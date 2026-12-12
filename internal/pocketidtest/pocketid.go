//go:build integration

// Package pocketidtest runs Pocket ID in Docker for SSO tests and signs a
// user in without a browser or a passkey (facts: internal/auth/testdata/POCKETID.md).
package pocketidtest

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Image is the Pocket ID image the tests run.
const Image = "ghcr.io/pocket-id/pocket-id:v2.19.3"

// Server is a running Pocket ID with one OIDC client.
type Server struct {
	Issuer   string
	ClientID string
	Secret   string
	apiKey   string
	name     string
}

// Logs returns the container's logs, to explain a failure.
func (s *Server) Logs() string {
	out, _ := exec.Command("docker", "logs", "--tail", "40", s.name).CombinedOutput()
	return string(out)
}

// User is a Pocket ID account.
type User struct {
	ID       string // the id_token's sub
	Username string
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// Start runs Pocket ID until the test ends, with a client accepting callbacks.
func Start(t *testing.T, callbackURLs ...string) *Server {
	t.Helper()
	port := freePort(t)
	name := "warden-test-pocketid-" + random(4)
	s := &Server{Issuer: fmt.Sprintf("http://localhost:%d", port), apiKey: random(16), name: name}
	out, err := exec.Command("docker", "run", "-d", "--name", name,
		"-p", fmt.Sprintf("127.0.0.1:%d:1411", port),
		"-e", "APP_URL="+s.Issuer, "-e", "ENCRYPTION_KEY="+random(16), "-e", "STATIC_API_KEY="+s.apiKey,
		"-e", "ANALYTICS_DISABLED=true", "-e", "VERSION_CHECK_DISABLED=true",
		"--label", "warden.test=true", Image).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run pocket-id: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := http.Get(s.Issuer + "/.well-known/openid-configuration")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("pocket-id did not start: %v\n%s", err, logs)
		}
		time.Sleep(300 * time.Millisecond)
	}
	var client struct {
		ID            string `json:"id"`
		CreatedSecret struct {
			Secret string `json:"secret"`
		} `json:"createdSecret"`
	}
	s.api(t, "POST", "/api/oidc/clients", map[string]any{"name": "Warden", "callbackURLs": callbackURLs, "isPublic": false}, &client)
	s.ClientID, s.Secret = client.ID, client.CreatedSecret.Secret
	// Right after start, Pocket ID can read its settings before they are loaded
	// and create the client without its automatic secret: add one explicitly.
	if s.Secret == "" {
		var created struct {
			Secret string `json:"secret"`
		}
		s.api(t, "POST", "/api/oidc/clients/"+s.ClientID+"/secrets", map[string]any{}, &created)
		if created.Secret == "" {
			t.Fatalf("pocket-id gave client %s no secret", s.ClientID)
		}
		s.Secret = created.Secret
	}
	return s
}

// api calls the admin API with the static API key.
func (s *Server) api(t *testing.T, method, path string, body, out any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, s.Issuer+path, bytes.NewReader(b))
	req.Header.Set("X-API-KEY", s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// NewUser creates an account.
func (s *Server) NewUser(t *testing.T, username string) User {
	t.Helper()
	var u struct {
		ID string `json:"id"`
	}
	s.api(t, "POST", "/api/users", map[string]any{"username": username, "email": username + "@example.org",
		"firstName": strings.ToUpper(username[:1]) + username[1:], "lastName": "Test"}, &u)
	return User{ID: u.ID, Username: username}
}

// session signs u in with a one-time access token and returns its cookie.
// The cookie is Secure: it is sent by hand, Go's jar keeps it for https.
func (s *Server) session(t *testing.T, u User) string {
	t.Helper()
	var tok struct {
		Token string `json:"token"`
	}
	s.api(t, "POST", "/api/users/"+u.ID+"/one-time-access-token", map[string]any{}, &tok)
	resp, err := http.Post(s.Issuer+"/api/one-time-access-token/"+tok.Token, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "access_token" {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("no session cookie (status %d)", resp.StatusCode)
	return ""
}

// Authorize opens authURL (Pocket ID's /authorize with Warden's query) as u,
// gives consent if asked, and returns the callback URL Pocket ID redirects to.
func (s *Server) Authorize(t *testing.T, u User, authURL string) *url.URL {
	t.Helper()
	cookie := s.session(t, u)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(raw string) *url.URL {
		t.Helper()
		req, _ := http.NewRequest("GET", raw, nil)
		req.Header.Set("Cookie", cookie)
		resp, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		loc, err := resp.Location()
		if err != nil {
			t.Fatalf("GET %s: status %d, no redirect", raw, resp.StatusCode)
		}
		return loc
	}
	loc := get(authURL)
	for range 5 {
		id := loc.Query().Get("interaction")
		if id == "" {
			return loc // the callback, with code or error
		}
		req, _ := http.NewRequest("POST", s.Issuer+"/api/oidc/interactions/"+id+"/complete", strings.NewReader(`{"step":"consent"}`))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var next struct {
			RedirectURL string `json:"redirectUrl"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&next)
		_ = resp.Body.Close()
		if next.RedirectURL == "" {
			t.Fatalf("interaction %s: status %d", id, resp.StatusCode)
		}
		loc = get(s.Issuer + next.RedirectURL)
	}
	t.Fatal("too many interaction steps")
	return nil
}
