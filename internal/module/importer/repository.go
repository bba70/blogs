package importer

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/bba70/blogs/internal/module/blog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ db *pgxpool.Pool }

func NewRepository(db *pgxpool.Pool) *Repository { return &Repository{db: db} }
func (r *Repository) Save(ctx context.Context, p *Preview) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	manifest, _ := json.Marshal(p.Manifest)
	warnings, _ := json.Marshal(p.Warnings)
	blocking, _ := json.Marshal(p.BlockingErrors)
	_, err = tx.Exec(ctx, `INSERT INTO content_imports(id,file_hash,preview_version,file_type,manifest,markdown,warnings,blocking_errors,source_trust,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, p.ID, p.FileHash, p.Version, p.FileType, manifest, p.Markdown, warnings, blocking, p.SourceTrust, p.ExpiresAt)
	if err != nil {
		return err
	}
	for _, asset := range p.Assets {
		_, err = tx.Exec(ctx, `INSERT INTO content_import_assets(import_id,path,sha256,media_type,content) VALUES($1,$2,$3,$4,$5)`, p.ID, asset.Path, asset.SHA256, asset.MediaType, asset.Content)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (r *Repository) Get(ctx context.Context, id string) (*Preview, error) {
	p := new(Preview)
	var manifest, warnings, blocking []byte
	err := r.db.QueryRow(ctx, `SELECT id,file_hash,preview_version,file_type,manifest,markdown,warnings,blocking_errors,source_trust,status,expires_at,confirmed_post_id FROM content_imports WHERE id::text=$1`, id).Scan(&p.ID, &p.FileHash, &p.Version, &p.FileType, &manifest, &p.Markdown, &warnings, &blocking, &p.SourceTrust, &p.Status, &p.ExpiresAt, &p.PostID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(manifest, &p.Manifest); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(warnings, &p.Warnings); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(blocking, &p.BlockingErrors); err != nil {
		return nil, err
	}
	p.Assets = []Asset{}
	rows, err := r.db.Query(ctx, `SELECT path,sha256,media_type,content FROM content_import_assets WHERE import_id=$1 ORDER BY path`, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var asset Asset
		if err = rows.Scan(&asset.Path, &asset.SHA256, &asset.MediaType, &asset.Content); err != nil {
			return nil, err
		}
		asset.Size = len(asset.Content)
		p.Assets = append(p.Assets, asset)
	}
	return p, rows.Err()
}
func (r *Repository) Confirm(ctx context.Context, id, version, key, confirmedVersion string, post *blog.Post) (*Confirmed, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Serialize confirmations only; preview and browsing remain concurrent.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('content-imports',0))`); err != nil {
		return nil, err
	}
	var actual, status string
	var expires time.Time
	var existingVersion *string
	var existingID *int64
	err = tx.QueryRow(ctx, `SELECT preview_version,status,expires_at,confirmed_version,confirmed_post_id FROM content_imports WHERE id::text=$1 FOR UPDATE`, id).Scan(&actual, &status, &expires, &existingVersion, &existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if actual != version {
		return nil, ErrConflict
	}
	if status == "confirmed" {
		if existingVersion == nil || existingID == nil || *existingVersion != confirmedVersion {
			return nil, ErrConflict
		}
		return confirmedPost(ctx, tx, *existingID, true)
	}
	if time.Now().After(expires) {
		return nil, ErrExpired
	}
	var duplicateVersion string
	var duplicateID *int64
	err = tx.QueryRow(ctx, `SELECT confirmed_version,confirmed_post_id FROM content_imports WHERE status='confirmed' AND (idempotency_key=$1 OR confirmed_version=$2) ORDER BY (idempotency_key=$1) DESC LIMIT 1`, key, confirmedVersion).Scan(&duplicateVersion, &duplicateID)
	if err == nil {
		if duplicateVersion != confirmedVersion || duplicateID == nil {
			return nil, ErrConflict
		}
		return confirmedPost(ctx, tx, *duplicateID, true)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	// A declared URL cannot silently become a verified mapping or create another
	// copy when the same source already exists. It needs explicit reconciliation.
	var sourceURL string
	if err = tx.QueryRow(ctx, `SELECT manifest->>'source_url' FROM content_imports WHERE id::text=$1`, id).Scan(&sourceURL); err != nil {
		return nil, err
	}
	if sourceURL != "" {
		var exists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM content_imports WHERE status='confirmed' AND manifest->>'source_url'=$1 UNION ALL SELECT 1 FROM sync_links WHERE source_url=$1)`, sourceURL).Scan(&exists)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrConflict
		}
	}
	if err = blog.CreatePostInTransaction(ctx, tx, post); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE content_imports SET status='confirmed',confirmed_post_id=$2,confirmed_version=$3,idempotency_key=$4,updated_at=now() WHERE id::text=$1`, id, post.ID, confirmedVersion, key)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &Confirmed{PostID: post.ID, Slug: post.Slug, EditPath: "/editor/" + post.Slug}, nil
}
func confirmedPost(ctx context.Context, tx pgx.Tx, id int64, duplicate bool) (*Confirmed, error) {
	var slug string
	if err := tx.QueryRow(ctx, `SELECT slug FROM posts WHERE id=$1`, id).Scan(&slug); err != nil {
		return nil, err
	}
	return &Confirmed{PostID: id, Slug: slug, EditPath: "/editor/" + slug, Duplicate: duplicate}, nil
}
func (r *Repository) Cleanup(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `DELETE FROM content_imports WHERE status='preview' AND expires_at<now()-interval '24 hours'`)
	return err
}
