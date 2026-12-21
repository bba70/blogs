package media

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/bba70/blogs/internal/pkg/response"
	"github.com/go-chi/chi/v5"
)

func (h *Handler) AdminOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := h.manager.GetOverview(r.Context())
	if err != nil {
		slog.Error("media overview failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法读取媒体库概览")
		return
	}
	response.JSON(w, http.StatusOK, overview)
}

func (h *Handler) AdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var req Settings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "设置参数格式无效")
		return
	}
	updated, err := h.manager.UpdateSettings(r.Context(), req)
	if err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "限额或缓存参数不合法，请检查数值范围")
		return
	}
	response.JSON(w, http.StatusOK, updated)
}

func (h *Handler) AdminListAssets(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("filter")
	query := r.URL.Query().Get("q")
	assets, unlinked, err := h.manager.ListAssets(r.Context(), filter, query)
	if err != nil {
		slog.Error("list media assets failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法读取媒体资源列表")
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{
		"assets":              assets,
		"unlinked_references": unlinked,
	})
}

func (h *Handler) AdminUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	refID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || refID <= 0 {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "无效的引用标识")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		Strategy string `json:"strategy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "请求格式无效")
		return
	}
	ref, err := h.manager.UpdateReferenceStrategy(r.Context(), refID, req.Strategy)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			response.Error(w, http.StatusNotFound, response.CodeNotFound, "引用记录不存在")
			return
		}
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "策略参数必须是 mirror_r2 或 external_only")
		return
	}
	response.JSON(w, http.StatusOK, ref)
}

func (h *Handler) AdminListTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := h.manager.ListTasks(r.Context())
	if err != nil {
		slog.Error("list mirror tasks failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法读取转存任务")
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (h *Handler) AdminRetryTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || taskID <= 0 {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "无效的任务标识")
		return
	}
	task, err := h.manager.RetryTask(r.Context(), taskID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			response.Error(w, http.StatusNotFound, response.CodeNotFound, "转存任务不存在")
			return
		}
		slog.Error("retry mirror task failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法重试该任务")
		return
	}
	response.JSON(w, http.StatusOK, task)
}

func (h *Handler) AdminReplacePreview(w http.ResponseWriter, r *http.Request) {
	assetID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || assetID <= 0 {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "无效的资源标识")
		return
	}
	preview, err := h.manager.PreviewAssetReplacement(r.Context(), assetID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			response.Error(w, http.StatusNotFound, response.CodeNotFound, "媒体资源不存在")
			return
		}
		slog.Error("replace preview failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法生成替换影响清单")
		return
	}
	response.JSON(w, http.StatusOK, preview)
}

func (h *Handler) AdminReplaceConfirm(w http.ResponseWriter, r *http.Request) {
	assetID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || assetID <= 0 {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "无效的资源标识")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxExternalImageSize+(1<<20))
	if err := r.ParseMultipartForm(MaxExternalImageSize + (1 << 20)); err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "请上传有效的新图片文件（不超过 10 MB）")
		return
	}
	defer r.MultipartForm.RemoveAll()
	manifestHash := r.PostForm.Get("manifest_hash")
	if manifestHash == "" {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "缺少二次确认清单校验值")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "请选择用于替换的新图片")
		return
	}
	data, readErr := io.ReadAll(io.LimitReader(file, MaxExternalImageSize+1))
	file.Close()
	if readErr != nil {
		response.Error(w, http.StatusBadRequest, response.CodeValidation, "读取图片文件失败")
		return
	}
	newAsset, preview, err := h.manager.ConfirmAssetReplacement(r.Context(), assetID, manifestHash, data)
	if err != nil {
		switch {
		case errors.Is(err, ErrManifestChanged):
			response.JSON(w, http.StatusConflict, map[string]any{
				"reason":  "manifest_changed",
				"message": "受影响引用范围已变化，请核对最新清单后再次确认。",
				"preview": preview,
			})
			return
		case errors.Is(err, ErrNotFound):
			response.Error(w, http.StatusNotFound, response.CodeNotFound, "原媒体资源不存在")
			return
		case errors.Is(err, ErrTooLarge):
			response.Error(w, http.StatusRequestEntityTooLarge, response.CodeValidation, "图片大小超过 10 MB 限制")
			return
		case errors.Is(err, ErrInvalidImage):
			response.Error(w, http.StatusBadRequest, response.CodeValidation, "请上传有效的 JPEG、PNG、GIF 或 WebP 图片")
			return
		default:
			slog.Error("confirm replace failed", "error", err)
			response.Error(w, http.StatusInternalServerError, response.CodeInternal, "替换失败，已保留原图及全部引用")
			return
		}
	}
	response.JSON(w, http.StatusOK, map[string]any{
		"asset":   newAsset,
		"preview": preview,
	})
}

func (h *Handler) AdminStartMigration(w http.ResponseWriter, r *http.Request) {
	run, err := h.manager.StartHistoricalMigration(r.Context())
	if err != nil {
		switch {
		case errors.Is(err, ErrR2Unconfigured):
			response.Error(w, http.StatusBadRequest, response.CodeValidation, "尚未配置 Cloudflare R2，无法执行历史图片迁移")
		case errors.Is(err, ErrMigrationBusy):
			response.Error(w, http.StatusConflict, response.CodeConflict, "已有历史迁移任务正在执行，请等待完成")
		default:
			slog.Error("start historical migration failed", "error", err)
			response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法启动历史迁移任务")
		}
		return
	}
	response.JSON(w, http.StatusAccepted, run)
}

func (h *Handler) AdminListMigrations(w http.ResponseWriter, r *http.Request) {
	runs, err := h.manager.ListMigrationRuns(r.Context())
	if err != nil {
		slog.Error("list migrations failed", "error", err)
		response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法读取迁移记录")
		return
	}
	response.JSON(w, http.StatusOK, map[string]any{"runs": runs})
}
