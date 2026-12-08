package blog

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// CreatePostInTransaction lets import orchestration commit the draft, tags and
// source mapping as one unit. Validation and publication policy stay in service.
func CreatePostInTransaction(ctx context.Context, tx pgx.Tx, p *Post) error {
	err := tx.QueryRow(ctx, `INSERT INTO posts(title,slug,content,summary,cover_url,status,kind,published_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,created_at,updated_at`, p.Title, p.Slug, p.Content, p.Summary, p.CoverURL, p.Status, p.Kind, p.PublishedAt).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if isUniqueViolation(err) {
		return ErrSlugExists
	}
	if err != nil {
		return err
	}
	for _, name := range p.Tags {
		var tagID int64
		err = tx.QueryRow(ctx, `INSERT INTO tags(name) VALUES($1) ON CONFLICT(name) DO UPDATE SET name=excluded.name RETURNING id`, name).Scan(&tagID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO post_tags(post_id,tag_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, p.ID, tagID); err != nil {
			return err
		}
	}
	return nil
}
