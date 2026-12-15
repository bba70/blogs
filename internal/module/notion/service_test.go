package notion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bba70/blogs/internal/module/media"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func result(content string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(content))}
}

func TestQueryOnlyExplicitSubmissions(t *testing.T) {
	c := newClient("fixture", "source")
	c.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), `"greater_than":0`) || !strings.Contains(string(data), revisionProperty) || r.URL.Path != "/v1/data_sources/source/query" {
			t.Fatal("unexpected query")
		}
		return result(`{"results":[{"id":"page","properties":{"提交序号":{"type":"number","number":2},"名称":{"type":"title","title":[{"plain_text":"投稿"}]}}}]}`), nil
	})
	var got []submission
	err := c.submissions(context.Background(), func(s submission) error { got = append(got, s); return nil })
	if err != nil || len(got) != 1 || got[0] != (submission{"page", 2, "投稿"}) {
		t.Fatal(got, err)
	}
}
func TestImageAddressBounds(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "169.254.169.254", "10.1.2.3", "100.64.0.1", "::1"} {
		if publicIPv4(netip.MustParseAddr(raw)) {
			t.Fatal(raw)
		}
	}
}
func TestSyncUpdateAndImageFailure(t *testing.T) {
	dsn := os.Getenv("BLOGS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BLOGS_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("notion_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	db := stdlib.OpenDB(*cfg.ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	storage, err := media.NewLocalStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(pool, storage, "fixture", "source")
	item := submission{"12345678-1234-4321-9876-123456789abc", 1, "第一稿"}
	body := "旧正文"
	svc.source.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		return result(fmt.Sprintf(`{"markdown":%q}`, body)), nil
	})
	var img bytes.Buffer
	if err = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	fail := true
	svc.images.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if fail && r.URL.Path == "/two" {
			return nil, errors.New("missing")
		}
		return result(img.String()), nil
	})
	run := func() {
		t.Helper()
		if err := svc.process(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	run()
	var id int64
	var slug string
	if err = pool.QueryRow(ctx, "SELECT id,slug FROM posts WHERE status='draft'").Scan(&id, &slug); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE posts SET kind='essay',status='published',summary='摘要',cover_url='/cover',content='博客修改' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	run()
	assertArticle := func(title, expected string) {
		t.Helper()
		var actualTitle, content string
		err := pool.QueryRow(ctx, "SELECT title,content FROM posts WHERE id=$1 AND slug=$2 AND kind='essay' AND status='published' AND summary='摘要' AND cover_url='/cover'", id, slug).Scan(&actualTitle, &content)
		if err != nil || actualTitle != title || !strings.Contains(content, expected) {
			t.Fatal(err, actualTitle, content)
		}
	}
	assertArticle("第一稿", "博客修改")
	item.Title = "第二稿"
	item.Revision = 2
	body = "新正文\n\n![一](https://example.org/one)\n\n![二](https://example.org/two)"
	run()
	assertArticle("第一稿", "博客修改")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("temporary uploads", entries, err)
	}
	log, err := svc.repo.recent(ctx)
	if err != nil || log[0].Status != "failed" || !strings.Contains(log[0].Detail, "第 2 张") {
		t.Fatal(log, err)
	}
	fail = false
	run()
	assertArticle("第二稿", "/api/v1/media/")
	run()
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	if _, err = pool.Exec(ctx, "DELETE FROM posts WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	item.Revision++
	run()
	if err = pool.QueryRow(ctx, "SELECT id FROM posts").Scan(&id); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("deleted article recreated", err)
	}
}
