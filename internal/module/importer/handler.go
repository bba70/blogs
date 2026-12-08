package importer

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/bba70/blogs/internal/module/auth"
	"github.com/bba70/blogs/internal/module/blog"
	"github.com/bba70/blogs/internal/pkg/response"
	"github.com/go-chi/chi/v5"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }
func reply(w http.ResponseWriter, status int, value any, err error) {
	if err == nil {
		response.JSON(w, status, value)
		return
	}
	switch {
	case errors.Is(err, ErrUnauthorized):
		response.Error(w, 401, response.CodeUnauthorized, ErrUnauthorized.Error())
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrBlocked):
		response.Error(w, 400, response.CodeValidation, "文件或导入选项无效，请检查预检结果")
	case errors.Is(err, ErrExpired):
		response.Error(w, 410, response.CodeNotFound, "预检已过期，请重新上传")
	case errors.Is(err, ErrNotFound):
		response.Error(w, 404, response.CodeNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrConflict), errors.Is(err, blog.ErrSlugExists):
		response.Error(w, 409, response.CodeConflict, "来源、版本或文章地址冲突，未覆盖已有文章")
	default:
		response.Error(w, 500, response.CodeInternal, "导入暂时失败，请稍后重试")
	}
}
func (h *Handler) Routes(owner func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(owner)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	})
	r.Post("/markdown/preview", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, MaxUpload+(1<<20))
		reader, err := r.MultipartReader()
		if err != nil {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "file" || part.FileName() == "" {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		name := part.FileName()
		data, err := readLimited(part, MaxUpload)
		part.Close()
		if err != nil {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		if _, err = reader.NextPart(); err != io.EOF {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		preview, err := h.svc.Preview(r.Context(), auth.IsOwner(r.Context()), name, data)
		reply(w, 201, preview, err)
	})
	r.Get("/markdown/{id}", func(w http.ResponseWriter, r *http.Request) {
		value, err := h.svc.Get(r.Context(), auth.IsOwner(r.Context()), chi.URLParam(r, "id"))
		reply(w, 200, value, err)
	})
	r.Post("/markdown/{id}/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req ConfirmRequest
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		if decoder.Decode(new(any)) != io.EOF {
			reply(w, 0, nil, ErrInvalid)
			return
		}
		value, err := h.svc.Confirm(r.Context(), auth.IsOwner(r.Context()), chi.URLParam(r, "id"), req)
		reply(w, 201, value, err)
	})
	r.Get("/markdown/{id}/assets/{hash}", func(w http.ResponseWriter, r *http.Request) {
		preview, err := h.svc.Get(r.Context(), auth.IsOwner(r.Context()), chi.URLParam(r, "id"))
		if err != nil {
			reply(w, 0, nil, err)
			return
		}
		id := chi.URLParam(r, "hash")
		for _, asset := range preview.Assets {
			if asset.SHA256 == id {
				w.Header().Set("Content-Type", asset.MediaType)
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Security-Policy", "default-src 'none'")
				http.ServeContent(w, r, "image", preview.ExpiresAt, strings.NewReader(string(asset.Content)))
				return
			}
		}
		reply(w, 0, nil, ErrNotFound)
	})
	return r
}
