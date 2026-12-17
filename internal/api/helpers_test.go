package api_test

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/api"
	"warden/internal/audit"
	"warden/internal/auth"
	"warden/internal/store"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func authDeps(t *testing.T) (api.Deps, *sql.DB) {
	t.Helper()
	db := openDB(t)
	return api.Deps{
		Version:      "test",
		Auth:         &auth.Store{DB: db},
		Audit:        &audit.Recorder{DB: db},
		LoginLimiter: auth.NewLimiter(5, time.Minute),
		SetupCode:    setupCode,
	}, db
}

// setupCode is what Warden printed at start, in the tests.
const setupCode = "ABCD-EFGH-JKLM"

type req struct {
	method, path, body string
	cookie             *http.Cookie
	headers            map[string]string
}

func send(t *testing.T, h http.Handler, r req) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	hr := httptest.NewRequest(r.method, r.path, body)
	if r.method != "GET" {
		hr.Header.Set("X-Warden", "1")
		hr.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.headers {
		if v == "" {
			hr.Header.Del(k)
		} else {
			hr.Header.Set(k, v)
		}
	}
	if r.cookie != nil {
		hr.AddCookie(r.cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, hr)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "warden_session" {
			return c
		}
	}
	t.Fatalf("no warden_session cookie; headers %v", rec.Header())
	return nil
}

// setupAdmin creates the admin and returns its session cookie.
func setupAdmin(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"salim","password":"long enough pw","code":"` + setupCode + `"}`})
	if rec.Code != 201 {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	return sessionCookie(t, rec)
}

func body(rec *httptest.ResponseRecorder) string { return strings.TrimSpace(rec.Body.String()) }
