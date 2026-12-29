package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bba70/blogs/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

type fakeR2 struct {
	mu      sync.Mutex
	objects map[string][]byte
	mimes   map[string]string
}

func newFakeR2() *fakeR2 {
	return &fakeR2{objects: map[string][]byte{}, mimes: map[string]string{}}
}

func (f *fakeR2) PutObject(_ context.Context, key, contentType string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]byte, len(data))
	copy(cp, data)
	f.objects[key] = cp
	f.mimes[key] = contentType
	return nil
}

func (f *fakeR2) GetObject(_ context.Context, key string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return nil, "", ErrObjectNotFound
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return cp, f.mimes[key], nil
}

func (f *fakeR2) HeadObject(_ context.Context, key string) (bool, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return false, 0, nil
	}
	return true, int64(len(data)), nil
}

func (f *fakeR2) DeleteObject(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	delete(f.mimes, key)
	return nil
}

type fakePurger struct {
	mu   sync.Mutex
	urls []string
}

func (p *fakePurger) PurgeURLs(_ context.Context, urls []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.urls = append(p.urls, urls...)
	return nil
}

func setupMediaTestDB(t *testing.T) (*pgxpool.Pool, func()) {
	t.Helper()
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
	schema := fmt.Sprintf("media_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg.ConnConfig)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"))
	if err != nil {
		db.Close()
		pool.Close()
		admin.Close()
		t.Fatal(err)
	}
	if _, err := provider.Up(ctx); err != nil {
		db.Close()
		pool.Close()
		admin.Close()
		t.Fatal(err)
	}
	db.Close()

	cleanup := func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	}
	return pool, cleanup
}

