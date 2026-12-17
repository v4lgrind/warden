package api_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"warden/internal/api"
	"warden/internal/auth"
	"warden/internal/config"
)

// fakeIdP is a minimal OIDC provider: discovery, JWKS, and a token endpoint
// that checks PKCE and signs an id_token for the sub chosen by the test.
type fakeIdP struct {
	srv  *httptest.Server
	key  *rsa.PrivateKey
	mu   sync.Mutex
	code map[string]issued
}

type issued struct{ sub, nonce, challenge string }

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	p := &fakeIdP{key: key, code: map[string]issued{}}
	mux := http.NewServeMux()
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.srv.URL, "authorization_endpoint": p.srv.URL + "/authorize", "token_endpoint": p.srv.URL + "/token",
			"jwks_uri": p.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		is, ok := p.code[r.PostForm.Get("code")]
		delete(p.code, r.PostForm.Get("code"))
		p.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != is.challenge {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		user, _, _ := r.BasicAuth()
		claims, _ := json.Marshal(map[string]any{"iss": p.srv.URL, "sub": is.sub, "aud": user, "nonce": is.nonce,
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "email": is.sub + "@example.org"})
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
		jws, _ := signer.Sign(claims)
		idt, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "id_token": idt})
	})
	return p
}

// approve plays the provider: sub signs in at authURL; returns the callback query.
func (p *fakeIdP) approve(t *testing.T, authURL, sub string) url.Values {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, p.srv.URL+"/authorize") {
		t.Fatalf("auth URL = %q", authURL)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
		t.Fatalf("auth URL query = %v", q)
	}
	code := auth.RandomString(12)
	p.mu.Lock()
	p.code[code] = issued{sub: sub, nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	p.mu.Unlock()
	return url.Values{"code": {code}, "state": {q.Get("state")}}
}

type ssoEnv struct {
	h      http.Handler
	idp    *fakeIdP
	d      api.Deps
	live   *config.Live
	cookie *http.Cookie // the admin's session
}

func newSSOEnv(t *testing.T, extra string) *ssoEnv {
	t.Helper()
	idp := newFakeIdP(t)
	d, _ := authDeps(t)
	dir := t.TempDir()
	yaml := fmt.Sprintf("server:\n  public_url: https://warden.example.org\noidc:\n  enabled: true\n  issuer: %s\n  client_id: warden\n  client_secret: s3cret\n%s", idp.srv.URL, extra)
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Settings = config.NewLive(loaded, nil)
	d.OIDC = &auth.OIDC{HTTP: idp.srv.Client()}
	e := &ssoEnv{h: api.NewRouter(d), idp: idp, d: d, live: d.Settings}
	rec := send(t, e.h, req{method: "POST", path: "/api/setup", body: `{"username":"salim","password":"correct horse battery","code":"` + setupCode + `"}`})
	if rec.Code != 201 {
		t.Fatalf("setup %d", rec.Code)
	}
	e.cookie = sessionCookie(t, rec)
	return e
}

// newSession is the session cookie a response sets, or nil.
func newSession(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "warden_session" && c.Value != "" {
			return c
		}
	}
	return nil
}

func flowCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "warden_oidc" {
			return c
		}
	}
	t.Fatalf("no warden_oidc cookie (status %d)", rec.Code)
	return nil
}

// callback sends the provider's answer back to Warden with the flow cookie,
// and the admin's session when given.
func (e *ssoEnv) callback(t *testing.T, q url.Values, flow, session *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	hr := httptest.NewRequest("GET", "/api/auth/oidc/callback?"+q.Encode(), nil)
	if flow != nil {
		hr.AddCookie(flow)
	}
	if session != nil {
		hr.AddCookie(session)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, hr)
	return rec
}

