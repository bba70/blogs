package importer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/bba70/blogs/internal/module/media"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func importerDB(t *testing.T) (*Repository, context.Context) {
	t.Helper()
	dsn := os.Getenv("BLOGS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BLOGS_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("import_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := stdlib.OpenDB(*cfg.ConnConfig)
	defer db.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	return NewRepository(pool), ctx
}

func TestDeletingImportedDraftPreservesHistoryAndDoesNotRecreateIt(t *testing.T) {
	repo, ctx := importerDB(t)
	storage, err := media.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(repo, storage)
	preview, err := svc.Preview(ctx, true, "article.md", []byte("# 待删除草稿\n\n正文"))
	if err != nil {
		t.Fatal(err)
	}
	req := ConfirmRequest{PreviewVersion: preview.Version, IdempotencyKey: "delete-fixture"}
	result, err := svc.Confirm(ctx, true, preview.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.db.Exec(ctx, `DELETE FROM posts WHERE id=$1`, result.PostID); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Confirm(ctx, true, preview.ID, req); !errors.Is(err, ErrConflict) {
		t.Fatalf("deleted draft recreated: %v", err)
	}
	var count int
	if err = repo.db.QueryRow(ctx, `SELECT count(*) FROM posts`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("posts=%d %v", count, err)
	}
}

func TestExpiredPreviewsCleanupDoesNotDeleteConfirmedImports(t *testing.T) {
	repo, ctx := importerDB(t)
	storage, err := media.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(repo, storage)
	expired, err := svc.Preview(ctx, true, "expired.md", []byte("# 过期预检"))
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := svc.Preview(ctx, true, "confirmed.md", []byte("# 已确认导入"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Confirm(ctx, true, confirmed.ID, ConfirmRequest{PreviewVersion: confirmed.Version, IdempotencyKey: "cleanup-confirmed"}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.db.Exec(ctx, `UPDATE content_imports SET expires_at=now()-interval '25 hours'`); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Get(ctx, true, expired.ID); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired access=%v", err)
	}
	if err = repo.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.Get(ctx, expired.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired record retained=%v", err)
	}
	if _, err = svc.Get(ctx, true, confirmed.ID); err != nil {
		t.Fatalf("confirmed import lost=%v", err)
	}
}
func TestImportConfirmsOnceAndRollsBackWithMediaCompensation(t *testing.T) {
	repo, ctx := importerDB(t)
	directory := t.TempDir()
	storage, err := media.NewLocalStorage(directory)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(repo, storage)
	files, _ := validBundle(t)
	p, err := svc.Preview(ctx, true, "sample.zip", zipFixture(t, files))
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err = repo.db.QueryRow(ctx, `SELECT count(*) FROM posts`).Scan(&count); err != nil || count != 0 {
		t.Fatal("preview created a post")
	}
	req := ConfirmRequest{PreviewVersion: p.Version, IdempotencyKey: "fixture"}
	results := make(chan *Confirmed, 5)
	errs := make(chan error, 5)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { r, err := svc.Confirm(ctx, true, p.ID, req); results <- r; errs <- err })
	}
	wg.Wait()
	close(errs)
	close(results)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id int64
	for r := range results {
		if id != 0 && id != r.PostID {
			t.Fatal("duplicate article")
		}
		id = r.PostID
	}
	var status, kind, content string
	err = repo.db.QueryRow(ctx, `SELECT status,kind,content FROM posts WHERE id=$1`, id).Scan(&status, &kind, &content)
	if err != nil || status != "draft" || kind != "article" {
		t.Fatalf("post=%s/%s %v", status, kind, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 {
		t.Fatalf("duplicate media leaked: %d %v", len(entries), err)
	}
	// Re-uploading identical content with a new idempotency key returns the same post.
	p2, err := svc.Preview(ctx, true, "again.zip", zipFixture(t, files))
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Confirm(ctx, true, p2.ID, ConfirmRequest{PreviewVersion: p2.Version, IdempotencyKey: "new-key"})
	if err != nil || second.PostID != id || !second.Duplicate {
		t.Fatalf("reupload=%+v %v", second, err)
	}
	// Force the final import-record update to fail after article creation.
	if _, err = repo.db.Exec(ctx, `CREATE FUNCTION reject_confirm() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test rollback'; END $$; CREATE TRIGGER reject_confirm BEFORE UPDATE ON content_imports FOR EACH ROW EXECUTE FUNCTION reject_confirm()`); err != nil {
		t.Fatal(err)
	}
	p3, err := svc.Preview(ctx, true, "rollback.zip", zipFixture(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Confirm(ctx, true, p3.ID, ConfirmRequest{PreviewVersion: p3.Version, IdempotencyKey: "rollback", Title: "different", Slug: "rollback"}); err == nil {
		t.Fatal("forced failure succeeded")
	}
	if err = repo.db.QueryRow(ctx, `SELECT count(*) FROM posts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("orphan post: %d %v", count, err)
	}
	entries, err = os.ReadDir(directory)
	if err != nil || len(entries) != 1 {
		t.Fatalf("orphan media: %d %v", len(entries), err)
	}
}
