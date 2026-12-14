package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/api"
	"warden/internal/config"
	"warden/internal/notify"
)

const settingsYAML = `# my warden
server:
  public_url: https://warden.example.org # behind Caddy
oidc:
  enabled: true
  issuer: https://id.example.org
  client_id: warden
  client_secret: oidc-s3cret
notifications:
  language: fr
  destinations:
    - id: amis
      name: Discord des amis
      type: discord
      url: https://discord.com/api/webhooks/1/discord-s3cret
    - id: tel
      name: Téléphone
      type: ntfy
      url: https://ntfy.sh
      topic: warden
      token: ntfy-s3cret
    - id: hook
      name: Domotique
      type: webhook
      url: https://home.example.org/hook
      secret: hook-s3cret
`

var secretValues = []string{"oidc-s3cret", "discord-s3cret", "ntfy-s3cret", "hook-s3cret"}

type fakeNotifier struct{ got []config.Destination }

func (f *fakeNotifier) Test(_ context.Context, d config.Destination) error {
	f.got = append(f.got, d)
	if d.Type == "ntfy" {
		return &notify.SendError{Reason: "http", Status: 401}
	}
	return nil
}

type settingsEnv struct {
	h      http.Handler
	d      api.Deps
	path   string
	cookie *http.Cookie
	notif  *fakeNotifier
}

