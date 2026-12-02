package importer

import (
	"context"
	"github.com/bba70/blogs/internal/module/auth"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnonymousImportRoutesRejectBeforeReadingFile(t *testing.T) {
	h := NewHandler(NewService(nil, nil))
	routes := h.Routes(auth.NewMiddleware(nil).RequireOwner)
	for _, item := range []struct{ method, path string }{{"POST", "/markdown/preview"}, {"GET", "/markdown/fixture"}, {"POST", "/markdown/fixture/confirm"}, {"GET", "/markdown/fixture/assets/hash"}} {
		request := httptest.NewRequest(item.method, item.path, strings.NewReader("untrusted input"))
		response := httptest.NewRecorder()
		routes.ServeHTTP(response, request)
		if response.Code != 401 {
			t.Fatalf("%s %s=%d", item.method, item.path, response.Code)
		}
		if strings.Contains(response.Body.String(), "untrusted input") {
			t.Fatal("input echoed")
		}
	}
	svc := NewService(nil, nil)
	if _, err := svc.Preview(context.Background(), false, "sample.md", []byte("# sample")); err != ErrUnauthorized {
		t.Fatal(err)
	}
	if _, err := svc.Get(context.Background(), false, "fixture"); err != ErrUnauthorized {
		t.Fatal(err)
	}
	if _, err := svc.Confirm(context.Background(), false, "fixture", ConfirmRequest{}); err != ErrUnauthorized {
		t.Fatal(err)
	}
}
