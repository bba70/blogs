package sync

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/bba70/blogs/internal/module/auth"
	"github.com/bba70/blogs/internal/pkg/response"
	"github.com/go-chi/chi/v5"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler    { return &Handler{svc: svc} }
func principal(r *http.Request) Principal { return Principal{IsOwner: auth.IsOwner(r.Context())} }
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return ErrInvalid
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return ErrInvalid
	}
	return nil
}
func respond(w http.ResponseWriter, status int, value any, err error) {
	if err == nil {
		response.JSON(w, status, value)
		return
	}
	switch {
	case errors.Is(err, ErrUnauthorized):
		response.Error(w, 401, response.CodeUnauthorized, ErrUnauthorized.Error())
	case errors.Is(err, ErrInvalid):
		response.Error(w, 400, response.CodeValidation, ErrInvalid.Error())
	case errors.Is(err, ErrNotFound):
		response.Error(w, 404, response.CodeNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrLease):
		response.Error(w, 409, response.CodeConflict, ErrLease.Error())
	case errors.Is(err, ErrConflict), errors.Is(err, ErrUnsafeRetry):
		response.Error(w, 409, response.CodeConflict, "任务冲突或需先核对结果")
	default:
		response.Error(w, 500, response.CodeInternal, "同步服务暂不可用")
	}
}
func (h *Handler) Routes(owner func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(owner)
	r.Get("/status", func(w http.ResponseWriter, r *http.Request) {
		value, err := h.svc.Status(r.Context(), principal(r))
		respond(w, 200, value, err)
	})
	r.Get("/posts/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			respond(w, 0, nil, ErrInvalid)
			return
		}
		value, err := h.svc.PostStatus(r.Context(), principal(r), id)
		respond(w, 200, value, err)
	})
	r.Post("/jobs", func(w http.ResponseWriter, r *http.Request) {
		var req CreateRequest
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		value, err := h.svc.Create(r.Context(), principal(r), req)
		respond(w, 202, value, err)
	})
	r.Get("/jobs", func(w http.ResponseWriter, r *http.Request) {
		page, per := 1, 20
		var err error
		if v := r.URL.Query().Get("page"); v != "" {
			page, err = strconv.Atoi(v)
			if err != nil {
				respond(w, 0, nil, ErrInvalid)
				return
			}
		}
		if v := r.URL.Query().Get("per_page"); v != "" {
			per, err = strconv.Atoi(v)
			if err != nil {
				respond(w, 0, nil, ErrInvalid)
				return
			}
		}
		jobs, total, err := h.svc.List(r.Context(), principal(r), page, per)
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		response.JSONWithMeta(w, 200, jobs, response.Meta{Page: page, PerPage: per, Total: total})
	})
	r.Get("/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		value, err := h.svc.Get(r.Context(), principal(r), chi.URLParam(r, "id"))
		respond(w, 200, value, err)
	})
	r.Post("/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		value, err := h.svc.Retry(r.Context(), principal(r), chi.URLParam(r, "id"))
		respond(w, 202, value, err)
	})
	r.Post("/scans", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		value, err := h.svc.Scan(r.Context(), principal(r), req.IdempotencyKey)
		respond(w, 202, value, err)
	})
	return r
}

// This router is mounted only on the independent worker listener.
func (h *Handler) WorkerRoutes(credential string) http.Handler {
	r := chi.NewRouter()
	expected := sha256.Sum256([]byte(credential))
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			supplied, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			actual := sha256.Sum256([]byte(supplied))
			if !ok || len(credential) < 32 || subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 {
				response.Error(w, 401, response.CodeUnauthorized, "invalid worker credential")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	})
	r.Post("/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var req Worker
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		err := h.svc.Heartbeat(r.Context(), req)
		respond(w, 200, map[string]any{"accepted": err == nil}, err)
	})
	r.Post("/claim", func(w http.ResponseWriter, r *http.Request) {
		var req Worker
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		claim, err := h.svc.Claim(r.Context(), req)
		if err == nil && claim == nil {
			w.WriteHeader(204)
			return
		}
		respond(w, 200, claim, err)
	})
	r.Post("/attempts/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		var req Event
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		err := h.svc.Event(r.Context(), chi.URLParam(r, "id"), req, nil)
		respond(w, 200, map[string]any{"accepted": err == nil}, err)
	})
	r.Post("/attempts/{id}/result", func(w http.ResponseWriter, r *http.Request) {
		var req Result
		if err := decode(w, r, &req); err != nil {
			respond(w, 0, nil, err)
			return
		}
		err := h.svc.Event(r.Context(), chi.URLParam(r, "id"), req.Event, &req)
		respond(w, 200, map[string]any{"accepted": err == nil}, err)
	})
	return r
}