// link links sub to the admin through the Settings flow.
func (e *ssoEnv) link(t *testing.T, sub string) {
	t.Helper()
	rec := send(t, e.h, req{method: "POST", path: "/api/auth/oidc/link", cookie: e.cookie})
	if rec.Code != 200 {
		t.Fatalf("link %d %s", rec.Code, body(rec))
	}
	var out struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	back := e.callback(t, e.idp.approve(t, out.URL, sub), flowCookie(t, rec), e.cookie)
	if back.Code != 302 || back.Header().Get("Location") != "/settings?sso=linked" {
		t.Fatalf("link callback %d → %s", back.Code, back.Header().Get("Location"))
	}
}

// start begins a login and returns the provider URL and the flow cookie.
func (e *ssoEnv) start(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	rec := send(t, e.h, req{method: "GET", path: "/api/auth/oidc/start"})
	if rec.Code != 302 {
		t.Fatalf("start %d %s", rec.Code, body(rec))
	}
	c := flowCookie(t, rec)
	if !c.HttpOnly || c.Path != "/api/auth/oidc" || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("flow cookie = %+v", c)
	}
	return rec.Header().Get("Location"), c
}

func (e *ssoEnv) audits(t *testing.T, action string) []string {
	t.Helper()
	rows, err := e.d.Audit.DB.Query(`SELECT COALESCE(details, '') FROM audit_events WHERE action = ?`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestCallbackOpensSession(t *testing.T) {
	e := newSSOEnv(t, "")
	e.link(t, "alex-sub")
	authURL, flow := e.start(t)
	rec := e.callback(t, e.idp.approve(t, authURL, "alex-sub"), flow, nil)
	if rec.Code != 302 || rec.Header().Get("Location") != "/" {
		t.Fatalf("callback %d → %s", rec.Code, rec.Header().Get("Location"))
	}
	s := newSession(rec)
	if s == nil {
		t.Fatal("no session cookie")
	}
	if me := send(t, e.h, req{method: "GET", path: "/api/auth/me", cookie: s}); me.Code != 200 || !strings.Contains(body(me), "salim") {
		t.Fatalf("me %d %s", me.Code, body(me))
	}
	if len(e.audits(t, "auth.oidc_login")) != 1 || len(e.audits(t, "auth.oidc_link")) != 1 {
		t.Fatal("audit rows missing")
	}
	// The flow cookie is spent: the same answer again is refused.
	if again := e.callback(t, url.Values{"code": {"x"}, "state": {"y"}}, nil, nil); again.Header().Get("Location") != "/login?sso_error=sso_expired" {
		t.Fatalf("replay → %s", again.Header().Get("Location"))
	}
}

func TestCallbackStateMismatch(t *testing.T) {
	e := newSSOEnv(t, "")
	e.link(t, "alex-sub")
	authURL, flow := e.start(t)
	q := e.idp.approve(t, authURL, "alex-sub")
	q.Set("state", "forged")
	rec := e.callback(t, q, flow, nil)
	if rec.Header().Get("Location") != "/login?sso_error=sso_failed" || newSession(rec) != nil {
		t.Fatalf("state mismatch → %d %s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCallbackRefusesOtherAccount(t *testing.T) {
	e := newSSOEnv(t, "")
	e.link(t, "alex-sub")
	authURL, flow := e.start(t)
	rec := e.callback(t, e.idp.approve(t, authURL, "intruder"), flow, nil)
	if rec.Header().Get("Location") != "/login?sso_error=sso_refused" || newSession(rec) != nil {
		t.Fatalf("other account → %s", rec.Header().Get("Location"))
	}
	refused := e.audits(t, "auth.oidc_refused")
	if len(refused) != 1 || !strings.Contains(refused[0], "intruder") {
		t.Fatalf("refused audit = %q", refused)
	}
}

func TestProviderErrorIsReported(t *testing.T) {
	e := newSSOEnv(t, "")
	_, flow := e.start(t)
	rec := e.callback(t, url.Values{"error": {"access_denied"}, "state": {"x"}}, flow, nil)
	if rec.Header().Get("Location") != "/login?sso_error=sso_failed" {
		t.Fatalf("provider error → %s", rec.Header().Get("Location"))
	}
}

func TestLinkNeedsSession(t *testing.T) {
	e := newSSOEnv(t, "")
	if rec := send(t, e.h, req{method: "POST", path: "/api/auth/oidc/link"}); rec.Code != 401 {
		t.Fatalf("link without session: %d", rec.Code)
	}
	if rec := send(t, e.h, req{method: "DELETE", path: "/api/auth/oidc/link"}); rec.Code != 401 {
		t.Fatalf("unlink without session: %d", rec.Code)
	}
	// A link flow finished without the session that started it does not link.
	rec := send(t, e.h, req{method: "POST", path: "/api/auth/oidc/link", cookie: e.cookie})
	var out struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	back := e.callback(t, e.idp.approve(t, out.URL, "alex-sub"), flowCookie(t, rec), nil)
	if back.Header().Get("Location") != "/settings?sso_error=sso_expired" {
		t.Fatalf("link without session → %s", back.Header().Get("Location"))
	}
	if del := send(t, e.h, req{method: "DELETE", path: "/api/auth/oidc/link", cookie: e.cookie}); del.Code != 204 {
		t.Fatalf("unlink %d", del.Code)
	}
}

func TestMethodsHidesUnconfiguredSSO(t *testing.T) {
	methods := func(h http.Handler) map[string]any {
		rec := send(t, h, req{method: "GET", path: "/api/auth/methods"})
		var out struct{ SSO map[string]any }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.SSO
	}
	e := newSSOEnv(t, "")
	if m := methods(e.h); m["enabled"] != false || m["name"] != "Pocket ID" {
		t.Fatalf("not linked yet: %v", m)
	}
	e.link(t, "alex-sub")
	if m := methods(e.h); m["enabled"] != true {
		t.Fatalf("linked: %v", m)
	}
	if err := e.live.Save(map[string]any{"server.public_url": ""}); err != nil {
		t.Fatal(err)
	}
	if m := methods(e.h); m["enabled"] != false {
		t.Fatalf("no public URL: %v", m)
	}
	if rec := send(t, e.h, req{method: "GET", path: "/api/auth/oidc/start"}); rec.Header().Get("Location") != "/login?sso_error=sso_needs_public_url" {
		t.Fatalf("start without public URL → %s", rec.Header().Get("Location"))
	}
	if err := e.live.Save(map[string]any{"server.public_url": "https://warden.example.org", "oidc.enabled": false}); err != nil {
		t.Fatal(err)
	}
	if m := methods(e.h); m["enabled"] != false {
		t.Fatalf("disabled: %v", m)
	}
	if strings.Contains(body(send(t, e.h, req{method: "GET", path: "/api/auth/methods"})), "s3cret") {
		t.Fatal("secret leaked")
	}
}

func TestAllowedSubjectFromConfig(t *testing.T) {
	e := newSSOEnv(t, "  allowed_subject: typed-sub\n")
	authURL, flow := e.start(t)
	if rec := e.callback(t, e.idp.approve(t, authURL, "typed-sub"), flow, nil); rec.Header().Get("Location") != "/" {
		t.Fatalf("allowed subject → %s", rec.Header().Get("Location"))
	}
	if rec := send(t, e.h, req{method: "POST", path: "/api/auth/oidc/link", cookie: e.cookie}); rec.Code != 409 {
		t.Fatalf("link while allowed_subject is set: %d", rec.Code)
	}
}

func TestCallbackRateLimited(t *testing.T) {
	e := newSSOEnv(t, "")
	e.link(t, "alex-sub")
	for range 5 {
		authURL, flow := e.start(t)
		e.callback(t, e.idp.approve(t, authURL, "intruder"), flow, nil)
	}
	rec := send(t, e.h, req{method: "GET", path: "/api/auth/oidc/start"})
	if rec.Header().Get("Location") != "/login?sso_error=rate_limited" {
		t.Fatalf("after 5 refusals → %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if login := send(t, e.h, req{method: "POST", path: "/api/auth/login", body: `{"username":"salim","password":"correct horse battery"}`}); login.Code != 429 {
		t.Fatalf("password login shares the limit: %d", login.Code)
	}
}
