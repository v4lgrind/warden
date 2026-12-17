package api_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"warden/internal/api"
	"warden/internal/config"
)

const wrongLogin = `{"username":"salim","password":"wrong wrong wrong"}`

func withYAML(t *testing.T, d api.Deps, yaml string) api.Deps {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Settings = config.NewLive(loaded, nil)
	return d
}

func loginFrom(h http.Handler, remote, xff string) int {
	hr := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(wrongLogin))
	hr.RemoteAddr = remote
	hr.Header.Set("X-Warden", "1")
	if xff != "" {
		hr.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, hr)
	return rec.Code
}

func TestSetupNeedsTheCode(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	for _, code := range []string{"", "AAAA-AAAA-AAAA"} {
		rec := send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"x","password":"long enough pw","code":"` + code + `"}`})
		if rec.Code != 422 || body(rec) != `{"error":{"code":"setup_code_invalid","field":"code"}}` {
			t.Fatalf("code %q: %d %s", code, rec.Code, body(rec))
		}
	}
	// Typed by hand: case, spaces and dashes do not matter.
	rec := send(t, h, req{method: "POST", path: "/api/setup", body: `{"username":"salim","password":"long enough pw","code":" abcdefgh jklm "}`})
	if rec.Code != 201 {
		t.Fatalf("right code: %d %s", rec.Code, body(rec))
	}
}

func TestSetupWithoutACodeIsClosed(t *testing.T) {
	d, _ := authDeps(t)
	d.SetupCode = ""
	rec := send(t, api.NewRouter(d), req{method: "POST", path: "/api/setup", body: `{"username":"x","password":"long enough pw","code":""}`})
	if rec.Code != 422 {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestParallelLoginsRespectTheLimit(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	var tried atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if loginFrom(h, "192.0.2.50:4000", "") == 401 {
				tried.Add(1)
			}
		})
	}
	wg.Wait()
	if n := tried.Load(); n != 5 {
		t.Fatalf("%d passwords tried at once, want 5", n)
	}
}

// One IPv6 client owns a whole /64: changing address inside it is free.
func TestIPv6LimitIsPerNetwork(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	for _, a := range []string{"1", "2", "3", "4", "5"} {
		loginFrom(h, "[2001:db8:1:1::"+a+"]:4000", "")
	}
	if code := loginFrom(h, "[2001:db8:1:1::6]:4000", ""); code != 429 {
		t.Fatalf("same /64: %d, want 429", code)
	}
	if code := loginFrom(h, "[2001:db8:1:2::1]:4000", ""); code != 401 {
		t.Fatalf("other /64: %d, want 401", code)
	}
}

func TestTrustedProxiesSetting(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(withYAML(t, d, "server:\n  trusted_proxies: 172.18.0.1, 10.1.0.0/16\n"))
	setupAdmin(t, h)
	// A machine on the LAN is no longer believed...
	for range 5 {
		loginFrom(h, "192.168.1.20:4000", "203.0.113.1")
	}
	if code := loginFrom(h, "192.168.1.20:4000", "203.0.113.2"); code != 429 {
		t.Fatalf("forged by a LAN machine: %d, want 429", code)
	}
	// ...the listed proxies are.
	for _, proxy := range []string{"172.18.0.1:1", "10.1.2.3:1"} {
		for range 5 {
			loginFrom(h, proxy, "203.0.113.7")
		}
		if code := loginFrom(h, proxy, "198.51.100."+proxy[:2]); code != 401 {
			t.Fatalf("client behind %s: %d, want 401", proxy, code)
		}
	}
}

func TestSecureCookieWithAProtoList(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	setupAdmin(t, h)
	for proto, want := range map[string]bool{"https, http": true, "HTTPS": true, "http, https": false, "http": false, "": false} {
		rec := send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"long enough pw"}`,
			headers: map[string]string{"X-Forwarded-Proto": proto}})
		if got := sessionCookie(t, rec).Secure; got != want {
			t.Errorf("%q: Secure = %v, want %v", proto, got, want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	d, _ := authDeps(t)
	d.Static = spa
	h := api.NewRouter(withYAML(t, d, "server:\n  public_url: https://warden.example.org\n"))
	for _, path := range []string{"/", "/assets/index-abc.js", "/api/health", "/api/auth/me"} {
		rec := send(t, h, req{method: "GET", path: path})
		hd := rec.Header()
		csp := hd.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self';", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if hd.Get("X-Frame-Options") != "DENY" || hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: %v", path, hd)
		}
	}
	// HSTS only over HTTPS and on the public address: never on localhost or an IP.
	hsts := func(host, proto string) string {
		hr := httptest.NewRequest("GET", "/api/health", nil)
		hr.Host = host
		hr.Header.Set("X-Forwarded-Proto", proto)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, hr)
		return rec.Header().Get("Strict-Transport-Security")
	}
	if hsts("warden.example.org", "https") == "" {
		t.Error("no HSTS on the public HTTPS address")
	}
	if hsts("localhost", "https") != "" || hsts("warden.example.org", "http") != "" {
		t.Error("HSTS sent where it must not be")
	}
}

