package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	stdsync "sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func testRepository(t *testing.T) (*Repository, context.Context) {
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
	schema := fmt.Sprintf("sync_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := stdlib.OpenDB(*cfg.ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	return NewRepository(pool), ctx
}
func testJob(key, version string) *Job {
	return &Job{ID: newID(), Kind: "export", Direction: "blog_to_wechat", AccountKey: "fixture", SourceKey: "post:1", SourceVersion: version, OutputMode: "deploy", Engine: "web_editor", Snapshot: json.RawMessage(`{"title":"冻结标题"}`), IdempotencyKey: key}
}
func TestEnqueueAndClaimConcurrency(t *testing.T) {
	repo, ctx := testRepository(t)
	first, err := repo.Enqueue(ctx, testJob("same", "v1"))
	if err != nil {
		t.Fatal(err)
	}
	replay, err := repo.Enqueue(ctx, testJob("same", "v1"))
	if err != nil || first.ID != replay.ID {
		t.Fatalf("replay: %v", err)
	}
	if _, err = repo.Enqueue(ctx, testJob("same", "v2")); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed idempotency: %v", err)
	}
	replay, err = repo.Enqueue(ctx, testJob("new-key", "v1"))
	if err != nil || replay.ID != first.ID {
		t.Fatalf("version dedup: %v", err)
	}
	w := Worker{ExecutorID: "primary", InstanceID: "instance", AccountKey: "fixture", WechatStatus: "ready", BrowserStatus: "running", ExtensionStatus: "disconnected", Capabilities: []string{"web_editor"}}
	if err = repo.Heartbeat(ctx, w); err != nil {
		t.Fatal(err)
	}
	var wg stdsync.WaitGroup
	claims := make(chan *Claim, 10)
	errs := make(chan error, 10)
	for range 10 {
		wg.Go(func() { claim, err := repo.Claim(ctx, w); claims <- claim; errs <- err })
	}
	wg.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var claimed *Claim
	count := 0
	for claim := range claims {
		if claim != nil {
			count++
			claimed = claim
		}
	}
	if count != 1 {
		t.Fatalf("claims=%d", count)
	}
	e := Event{Worker: w, JobID: first.ID, Generation: claimed.Attempt.Generation, Sequence: 1, Type: "started", SourceVersion: first.SourceVersion}
	if err = repo.Apply(ctx, claimed.Attempt.ID, e, nil); err != nil {
		t.Fatal(err)
	}
	if err = repo.Apply(ctx, claimed.Attempt.ID, e, nil); err != nil {
		t.Fatalf("duplicate callback: %v", err)
	}
	altered := e
	altered.Type = "write_intent"
	if err = repo.Apply(ctx, claimed.Attempt.ID, altered, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed duplicate: %v", err)
	}
	e.Sequence++
	e.Type = "write_intent"
	if err = repo.Apply(ctx, claimed.Attempt.ID, e, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.db.Exec(ctx, `UPDATE sync_attempts SET lease_until=now()-interval '1 second' WHERE id=$1`, claimed.Attempt.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.Claim(ctx, w); err != nil {
		t.Fatal(err)
	}
	recovered, err := repo.Get(ctx, first.ID)
	if err != nil || recovered.Status != "unknown" {
		t.Fatalf("recovery=%+v %v", recovered, err)
	}
	if _, err = repo.Retry(ctx, first.ID); !errors.Is(err, ErrUnsafeRetry) {
		t.Fatalf("unsafe retry=%v", err)
	}
	e.Sequence++
	e.Type = "external_saved"
	e.ExternalID = "123"
	if err = repo.Apply(ctx, claimed.Attempt.ID, e, nil); !errors.Is(err, ErrLease) {
		t.Fatalf("late event=%v", err)
	}
}
