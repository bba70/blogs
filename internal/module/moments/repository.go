package moments

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ db *pgxpool.Pool }

func NewRepository(db *pgxpool.Pool) *Repository { return &Repository{db: db} }

const entryColumns = `m.id, m.body, m.public, m.created_at,
	ARRAY(SELECT mi.id FROM moment_images mi WHERE mi.moment_id = m.id ORDER BY mi.id),
	ARRAY(SELECT COALESCE(mi.external_url, '') FROM moment_images mi WHERE mi.moment_id = m.id ORDER BY mi.id)`

// public visibility is checked alongside the row, with the same database snapshot.
const visibleEntry = `($1 OR (m.public AND (SELECT public FROM moment_settings WHERE singleton)))`

func scanEntry(row pgx.Row) (Entry, error) {
	var (
		entry        Entry
		externalURLs []string
	)
	err := row.Scan(&entry.ID, &entry.Body, &entry.Public, &entry.CreatedAt, &entry.ImageIDs, &externalURLs)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	if entry.ImageIDs == nil {
		entry.ImageIDs = []int64{}
	}
	entry.Images = make([]ImageRef, 0, len(entry.ImageIDs))
	for i, imgID := range entry.ImageIDs {
		imgURL := fmt.Sprintf("/api/v1/moments/images/%d", imgID)
		if i < len(externalURLs) && externalURLs[i] != "" {
			imgURL = externalURLs[i]
		}
		entry.Images = append(entry.Images, ImageRef{ID: imgID, URL: imgURL})
	}
	return entry, nil
}

func (r *Repository) Public(ctx context.Context) (bool, error) {
	var public bool
	err := r.db.QueryRow(ctx, `SELECT public FROM moment_settings WHERE singleton`).Scan(&public)
	return public, err
}

func (r *Repository) SetPublic(ctx context.Context, public bool) error {
	_, err := r.db.Exec(ctx, `UPDATE moment_settings SET public = $1 WHERE singleton`, public)
	return err
}

func (r *Repository) List(ctx context.Context, owner bool, before int64, limit int) ([]Entry, error) {
	rows, err := r.db.Query(ctx, `SELECT `+entryColumns+` FROM moments m
		WHERE `+visibleEntry+` AND ($2::bigint = 0 OR m.id < $2)
		ORDER BY m.id DESC LIMIT $3`, owner, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (r *Repository) Get(ctx context.Context, owner bool, id int64) (Entry, error) {
	return scanEntry(r.db.QueryRow(ctx, `SELECT `+entryColumns+` FROM moments m
		WHERE `+visibleEntry+` AND m.id = $2`, owner, id))
}

func (r *Repository) GetImage(ctx context.Context, owner bool, id int64) (Image, error) {
	var image Image
	err := r.db.QueryRow(ctx, `SELECT mi.mime_type, mi.data FROM moment_images mi
		JOIN moments m ON m.id = mi.moment_id
		WHERE `+visibleEntry+` AND mi.id = $2 AND mi.data IS NOT NULL AND mi.mime_type IS NOT NULL`, owner, id).Scan(&image.MIME, &image.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return image, err
}

func (r *Repository) Save(ctx context.Context, id int64, body string, public bool, keep []int64, images []Image, imageURLs []string) (Entry, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback(ctx)
	if id == 0 {
		if err := tx.QueryRow(ctx, `INSERT INTO moments(body, public) VALUES ($1, $2) RETURNING id`, body, public).Scan(&id); err != nil {
			return Entry{}, err
		}
	} else {
		updated, err := tx.Exec(ctx, `UPDATE moments SET body = $2, public = $3 WHERE id = $1`, id, body, public)
		if err != nil {
			return Entry{}, err
		}
		if updated.RowsAffected() == 0 {
			return Entry{}, ErrNotFound
		}
		if keep == nil {
			keep = []int64{}
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM moment_images WHERE moment_id = $1 AND id = ANY($2)`, id, keep).Scan(&count); err != nil {
			return Entry{}, err
		}
		if count != len(keep) {
			return Entry{}, ErrInput
		}
		if _, err := tx.Exec(ctx, `DELETE FROM moment_images WHERE moment_id = $1 AND NOT (id = ANY($2))`, id, keep); err != nil {
			return Entry{}, err
		}
	}
	for _, image := range images {
		if _, err := tx.Exec(ctx, `INSERT INTO moment_images(moment_id, mime_type, data) VALUES ($1, $2, $3)`, id, image.MIME, image.Data); err != nil {
			return Entry{}, err
		}
	}
	for _, externalURL := range imageURLs {
		if _, err := tx.Exec(ctx, `INSERT INTO moment_images(moment_id, external_url) VALUES ($1, $2)`, id, externalURL); err != nil {
			return Entry{}, err
		}
	}
	entry, err := scanEntry(tx.QueryRow(ctx, `SELECT `+entryColumns+` FROM moments m WHERE m.id = $1`, id))
	if err != nil {
		return Entry{}, err
	}
	return entry, tx.Commit(ctx)
}

func (r *Repository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.Exec(ctx, `DELETE FROM moments WHERE id = $1`, id)
	if err == nil && result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
