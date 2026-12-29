package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestClassifyAndWhitelistPreservesResourceKey(t *testing.T) {
	driveRaw := "https://drive.google.com/file/d/1AbCdEfGhIjKlMnOpQr/view?usp=sharing&resourcekey=0-TestKey123"
	if !IsWhitelistedProxyURL(driveRaw) {
		t.Fatal("expected Google Drive URL to be whitelisted")
	}
	norm, ok := NormalizeGoogleDriveFetchURL(driveRaw)
	if !ok || !strings.Contains(norm, "id=1AbCdEfGhIjKlMnOpQr") || !strings.Contains(norm, "resourcekey=0-TestKey123") {
		t.Fatalf("resourcekey not preserved: %q", norm)
	}
	kind, strat := ClassifySourceURL(driveRaw)
	if kind != SourceGoogleDrive || strat != StrategyMirrorR2 {
		t.Fatalf("got (%s, %s), want (%s, %s)", kind, strat, SourceGoogleDrive, StrategyMirrorR2)
	}

	notionRaw := "https://prod-files-secure.s3.us-west-2.amazonaws.com/abc/def/photo.png?X-Amz-Expires=3600"
	if !IsNotionTemporaryURL(notionRaw) {
		t.Fatal("expected Notion temporary URL detection")
	}
	if CanDirectFallback(notionRaw) {
		t.Fatal("Notion temporary URL must never be exposed for browser direct fallback")
	}
	kind, strat = ClassifySourceURL(notionRaw)
	if kind != SourceNotionHost || strat != StrategyMirrorR2 {
		t.Fatalf("got (%s, %s)", kind, strat)
	}

	otherExt := "https://cdn.example.com/photo.jpg"
	if IsWhitelistedProxyURL(otherExt) {
		t.Fatal("arbitrary external domain must NOT be whitelisted for proxy")
	}
	kind, strat = ClassifySourceURL(otherExt)
	if kind != SourceExternal || strat != StrategyExternalOnly {
		t.Fatalf("got (%s, %s)", kind, strat)
	}
	if !CanDirectFallback(otherExt) {
		t.Fatal("normal external image should allow browser direct fallback")
	}

	localURL := "/api/v1/media/0123456789abcdef0123456789abcdef.png"
	if CanDirectFallback(localURL) {
		t.Fatal("local media path must not be treated as external direct fallback")
	}
	kind, strat = ClassifySourceURL(localURL)
	if kind != SourceLocalUpload || strat != StrategyMirrorR2 {
		t.Fatalf("got (%s, %s)", kind, strat)
	}
}

func TestMemoryCacheLRUAndTagInvalidation(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	cache := NewMemoryCache(10, 5*time.Minute)
	cache.now = func() time.Time { return now }

	cache.Set("k1", CachedImage{Data: []byte("12345"), ContentType: "image/png"}, "post:1", "asset:10")
	cache.Set("k2", CachedImage{Data: []byte("67890"), ContentType: "image/png"}, "post:2", "asset:10")

	// Access k1 to make k2 least-recently-used.
	if _, ok := cache.Get("k1"); !ok {
		t.Fatal("expected k1 hit")
	}
	// Insert k3 (6 bytes) -> evicts k2, keeps k1? Wait: 5+6=11>10 -> evicts k2 then k1!
	cache.Set("k3", CachedImage{Data: []byte("abcdef"), ContentType: "image/png"}, "post:3")
	if _, ok := cache.Get("k2"); ok {
		t.Fatal("expected k2 evicted")
	}
	if _, ok := cache.Get("k3"); !ok {
		t.Fatal("expected k3 hit")
	}

	// Tag invalidation
	cache.InvalidateTag("post:3")
	if _, ok := cache.Get("k3"); ok {
		t.Fatal("expected k3 invalidated by tag")
	}

	// TTL expiry
	cache.Set("k4", CachedImage{Data: []byte("1234"), ContentType: "image/png"}, "post:4")
	now = now.Add(6 * time.Minute)
	if _, ok := cache.Get("k4"); ok {
		t.Fatal("expected k4 expired")
	}
}

