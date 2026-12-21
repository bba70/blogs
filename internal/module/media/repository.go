package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bba70/blogs/internal/pkg/markdownmedia"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound        = errors.New("media resource not found")
	ErrManifestChanged = errors.New("affected references changed since preview")
	ErrMigrationBusy   = errors.New("a historical migration is already running")
)

var shanghaiLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}()

type Repository struct {
	pool       *pgxpool.Pool
	manualOnly bool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) GetSettings(ctx context.Context) (Settings, error) {
	var s Settings
	err := r.pool.QueryRow(ctx, `
		SELECT proxy_daily_limit_bytes, proxy_monthly_limit_bytes, r2_storage_limit_bytes,
		       cache_max_bytes, cache_ttl_seconds, retry_max_attempts, retention_days, updated_at
		FROM media_settings WHERE singleton = TRUE`).Scan(
		&s.ProxyDailyLimitBytes, &s.ProxyMonthlyLimitBytes, &s.R2StorageLimitBytes,
		&s.CacheMaxBytes, &s.CacheTTLSeconds, &s.RetryMaxAttempts, &s.RetentionDays, &s.UpdatedAt,
	)
	return s, err
}

func (r *Repository) UpdateSettings(ctx context.Context, s Settings) (Settings, error) {
	var out Settings
	err := r.pool.QueryRow(ctx, `
		UPDATE media_settings
		SET proxy_daily_limit_bytes = $1,
		    proxy_monthly_limit_bytes = $2,
		    r2_storage_limit_bytes = $3,
		    cache_max_bytes = $4,
		    cache_ttl_seconds = $5,
		    retry_max_attempts = $6,
		    retention_days = $7,
		    updated_at = NOW()
		WHERE singleton = TRUE
		RETURNING proxy_daily_limit_bytes, proxy_monthly_limit_bytes, r2_storage_limit_bytes,
		          cache_max_bytes, cache_ttl_seconds, retry_max_attempts, retention_days, updated_at`,
		s.ProxyDailyLimitBytes, s.ProxyMonthlyLimitBytes, s.R2StorageLimitBytes,
		s.CacheMaxBytes, s.CacheTTLSeconds, s.RetryMaxAttempts, s.RetentionDays,
	).Scan(
		&out.ProxyDailyLimitBytes, &out.ProxyMonthlyLimitBytes, &out.R2StorageLimitBytes,
		&out.CacheMaxBytes, &out.CacheTTLSeconds, &out.RetryMaxAttempts, &out.RetentionDays, &out.UpdatedAt,
	)
	return out, err
}

// CheckPostAccess verifies whether viewer (owner or anonymous) can view the post,
// and returns all currently referenced image URLs in that post (cover + body).
func (r *Repository) CheckPostAccess(ctx context.Context, isOwner bool, postID int64, slug string) (ContentOwnerInfo, map[string]struct{}, error) {
	var (
		id       int64
		status   string
		kind     string
		coverURL string
		content  string
		err      error
	)
	if postID > 0 {
		err = r.pool.QueryRow(ctx, `SELECT id, status, kind, cover_url, content FROM posts WHERE id = $1`, postID).
			Scan(&id, &status, &kind, &coverURL, &content)
	} else if slug != "" {
		err = r.pool.QueryRow(ctx, `SELECT id, status, kind, cover_url, content FROM posts WHERE slug = $1`, slug).
			Scan(&id, &status, &kind, &coverURL, &content)
	} else {
		return ContentOwnerInfo{}, nil, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ContentOwnerInfo{}, nil, nil
	}
	if err != nil {
		return ContentOwnerInfo{}, nil, err
	}
	isPublic := status == "published" && kind == "article"
	if !isOwner && !isPublic {
		return ContentOwnerInfo{Exists: true, OwnerID: id, IsPublic: false}, nil, nil
	}
	refs := make(map[string]struct{})
	if c := strings.TrimSpace(coverURL); c != "" {
		refs[c] = struct{}{}
	}
	for _, raw := range markdownmedia.URLs([]byte(content)) {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			refs[trimmed] = struct{}{}
		}
	}
	return ContentOwnerInfo{Exists: true, OwnerID: id, IsPublic: isPublic}, refs, nil
}

// CheckMomentAccess verifies whether viewer can view the moment and returns all
// image URLs currently attached to that moment.
func (r *Repository) CheckMomentAccess(ctx context.Context, isOwner bool, momentID int64) (ContentOwnerInfo, map[string]struct{}, error) {
	if momentID <= 0 {
		return ContentOwnerInfo{}, nil, nil
	}
	var (
		momentPublic bool
		modulePublic bool
	)
	err := r.pool.QueryRow(ctx, `
		SELECT m.public, (SELECT public FROM moment_settings WHERE singleton = TRUE)
		FROM moments m WHERE m.id = $1`, momentID).Scan(&momentPublic, &modulePublic)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContentOwnerInfo{}, nil, nil
	}
	if err != nil {
		return ContentOwnerInfo{}, nil, err
	}
	isPublic := momentPublic && modulePublic
	if !isOwner && !isPublic {
		return ContentOwnerInfo{Exists: true, OwnerID: momentID, IsPublic: false}, nil, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT id, COALESCE(external_url, '') FROM moment_images WHERE moment_id = $1`, momentID)
	if err != nil {
		return ContentOwnerInfo{}, nil, err
	}
	defer rows.Close()
	refs := make(map[string]struct{})
	for rows.Next() {
		var imgID int64
		var extURL string
		if err := rows.Scan(&imgID, &extURL); err != nil {
			return ContentOwnerInfo{}, nil, err
		}
		if extURL != "" {
			refs[extURL] = struct{}{}
		} else {
			refs[fmt.Sprintf("/api/v1/moments/images/%d", imgID)] = struct{}{}
		}
	}
	return ContentOwnerInfo{Exists: true, OwnerID: momentID, IsPublic: isPublic}, refs, rows.Err()
}

func (r *Repository) GetReferencesByOwner(ctx context.Context, ownerType string, ownerID int64) ([]Reference, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, owner_type, owner_id, slot, source_url, source_kind, strategy,
		       strategy_manual, manual_override, asset_id, source_etag, source_last_modified,
		       source_checked_at, created_at, updated_at
		FROM media_references
		WHERE owner_type = $1 AND owner_id = $2
		ORDER BY id`, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Reference
	for rows.Next() {
		var ref Reference
		if err := rows.Scan(
			&ref.ID, &ref.OwnerType, &ref.OwnerID, &ref.Slot, &ref.SourceURL,
			&ref.SourceKind, &ref.Strategy, &ref.StrategyManual, &ref.ManualOverride,
			&ref.AssetID, &ref.SourceETag, &ref.SourceLastModified, &ref.SourceCheckedAt,
			&ref.CreatedAt, &ref.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, ref)
	}
	return list, rows.Err()
}

