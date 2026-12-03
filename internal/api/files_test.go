package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func filesEnv(t *testing.T) *serversEnv {
	t.Helper()
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	dir := filepath.Join(e.svc.DataDir, "servers", "survie", "data", "config")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "mod.json"), []byte(`{"a": 1}`), 0o644)
	_ = os.WriteFile(filepath.Join(e.svc.DataDir, "servers", "survie", "data", ".rcon-cli.env"), []byte("password=x"), 0o600)
	return e
}

func raw(t *testing.T, e *serversEnv, method, path, ctype, payload string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(payload))
	r.AddCookie(e.cookie)
	if method != "GET" {
		r.Header.Set("X-Warden", "1")
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, strings.TrimSpace(string(b))
}

func TestFilesEndpoints(t *testing.T) {
	e := filesEnv(t)
	if code, arr := raw(t, e, "GET", "/api/servers/survie/files", "", ""); code != 200 || !strings.Contains(arr, `"path":"config/mod.json"`) || strings.Contains(arr, "rcon") {
		t.Fatalf("list %d %s", code, arr)
	}
	if code, b := raw(t, e, "GET", "/api/servers/survie/files/config/mod.json", "", ""); code != 200 || b != `{"a": 1}` {
		t.Fatalf("read %d %s", code, b)
	}
	if code, b := raw(t, e, "PUT", "/api/servers/survie/files/config/mod.json", "text/plain", `{"a": 2}`); code != 204 {
		t.Fatalf("write %d %s", code, b)
	}
	if code, b := raw(t, e, "PUT", "/api/servers/survie/files/config/mod.json", "text/plain", "{\n oops"); code != 422 ||
		b != `{"error":{"code":"syntax_error","field":"content","line":2}}` {
		t.Fatalf("syntax %d %s", code, b)
	}
}

func TestFilesEndpointRefusals(t *testing.T) {
	e := filesEnv(t)
	for _, c := range []struct {
		path string
		code int
		body string
	}{
		{"/api/servers/survie/files/..%2F..%2Fwarden.yaml", 400, `{"error":{"code":"path_invalid","field":"path"}}`},
		{"/api/servers/survie/files/.rcon-cli.env", 403, `{"error":{"code":"path_forbidden","field":"path"}}`},
		{"/api/servers/survie/files/config/none.json", 404, `{"error":{"code":"not_found","field":"path"}}`},
	} {
		if code, b := raw(t, e, "GET", c.path, "", ""); code != c.code || b != c.body {
			t.Errorf("%s: %d %s", c.path, code, b)
		}
	}
	if code, _ := raw(t, e, "PUT", "/api/servers/survie/files/config/mod.json", "text/plain", strings.Repeat("x", 2<<20)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("large body: %d", code)
	}
}
