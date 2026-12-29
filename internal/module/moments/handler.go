package moments

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/bba70/blogs/internal/module/auth"
	"github.com/bba70/blogs/internal/pkg/response"
	"github.com/go-chi/chi/v5"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) Routes(ownerOnly func(http.Handler) http.Handler) chi.Router {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			// Both public switches can change, including after a photo has been shared.
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Add("Vary", "Cookie")
			next.ServeHTTP(w, req)
		})
	})
	r.Get("/", h.list)
	r.Get("/settings", h.settings)
	r.Get("/images/{id}", h.image)
	r.Get("/{id}", h.get)
	r.With(ownerOnly).Post("/", h.save)
	r.With(ownerOnly).Put("/settings", h.updateSettings)
	r.With(ownerOnly).Put("/{id}", h.save)
	r.With(ownerOnly).Delete("/{id}", h.delete)
	return r
}

type settingsPayload struct {
	Public bool `json:"public"`
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	public, err := h.service.Public(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, settingsPayload{Public: public})
}

func (h *Handler) updateSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var payload struct {
		Public *bool `json:"public"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Public == nil {
		writeError(w, ErrInput)
		return
	}
	if err := h.service.SetPublic(r.Context(), *payload.Public); err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, settingsPayload{Public: *payload.Public})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	var before int64
	if value := r.URL.Query().Get("before"); value != "" {
		var err error
		before, err = strconv.ParseInt(value, 10, 64)
		if err != nil || before <= 0 {
			writeError(w, ErrInput)
			return
		}
	}
	page, err := h.service.List(r.Context(), auth.IsOwner(r.Context()), before)
	if err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, page)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := entryID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := h.service.Get(r.Context(), auth.IsOwner(r.Context()), id)
	if err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, entry)
}

func (h *Handler) image(w http.ResponseWriter, r *http.Request) {
	id, err := entryID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	image, err := h.service.GetImage(r.Context(), auth.IsOwner(r.Context()), id)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", image.MIME)
	_, _ = w.Write(image.Data)
}

func (h *Handler) save(w http.ResponseWriter, r *http.Request) {
	id, status := int64(0), http.StatusCreated
	if r.Method == http.MethodPut {
		var err error
		id, err = entryID(r)
		if err != nil {
			writeError(w, err)
			return
		}
		status = http.StatusOK
	}
	draft, err := readDraft(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := h.service.Save(r.Context(), id, draft)
	if err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, status, entry)
}

func readDraft(w http.ResponseWriter, r *http.Request) (Draft, error) {
	const maxRequest = MaxUpload + 64<<10
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	if err := r.ParseMultipartForm(maxRequest); err != nil {
		return Draft{}, ErrImages
	}
	defer r.MultipartForm.RemoveAll()
	public := false
	if value := r.PostForm.Get("public"); value != "" {
		var err error
		public, err = strconv.ParseBool(value)
		if err != nil {
			return Draft{}, ErrInput
		}
	}
	draft := Draft{Body: r.PostForm.Get("body"), Public: public}
	kept := r.PostForm["keep"]
	imageURLs := r.PostForm["image_urls"]
	files := r.MultipartForm.File["images"]
	if len(kept)+len(files)+len(imageURLs) > MaxImages {
		return Draft{}, ErrInput
	}
	draft.ImageURLs = imageURLs
	for _, value := range kept {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return Draft{}, ErrInput
		}
		draft.KeepImages = append(draft.KeepImages, id)
	}
	for _, file := range files {
		reader, err := file.Open()
		if err != nil {
			return Draft{}, ErrImages
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return Draft{}, ErrImages
		}
		draft.Images = append(draft.Images, data)
	}
	return draft, nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := entryID(r)
	if err == nil {
		err = h.service.Delete(r.Context(), id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func entryID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInput), errors.Is(err, ErrImages), errors.Is(err, ErrImageURL):
		response.Error(w, http.StatusBadRequest, response.CodeValidation, err.Error())
	case errors.Is(err, ErrNotFound):
		response.Error(w, http.StatusNotFound, response.CodeNotFound, err.Error())
	default:
		slog.Error("moment request failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "暂时无法处理动态，请重试。")
	}
}