func (r *Repository) GetReferenceByID(ctx context.Context, id int64) (*Reference, error) {
	var ref Reference
	err := r.pool.QueryRow(ctx, `
		SELECT id, owner_type, owner_id, slot, source_url, source_kind, strategy,
		       strategy_manual, manual_override, asset_id, source_etag, source_last_modified,
		       source_checked_at, created_at, updated_at
		FROM media_references WHERE id = $1`, id).Scan(
		&ref.ID, &ref.OwnerType, &ref.OwnerID, &ref.Slot, &ref.SourceURL,
		&ref.SourceKind, &ref.Strategy, &ref.StrategyManual, &ref.ManualOverride,
		&ref.AssetID, &ref.SourceETag, &ref.SourceLastModified, &ref.SourceCheckedAt,
		&ref.CreatedAt, &ref.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

func (r *Repository) GetAssetByID(ctx context.Context, id int64) (*Asset, error) {
	return scanAsset(r.pool.QueryRow(ctx, assetSelectSQL+` WHERE id = $1`, id))
}

func (r *Repository) GetAssetBySHA256(ctx context.Context, sum string) (*Asset, error) {
	return scanAsset(r.pool.QueryRow(ctx, assetSelectSQL+` WHERE sha256 = $1`, sum))
}

func (r *Repository) GetPublicAssetByToken(ctx context.Context, token string) (*Asset, error) {
	return scanAsset(r.pool.QueryRow(ctx, assetSelectSQL+` WHERE public_token = $1 AND public_enabled = TRUE AND EXISTS (
		SELECT 1 FROM media_references mr
		WHERE mr.asset_id=media_assets.id AND (
			(mr.owner_type='post' AND EXISTS(SELECT 1 FROM posts p WHERE p.id=mr.owner_id AND p.status='published' AND p.kind='article'))
			OR (mr.owner_type='moment' AND EXISTS(SELECT 1 FROM moments m WHERE m.id=mr.owner_id AND m.public)
			    AND (SELECT public FROM moment_settings WHERE singleton))
		))`, token))
}

const assetSelectSQL = `
	SELECT id, sha256, mime_type, extension, size_bytes, width, height,
	       storage_backend, object_key, public_token, public_enabled,
	       public_revoked_at, purge_pending, purge_url, purge_attempts,
	       purge_last_error, unreferenced_since, created_at, updated_at
	FROM media_assets`

func scanAsset(row pgx.Row) (*Asset, error) {
	var a Asset
	err := row.Scan(
		&a.ID, &a.SHA256, &a.MIMEType, &a.Extension, &a.SizeBytes, &a.Width, &a.Height,
		&a.StorageBackend, &a.ObjectKey, &a.PublicToken, &a.PublicEnabled,
		&a.PublicRevokedAt, &a.PurgePending, &a.PurgeURL, &a.PurgeAttempts,
		&a.PurgeLastError, &a.UnreferencedSince, &a.CreatedAt, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// UpsertAssetBySHA256 atomically deduplicates concurrent asset writes by SHA-256.
// If an existing asset was stored locally and is now being uploaded to R2, it upgrades
// the storage backend to r2 cleanly.
func (r *Repository) UpsertAssetBySHA256(ctx context.Context, a Asset) (*Asset, bool, error) {
	token, err := randomHex(16)
	if err != nil {
		return nil, false, err
	}
	var existed bool
	var out Asset
	err = r.pool.QueryRow(ctx, `
		INSERT INTO media_assets (
			sha256, mime_type, extension, size_bytes, width, height,
			storage_backend, object_key, public_token, unreferenced_since
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW())
		ON CONFLICT (sha256) DO UPDATE SET
			storage_backend = CASE
				WHEN EXCLUDED.storage_backend = 'r2' THEN 'r2'
				ELSE media_assets.storage_backend
			END,
			object_key = CASE
				WHEN EXCLUDED.storage_backend = 'r2' THEN EXCLUDED.object_key
				ELSE media_assets.object_key
			END,
			width = CASE WHEN media_assets.width = 0 THEN EXCLUDED.width ELSE media_assets.width END,
			height = CASE WHEN media_assets.height = 0 THEN EXCLUDED.height ELSE media_assets.height END,
			unreferenced_since = CASE WHEN media_assets.unreferenced_since IS NULL THEN NULL ELSE NOW() END,
			updated_at = NOW()
		RETURNING id, sha256, mime_type, extension, size_bytes, width, height,
		          storage_backend, object_key, public_token, public_enabled,
		          public_revoked_at, purge_pending, purge_url, purge_attempts,
		          purge_last_error, unreferenced_since, created_at, updated_at,
		          (xmax <> 0)`,
		a.SHA256, a.MIMEType, a.Extension, a.SizeBytes, a.Width, a.Height,
		a.StorageBackend, a.ObjectKey, token,
	).Scan(
		&out.ID, &out.SHA256, &out.MIMEType, &out.Extension, &out.SizeBytes, &out.Width, &out.Height,
		&out.StorageBackend, &out.ObjectKey, &out.PublicToken, &out.PublicEnabled,
		&out.PublicRevokedAt, &out.PurgePending, &out.PurgeURL, &out.PurgeAttempts,
		&out.PurgeLastError, &out.UnreferencedSince, &out.CreatedAt, &out.UpdatedAt,
		&existed,
	)
	if err != nil {
		return nil, false, err
	}
	return &out, existed, nil
}

// RecomputeAssetState recalculates public visibility and 30-day recycling state
// for a single asset. When the last public reference disappears, it immediately
// disables public access, rotates public_token, and returns the revoked old token
// so callers can purge caches.
func (r *Repository) RecomputeAssetState(ctx context.Context, assetID int64, publicURLBuilder func(token string) string) (revokedOldToken string, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		revokedOldToken, err = recomputeAssetStateTx(ctx, tx, assetID, publicURLBuilder)
		return err
	})
	return revokedOldToken, err
}

func recomputeAssetStateTx(ctx context.Context, tx pgx.Tx, assetID int64, publicURLBuilder func(token string) string) (string, error) {
	var (
		wasPublic bool
		oldToken  string
	)
	err := tx.QueryRow(ctx, `SELECT public_enabled, public_token FROM media_assets WHERE id = $1 FOR UPDATE`, assetID).
		Scan(&wasPublic, &oldToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	var totalRefs, publicRefs int
	err = tx.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE
				(mr.owner_type = 'post' AND EXISTS (
					SELECT 1 FROM posts p WHERE p.id = mr.owner_id AND p.status = 'published' AND p.kind = 'article'
				))
				OR
				(mr.owner_type = 'moment' AND (SELECT public FROM moment_settings WHERE singleton = TRUE) = TRUE AND EXISTS (
					SELECT 1 FROM moments m WHERE m.id = mr.owner_id AND m.public = TRUE
				))
			)::int
		FROM media_references mr
		WHERE mr.asset_id = $1`, assetID).Scan(&totalRefs, &publicRefs)
	if err != nil {
		return "", err
	}

	if publicRefs > 0 {
		_, err = tx.Exec(ctx, `
			UPDATE media_assets
			SET public_enabled = TRUE,
			    public_revoked_at = NULL,
			    unreferenced_since = NULL,
			    updated_at = NOW()
			WHERE id = $1`, assetID)
		return "", err
	}

	// No public references remain.
	revokedToken := ""
	newToken := oldToken
	purgePending := false
	purgeURL := ""
	if wasPublic {
		revokedToken = oldToken
		generated, genErr := randomHex(16)
		if genErr != nil {
			return "", genErr
		}
		newToken = generated
		purgePending = true
		if publicURLBuilder != nil {
			purgeURL = publicURLBuilder(oldToken)
		}
		if purgeURL == "" {
			purgeURL = URLPrefix + "public/" + oldToken
		}
		if _, err := tx.Exec(ctx, `INSERT INTO media_purge_queue(url,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, purgeURL, assetID); err != nil {
			return "", err
		}
	}

	if totalRefs > 0 {
		// Still referenced by private content (drafts, essays, private moments).
		// Revoke public access immediately, but do NOT start 30-day recycling.
		_, err = tx.Exec(ctx, `
			UPDATE media_assets
			SET public_enabled = FALSE,
			    public_token = $2,
			    public_revoked_at = CASE WHEN $3 THEN NOW() ELSE public_revoked_at END,
			    purge_pending = CASE WHEN $3 THEN TRUE ELSE purge_pending END,
			    purge_url = CASE WHEN $3 THEN $4 ELSE purge_url END,
			    purge_attempts = CASE WHEN $3 THEN 0 ELSE purge_attempts END,
			    purge_last_error = CASE WHEN $3 THEN '' ELSE purge_last_error END,
			    unreferenced_since = NULL,
			    updated_at = NOW()
			WHERE id = $1`, assetID, newToken, purgePending, purgeURL)
		return revokedToken, err
	}

	// Zero references anywhere -> revoke public access AND start 30-day recycling timer.
	_, err = tx.Exec(ctx, `
		UPDATE media_assets
		SET public_enabled = FALSE,
		    public_token = $2,
		    public_revoked_at = CASE WHEN $3 THEN NOW() ELSE public_revoked_at END,
		    purge_pending = CASE WHEN $3 THEN TRUE ELSE purge_pending END,
		    purge_url = CASE WHEN $3 THEN $4 ELSE purge_url END,
		    purge_attempts = CASE WHEN $3 THEN 0 ELSE purge_attempts END,
		    purge_last_error = CASE WHEN $3 THEN '' ELSE purge_last_error END,
		    unreferenced_since = COALESCE(unreferenced_since, NOW()),
		    updated_at = NOW()
		WHERE id = $1`, assetID, newToken, purgePending, purgeURL)
	return revokedToken, err
}

// ReconcileOwnerReferences synchronizes media_references for a post or moment,
// returning affected asset IDs to recompute and reference IDs that need mirroring or source checks.
func (r *Repository) ReconcileOwnerReferences(ctx context.Context, ownerType string, ownerID int64, items []OwnerSlotURL, maxAttempts int) (affectedAssetIDs []int64, enqueuedRefIDs []int64, err error) {
	dedup := make(map[string]OwnerSlotURL, len(items))
	for _, it := range items {
		urlStr := strings.TrimSpace(it.SourceURL)
		if urlStr == "" {
			continue
		}
		key := it.Slot + "\x00" + urlStr
		dedup[key] = OwnerSlotURL{Slot: it.Slot, SourceURL: urlStr}
	}

	assetSet := make(map[int64]struct{})
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		rows, qErr := tx.Query(ctx, `
			SELECT id, slot, source_url, strategy, manual_override, asset_id
			FROM media_references
			WHERE owner_type = $1 AND owner_id = $2
			FOR UPDATE`, ownerType, ownerID)
		if qErr != nil {
			return qErr
		}
		type existingRow struct {
			id             int64
			slot           string
			sourceURL      string
			strategy       string
			manualOverride bool
			assetID        *int64
		}
		existing := make(map[string]existingRow)
		for rows.Next() {
			var er existingRow
			if err := rows.Scan(&er.id, &er.slot, &er.sourceURL, &er.strategy, &er.manualOverride, &er.assetID); err != nil {
				rows.Close()
				return err
			}
			existing[er.slot+"\x00"+er.sourceURL] = er
			if er.assetID != nil {
				assetSet[*er.assetID] = struct{}{}
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return rows.Err()
		}

		// Delete references no longer present in the content.
		for key, er := range existing {
			if _, keep := dedup[key]; !keep {
				if _, err := tx.Exec(ctx, `DELETE FROM media_references WHERE id = $1`, er.id); err != nil {
					return err
				}
			}
		}

		// Insert new references or enqueue source-change checks on existing ones.
		for key, it := range dedup {
			if er, exists := existing[key]; exists {
				if !r.manualOnly && er.strategy == StrategyMirrorR2 && !er.manualOverride {
					if err := upsertMirrorTaskTx(ctx, tx, er.id, er.sourceURL, maxAttempts); err != nil {
						return err
					}
					enqueuedRefIDs = append(enqueuedRefIDs, er.id)
				}
				continue
			}

			kind, strategy := ClassifySourceURL(it.SourceURL)
			var preAssetID *int64
			// If this is a legacy local URL already migrated, link its asset immediately.
			if kind == SourceLocalUpload || kind == SourceMomentBlob {
				var aliasAssetID int64
				if err := tx.QueryRow(ctx, `SELECT asset_id FROM media_legacy_aliases WHERE legacy_url = $1`, it.SourceURL).Scan(&aliasAssetID); err == nil {
					preAssetID = &aliasAssetID
					assetSet[aliasAssetID] = struct{}{}
				}
			}

			var refID int64
			if err := tx.QueryRow(ctx, `
				INSERT INTO media_references (owner_type, owner_id, slot, source_url, source_kind, strategy, asset_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				RETURNING id`,
				ownerType, ownerID, it.Slot, it.SourceURL, kind, strategy, preAssetID,
			).Scan(&refID); err != nil {
				return err
			}
			if !r.manualOnly && strategy == StrategyMirrorR2 {
				if err := upsertMirrorTaskTx(ctx, tx, refID, it.SourceURL, maxAttempts); err != nil {
					return err
				}
				enqueuedRefIDs = append(enqueuedRefIDs, refID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for id := range assetSet {
		affectedAssetIDs = append(affectedAssetIDs, id)
	}
	return affectedAssetIDs, enqueuedRefIDs, nil
}

func (r *Repository) DeleteOwnerReferences(ctx context.Context, ownerType string, ownerID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		DELETE FROM media_references
		WHERE owner_type = $1 AND owner_id = $2
		RETURNING asset_id`, ownerType, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := make(map[int64]struct{})
	for rows.Next() {
		var assetID *int64
		if err := rows.Scan(&assetID); err != nil {
			return nil, err
		}
		if assetID != nil {
			set[*assetID] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out, nil
}

func (r *Repository) ListMomentReferencedAssetIDs(ctx context.Context) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT asset_id FROM media_references
		WHERE owner_type = 'moment' AND asset_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func upsertMirrorTaskTx(ctx context.Context, tx pgx.Tx, refID int64, sourceURL string, maxAttempts int) error {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO media_mirror_tasks (reference_id, source_url, status, attempts, max_attempts, next_retry_at)
		VALUES ($1, $2, 'pending', 0, $3, NOW())
		ON CONFLICT (reference_id) DO UPDATE SET
			source_url = EXCLUDED.source_url,
			status = CASE WHEN media_mirror_tasks.status = 'running' THEN 'running' ELSE 'pending' END,
			attempts = CASE WHEN media_mirror_tasks.status = 'running' THEN media_mirror_tasks.attempts ELSE 0 END,
			max_attempts = EXCLUDED.max_attempts,
			next_retry_at = CASE WHEN media_mirror_tasks.status = 'running' THEN media_mirror_tasks.next_retry_at ELSE NOW() END,
			last_error = CASE WHEN media_mirror_tasks.status = 'running' THEN media_mirror_tasks.last_error ELSE '' END,
			error_category = CASE WHEN media_mirror_tasks.status = 'running' THEN media_mirror_tasks.error_category ELSE '' END,
			action_hint = CASE WHEN media_mirror_tasks.status = 'running' THEN media_mirror_tasks.action_hint ELSE '' END,
			updated_at = NOW()`, refID, sourceURL, maxAttempts)
	return err
}

func (r *Repository) EnqueueMirrorTask(ctx context.Context, refID int64, sourceURL string, maxAttempts int) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		return upsertMirrorTaskTx(ctx, tx, refID, sourceURL, maxAttempts)
	})
}

// ClaimNextMirrorTask atomically locks and marks the next due mirror task as running.
func (r *Repository) ClaimNextMirrorTask(ctx context.Context) (*MirrorTask, error) {
	var t MirrorTask
	err := r.pool.QueryRow(ctx, `
		WITH next_task AS (
			SELECT id FROM media_mirror_tasks
			WHERE status IN ('pending', 'failed') AND next_retry_at <= NOW()
			ORDER BY next_retry_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE media_mirror_tasks m
		SET status = 'running', attempts = m.attempts + 1, updated_at = NOW()
		FROM next_task
		WHERE m.id = next_task.id
		RETURNING m.id, m.reference_id, m.source_url, m.status, m.attempts, m.max_attempts,
		          m.next_retry_at, m.last_error, m.error_category, m.action_hint, m.created_at, m.updated_at`).Scan(
		&t.ID, &t.ReferenceID, &t.SourceURL, &t.Status, &t.Attempts, &t.MaxAttempts,
		&t.NextRetryAt, &t.LastError, &t.ErrorCategory, &t.ActionHint, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) CompleteMirrorTaskSuccess(ctx context.Context, taskID, refID, newAssetID int64, etag, lastModified string) (oldAssetID *int64, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT asset_id FROM media_references WHERE id = $1 AND NOT manual_override AND strategy='mirror_r2' FOR UPDATE`, refID).Scan(&oldAssetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrManifestChanged
			}
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE media_references
			SET asset_id = $2, source_etag = $3, source_last_modified = $4, source_checked_at = NOW(), updated_at = NOW()
			WHERE id = $1`, refID, newAssetID, etag, lastModified); err != nil {
			return err
		}
		// Publish the alias under the same lock as the reference. A concurrent
		// manual replacement must never be undone by a late worker.
		if _, err := tx.Exec(ctx, `INSERT INTO media_legacy_aliases(legacy_url,asset_id)
			SELECT source_url,asset_id FROM media_references WHERE id=$1 AND source_kind IN ('local_upload','moment_blob')
			ON CONFLICT(legacy_url) DO UPDATE SET asset_id=EXCLUDED.asset_id`, refID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE media_mirror_tasks
			SET status = 'succeeded', last_error = '', error_category = '', action_hint = '', updated_at = NOW()
			WHERE reference_id = $1 AND ($2::bigint=0 OR id=$2)`, refID, taskID)
		return err
	})
	return oldAssetID, err
}

func (r *Repository) CompleteMirrorTaskFailure(ctx context.Context, taskID int64, status, category, errMsg, hint string, nextRetry time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE media_mirror_tasks
		SET status = $2, error_category = $3, last_error = $4, action_hint = $5,
		    next_retry_at = $6, updated_at = NOW()
		WHERE id = $1`, taskID, status, category, errMsg, hint, nextRetry)
	return err
}

func (r *Repository) ManualRetryTask(ctx context.Context, taskID int64, maxAttempts int) (*MirrorTask, error) {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	var t MirrorTask
	err := r.pool.QueryRow(ctx, `
		UPDATE media_mirror_tasks
		SET status = CASE WHEN status = 'running' THEN 'running' ELSE 'pending' END,
		    attempts = CASE WHEN status = 'running' THEN attempts ELSE 0 END,
		    max_attempts = $2,
		    next_retry_at = CASE WHEN status = 'running' THEN next_retry_at ELSE NOW() END,
		    last_error = CASE WHEN status = 'running' THEN last_error ELSE '' END,
		    error_category = CASE WHEN status = 'running' THEN error_category ELSE '' END,
		    action_hint = CASE WHEN status = 'running' THEN action_hint ELSE '' END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, reference_id, source_url, status, attempts, max_attempts,
		          next_retry_at, last_error, error_category, action_hint, created_at, updated_at`,
		taskID, maxAttempts,
	).Scan(
		&t.ID, &t.ReferenceID, &t.SourceURL, &t.Status, &t.Attempts, &t.MaxAttempts,
		&t.NextRetryAt, &t.LastError, &t.ErrorCategory, &t.ActionHint, &t.CreatedAt, &t.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) UpdateReferenceStrategy(ctx context.Context, refID int64, strategy string, maxAttempts int) (*Reference, error) {
	var ref Reference
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE media_references
			SET strategy = $2, strategy_manual = TRUE, updated_at = NOW()
			WHERE id = $1
			RETURNING id, owner_type, owner_id, slot, source_url, source_kind, strategy,
			          strategy_manual, manual_override, asset_id, source_etag, source_last_modified,
			          source_checked_at, created_at, updated_at`, refID, strategy).Scan(
			&ref.ID, &ref.OwnerType, &ref.OwnerID, &ref.Slot, &ref.SourceURL,
			&ref.SourceKind, &ref.Strategy, &ref.StrategyManual, &ref.ManualOverride,
			&ref.AssetID, &ref.SourceETag, &ref.SourceLastModified, &ref.SourceCheckedAt,
			&ref.CreatedAt, &ref.UpdatedAt,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if strategy == StrategyMirrorR2 {
			return upsertMirrorTaskTx(ctx, tx, ref.ID, ref.SourceURL, maxAttempts)
		}
		// Switching to external_only removes any pending mirror task; existing R2 copy (if any) stays intact until unreferenced.
		_, err = tx.Exec(ctx, `DELETE FROM media_mirror_tasks WHERE reference_id = $1 AND status <> 'running'`, ref.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

func (r *Repository) GetProxyUsage(ctx context.Context, now time.Time, settings Settings) (ProxyUsageSnapshot, error) {
	local := now.In(shanghaiLoc)
	dayKey := local.Format("2006-01-02")
	monthKey := local.Format("2006-01")
	snap := ProxyUsageSnapshot{
		DailyLimitBytes:   settings.ProxyDailyLimitBytes,
		MonthlyLimitBytes: settings.ProxyMonthlyLimitBytes,
		DailyPeriodKey:    dayKey,
		MonthlyPeriodKey:  monthKey,
	}
	rows, err := r.pool.Query(ctx, `
		SELECT period_kind, bytes_used, request_count
		FROM media_proxy_usage
		WHERE (period_kind = 'day' AND period_key = $1)
		   OR (period_kind = 'month' AND period_key = $2)`, dayKey, monthKey)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var bytesUsed, reqs int64
		if err := rows.Scan(&kind, &bytesUsed, &reqs); err != nil {
			return snap, err
		}
		if kind == "day" {
			snap.DailyBytesUsed = bytesUsed
			snap.DailyRequests = reqs
		} else if kind == "month" {
			snap.MonthlyBytesUsed = bytesUsed
			snap.MonthlyRequests = reqs
		}
	}
	if err := rows.Err(); err != nil {
		return snap, err
	}
	if snap.DailyLimitBytes > 0 && snap.DailyBytesUsed >= snap.DailyLimitBytes {
		snap.DailyExceeded = true
	}
	if snap.MonthlyLimitBytes > 0 && snap.MonthlyBytesUsed >= snap.MonthlyLimitBytes {
		snap.MonthlyExceeded = true
	}
	return snap, nil
}

func (r *Repository) AddProxyUsage(ctx context.Context, now time.Time, bytes int64) error {
	if bytes <= 0 {
		return nil
	}
	local := now.In(shanghaiLoc)
	dayKey := local.Format("2006-01-02")
	monthKey := local.Format("2006-01")
	_, err := r.pool.Exec(ctx, `
		INSERT INTO media_proxy_usage (period_kind, period_key, bytes_used, request_count, updated_at)
		VALUES ('day', $1, $3, 1, NOW()), ('month', $2, $3, 1, NOW())
		ON CONFLICT (period_kind, period_key) DO UPDATE SET
			bytes_used = media_proxy_usage.bytes_used + EXCLUDED.bytes_used,
			request_count = media_proxy_usage.request_count + 1,
			updated_at = NOW()`, dayKey, monthKey, bytes)
	return err
}

func (r *Repository) UpsertLegacyAlias(ctx context.Context, legacyURL string, assetID int64, localDeleted bool) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO media_legacy_aliases (legacy_url, asset_id, local_file_deleted)
		VALUES ($1, $2, $3)
		ON CONFLICT (legacy_url) DO UPDATE SET
			asset_id = EXCLUDED.asset_id,
			local_file_deleted = media_legacy_aliases.local_file_deleted OR EXCLUDED.local_file_deleted`,
		legacyURL, assetID, localDeleted)
	return err
}

func (r *Repository) MarkLegacyAliasLocalDeleted(ctx context.Context, legacyURL string) error {
	_, err := r.pool.Exec(ctx, `UPDATE media_legacy_aliases SET local_file_deleted = TRUE WHERE legacy_url = $1`, legacyURL)
	return err
}

// PublicUpload checks the actual source address, including articles published
// before reference indexing. Sharing the same bytes does not publish another URL.
func (r *Repository) PublicUpload(ctx context.Context, source string) (bool, error) {
	if _, ok := mediaFileName(source); !ok {
		return false, nil
	}
	var published bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM site_profile WHERE avatar_url=$1)
		OR EXISTS(SELECT 1 FROM posts WHERE status='published' AND kind='article' AND cover_url=$1)`, source).Scan(&published)
	if err != nil || published {
		return published, err
	}
	rows, err := r.pool.Query(ctx, `SELECT content FROM posts WHERE status='published' AND kind='article' AND strpos(content,$1)>0`, source)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return false, err
		}
		for _, u := range markdownmedia.URLs([]byte(body)) {
			if strings.TrimSpace(u) == source {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

func (r *Repository) GetLegacyAliasAsset(ctx context.Context, legacyURL string) (*Asset, error) {
	return scanAsset(r.pool.QueryRow(ctx, `
		SELECT a.id, a.sha256, a.mime_type, a.extension, a.size_bytes, a.width, a.height,
		       a.storage_backend, a.object_key, a.public_token, a.public_enabled,
		       a.public_revoked_at, a.purge_pending, a.purge_url, a.purge_attempts,
		       a.purge_last_error, a.unreferenced_since, a.created_at, a.updated_at
		FROM media_legacy_aliases l
		JOIN media_assets a ON a.id = l.asset_id
		WHERE l.legacy_url = $1`, legacyURL))
}

func (r *Repository) IsOffloaded(ctx context.Context, source string, assetID int64) (bool, error) {
	var done bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM media_legacy_aliases WHERE legacy_url=$1 AND asset_id=$2 AND local_file_deleted)`, source, assetID).Scan(&done)
	return done, err
}

