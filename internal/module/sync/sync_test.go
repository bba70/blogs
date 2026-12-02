package sync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bba70/blogs/internal/middleware"
	"github.com/bba70/blogs/internal/module/auth"
)

func TestTransitionNeverRetriesUncertainWrites(t *testing.T) {
	job := Job{Kind: "export", OutputMode: "deploy"}
	a := Attempt{Phase: "claimed"}
	var err error
	if _, err = transition(a, job, Event{Type: "write_intent"}, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("write before started accepted")
	}
	a, err = transition(a, job, Event{Type: "started"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	debug := job
	debug.OutputMode = "debug"
	if _, err = transition(a, debug, Event{Type: "write_intent"}, nil); !errors.Is(err, ErrConflict) {
		t.Fatal("debug write accepted")
	}
	a, err = transition(a, job, Event{Type: "write_intent"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"failed", "waiting_login", "needs_attention", "succeeded"} {
		if _, err = transition(a, job, Event{}, &Result{Status: state, Verified: true}); err == nil {
			t.Fatalf("unsafe %s accepted", state)
		}
	}
	if _, err = transition(a, job, Event{}, &Result{Status: "unknown"}); err != nil {
		t.Fatal(err)
	}
	a, err = transition(a, job, Event{Type: "external_saved", ExternalID: "123"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = transition(a, job, Event{ExternalID: "123"}, &Result{Status: "succeeded", Verified: false}); err == nil {
		t.Fatal("unverified save succeeded")
	}
	if _, err = transition(a, job, Event{ExternalID: "124"}, &Result{Status: "succeeded", Verified: true}); err == nil {
		t.Fatal("wrong draft succeeded")
	}
	if _, err = transition(a, job, Event{ExternalID: "123"}, &Result{Status: "succeeded", Verified: true}); err != nil {
		t.Fatal(err)
	}
}
func TestSourceURLsRejectBackendCredentials(t *testing.T) {
	for _, raw := range []string{"http://mp.weixin.qq.com/s/a", "https://mp.weixin.qq.com.evil/s/a", "https://mp.weixin.qq.com/cgi-bin/home?token=secret", "https://mp.weixin.qq.com/s/a?key=secret", "https://mp.weixin.qq.com/s?__biz=x&mid=1", "https://user@mp.weixin.qq.com/s/a"} {
		if _, _, err := sourceKey(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"https://mp.weixin.qq.com/s/abc", "https://mp.weixin.qq.com/s?__biz=x&mid=1&idx=2&sn=abc"} {
		if _, _, err := sourceKey(raw); err != nil {
			t.Fatal(err)
		}
	}
}
func TestOwnerAndWorkerRoutersAreSeparate(t *testing.T) {
	h := NewHandler(NewService(nil, nil, nil, "fixture", "primary"))
	mw := auth.NewMiddleware(nil)
	author := middleware.OriginGuard([]string{"https://blog.test"})(h.Routes(mw.RequireOwner))
	for _, path := range []string{"/status", "/jobs", "/posts/1/status", "/internal/sync/claim"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		author.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("anonymous %s: %d", path, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/jobs", strings.NewReader(`{}`))
	r.Header.Set("Origin", "https://evil.test")
	r = r.WithContext(auth.ContextWithOwner(r.Context()))
	w := httptest.NewRecorder()
	author.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("origin: %d", w.Code)
	}
	worker := h.WorkerRoutes(strings.Repeat("a", 32))
	for _, credential := range []string{"", "Bearer wrong"} {
		r := httptest.NewRequest("POST", "/claim", strings.NewReader(`{}`))
		r.Header.Set("Authorization", credential)
		w := httptest.NewRecorder()
		worker.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("worker credential: %d", w.Code)
		}
	}
	req := CreateRequest{Direction: "wechat_to_blog", SourceURL: "https://mp.weixin.qq.com/s/a", OutputMode: "debug", Engine: "extension", IdempotencyKey: "fixture"}
	body, _ := json.Marshal(req)
	// The service accepts an authenticated principal; it never reads HTTP cookies.
	svc := NewService(&memoryStore{}, nil, nil, "fixture", "primary")
	if _, err := svc.Create(context.Background(), Principal{IsOwner: true}, req); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), Principal{}, req); err != ErrUnauthorized {
		t.Fatal(err)
	}
	h = NewHandler(svc)
	r = httptest.NewRequest("POST", "/jobs", strings.NewReader(string(body)))
	r = r.WithContext(auth.ContextWithOwner(r.Context()))
	w = httptest.NewRecorder()
	h.Routes(mw.RequireOwner).ServeHTTP(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("principal handler: %d %s", w.Code, w.Body.String())
	}
}

type memoryStore struct{ Store }

func (m *memoryStore) Enqueue(_ context.Context, j *Job) (*Job, error) { return j, nil }
