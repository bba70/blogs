package media

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/bba70/blogs/internal/module/auth"
	"github.com/bba70/blogs/internal/pkg/response"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	service *Service
	reader  Reader
	manager *Manager
}

func NewHandler(service *Service, reader Reader) *Handler {
	return &Handler{service: service, reader: reader}
}

func (h *Handler) WithManager(manager *Manager) *Handler {
	h.manager = manager
	return h
}

func (h *Handler) Routes(ownerOnly func(http.Handler) http.Handler) chi.Router {
	r := chi.NewRouter()
	r.With(ownerOnly).Post("/", h.Upload)
	if h.manager != nil {
		r.Post("/resolve", h.Resolve)
		r.Get("/proxy", h.Proxy)
		r.With(ownerOnly).Get("/preview-proxy", h.PreviewProxy)
		r.Get("/public/{token}", h.PublicAsset)
		r.With(ownerOnly).Get("/private/{id}", h.PrivateAsset)
		r.Route("/admin", func(ar chi.Router) {
			ar.Use(ownerOnly)
			ar.Get("/overview", h.AdminOverview)
			ar.Get("/assets", h.AdminListAssets)
			ar.Get("/tasks", h.AdminListTasks)
			ar.Get("/migrations", h.AdminListMigrations)
			if h.manager.cfg.ManualOnly {
				return
			}
			ar.Put("/settings", h.AdminUpdateSettings)
			ar.Put("/references/{id}/strategy", h.AdminUpdateStrategy)
			ar.Post("/tasks/{id}/retry", h.AdminRetryTask)
			ar.Post("/assets/{id}/replace/preview", h.AdminReplacePreview)
			ar.Post("/assets/{id}/replace/confirm", h.AdminReplaceConfirm)
			ar.Post("/migrations", h.AdminStartMigration)
		})
	}
	r.Get("/{name}", h.Get)
	return r
}

func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOwner(r.Context()) {
		response.Error(w, 401, response.CodeUnauthorized, "authentication required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxImageSize+(1<<20))
	defer r.Body.Close()
	multipart, err := r.MultipartReader()
	if err != nil {
		response.Error(w, 400, response.CodeValidation, "multipart image file is required")
		return
	}
	for {
		part, err := multipart.NextPart()
		if err != nil {
			h.uploadError(w, err)
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, MaxImageSize+1))
		part.Close()
		if err != nil {
			h.uploadError(w, err)
			return
		}
		var url string
		if h.manager != nil && h.manager.cfg.ManualOnly {
			// An explicit author upload is the only write to R2 in this mode.
			url, err = h.manager.StoreAttachment(r.Context(), data)
		} else {
			url, err = h.service.Upload(r.Context(), auth.IsOwner(r.Context()), data)
		}
		if err != nil {
			h.uploadError(w, err)
			return
		}
		response.JSON(w, http.StatusCreated, struct {
			URL string `json:"url"`
		}{url})
		return
	}
}

func (h *Handler) uploadError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, ErrTooLarge), errors.As(err, &tooLarge):
		response.Error(w, 413, response.CodeValidation, "image exceeds 5 MB")
	case errors.Is(err, ErrUnauthorized):
		response.Error(w, 401, response.CodeUnauthorized, "authentication required")
	case errors.Is(err, ErrInvalidImage), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		response.Error(w, 400, response.CodeValidation, "a valid JPEG, PNG or GIF image is required")
	default:
		slog.Error("image upload failed", "error", err)
		response.Error(w, 500, response.CodeInternal, "image upload failed")
	}
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	name := chi.URLParam(r, "name")
	if h.manager != nil {
		legacyURL := URLPrefix + name
		owner := auth.IsOwner(r.Context())
		if !owner {
			allowed, err := h.manager.repo.PublicUpload(r.Context(), legacyURL)
			if err != nil || !allowed {
				response.Error(w, http.StatusNotFound, response.CodeNotFound, "image not found")
				return
			}
		}
		found, img, isPublic, err := h.manager.ServeLegacyURL(r.Context(), owner, legacyURL)
		if found || err != nil {
			if err != nil {
				if errors.Is(err, ErrNotFound) || errors.Is(err, ErrObjectNotFound) {
					response.Error(w, http.StatusNotFound, response.CodeNotFound, "image not found")
				} else {
					slog.Error("legacy media read failed", "error", err)
					response.Error(w, http.StatusInternalServerError, response.CodeInternal, "image unavailable")
				}
				return
			}
			writeImageBytes(w, img, isPublic)
			return
		}
	}

	file, err := h.reader.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			response.Error(w, 404, response.CodeNotFound, "image not found")
		} else {
			slog.Error("image read failed", "error", err)
			response.Error(w, 500, response.CodeInternal, "image unavailable")
		}
		return
	}
	defer file.Content.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Vary", "Cookie")
	http.ServeContent(w, r, file.Name, file.Modified, file.Content)
}