func (r *Repository) CleanupReady(ctx context.Context, sourceURL string, assetID int64) (bool, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT (
			SELECT COUNT(*) FROM media_references WHERE source_url = $1 AND asset_id IS DISTINCT FROM $2
		) + (
			SELECT COUNT(*) FROM media_mirror_tasks WHERE source_url = $1 AND status IN ('pending', 'running')
		) + CASE WHEN EXISTS(SELECT 1 FROM media_legacy_aliases WHERE legacy_url=$1 AND asset_id=$2 AND NOT local_file_deleted)
			AND NOT EXISTS(SELECT 1 FROM site_profile WHERE avatar_url=$1) THEN 0 ELSE 1 END`, sourceURL, assetID).Scan(&count)
	return count == 0, err
}

type pendingPurge struct {
	AssetID int64
	URL     string
}

func (r *Repository) ListPendingPurges(ctx context.Context, limit int) ([]pendingPurge, error) {
	rows, err := r.pool.Query(ctx, `SELECT asset_id,url FROM media_purge_queue ORDER BY last_attempt NULLS FIRST,url LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[pendingPurge])
}

func (r *Repository) MarkPurgeResult(ctx context.Context, item pendingPurge, failure string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if failure != "" {
			if _, err := tx.Exec(ctx, `UPDATE media_purge_queue SET last_attempt=now() WHERE url=$1`, item.URL); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE media_assets SET purge_attempts=purge_attempts+1,purge_last_error=$2 WHERE id=$1 AND purge_pending`, item.AssetID, failure)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM media_purge_queue WHERE url=$1`, item.URL); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE media_assets SET purge_pending=FALSE,purge_url='',purge_last_error=''
			WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM media_purge_queue WHERE asset_id=$1)`, item.AssetID)
		return err
	})
}

func (r *Repository) ListExpiredUnreferencedAssets(ctx context.Context, cutoff time.Time, limit int) ([]Asset, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, assetSelectSQL+`
		WHERE unreferenced_since IS NOT NULL AND unreferenced_since <= $1
		ORDER BY unreferenced_since ASC LIMIT $2`, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *a)
	}
	return list, rows.Err()
}

// DeleteAssetIfStillUnreferenced re-verifies inside a transaction that zero
// references and zero active mirror tasks depend on assetID before deleting it.
func (r *Repository) DeleteAssetIfStillUnreferenced(ctx context.Context, assetID int64, cutoff time.Time) (deleted bool, objectKey, backend string, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var unrefSince *time.Time
		if err := tx.QueryRow(ctx, `
			SELECT storage_backend, object_key, unreferenced_since
			FROM media_assets WHERE id = $1 FOR UPDATE`, assetID).Scan(&backend, &objectKey, &unrefSince); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		if unrefSince == nil || unrefSince.After(cutoff) {
			return nil
		}
		var refCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM media_references WHERE asset_id = $1`, assetID).Scan(&refCount); err != nil {
			return err
		}
		if refCount > 0 {
			_, _ = tx.Exec(ctx, `UPDATE media_assets SET unreferenced_since = NULL, updated_at = NOW() WHERE id = $1`, assetID)
			return nil
		}
		var aliasRefCount int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM media_legacy_aliases l
			LEFT JOIN media_references r ON r.source_url = l.legacy_url
			WHERE l.asset_id = $1 AND (r.id IS NOT NULL OR EXISTS (SELECT 1 FROM site_profile WHERE avatar_url=l.legacy_url))`, assetID).Scan(&aliasRefCount); err != nil {
			return err
		}
		if aliasRefCount > 0 {
			return nil
		}
		var activeTaskCount int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM media_mirror_tasks t
			JOIN media_references r ON r.id = t.reference_id
			WHERE r.asset_id = $1 AND t.status IN ('pending', 'running')`, assetID).Scan(&activeTaskCount); err != nil {
			return err
		}
		if activeTaskCount > 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM media_assets WHERE id = $1`, assetID); err != nil {
			return err
		}
		deleted = true
		return nil
	})
	return deleted, objectKey, backend, err
}

func (r *Repository) BuildReplacePreview(ctx context.Context, assetID int64) (ReplacePreview, error) {
	var preview ReplacePreview
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM media_assets WHERE id = $1)`, assetID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		var bErr error
		preview, bErr = buildReplacePreviewTx(ctx, tx, assetID)
		return bErr
	})
	return preview, err
}

