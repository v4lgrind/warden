package api_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"warden/internal/api"
)

func get(t *testing.T, d api.Deps, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	api.NewRouter(d).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestHealth(t *testing.T) {
	rec := get(t, api.Deps{Version: "0.1.0-test"}, "/api/health")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok","version":"0.1.0-test"}` {
		t.Fatalf("body = %s", got)
	}
}

func TestUnknownAPIRouteIsJSON404(t *testing.T) {
	rec := get(t, api.Deps{}, "/api/nope")
	if rec.Code != 404 {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"error":{"code":"not_found"}}` {
		t.Fatalf("body = %s", got)
	}
}