func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var req ResolveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "invalid resolve payload")
		return
	}
	res, err := h.manager.Resolve(r.Context(), auth.IsOwner(r.Context()), req)
	if err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "unable to resolve media URLs")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	response.JSON(w, http.StatusOK, res)
}

func (h *Handler) Proxy(w http.ResponseWriter, r *http.Request) {
	ownerType := r.URL.Query().Get("owner_type")
	ownerID, err := strconv.ParseInt(r.URL.Query().Get("owner_id"), 10, 64)
	src := r.URL.Query().Get("src")
	if (ownerType != "post" && ownerType != "moment") || err != nil || ownerID <= 0 || src == "" {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "invalid proxy parameters")
		return
	}
	img, isPublic, err := h.manager.ServeProxy(r.Context(), auth.IsOwner(r.Context()), ownerType, ownerID, src)
	if err != nil {
		writeDeliveryError(w, err)
		return
	}
	writeImageBytes(w, img, isPublic)
}

func (h *Handler) PreviewProxy(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("src")
	if src == "" {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "src is required")
		return
	}
	img, err := h.manager.ServePreviewProxy(r.Context(), auth.IsOwner(r.Context()), src)
	if err != nil {
		writeDeliveryError(w, err)
		return
	}
	writeImageBytes(w, img, false)
}

func (h *Handler) PublicAsset(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	if token == "" {
		response.Error(w, http.StatusNotFound, response.CodeNotFound, "image not found")
		return
	}
	img, _, err := h.manager.ServePublicAsset(r.Context(), token)
	if err != nil {
		writeDeliveryError(w, err)
		return
	}
	writeImageBytes(w, img, true)
}

func (h *Handler) PrivateAsset(w http.ResponseWriter, r *http.Request) {
	assetID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || assetID <= 0 {
		response.Error(w, http.StatusNotFound, response.CodeNotFound, "image not found")
		return
	}
	refID, _ := strconv.ParseInt(r.URL.Query().Get("ref"), 10, 64)
	exp, _ := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	sig := r.URL.Query().Get("sig")
	img, _, err := h.manager.ServePrivateAsset(r.Context(), auth.IsOwner(r.Context()), assetID, refID, exp, sig)
	if err != nil {
		writeDeliveryError(w, err)
		return
	}
	writeImageBytes(w, img, false)
}

func writeImageBytes(w http.ResponseWriter, img CachedImage, isPublic bool) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if img.ContentType != "" {
		w.Header().Set("Content-Type", img.ContentType)
	}
	if isPublic {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Cookie")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(img.Data)
}

func writeDeliveryError(w http.ResponseWriter, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var fe *FetchError
	switch {
	case errors.Is(err, ErrUnauthorized):
		response.Error(w, http.StatusForbidden, response.CodeForbidden, "forbidden")
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrObjectNotFound):
		response.Error(w, http.StatusNotFound, response.CodeNotFound, "image not found")
	case errors.As(err, &fe):
		switch fe.Category {
		case ErrorCategoryQuotaExceeded:
			w.Header().Set("X-Media-Skip-Proxy", "quota")
			response.Error(w, http.StatusTooManyRequests, response.CodeRateLimited, "proxy quota exceeded")
		case ErrorCategoryAuthRequired:
			response.Error(w, http.StatusBadGateway, response.CodeInternal, "upstream requires authentication")
		case ErrorCategoryNotFound:
			response.Error(w, http.StatusNotFound, response.CodeNotFound, "upstream image not found")
		case ErrorCategoryInvalidImage:
			response.Error(w, http.StatusBadGateway, response.CodeInternal, "invalid upstream image")
		default:
			response.Error(w, http.StatusBadGateway, response.CodeInternal, "upstream image unavailable")
		}
	default:
		slog.Error("media delivery failed", "error", err)
		response.Error(w, http.StatusBadGateway, response.CodeInternal, "image unavailable")
	}
}