func buildReplacePreviewTx(ctx context.Context, tx pgx.Tx, assetID int64) (ReplacePreview, error) {
	rows, err := tx.Query(ctx, `
		SELECT mr.id, mr.owner_type, mr.owner_id, mr.slot, mr.source_url, mr.source_kind,
		       mr.strategy, mr.strategy_manual, mr.manual_override, mr.asset_id,
		       COALESCE(p.title, LEFT(m.body, 60), ''),
		       COALESCE(p.slug, ''),
		       COALESCE(p.kind, ''),
		       COALESCE(p.status, ''),
		       CASE
		         WHEN mr.owner_type = 'post' THEN (p.status = 'published' AND p.kind = 'article')
		         WHEN mr.owner_type = 'moment' THEN (COALESCE(m.public, FALSE) AND (SELECT public FROM moment_settings WHERE singleton = TRUE))
		         ELSE FALSE
		       END
		FROM media_references mr
		LEFT JOIN posts p ON mr.owner_type = 'post' AND p.id = mr.owner_id
		LEFT JOIN moments m ON mr.owner_type = 'moment' AND m.id = mr.owner_id
		WHERE mr.asset_id = $1
		ORDER BY mr.owner_type, mr.owner_id, mr.slot, mr.source_url`, assetID)
	if err != nil {
		return ReplacePreview{}, err
	}
	defer rows.Close()

	preview := ReplacePreview{AssetID: assetID, Items: []ReferenceItem{}}
	sigLines := []string{}
	for rows.Next() {
		var item ReferenceItem
		if err := rows.Scan(
			&item.ID, &item.OwnerType, &item.OwnerID, &item.Slot, &item.SourceURL, &item.SourceKind,
			&item.Strategy, &item.StrategyManual, &item.ManualOverride, &item.AssetID,
			&item.OwnerTitle, &item.OwnerSlug, &item.OwnerKind, &item.OwnerStatus, &item.OwnerPublic,
		); err != nil {
			return ReplacePreview{}, err
		}
		preview.Items = append(preview.Items, item)
		preview.Counts.Total++
		switch {
		case item.OwnerType == "moment":
			preview.Counts.Moments++
		case item.OwnerStatus == "draft":
			preview.Counts.Drafts++
		case item.OwnerKind == "essay":
			preview.Counts.Essays++
		default:
			preview.Counts.Articles++
		}
		sigLines = append(sigLines, fmt.Sprintf("%d:%s:%d:%s:%s", item.ID, item.OwnerType, item.OwnerID, item.Slot, item.SourceURL))
	}
	if err := rows.Err(); err != nil {
		return ReplacePreview{}, err
	}
	sort.Strings(sigLines)
	preview.ManifestHash = SHA256Hex([]byte(strings.Join(sigLines, "\n")))
	return preview, nil
}

