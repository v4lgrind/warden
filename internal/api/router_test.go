package api_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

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

var spa = fstest.MapFS{
	"index.html":          {Data: []byte(`<!doctype html><div id="app"></div>`)},
	"assets/index-abc.js": {Data: []byte(`console.log(1)`)},
	"favicon.ico":         {Data: []byte{0}},
}

func TestServesIndexAtRoot(t *testing.T) {
	rec := get(t, api.Deps{Static: spa}, "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<div id="app">`) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

func TestSPAFallbackOnDeepLink(t *testing.T) {
	rec := get(t, api.Deps{Static: spa}, "/servers/survie")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<div id="app">`) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

func TestServesHashedAsset(t *testing.T) {
	rec := get(t, api.Deps{Static: spa}, "/assets/index-abc.js")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", cc)
	}
}

func TestMissingAssetIs404(t *testing.T) {
	rec := get(t, api.Deps{Static: spa}, "/assets/absent.js")
	if rec.Code != 404 {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestAPITypoStaysJSON404(t *testing.T) {
	rec := get(t, api.Deps{Static: spa}, "/api/heath")
	if rec.Code != 404 || strings.TrimSpace(rec.Body.String()) != `{"error":{"code":"not_found"}}` {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}
