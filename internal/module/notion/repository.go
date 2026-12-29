package notion

import (
	"context"
	"errors"
	"github.com/bba70/blogs/internal/module/blog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"time"
)

type repository struct{ pool *pgxpool.Pool }
type record struct {
	Page     string    `json:"page"`
	Revision int64     `json:"revision"`
	Title    string    `json:"title"`
	Status   string    `json:"status"`
	Detail   string    `json:"detail"`
	Slug     string    `json:"slug"`
	Updated  time.Time `json:"updated_at"`
}

func (r repository) pending(ctx context.Context, s submission) (bool, error) {
	_, err := r.pool.Exec(ctx, `INSERT INTO notion_submissions(page_id,revision,title,status) VALUES($1,$2,$3,'pending') ON CONFLICT DO NOTHING`, s.Page, s.Revision, s.Title)
	if err != nil {
		return false, err
	}
	var ready bool
	err = r.pool.QueryRow(ctx, `SELECT status <> 'done' AND revision=(SELECT max(revision) FROM notion_submissions WHERE page_id=$1) FROM notion_submissions WHERE page_id=$1 AND revision=$2`, s.Page, s.Revision).Scan(&ready)
	return ready, err
}

func (r repository) failed(ctx context.Context, s submission, detail string) error {
	_, err := r.pool.Exec(ctx, `UPDATE notion_submissions SET status='failed',detail=$3,updated_at=now() WHERE page_id=$1 AND revision=$2 AND status<>'done'`, s.Page, s.Revision, detail)
	return err
}

var errObsolete = errors.New("该提交已处理或已有更新的提交")
var errDeleted = errors.New("对应博文已在博客中删除")

func (r repository) apply(ctx context.Context, s submission, content string) (int64, string, error) {
	var postID int64
	var coverURL string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, s.Page); err != nil {
			return err
		}
		var latest int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT revision,status FROM notion_submissions WHERE page_id=$1 ORDER BY revision DESC LIMIT 1 FOR UPDATE`, s.Page).Scan(&latest, &status); err != nil {
			return err
		}
		if latest != s.Revision || status == "done" {
			return errObsolete
		}
		var id *int64
		err := tx.QueryRow(ctx, `SELECT post_id FROM notion_submissions WHERE page_id=$1 AND status='done' ORDER BY revision DESC LIMIT 1`, s.Page).Scan(&id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			p := blog.Post{Title: s.Title, Content: content, Slug: "notion-" + s.Page, Status: blog.StatusDraft, Kind: blog.KindArticle}
			if err = blog.CreatePostInTransaction(ctx, tx, &p); err != nil {
				return err
			}
			id = &p.ID
		case err != nil:
			return err
		case id == nil:
			return errDeleted
		default:
			if err := tx.QueryRow(ctx, `UPDATE posts SET title=$2,content=$3,updated_at=now() WHERE id=$1 RETURNING cover_url`, *id, s.Title, content).Scan(&coverURL); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errDeleted
				}
				return err
			}
		}
		postID = *id
		_, err = tx.Exec(ctx, `UPDATE notion_submissions SET status='done',title=$3,post_id=$4,detail='',updated_at=now() WHERE page_id=$1 AND revision=$2`, s.Page, s.Revision, s.Title, *id)
		return err
	})
	return postID, coverURL, err
}
func (r repository) recent(ctx context.Context) ([]record, error) {
	rows, err := r.pool.Query(ctx, `SELECT s.page_id::text,s.revision,s.title,s.status,s.detail,coalesce(p.slug,''),s.updated_at FROM notion_submissions s LEFT JOIN posts p ON p.id=s.post_id ORDER BY s.updated_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []record{}
	for rows.Next() {
		var item record
		if err = rows.Scan(&item.Page, &item.Revision, &item.Title, &item.Status, &item.Detail, &item.Slug, &item.Updated); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