func TestMediaLifecycleAuthRevocationReplaceMigrationAndRecycle(t *testing.T) {
	pool, cleanup := setupMediaTestDB(t)
	defer cleanup()

	ctx := context.Background()
	uploadDir := t.TempDir()
	local, err := NewLocalStorage(uploadDir)
	if err != nil {
		t.Fatal(err)
	}
	r2 := newFakeR2()
	purger := &fakePurger{}

	mediaCfg := config.MediaConfig{
		CacheMaxBytes:          16 << 20,
		CacheTTLSeconds:        900,
		PrivateTokenTTLSeconds: 60,
		SigningSecret:          "0123456789abcdef0123456789abcdef",
		SitePublicOrigin:       "https://blog.example.com",
	}
	mgr, err := NewManager(NewRepository(pool), local, mediaCfg)
	if err != nil {
		t.Fatal(err)
	}
	mgr.r2 = r2
	mgr.purger = purger

	// 1. Upload local image and attach to BOTH a public article AND a private essay.
	imgV1 := makeTestPNG(t, 200, 64, 44)
	localURL, err := NewService(local).Upload(ctx, true, imgV1)
	if err != nil {
		t.Fatal(err)
	}
	var pubPostID, essayID int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (title, slug, content, status, kind) VALUES ('Pub', 'pub-1', $1, 'published', 'article') RETURNING id`,
		fmt.Sprintf("![pic](%s)", localURL)).Scan(&pubPostID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO posts (title, slug, content, status, kind) VALUES ('Essay', 'essay-1', $1, 'published', 'essay') RETURNING id`,
		fmt.Sprintf("![pic](%s)", localURL)).Scan(&essayID); err != nil {
		t.Fatal(err)
	}

	mgr.SyncPostReferences(ctx, pubPostID, "", fmt.Sprintf("![pic](%s)", localURL))
	mgr.SyncPostReferences(ctx, essayID, "", fmt.Sprintf("![pic](%s)", localURL))
	mgr.drainMirrorTasks(ctx, 10)

	name, _ := mediaFileName(localURL)
	if _, err := local.Open(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("local source not cleaned: %v", err)
	}
	export, err := mgr.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := io.ReadAll(export.Content)
	export.Content.Close()
	if err != nil || !bytes.Equal(exported, imgV1) {
		t.Fatal("export reader lost original after cleanup")
	}
	// Deduplication: only 1 asset in media_assets and 1 object in R2.
	assets, _, err := mgr.ListAssets(ctx, "all", "")
	if err != nil || len(assets) != 1 {
		t.Fatalf("expected 1 deduplicated asset, got %d (err=%v)", len(assets), err)
	}
	assetV1 := assets[0]
	if !assetV1.PublicEnabled || assetV1.TotalRefCount != 2 || assetV1.PublicRefCount != 1 {
		t.Fatalf("unexpected shared asset state: %+v", assetV1)
	}
	oldPublicToken := assetV1.PublicToken

	// Anonymous can resolve & read public article image, but NOT private essay.
	anonPub, err := mgr.Resolve(ctx, false, ResolveRequest{OwnerType: "post", OwnerID: pubPostID, URLs: []string{localURL}})
	if err != nil || !anonPub.Items[0].Authorized || len(anonPub.Items[0].Tiers) == 0 || anonPub.Items[0].Tiers[0].Kind != "r2" {
		t.Fatalf("expected public article R2 tier: %+v err=%v", anonPub, err)
	}
	anonEssay, err := mgr.Resolve(ctx, false, ResolveRequest{OwnerType: "post", OwnerID: essayID, URLs: []string{localURL}})
	if err != nil || anonEssay.Items[0].Authorized || len(anonEssay.Items[0].Tiers) != 0 {
		t.Fatalf("anonymous must NOT be authorized for private essay: %+v", anonEssay)
	}
	// Owner resolving private essay gets short-lived private signed URL (not public URL).
	ownerEssay, err := mgr.Resolve(ctx, true, ResolveRequest{OwnerType: "post", OwnerID: essayID, URLs: []string{localURL}})
	if err != nil || !ownerEssay.Items[0].Authorized || !strings.HasPrefix(ownerEssay.Items[0].Tiers[0].URL, "/api/v1/media/private/") {
		t.Fatalf("expected private signed URL for essay: %+v", ownerEssay)
	}
	// Public token works before revocation.
	if img, _, err := mgr.ServePublicAsset(ctx, oldPublicToken); err != nil || !bytes.Equal(img.Data, imgV1) {
		t.Fatalf("expected public asset hit before revocation: err=%v", err)
	}

	// 2. Convert public article to draft -> last public reference disappears!
	if _, err := pool.Exec(ctx, `UPDATE posts SET status = 'draft' WHERE id = $1`, pubPostID); err != nil {
		t.Fatal(err)
	}
	mgr.SyncPostReferences(ctx, pubPostID, "", fmt.Sprintf("![pic](%s)", localURL))
	mgr.ProcessPendingPurges(ctx)

	// Old public URL immediately returns ErrNotFound!
	if _, _, err := mgr.ServePublicAsset(ctx, oldPublicToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected revoked public URL to fail with ErrNotFound, got %v", err)
	}
	// CDN purge was triggered for the revoked public URL.
	purger.mu.Lock()
	purged := append([]string(nil), purger.urls...)
	purger.mu.Unlock()
	if len(purged) == 0 || !strings.Contains(purged[0], oldPublicToken) {
		t.Fatalf("expected CDN purge for revoked token %s, got %+v", oldPublicToken, purged)
	}
	// Asset is STILL retained (private essay + draft still reference it; NOT in recycling!).
	refreshedV1, err := mgr.repo.GetAssetByID(ctx, assetV1.ID)
	if err != nil || refreshedV1.PublicEnabled || refreshedV1.UnreferencedSince != nil {
		t.Fatalf("expected private retained asset without recycling: %+v", refreshedV1)
	}

	// 3. Moments global switch OFF revokes moment's public asset immediately.
	if _, err := pool.Exec(ctx, `UPDATE moment_settings SET public = TRUE WHERE singleton = TRUE`); err != nil {
		t.Fatal(err)
	}
	var momentID, momentImgID int64
	if err := pool.QueryRow(ctx, `INSERT INTO moments (body, public) VALUES ('hello', TRUE) RETURNING id`).Scan(&momentID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO moment_images (moment_id, mime_type, data) VALUES ($1, 'image/png', $2) RETURNING id`, momentID, makeTestPNG(t, 10, 20, 30)).Scan(&momentImgID); err != nil {
		t.Fatal(err)
	}
	mURL := fmt.Sprintf("/api/v1/moments/images/%d", momentImgID)
	mgr.SyncMomentReferences(ctx, momentID, []string{mURL})
	mgr.drainMirrorTasks(ctx, 5)
	if _, data, err := mgr.repo.ReadMomentImageBlob(ctx, momentImgID); err != nil || len(data) != 0 {
		t.Fatalf("moment blob not cleared: %v", err)
	}
	if found, img, _, err := mgr.ServeLegacyURL(ctx, false, mURL); err != nil || !found || !bytes.Equal(img.Data, makeTestPNG(t, 10, 20, 30)) {
		t.Fatal("moment URL lost after cleanup")
	}
	mAssets, _, _ := mgr.ListAssets(ctx, "public", "")
	if len(mAssets) != 1 {
		t.Fatalf("expected 1 public moment asset, got %d", len(mAssets))
	}
	momentToken := mAssets[0].PublicToken
	if _, err := pool.Exec(ctx, `UPDATE moment_settings SET public = FALSE WHERE singleton = TRUE`); err != nil {
		t.Fatal(err)
	}
	mgr.OnMomentsPublicChanged(ctx, false)
	if _, _, err := mgr.ServePublicAsset(ctx, momentToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected moment public URL revoked when module toggle OFF, got %v", err)
	}

	// 4. Batch replacement with two-step manifest verification.
	preview, err := mgr.PreviewAssetReplacement(ctx, assetV1.ID)
	if err != nil || preview.Counts.Total != 2 || preview.Counts.Drafts != 1 || preview.Counts.Essays != 1 {
		t.Fatalf("unexpected replace preview: %+v err=%v", preview, err)
	}
	imgV2 := makeTestPNG(t, 10, 180, 90)
	// Stale manifest hash must be rejected with ErrManifestChanged.
	if _, _, err := mgr.ConfirmAssetReplacement(ctx, assetV1.ID, "wrong-hash", imgV2); !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("expected ErrManifestChanged, got %v", err)
	}
	// Valid confirm switches all refs and starts recycling timer on old assetV1!
	newAsset, _, err := mgr.ConfirmAssetReplacement(ctx, assetV1.ID, preview.ManifestHash, imgV2)
	if err != nil || newAsset.ID == assetV1.ID {
		t.Fatalf("expected replacement to new asset, got %+v err=%v", newAsset, err)
	}
	oldAfterReplace, err := mgr.repo.GetAssetByID(ctx, assetV1.ID)
	if err != nil || oldAfterReplace.UnreferencedSince == nil {
		t.Fatalf("expected replaced old asset to enter 30-day recycling: %+v", oldAfterReplace)
	}

	if _, err := mgr.repo.CompleteMirrorTaskSuccess(ctx, 0, preview.Items[0].ID, assetV1.ID, "", ""); !errors.Is(err, ErrManifestChanged) {
		t.Fatalf("late mirror must not overwrite manual replacement: %v", err)
	}
	// 5. Historical migration verifies R2 copy, keeps legacy URL readable, and auto-cleans local disk file.
	imgMig := makeTestPNG(t, 99, 88, 77)
	migLocalURL, err := NewService(local).Upload(ctx, true, imgMig)
	if err != nil {
		t.Fatal(err)
	}
	var migPostID int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts (title, slug, content, status, kind) VALUES ('Mig', 'mig-1', $1, 'published', 'article') RETURNING id`,
		fmt.Sprintf("![m](%s)", migLocalURL)).Scan(&migPostID); err != nil {
		t.Fatal(err)
	}
	run, err := mgr.RunHistoricalMigrationSync(ctx)
	if err != nil || run.CleanedLocalFiles < 1 {
		t.Fatalf("expected historical migration to clean verified local file: %+v err=%v", run, err)
	}
	after, err := mgr.PreviewAssetReplacement(ctx, newAsset.ID)
	if err != nil || len(after.Items) != 2 {
		t.Fatalf("migration lost manual replacements: %+v %v", after, err)
	}
	if _, img, _, err := mgr.ServeLegacyURL(ctx, true, localURL); err != nil || !bytes.Equal(img.Data, imgV2) {
		t.Fatal("migration reverted alias")
	}
	migName, _ := mediaFileName(migLocalURL)
	if _, statErr := os.Stat(filepath.Join(uploadDir, migName)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected verified local file deleted after migration, got statErr=%v", statErr)
	}
	// Old URL still readable via ServeLegacyURL with public permission!
	found, served, isPub, err := mgr.ServeLegacyURL(ctx, false, migLocalURL)
	if !found || err != nil || !isPub || !bytes.Equal(served.Data, imgMig) {
		t.Fatalf("expected legacy URL readable after local cleanup: found=%v pub=%v err=%v", found, isPub, err)
	}

	// 6. 30-day recycling deletes expired unreferenced asset from R2 without touching referenced ones.
	mgr.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	deleted := mgr.RunRecyclePass(ctx)
	if deleted < 1 {
		t.Fatalf("expected expired unreferenced assetV1 to be recycled, deleted=%d", deleted)
	}
	if exists, _, _ := r2.HeadObject(ctx, assetV1.ObjectKey); exists {
		t.Fatal("expected recycled assetV1 object deleted from R2")
	}
	// Referenced newAsset must still exist in R2!
	if exists, _, _ := r2.HeadObject(ctx, newAsset.ObjectKey); !exists {
		t.Fatal("referenced newAsset must NOT be deleted")
	}
}