func TestTokenSignerExpiryAndTamper(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	signer := NewTokenSigner("0123456789abcdef0123456789abcdef", 2*time.Minute)
	signer.now = func() time.Time { return now }

	exp, sig := signer.SignPrivate(42, 7)
	if !signer.VerifyPrivate(42, 7, exp, sig) {
		t.Fatal("expected valid signature")
	}
	if signer.VerifyPrivate(43, 7, exp, sig) {
		t.Fatal("tampered assetID must fail")
	}
	if signer.VerifyPrivate(42, 8, exp, sig) {
		t.Fatal("tampered refID must fail")
	}
	now = now.Add(3 * time.Minute)
	if signer.VerifyPrivate(42, 7, exp, sig) {
		t.Fatal("expired token must fail")
	}
}

func TestR2StoreSigV4Operations(t *testing.T) {
	var (
		mu      sync.Mutex
		objects = map[string][]byte{}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=ak/20261215/auto/s3/aws4_request") {
			t.Errorf("unexpected Authorization header: %q", auth)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("x-amz-content-sha256") == "" || r.Header.Get("x-amz-date") != "20261215T120000Z" {
			t.Errorf("missing sigv4 headers")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/my-bucket/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(r.Body)
			objects[key] = buf.Bytes()
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	store := NewR2Store(srv.URL, "my-bucket", "ak", "sk", "auto")
	store.now = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }

	ctx := context.Background()
	payload := makeTestPNG(t, 200, 64, 44)
	key := R2ObjectKey(SHA256Hex(payload), ".png")

	if err := store.PutObject(ctx, key, "image/png", payload); err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}
	exists, _, err := store.HeadObject(ctx, key)
	if err != nil || !exists {
		t.Fatalf("HeadObject got exists=%v err=%v", exists, err)
	}
	got, ct, err := store.GetObject(ctx, key)
	if err != nil || ct != "image/png" || !bytes.Equal(got, payload) {
		t.Fatalf("GetObject mismatch: ct=%q err=%v", ct, err)
	}
	if err := store.DeleteObject(ctx, key); err != nil {
		t.Fatalf("DeleteObject failed: %v", err)
	}
	exists, _, err = store.HeadObject(ctx, key)
	if err != nil || exists {
		t.Fatalf("expected object deleted, got exists=%v err=%v", exists, err)
	}
}

func TestSafeFetcherRejectsPrivateIPsLoginPagesAndCoalesces(t *testing.T) {
	for _, ipStr := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1"} {
		if isPublicIP(netip.MustParseAddr(ipStr)) {
			t.Fatalf("expected %s to be blocked as non-public", ipStr)
		}
	}
	if !isPublicIP(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("expected 1.1.1.1 to be public")
	}

	pngBytes := makeTestPNG(t, 56, 54, 53)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>Sign in to Google</body></html>"))
		case "/redirect-login":
			http.Redirect(w, r, "https://accounts.google.com/ServiceLogin", http.StatusFound)
		case "/ok":
			hits.Add(1)
			time.Sleep(40 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}
	}))
	defer srv.Close()

	fetcher, err := NewSafeFetcher("")
	if err != nil {
		t.Fatal(err)
	}
	fetcher.allowPrivate = true

	// HTML login page rejected with auth_required
	if _, err := fetcher.Fetch(context.Background(), srv.URL+"/login", false); err == nil {
		t.Fatal("expected login HTML rejection")
	} else {
		var fe *FetchError
		if !errors.As(err, &fe) || fe.Category != ErrorCategoryAuthRequired {
			t.Fatalf("expected auth_required, got %v", err)
		}
	}

	// Redirect to accounts.google.com rejected immediately
	if _, err := fetcher.Fetch(context.Background(), srv.URL+"/redirect-login", false); err == nil {
		t.Fatal("expected accounts.google.com redirect rejection")
	} else {
		var fe *FetchError
		if !errors.As(err, &fe) || fe.Category != ErrorCategoryAuthRequired {
			t.Fatalf("expected auth_required on login redirect, got %v", err)
		}
	}

	// Singleflight coalesces concurrent identical fetches
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := fetcher.Fetch(context.Background(), srv.URL+"/ok", false)
			if err != nil || !bytes.Equal(res.Data, pngBytes) {
				t.Errorf("concurrent fetch failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("expected singleflight to coalesce 4 requests into 1, got %d", hits.Load())
	}
}
