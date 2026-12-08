package moments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bba70/blogs/internal/module/auth"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"golang.org/x/crypto/bcrypt"
)

func testRepository(t *testing.T) *Repository {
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
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("moment_test_%d", time.Now().UnixNano())
	schema := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	db := stdlib.OpenDB(*cfg.ConnConfig)
	defer db.Close()
	migrations, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrations.Up(ctx); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return NewRepository(pool)
}

func TestMomentVisibilityAcrossListDetailAndImage(t *testing.T) {
	repo := testRepository(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authService, err := auth.NewService(string(hash), strings.Repeat("m", auth.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	token, err := authService.IssueToken()
	if err != nil {
		t.Fatal(err)
	}
	authMW := auth.NewMiddleware(authService)
	router := chi.NewRouter()
	router.Use(authMW.Identity)
	router.Mount("/moments", NewHandler(NewService(repo)).Routes(authMW.RequireOwner))
	request := func(method, path, contentType string, body []byte, owner bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if owner {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s owner=%t: got %d want %d: %s", method, path, owner, res.Code, status, res.Body.String())
		}
		return res
	}
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	form := func(public bool, path string, keep string, includePhoto bool, method string, status int) Entry {
		t.Helper()
		var data bytes.Buffer
		form := multipart.NewWriter(&data)
		if err := form.WriteField("body", "一条测试动态"); err != nil {
			t.Fatal(err)
		}
		if err := form.WriteField("public", fmt.Sprint(public)); err != nil {
			t.Fatal(err)
		}
		if keep != "" {
			if err := form.WriteField("keep", keep); err != nil {
				t.Fatal(err)
			}
		}
		if includePhoto {
			part, err := form.CreateFormFile("images", "photo.png")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(photo.Bytes()); err != nil {
				t.Fatal(err)
			}
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		res := request(method, path, form.FormDataContentType(), data.Bytes(), true, status)
		var payload struct{ Data Entry }
		if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Data
	}
	request(http.MethodPost, "/moments", "", nil, false, http.StatusUnauthorized)
	request(http.MethodPut, "/moments/settings", "application/json", []byte(`{"public":true}`), false, http.StatusUnauthorized)
	entry := form(true, "/moments", "", true, http.MethodPost, http.StatusCreated)
	if len(entry.ImageIDs) != 1 {
		t.Fatalf("missing saved photo: %+v", entry)
	}
	path := fmt.Sprintf("/moments/%d", entry.ID)
	imagePath := fmt.Sprintf("/moments/images/%d", entry.ImageIDs[0])
	photoID := fmt.Sprint(entry.ImageIDs[0])
	request(http.MethodGet, path, "", nil, true, http.StatusOK)
	request(http.MethodGet, imagePath, "", nil, true, http.StatusOK)
	list := func(want int) {
		t.Helper()
		var payload struct{ Data Page }
		res := request(http.MethodGet, "/moments", "", nil, false, http.StatusOK)
		if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil || len(payload.Data.Entries) != want {
			t.Fatalf("unexpected feed: %s, error: %v", res.Body.String(), err)
		}
	}
	setPublic := func(public bool) {
		t.Helper()
		request(http.MethodPut, "/moments/settings", "application/json", []byte(fmt.Sprintf(`{"public":%t}`, public)), true, http.StatusOK)
	}
	visible := func(public bool) {
		t.Helper()
		status, entries := http.StatusNotFound, 0
		if public {
			status, entries = http.StatusOK, 1
		}
		list(entries)
		request(http.MethodGet, path, "", nil, false, status)
		image := request(http.MethodGet, imagePath, "", nil, false, status)
		if image.Header().Get("Cache-Control") != "private, no-store" || (public && !bytes.Equal(image.Body.Bytes(), photo.Bytes())) {
			t.Fatal("unexpected image content or cache behavior")
		}
	}
	visible(false)
	setPublic(true)
	visible(true)
	form(false, path, photoID, false, http.MethodPut, http.StatusOK)
	visible(false)
	form(true, path, "99999999", false, http.MethodPut, http.StatusBadRequest)
	visible(false)
	form(true, path, photoID, false, http.MethodPut, http.StatusOK)
	visible(true)
	setPublic(false)
	visible(false)
	setPublic(true)
	visible(true)
	request(http.MethodDelete, path, "", nil, true, http.StatusNoContent)
	visible(false)
	request(http.MethodGet, imagePath, "", nil, true, http.StatusNotFound)
}