type corruptReadback struct{ *fakeR2 }

func (s corruptReadback) GetObject(context.Context, string) ([]byte, string, error) {
	return []byte("corrupt"), "image/png", nil
}

func TestUploadVisibilityAndPendingRevocations(t *testing.T) {
	pool, cleanup := setupMediaTestDB(t)
	defer cleanup()
	ctx := context.Background()
	local, err := NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(NewRepository(pool), local, config.MediaConfig{SigningSecret: strings.Repeat("x", 32), SitePublicOrigin: "https://blog.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	m.r2 = newFakeR2()
	router := NewHandler(NewService(local), local).WithManager(m).Routes(func(h http.Handler) http.Handler { return h })
	check := func(path string, code int) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", strings.TrimPrefix(path, "/api/v1/media"), nil))
		if w.Code != code || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("expected %d no-store, got %d %v", code, w.Code, w.Header())
		}
	}
	data := makeTestPNG(t, 55, 65, 77)
	src, err := NewService(local).Upload(ctx, true, data)
	if err != nil {
		t.Fatal(err)
	}
	check(src, 404)
	body := "![draft](" + src + ")"
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO posts(title,slug,content,status,kind) VALUES ('test','test',$1,'draft','article') RETURNING id`, body).Scan(&id); err != nil {
		t.Fatal(err)
	}
	m.SyncPostReferences(ctx, id, "", body)
	check(src, 404)
	visibility := func(status string) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE posts SET status=$1 WHERE id=$2", status, id); err != nil {
			t.Fatal(err)
		}
		m.SyncPostReferences(ctx, id, "", body)
	}
	visibility("published")
	check(src, 200)
	store := newFakeR2()
	m.r2 = corruptReadback{store}
	m.drainMirrorTasks(ctx, 10)
	if _, err := m.repo.GetLegacyAliasAsset(ctx, src); !errors.Is(err, ErrNotFound) {
		t.Fatalf("corrupt copy was linked: %v", err)
	}
	check(src, 200)
	if _, err := m.StoreAttachment(ctx, data); err == nil {
		t.Fatal("corrupt attachment accepted")
	}
	m.r2 = store
	m.SyncPostReferences(ctx, id, "", body)
	m.drainMirrorTasks(ctx, 10)
	check(src, 200)
	attachment, err := m.StoreAttachment(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	check(attachment, 404) // shared bytes must not publish a private URL
	name, _ := mediaFileName(attachment)
	if _, err := local.Open(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Notion attachment persisted on disk")
	}
	for i := 0; i < 2; i++ {
		asset, err := m.repo.GetLegacyAliasAsset(ctx, src)
		if err != nil {
			t.Fatal(err)
		}
		url := m.PublicAssetURL(asset.PublicToken)
		check(url, 200)
		// A stale reference index must not keep the token readable after a post is hidden.
		if _, err := pool.Exec(ctx, "UPDATE posts SET status='draft' WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		check(url, 404)
		visibility("draft")
		check(src, 404)
		check(url, 404)
		m.ProcessPendingPurges(ctx)
		visibility("published")
	}
	pending, err := m.repo.ListPendingPurges(ctx, 20)
	if err != nil || len(pending) != 2 {
		t.Fatalf("missing configuration lost revocations: %v %v", pending, err)
	}
	p := &fakePurger{}
	m.purgeMu.Lock()
	m.purger = p
	m.purgeMu.Unlock()
	m.ProcessPendingPurges(ctx)
	if queued, err := m.repo.ListPendingPurges(ctx, 20); err != nil || len(queued) != 0 || len(p.urls) != 2 {
		t.Fatalf("purge retry failed: %v %v", queued, err)
	}
}

func TestCloudflareRequiresSuccessConfirmation(t *testing.T) {
	for _, body := range []string{`{"success":false}`, "", `{"success":true}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		p := NewCloudflarePurger("zone", "test")
		p.endpoint = server.URL
		err := p.PurgeURLs(context.Background(), []string{"https://blog.example.org/image"})
		server.Close()
		if (err == nil) != (body == `{"success":true}`) {
			t.Fatalf("unexpected purge result for %s: %v", body, err)
		}
	}
}