// ReplaceAssetReferencesTx atomically verifies manifest_hash, switches all matching
// references to newAssetID with manual_override=TRUE, updates legacy aliases, and
// recomputes public/recycling state for both old and new assets.
func (r *Repository) ReplaceAssetReferencesTx(ctx context.Context, oldAssetID, newAssetID int64, expectedManifestHash string, publicURLBuilder func(token string) string) (preview ReplacePreview, revokedTokens []string, affectedOwners []string, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM media_assets WHERE id = $1 FOR UPDATE)`, oldAssetID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		var pErr error
		preview, pErr = buildReplacePreviewTx(ctx, tx, oldAssetID)
		if pErr != nil {
			return pErr
		}
		if preview.ManifestHash != expectedManifestHash {
			return ErrManifestChanged
		}
		if oldAssetID != newAssetID {
			if _, err := tx.Exec(ctx, `
				UPDATE media_references
				SET asset_id = $2, manual_override = TRUE, updated_at = NOW()
				WHERE asset_id = $1`, oldAssetID, newAssetID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE media_legacy_aliases SET asset_id = $2 WHERE asset_id = $1`, oldAssetID, newAssetID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE media_references SET manual_override = TRUE, updated_at = NOW() WHERE asset_id = $1`, oldAssetID); err != nil {
				return err
			}
		}

		if tok, err := recomputeAssetStateTx(ctx, tx, oldAssetID, publicURLBuilder); err != nil {
			return err
		} else if tok != "" {
			revokedTokens = append(revokedTokens, tok)
		}
		if newAssetID != oldAssetID {
			if tok, err := recomputeAssetStateTx(ctx, tx, newAssetID, publicURLBuilder); err != nil {
				return err
			} else if tok != "" {
				revokedTokens = append(revokedTokens, tok)
			}
		}

		seen := make(map[string]struct{})
		for _, item := range preview.Items {
			tag := fmt.Sprintf("%s:%d", item.OwnerType, item.OwnerID)
			if _, ok := seen[tag]; !ok {
				seen[tag] = struct{}{}
				affectedOwners = append(affectedOwners, tag)
			}
		}
		return nil
	})
	return preview, revokedTokens, affectedOwners, err
}

func (r *Repository) ListAssetsWithReferences(ctx context.Context, filter, query string) ([]AssetView, []ReferenceItem, error) {
	rows, err := r.pool.Query(ctx, assetSelectSQL+` ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	assets := make([]AssetView, 0)
	assetIdx := make(map[int64]int)
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, nil, err
		}
		assetIdx[a.ID] = len(assets)
		assets = append(assets, AssetView{Asset: *a, References: []ReferenceItem{}})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	refRows, err := r.pool.Query(ctx, `
		SELECT mr.id, mr.owner_type, mr.owner_id, mr.slot, mr.source_url, mr.source_kind,
		       mr.strategy, mr.strategy_manual, mr.manual_override, mr.asset_id,
		       COALESCE(p.title, LEFT(m.body, 60), ''),
		       COALESCE(p.slug, ''),
		       COALESCE(p.kind, ''),
		       COALESCE(p.status, ''),
		       CASE
		         WHEN mr.owner_type = 'post' THEN (p.status = 'published' AND p.kind = 'article')
		         WHEN mr.owner_type = 'moment' THEN (COALESCE(m.public, FALSE) AND (SELECT public FROM moment_settings WHERE singleton = TRUE))
		         ELSE FALSE
		       END,
		       COALESCE(t.status, ''),
		       COALESCE(t.last_error, '')
		FROM media_references mr
		LEFT JOIN posts p ON mr.owner_type = 'post' AND p.id = mr.owner_id
		LEFT JOIN moments m ON mr.owner_type = 'moment' AND m.id = mr.owner_id
		LEFT JOIN media_mirror_tasks t ON t.reference_id = mr.id
		ORDER BY mr.updated_at DESC, mr.id DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer refRows.Close()

	unlinkedRefs := make([]ReferenceItem, 0)
	for refRows.Next() {
		var item ReferenceItem
		if err := refRows.Scan(
			&item.ID, &item.OwnerType, &item.OwnerID, &item.Slot, &item.SourceURL, &item.SourceKind,
			&item.Strategy, &item.StrategyManual, &item.ManualOverride, &item.AssetID,
			&item.OwnerTitle, &item.OwnerSlug, &item.OwnerKind, &item.OwnerStatus, &item.OwnerPublic,
			&item.TaskStatus, &item.TaskError,
		); err != nil {
			return nil, nil, err
		}
		if item.AssetID != nil {
			if idx, ok := assetIdx[*item.AssetID]; ok {
				assets[idx].References = append(assets[idx].References, item)
				assets[idx].TotalRefCount++
				if item.OwnerPublic {
					assets[idx].PublicRefCount++
				}
			}
		} else {
			unlinkedRefs = append(unlinkedRefs, item)
		}
	}
	if err := refRows.Err(); err != nil {
		return nil, nil, err
	}

	qLower := strings.ToLower(strings.TrimSpace(query))
	filteredAssets := make([]AssetView, 0, len(assets))
	for _, av := range assets {
		if !matchAssetFilter(av, filter) {
			continue
		}
		if qLower != "" && !matchAssetQuery(av, qLower) {
			continue
		}
		filteredAssets = append(filteredAssets, av)
	}
	filteredRefs := make([]ReferenceItem, 0, len(unlinkedRefs))
	for _, rf := range unlinkedRefs {
		if filter == "mirrored" || filter == "recycling" {
			continue
		}
		if filter == "failed" && rf.TaskStatus != "failed" && rf.TaskStatus != "needs_action" {
			continue
		}
		if filter == "external" && rf.Strategy != StrategyExternalOnly {
			continue
		}
		if qLower != "" &&
			!strings.Contains(strings.ToLower(rf.SourceURL), qLower) &&
			!strings.Contains(strings.ToLower(rf.OwnerTitle), qLower) {
			continue
		}
		filteredRefs = append(filteredRefs, rf)
	}
	return filteredAssets, filteredRefs, nil
}

func matchAssetFilter(av AssetView, filter string) bool {
	switch filter {
	case "", "all":
		return true
	case "mirrored":
		return av.StorageBackend == "r2"
	case "recycling":
		return av.UnreferencedSince != nil
	case "public":
		return av.PublicEnabled
	case "private":
		return !av.PublicEnabled && av.UnreferencedSince == nil
	case "external":
		return false
	case "failed":
		for _, rf := range av.References {
			if rf.TaskStatus == "failed" || rf.TaskStatus == "needs_action" {
				return true
			}
		}
		return av.PurgePending
	default:
		return true
	}
}

func matchAssetQuery(av AssetView, qLower string) bool {
	if strings.Contains(strings.ToLower(av.SHA256), qLower) || strings.Contains(strings.ToLower(av.ObjectKey), qLower) {
		return true
	}
	for _, rf := range av.References {
		if strings.Contains(strings.ToLower(rf.SourceURL), qLower) ||
			strings.Contains(strings.ToLower(rf.OwnerTitle), qLower) ||
			strings.Contains(strings.ToLower(rf.OwnerSlug), qLower) {
			return true
		}
	}
	return false
}

func (r *Repository) ListTasks(ctx context.Context, limit int) ([]MirrorTask, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT t.id, t.reference_id, t.source_url, t.status, t.attempts, t.max_attempts,
		       t.next_retry_at, t.last_error, t.error_category, t.action_hint,
		       mr.owner_type, mr.owner_id,
		       COALESCE(p.title, LEFT(m.body, 60), ''),
		       COALESCE(p.slug, ''),
		       mr.slot, t.created_at, t.updated_at
		FROM media_mirror_tasks t
		JOIN media_references mr ON mr.id = t.reference_id
		LEFT JOIN posts p ON mr.owner_type = 'post' AND p.id = mr.owner_id
		LEFT JOIN moments m ON mr.owner_type = 'moment' AND m.id = mr.owner_id
		ORDER BY
			CASE t.status WHEN 'needs_action' THEN 0 WHEN 'failed' THEN 1 WHEN 'running' THEN 2 WHEN 'pending' THEN 3 ELSE 4 END,
			t.updated_at DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]MirrorTask, 0)
	for rows.Next() {
		var t MirrorTask
		if err := rows.Scan(
			&t.ID, &t.ReferenceID, &t.SourceURL, &t.Status, &t.Attempts, &t.MaxAttempts,
			&t.NextRetryAt, &t.LastError, &t.ErrorCategory, &t.ActionHint,
			&t.OwnerType, &t.OwnerID, &t.OwnerTitle, &t.OwnerSlug, &t.Slot,
			&t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

func (r *Repository) GetStorageCounts(ctx context.Context) (r2Bytes, localBytes int64, assetCount, recyclingCount, refCount, pendingTasks, failedTasks int, err error) {
	err = r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(size_bytes) FILTER (WHERE storage_backend = 'r2'), 0),
			COALESCE(SUM(size_bytes) FILTER (WHERE storage_backend = 'local'), 0),
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE unreferenced_since IS NOT NULL)::int
		FROM media_assets`).Scan(&r2Bytes, &localBytes, &assetCount, &recyclingCount)
	if err != nil {
		return
	}
	if err = r.pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM media_references`).Scan(&refCount); err != nil {
		return
	}
	err = r.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('pending', 'running'))::int,
			COUNT(*) FILTER (WHERE status IN ('failed', 'needs_action'))::int
		FROM media_mirror_tasks`).Scan(&pendingTasks, &failedTasks)
	return
}