func TestPasswordChangeAndLogoutOthers(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d)
	mine := setupAdmin(t, h)
	login := func(pw string) *httptest.ResponseRecorder {
		return send(t, h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"` + pw + `"}`})
	}
	me := func(c *http.Cookie) int { return send(t, h, req{method: "GET", path: "/api/auth/me", cookie: c}).Code }
	change := func(c *http.Cookie, current, pw string) *httptest.ResponseRecorder {
		return send(t, h, req{method: "PUT", path: "/api/auth/password", cookie: c, body: `{"current":"` + current + `","password":"` + pw + `"}`})
	}

	if rec := change(nil, "long enough pw", "another long pw"); rec.Code != 401 {
		t.Fatalf("without a session: %d", rec.Code)
	}
	other := sessionCookie(t, login("long enough pw"))
	if rec := send(t, h, req{method: "POST", path: "/api/auth/logout-others", cookie: mine}); rec.Code != 204 {
		t.Fatalf("logout-others: %d %s", rec.Code, body(rec))
	}
	if me(mine) != 200 || me(other) != 401 {
		t.Fatalf("after logout-others: mine %d, other %d", me(mine), me(other))
	}

	other = sessionCookie(t, login("long enough pw"))
	if rec := change(mine, "long enough pw", "short"); rec.Code != 422 || body(rec) != `{"error":{"code":"password_too_short","field":"password"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := change(mine, "wrong wrong wrong", "another long pw"); rec.Code != 422 || body(rec) != `{"error":{"code":"current_password_wrong","field":"current"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := change(mine, "long enough pw", "another long pw"); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if me(mine) != 200 || me(other) != 401 {
		t.Fatalf("after the change: mine %d, other %d", me(mine), me(other))
	}
	if login("long enough pw").Code != 401 || login("another long pw").Code != 200 {
		t.Fatal("the old password still works, or the new one does not")
	}
	// A stolen session cannot guess the password either.
	var last int
	for range 6 {
		last = change(mine, "wrong wrong wrong", "another long pw").Code
	}
	if last != 429 {
		t.Fatalf("6th wrong current password: %d, want 429", last)
	}
}

// An open console or vitals page stops by itself once its session ends.
func TestSocketsCloseWhenTheSessionEnds(t *testing.T) {
	defer api.SetPingEvery(20 * time.Millisecond)()
	for _, page := range []string{"console", "vitals"} {
		t.Run(page, func(t *testing.T) {
			e := onlineServer(t)
			srv := httptest.NewServer(e.h)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/servers/survie/"+page,
				&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {e.cookie.Name + "=" + e.cookie.Value}}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.CloseNow() }()
			if code, _, _ := e.do(t, "POST", "/api/auth/logout", ""); code != 204 {
				t.Fatalf("logout: %d", code)
			}
			for {
				if _, _, err = c.Read(ctx); err != nil {
					break
				}
			}
			if websocket.CloseStatus(err) != 4401 {
				t.Fatalf("closed with %v, want 4401", err)
			}
		})
	}
}

// A client that announces a body and never sends it must not hold a connection.
func TestSlowBodyIsCut(t *testing.T) {
	defer api.SetBodyTimeout(100 * time.Millisecond)()
	d, _ := authDeps(t)
	srv := httptest.NewServer(api.NewRouter(d))
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.WriteString(conn, "POST /api/auth/login HTTP/1.1\r\nHost: x\r\nX-Warden: 1\r\nContent-Length: 100\r\n\r\n{")
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(conn) // ends only when the server closes
	if err != nil || !strings.HasPrefix(string(b), "HTTP/1.1 400") {
		t.Fatalf("err = %v, answer %q", err, b)
	}
}

// The body deadline must not cut a handler that works long after reading it.
func TestBodyDeadlineEndsWithTheBody(t *testing.T) {
	defer api.SetBodyTimeout(50 * time.Millisecond)()
	ended := make(chan error, 1)
	srv := httptest.NewServer(api.WithDeadlines(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		select {
		case <-r.Context().Done():
			ended <- r.Context().Err()
		case <-time.After(300 * time.Millisecond):
			ended <- nil
		}
	})))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/x", "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if err := <-ended; err != nil {
		t.Fatalf("handler cancelled: %v", err)
	}
}
