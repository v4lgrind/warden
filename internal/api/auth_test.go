package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/api"
	"warden/internal/config"
)

func TestProtectedRouteRequiresSession(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	rec := send(t, h, req{method: "GET", path: "/api/auth/me"})
	if rec.Code != 401 || body(rec) != `{"error":{"code":"unauthenticated"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	// Public routes stay public.
	if rec := send(t, h, req{method: "GET", path: "/api/health"}); rec.Code != 200 {
		t.Fatalf("health %d", rec.Code)
	}
	if rec := send(t, h, req{method: "GET", path: "/api/setup"}); rec.Code != 200 || body(rec) != `{"needsSetup":true}` {
		t.Fatalf("setup status %d %s", rec.Code, body(rec))
	}
}

func TestSetupThenMe(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	c := setupAdmin(t, h)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}
	rec := send(t, h, req{method: "GET", path: "/api/auth/me", cookie: c})
	if rec.Code != 200 || body(rec) != `{"username":"salim"}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"x","password":"long enough pw"}`})
	if rec.Code != 409 || body(rec) != `{"error":{"code":"already_set_up"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestSetupValidationErrors(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	rec := send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"salim","password":"short","code":"` + setupCode + `"}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"password_too_short","field":"password"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"  ","password":"long enough pw","code":"` + setupCode + `"}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"username_required","field":"username"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, h, req{method: "POST", path: "/api/setup", body: `not json`})
	if rec.Code != 400 || body(rec) != `{"error":{"code":"bad_request"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestLoginWrongPasswordAndRateLimit(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	for i := range 5 {
		rec := send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"wrong wrong wrong"}`})
		if rec.Code != 401 || body(rec) != `{"error":{"code":"invalid_credentials"}}` {
			t.Fatalf("attempt %d: %d %s", i+1, rec.Code, body(rec))
		}
	}
	rec := send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"long enough pw"}`})
	if rec.Code != 429 || body(rec) != `{"error":{"code":"rate_limited"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestLoginAndLogout(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	rec := send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"long enough pw"}`})
	if rec.Code != 200 || body(rec) != `{"username":"salim"}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	c := sessionCookie(t, rec)
	rec = send(t, h, req{method: "POST", path: "/api/auth/logout", cookie: c})
	if rec.Code != 204 {
		t.Fatalf("logout %d", rec.Code)
	}
	if cleared := sessionCookie(t, rec); cleared.MaxAge >= 0 {
		t.Fatalf("logout did not clear the cookie: %+v", cleared)
	}
	if rec := send(t, h, req{method: "GET", path: "/api/auth/me", cookie: c}); rec.Code != 401 {
		t.Fatalf("token still valid after logout: %d", rec.Code)
	}
}

func TestMutationWithoutHeaderIs403(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	rec := send(t, h, req{method: "POST", path: "/api/auth/logout", headers: map[string]string{"X-Warden": ""}})
	if rec.Code != 403 || body(rec) != `{"error":{"code":"csrf_failed"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestForeignOriginIs403(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	rec := send(t, h, req{method: "POST", path: "/api/auth/logout", headers: map[string]string{"Origin": "https://evil.example"}})
	if rec.Code != 403 {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, h, req{method: "POST", path: "/api/auth/logout", headers: map[string]string{"Origin": "http://example.com"}})
	if rec.Code != 204 {
		t.Fatalf("same-origin refused: %d %s", rec.Code, body(rec))
	}
}

func TestSecureCookieBehindHTTPSProxy(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	rec := send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"salim","password":"long enough pw","code":"` + setupCode + `"}`,
		headers: map[string]string{"X-Forwarded-Proto": "https"}})
	if c := sessionCookie(t, rec); !c.Secure {
		t.Fatal("cookie not Secure behind an HTTPS proxy")
	}
}

func TestAuditRecordsLoginAndSetup(t *testing.T) {
	d, db := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"nope nope nope"}`})
	send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"long enough pw"}`})
	rows, err := db.Query(`SELECT action FROM audit_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		got = append(got, a)
	}
	if strings.Join(got, ",") != "auth.setup,auth.login_failed,auth.login" {
		t.Fatalf("audit = %v", got)
	}
}

func TestSetupIsRateLimited(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	var rec *httptest.ResponseRecorder
	for range 6 {
		rec = send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"x","password":"long enough pw"}`})
	}
	if rec.Code != 429 {
		t.Fatalf("6th setup attempt: %d %s", rec.Code, body(rec))
	}
}

func TestClientIPBehindTrustedProxy(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	login := func(remote, xff string) int {
		r := req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"wrong wrong wrong"}`,
			headers: map[string]string{"X-Forwarded-For": xff}}
		hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		hr.RemoteAddr = remote
		hr.Header.Set("X-Warden", "1")
		hr.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, hr)
		return rec.Code
	}
	// Five failures from one client behind the local proxy...
	for range 5 {
		login("127.0.0.1:5000", "203.0.113.7")
	}
	if code := login("127.0.0.1:5000", "203.0.113.7"); code != 429 {
		t.Fatalf("same client: %d, want 429", code)
	}
	// ...do not lock out another client behind the same proxy.
	if code := login("127.0.0.1:5000", "198.51.100.9"); code != 401 {
		t.Fatalf("other client: %d, want 401", code)
	}
	// A direct, untrusted peer cannot dodge the limit by forging the header.
	for range 5 {
		login("192.0.2.50:4000", "10.0.0.1")
	}
	if code := login("192.0.2.50:4000", "10.0.0.2"); code != 429 {
		t.Fatalf("forged header: %d, want 429", code)
	}
}

func TestOriginBehindHostRewritingProxy(t *testing.T) {
	d, _ := authDeps(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte("server:\n  public_url: https://warden.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Settings = config.NewLive(loaded, nil)
	h := api.NewRouter(d)
	post := func(remote, host string, headers map[string]string) int {
		hr := httptest.NewRequest("POST", "/api/auth/logout", nil)
		hr.RemoteAddr, hr.Host = remote, host
		hr.Header.Set("X-Warden", "1")
		for k, v := range headers {
			hr.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, hr)
		return rec.Code
	}
	// nginx's default proxy_pass rewrites Host to the upstream name.
	if code := post("127.0.0.1:1", "warden:8080", map[string]string{"Origin": "https://warden.example.com"}); code != 204 {
		t.Fatalf("public_url origin refused: %d", code)
	}
	if code := post("127.0.0.1:1", "warden:8080", map[string]string{"Origin": "https://other.example", "X-Forwarded-Host": "other.example"}); code != 204 {
		t.Fatalf("X-Forwarded-Host from a trusted proxy refused: %d", code)
	}
	if code := post("192.0.2.50:1", "warden:8080", map[string]string{"Origin": "https://evil.example", "X-Forwarded-Host": "evil.example"}); code != 403 {
		t.Fatalf("forged X-Forwarded-Host accepted: %d", code)
	}
}

func TestSuccessfulLoginsAreNotRateLimited(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	for i := range 8 {
		rec := send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"long enough pw"}`})
		if rec.Code != 200 {
			t.Fatalf("login %d: %d %s", i+1, rec.Code, body(rec))
		}
	}
}
