//go:build integration

package auth_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"warden/internal/pocketidtest"
)

// TestPocketIDDiscoveryAndLogin checks the facts the SSO is built on, with a
// minimal OIDC client: discovery, a code for a user, an id_token with sub.
func TestPocketIDDiscoveryAndLogin(t *testing.T) {
	callback := "http://localhost:18080/api/auth/oidc/callback"
	pid := pocketidtest.Start(t, callback)

	resp, err := http.Get(pid.Issuer + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	var disco struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&disco)
	_ = resp.Body.Close()
	if disco.Issuer != pid.Issuer || !strings.HasSuffix(disco.AuthorizationEndpoint, "/authorize") || len(disco.CodeChallengeMethods) == 0 {
		t.Fatalf("discovery = %+v", disco)
	}

	alex := pid.NewUser(t, "alex")
	q := url.Values{"client_id": {pid.ClientID}, "response_type": {"code"}, "redirect_uri": {callback},
		"scope": {"openid profile email"}, "state": {"state-12345678"}, "nonce": {"nonce-12345678"}}
	back := pid.Authorize(t, alex, disco.AuthorizationEndpoint+"?"+q.Encode())
	code := back.Query().Get("code")
	if code == "" || back.Query().Get("state") != "state-12345678" || back.Query().Get("iss") != pid.Issuer {
		t.Fatalf("callback = %s", back.Redacted())
	}

	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback}}
	req, _ := http.NewRequest("POST", disco.TokenEndpoint, strings.NewReader(form.Encode()))
	req.SetBasicAuth(pid.ClientID, pid.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	_ = json.Unmarshal(raw, &tok)
	parts := strings.Split(tok.IDToken, ".")
	if len(parts) != 3 {
		// Seen once in CI (401), never locally: say why next time.
		t.Fatalf("token status %d, no id_token: %s\npocket-id logs:\n%s", resp.StatusCode, raw, pid.Logs())
	}
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(payload, &claims)
	if claims["sub"] != alex.ID || claims["nonce"] != "nonce-12345678" || claims["iss"] != pid.Issuer || claims["preferred_username"] != "alex" {
		t.Fatalf("claims = %v", claims)
	}
}