func newSettingsEnv(t *testing.T, environ ...string) *settingsEnv {
	t.Helper()
	d, _ := authDeps(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "warden.yaml")
	if err := os.WriteFile(path, []byte(settingsYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(dir, environ)
	if err != nil {
		t.Fatal(err)
	}
	d.Settings = config.NewLive(loaded, environ)
	n := &fakeNotifier{}
	d.Notifier = n
	h := api.NewRouter(d)
	return &settingsEnv{h: h, d: d, path: path, cookie: setupAdmin(t, h), notif: n}
}

func (e *settingsEnv) get(t *testing.T) (string, map[string]any) {
	t.Helper()
	rec := send(t, e.h, req{method: "GET", path: "/api/settings", cookie: e.cookie})
	if rec.Code != 200 {
		t.Fatalf("GET %d %s", rec.Code, body(rec))
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return body(rec), out
}

func (e *settingsEnv) patch(t *testing.T, b string) (int, string) {
	t.Helper()
	rec := send(t, e.h, req{method: "PATCH", path: "/api/settings", body: b, cookie: e.cookie})
	return rec.Code, body(rec)
}

func TestSettingsNeverReturnSecrets(t *testing.T) {
	e := newSettingsEnv(t)
	raw, out := e.get(t)
	for _, s := range secretValues {
		if strings.Contains(raw, s) {
			t.Fatalf("secret %q in GET /api/settings: %s", s, raw)
		}
	}
	secrets := out["secrets"].(map[string]any)
	for _, k := range []string{"oidc.client_secret", "notifications.destinations.amis.url", "notifications.destinations.tel.token", "notifications.destinations.hook.secret"} {
		if secrets[k] != true {
			t.Errorf("secrets[%s] = %v", k, secrets[k])
		}
	}
	values := out["values"].(map[string]any)
	if values["server.public_url"] != "https://warden.example.org" || values["oidc.display_name"] != "Pocket ID" {
		t.Fatalf("values = %v", values)
	}
	dests := values["notifications.destinations"].([]any)
	if len(dests) != 3 || dests[1].(map[string]any)["url"] != "https://ntfy.sh" {
		t.Fatalf("destinations = %v", dests)
	}
	o := out["oidc"].(map[string]any)
	if o["redirectUrl"] != "https://warden.example.org/api/auth/oidc/callback" || o["linked"] != nil || o["subjectFromFile"] != false {
		t.Fatalf("oidc = %v", o)
	}
	// A save that sets new secrets does not write them to the audit either.
	code, b := e.patch(t, `{"oidc.client_secret":"new-oidc-s3cret","oidc.issuer":"https://id2.example.org"}`)
	if code != 200 || strings.Contains(b, "new-oidc-s3cret") {
		t.Fatalf("PATCH %d %s", code, b)
	}
	var audit string
	_ = e.d.Audit.DB.QueryRow(`SELECT COALESCE(details, '') FROM audit_events WHERE action = 'settings.update'`).Scan(&audit)
	if !strings.Contains(audit, "oidc.client_secret") || strings.Contains(audit, "new-oidc-s3cret") || strings.Contains(audit, "id2.example.org") {
		t.Fatalf("audit = %s", audit)
	}
}

func TestPatchSettingsKeepsSecretWhenEmpty(t *testing.T) {
	e := newSettingsEnv(t)
	_, out := e.get(t)
	dests := out["values"].(map[string]any)["notifications.destinations"].([]any)
	dests[0].(map[string]any)["name"] = "Les amis"
	dests = append(dests, map[string]any{"name": "Les Amis !", "type": "gotify", "url": "https://gotify.example.org", "token": "gotify-s3cret"})
	b, _ := json.Marshal(map[string]any{"notifications.destinations": dests, "oidc.client_secret": ""})
	if code, body := e.patch(t, string(b)); code != 200 {
		t.Fatalf("PATCH %d %s", code, body)
	}
	cfg := e.d.Settings.Get()
	if cfg.OIDC.ClientSecret != "oidc-s3cret" {
		t.Fatalf("client secret = %q", cfg.OIDC.ClientSecret)
	}
	got := cfg.Notifications.Destinations
	if len(got) != 4 || got[0].Name != "Les amis" || got[0].URL != "https://discord.com/api/webhooks/1/discord-s3cret" ||
		got[1].Token != "ntfy-s3cret" || got[2].Secret != "hook-s3cret" {
		t.Fatalf("destinations = %+v", got)
	}
	if got[3].ID != "les-amis" || got[3].Token != "gotify-s3cret" {
		t.Fatalf("new destination = %+v", got[3])
	}
	// null clears a secret.
	if code, body := e.patch(t, `{"oidc.client_secret":null}`); code != 200 {
		t.Fatalf("PATCH null %d %s", code, body)
	}
	if e.d.Settings.Get().OIDC.ClientSecret != "" {
		t.Fatal("secret not cleared")
	}
}

func TestPatchLockedSettingRefused(t *testing.T) {
	e := newSettingsEnv(t, "WARDEN_PORTS_MIN=25570")
	_, out := e.get(t)
	if out["locked"].(map[string]any)["ports.min"] != "WARDEN_PORTS_MIN" {
		t.Fatalf("locked = %v", out["locked"])
	}
	code, b := e.patch(t, `{"ports.min":25000}`)
	if code != 422 || !strings.Contains(b, `"code":"locked"`) || !strings.Contains(b, `"field":"ports.min"`) {
		t.Fatalf("PATCH locked %d %s", code, b)
	}
	if code, b := e.patch(t, `{"ports.max":1}`); code != 422 || !strings.Contains(b, `"field":"ports`) {
		t.Fatalf("PATCH invalid %d %s", code, b)
	}
	if code, b := e.patch(t, `{"data.uid":0}`); code != 422 || !strings.Contains(b, "unknown_setting") {
		t.Fatalf("PATCH unknown key %d %s", code, b)
	}
}

func TestPatchSettingsWritesYAML(t *testing.T) {
	e := newSettingsEnv(t)
	if code, b := e.patch(t, `{"journal.retention_days":12,"oidc.display_name":"Mon SSO"}`); code != 200 {
		t.Fatalf("PATCH %d %s", code, b)
	}
	raw, _ := os.ReadFile(e.path)
	s := string(raw)
	if !strings.Contains(s, "# my warden") || !strings.Contains(s, "# behind Caddy") || !strings.Contains(s, "retention_days: 12") || !strings.Contains(s, "display_name: Mon SSO") {
		t.Fatalf("warden.yaml:\n%s", s)
	}
}

func TestNotificationTestUsesStoredSecret(t *testing.T) {
	e := newSettingsEnv(t)
	rec := send(t, e.h, req{method: "POST", path: "/api/settings/notifications/test", cookie: e.cookie,
		body: `{"destination":{"id":"amis","name":"Discord des amis","type":"discord","url":""}}`})
	if rec.Code != 200 || body(rec) != `{"ok":true}` {
		t.Fatalf("test %d %s", rec.Code, body(rec))
	}
	if len(e.notif.got) != 1 || e.notif.got[0].URL != "https://discord.com/api/webhooks/1/discord-s3cret" {
		t.Fatalf("sent to %+v", e.notif.got)
	}
	rec = send(t, e.h, req{method: "POST", path: "/api/settings/notifications/test", cookie: e.cookie,
		body: `{"destination":{"id":"tel","name":"Téléphone","type":"ntfy","url":"https://ntfy.sh","topic":"warden","token":""}}`})
	if body(rec) != `{"ok":false,"reason":"http","status":401}` || e.notif.got[1].Token != "ntfy-s3cret" {
		t.Fatalf("failed test → %s, sent %+v", body(rec), e.notif.got[1])
	}
}

func TestSettingsShowsConfigError(t *testing.T) {
	e := newSettingsEnv(t)
	go e.d.Settings.Watch(t.Context(), nil)
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(e.path, []byte(settingsYAML+"ports:\n  min: 30000\n  max: 26000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, out := e.get(t)
		if ce, ok := out["configError"].(map[string]any); ok {
			if ce["code"] != "ports.range_invalid" || ce["line"].(float64) == 0 {
				t.Fatalf("configError = %v", ce)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no configError")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// The legacy webhook forced by WARDEN_DISCORD_WEBHOOK_URL cannot be cleared:
// saving the destination list must not try to.
func TestPatchDestinationsWithEnvLockedLegacyWebhook(t *testing.T) {
	e := newSettingsEnv(t, "WARDEN_DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/1/env-token")
	code, b := e.patch(t, `{"notifications.destinations":[{"name":"Téléphone","type":"ntfy","url":"https://ntfy.sh","topic":"warden","token":"","events":["crash"]}]}`)
	if code != 200 {
		t.Fatalf("PATCH %d %s", code, b)
	}
	if strings.Contains(b, "env-token") || !strings.Contains(b, `"name":"Téléphone"`) || !strings.Contains(b, `"id":"discord"`) {
		t.Fatalf("GET after PATCH: %s", b)
	}
}

// fakeCurseForge accepts only goodKey on /v1/games/432.
func fakeCurseForge(t *testing.T, goodKey string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != goodKey {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"id":432}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCFKeyIsSecretSetting(t *testing.T) {
	e := newSettingsEnv(t)
	code, b := e.patch(t, `{"curseforge.api_key":"$2a$10$cfSECRET"}`)
	if code != 200 || strings.Contains(b, "cfSECRET") {
		t.Fatalf("PATCH %d %s", code, b)
	}
	raw, out := e.get(t)
	if strings.Contains(raw, "cfSECRET") || out["secrets"].(map[string]any)["curseforge.api_key"] != true {
		t.Fatalf("GET %s", raw)
	}
	if e.d.Settings.Get().CurseForge.APIKey != "$2a$10$cfSECRET" {
		t.Fatal("key not saved")
	}
	if code, _ := e.patch(t, `{"curseforge.api_key":""}`); code != 200 || e.d.Settings.Get().CurseForge.APIKey == "" {
		t.Fatal(`"" must keep the key`)
	}
	if code, _ := e.patch(t, `{"curseforge.api_key":null}`); code != 200 || e.d.Settings.Get().CurseForge.APIKey != "" {
		t.Fatal("null must clear the key")
	}
	var audit string
	_ = e.d.Audit.DB.QueryRow(`SELECT GROUP_CONCAT(COALESCE(details, '')) FROM audit_events`).Scan(&audit)
	if strings.Contains(audit, "cfSECRET") || !strings.Contains(audit, "curseforge.api_key") {
		t.Fatalf("audit = %s", audit)
	}
}

func TestCFKeyTestEndpoint(t *testing.T) {
	e := newSettingsEnv(t)
	srv := fakeCurseForge(t, "$2a$10$good")
	e.d.CurseForgeURL = srv.URL
	h := api.NewRouter(e.d)
	status := func(in string) string {
		t.Helper()
		rec := send(t, h, req{method: "POST", path: "/api/settings/curseforge/test", body: in, cookie: e.cookie})
		var out struct{ Status string }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != 200 || strings.Contains(body(rec), "good") {
			t.Fatalf("%d %s", rec.Code, body(rec))
		}
		return out.Status
	}
	if s := status(`{}`); s != "missing" {
		t.Fatalf("no key: %s", s)
	}
	if s := status(`{"key":"$2a$10$bad"}`); s != "refused" {
		t.Fatalf("bad key: %s", s)
	}
	if s := status(`{"key":"$2a$10$good"}`); s != "ok" {
		t.Fatalf("good key: %s", s)
	}
	if e.d.Settings.Get().CurseForge.APIKey != "" {
		t.Fatal("testing a key must not save it")
	}
	if code, _ := e.patch(t, `{"curseforge.api_key":"$2a$10$good"}`); code != 200 {
		t.Fatal("save")
	}
	if s := status(`{}`); s != "ok" {
		t.Fatalf("stored key: %s", s)
	}
	e.d.CurseForgeURL = "http://127.0.0.1:1"
	h = api.NewRouter(e.d)
	if s := status(`{}`); s != "unreachable" {
		t.Fatalf("unreachable: %s", s)
	}
}
