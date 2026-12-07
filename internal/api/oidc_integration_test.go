//go:build integration

package api_test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/api"
	"warden/internal/auth"
	"warden/internal/config"
	"warden/internal/pocketidtest"
)

// TestPocketIDLinkThenLogin: the admin links their Pocket ID account from
// Settings, then signs in with it; another Pocket ID account is refused.
func TestPocketIDLinkThenLogin(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	public := fmt.Sprintf("http://localhost:%d", l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	pid := pocketidtest.Start(t, public+"/api/auth/oidc/callback")
	alex, bob := pid.NewUser(t, "alex"), pid.NewUser(t, "bob")

	d, _ := authDeps(t)
	dir := t.TempDir()
	yaml := fmt.Sprintf("server:\n  public_url: %s\noidc:\n  enabled: true\n  issuer: %s\n  client_id: %s\n  client_secret: %s\n",
		public, pid.Issuer, pid.ClientID, pid.Secret)
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Settings = config.NewLive(loaded, nil)
	d.OIDC = &auth.OIDC{}
	h := api.NewRouter(d)
	session := setupAdmin(t, h)

	finish := func(callback *url.URL, flow, sess *http.Cookie) *httptest.ResponseRecorder {
		hr := httptest.NewRequest("GET", callback.RequestURI(), nil)
		hr.AddCookie(flow)
		if sess != nil {
			hr.AddCookie(sess)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, hr)
		return rec
	}

	rec := send(t, h, req{method: "POST", path: "/api/auth/oidc/link", cookie: session})
	var out struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if back := finish(pid.Authorize(t, alex, out.URL), flowCookie(t, rec), session); back.Header().Get("Location") != "/settings?sso=linked" {
		t.Fatalf("link → %s", back.Header().Get("Location"))
	}

	signIn := func(u pocketidtest.User) *httptest.ResponseRecorder {
		start := send(t, h, req{method: "GET", path: "/api/auth/oidc/start"})
		to, _ := url.Parse(start.Header().Get("Location"))
		if !strings.HasPrefix(to.String(), pid.Issuer) {
			t.Fatalf("start → %s", to)
		}
		return finish(pid.Authorize(t, u, to.String()), flowCookie(t, start), nil)
	}
	if rec := signIn(alex); rec.Header().Get("Location") != "/" || newSession(rec) == nil {
		t.Fatalf("alex → %s", rec.Header().Get("Location"))
	}
	if rec := signIn(bob); rec.Header().Get("Location") != "/login?sso_error=sso_refused" || newSession(rec) != nil {
		t.Fatalf("bob → %s", rec.Header().Get("Location"))
	}
}