func (r *Repository) CreateMigrationRun(ctx context.Context) (*MigrationRun, error) {
	var run MigrationRun
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var running int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM media_migration_runs WHERE status = 'running'`).Scan(&running); err != nil {
			return err
		}
		if running > 0 {
			return ErrMigrationBusy
		}
		return tx.QueryRow(ctx, `
			INSERT INTO media_migration_runs (status) VALUES ('running')
			RETURNING id, status, total_items, migrated_items, cleaned_local_files, failed_items, summary, started_at, finished_at`).Scan(
			&run.ID, &run.Status, &run.TotalItems, &run.MigratedItems, &run.CleanedLocalFiles,
			&run.FailedItems, &run.Summary, &run.StartedAt, &run.FinishedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *Repository) UpdateMigrationRun(ctx context.Context, run MigrationRun) error {
	summary := run.Summary
	if len(summary) == 0 {
		summary = json.RawMessage(`{}`)
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE media_migration_runs
		SET status = $2, total_items = $3, migrated_items = $4,
		    cleaned_local_files = $5, failed_items = $6, summary = $7, finished_at = $8
		WHERE id = $1`,
		run.ID, run.Status, run.TotalItems, run.MigratedItems,
		run.CleanedLocalFiles, run.FailedItems, summary, run.FinishedAt)
	return err
}

func (r *Repository) ListMigrationRuns(ctx context.Context, limit int) ([]MigrationRun, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, status, total_items, migrated_items, cleaned_local_files, failed_items, summary, started_at, finished_at
		FROM media_migration_runs ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]MigrationRun, 0)
	for rows.Next() {
		var run MigrationRun
		if err := rows.Scan(
			&run.ID, &run.Status, &run.TotalItems, &run.MigratedItems,
			&run.CleanedLocalFiles, &run.FailedItems, &run.Summary, &run.StartedAt, &run.FinishedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, run)
	}
	return list, rows.Err()
}

// Keep the image row, MIME type and stable ID. Empty bytea denotes an
// offloaded blob. Only discard the exact bytes verified against the R2 copy.
func (r *Repository) ClearMomentBlob(ctx context.Context, id int64, original []byte) error {
	_, err := r.pool.Exec(ctx, `UPDATE moment_images SET data=''::bytea WHERE id=$1 AND data=$2`, id, original)
	return err
}

func (r *Repository) ReadMomentImageBlob(ctx context.Context, imageID int64) (mimeType string, data []byte, err error) {
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(mime_type, ''), data FROM moment_images WHERE id = $1 AND data IS NOT NULL`, imageID).
		Scan(&mimeType, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return mimeType, data, err
}

func (r *Repository) ListAllPostsForScan(ctx context.Context) ([]struct {
	ID       int64
	CoverURL string
	Content  string
}, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, cover_url, content FROM posts ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []struct {
		ID       int64
		CoverURL string
		Content  string
	}
	for rows.Next() {
		var item struct {
			ID       int64
			CoverURL string
			Content  string
		}
		if err := rows.Scan(&item.ID, &item.CoverURL, &item.Content); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func (r *Repository) ListAllMomentsForScan(ctx context.Context) ([]struct {
	MomentID    int64
	ImageID     int64
	ExternalURL string
}, error) {
	rows, err := r.pool.Query(ctx, `SELECT moment_id, id, COALESCE(external_url, '') FROM moment_images ORDER BY moment_id, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []struct {
		MomentID    int64
		ImageID     int64
		ExternalURL string
	}
	for rows.Next() {
		var item struct {
			MomentID    int64
			ImageID     int64
			ExternalURL string
		}
		if err := rows.Scan(&item.MomentID, &item.ImageID, &item.ExternalURL); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}
