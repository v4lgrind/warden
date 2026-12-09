package notify_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"warden/internal/config"
	"warden/internal/notify"
)

var at = time.Date(2026, 12, 7, 3, 12, 0, 0, time.UTC)

func crashEvent() notify.Event {
	return notify.Event{ID: 42, At: at, ServerID: "survie", ServerName: "Survie", Kind: "crash",
		Details: map[string]any{"cause": "oom", "attempt": float64(1), "maxAttempts": float64(3)}}
}

func TestCategoryOfTable(t *testing.T) {
	for _, c := range []struct {
		kind    string
		details map[string]any
		want    string
		ok      bool
	}{
		{"crash", nil, "crash", true},
		{"gave_up", nil, "gave_up", true},
		{"image_failed", nil, "image_failed", true},
		{"backup_failed", nil, "backup_failed", true},
		{"backup_done", nil, "backup_done", true},
		{"restore_failed", nil, "restore_failed", true},
		{"version_failed", nil, "version_failed", true},
		{"log_pattern", nil, "log_pattern", true},
		{"autostart", nil, "started", true},
		{"task_done", map[string]any{"action": "restart"}, "started", true},
		{"task_done", map[string]any{"action": "command"}, "", false},
		{"stopped_ingame", nil, "stopped", true},
		{"lag", nil, "lag", true},
		{"log_error", nil, "log_error", true},
		{"crash_report", nil, "log_error", true},
		{"task_failed", nil, "task_failed", true},
		{"restore_done", nil, "", false},
		{"version_changed", nil, "", false},
		{"notify_failed", nil, "", false},
		{"log_startup_error", nil, "", false},
	} {
		got, ok := notify.CategoryOf(c.kind, c.details)
		if got != c.want || ok != c.ok {
			t.Errorf("CategoryOf(%s, %v) = %q, %v", c.kind, c.details, got, ok)
		}
	}
}

func TestRenderCrashFR(t *testing.T) {
	m := notify.Render(crashEvent(), "fr", "https://mc.example.org/")
	if m.Title != "Survie a planté" || m.Severity != "critical" || m.Category != "crash" {
		t.Fatalf("message = %+v", m)
	}
	if !strings.Contains(m.Body, "manqué de mémoire") || !strings.Contains(m.Body, "1 sur 3") {
		t.Fatalf("body = %q", m.Body)
	}
	if m.URL != "https://mc.example.org/servers/survie" {
		t.Fatalf("url = %q", m.URL)
	}
}

func TestRenderCrashEN(t *testing.T) {
	m := notify.Render(crashEvent(), "en", "")
	if m.Title != "Survie crashed" || !strings.Contains(m.Body, "ran out of memory") || m.URL != "" {
		t.Fatalf("message = %+v", m)
	}
}

func TestRenderEveryCategory(t *testing.T) {
	for _, kind := range []string{"crash", "gave_up", "image_failed", "backup_failed", "backup_done", "restore_failed",
		"version_failed", "log_pattern", "autostart", "task_done", "stopped_ingame", "lag", "log_error", "crash_report", "task_failed"} {
		for _, lang := range []string{"fr", "en"} {
			m := notify.Render(notify.Event{Kind: kind, ServerID: "s", ServerName: "S", At: at,
				Details: map[string]any{"action": "restart"}}, lang, "")
			if m.Title == "" || strings.Contains(m.Title, "%!") || strings.Contains(m.Body, "%!") {
				t.Errorf("%s/%s: %+v", kind, lang, m)
			}
		}
	}
}

// capture is a test HTTP endpoint keeping the last request.
type capture struct {
	srv     *httptest.Server
	path    string
	headers http.Header
	body    []byte
	status  int
}

func newCapture(t *testing.T) *capture {
	c := &capture{status: 204}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path, c.headers = r.URL.Path, r.Header.Clone()
		c.body, _ = io.ReadAll(r.Body)
		w.WriteHeader(c.status)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *capture) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(c.body, &m); err != nil {
		t.Fatalf("%v: %s", err, c.body)
	}
	return m
}

func send(t *testing.T, d config.Destination, m notify.Message) error {
	t.Helper()
	return notify.Send(context.Background(), http.DefaultClient, d, m)
}

func TestDiscordPayload(t *testing.T) {
	c := newCapture(t)
	m := notify.Render(crashEvent(), "fr", "https://mc.example.org")
	if err := send(t, config.Destination{Type: "discord", URL: c.srv.URL + "/api/webhooks/1/abc"}, m); err != nil {
		t.Fatal(err)
	}
	got := c.json(t)
	embed := got["embeds"].([]any)[0].(map[string]any)
	if c.path != "/api/webhooks/1/abc" || embed["title"] != "Survie a planté" || embed["url"] != "https://mc.example.org/servers/survie" ||
		embed["timestamp"] != "2026-12-07T03:12:00Z" || embed["color"] == nil {
		t.Fatalf("payload = %s", c.body)
	}
}

func TestDiscordNeverMentions(t *testing.T) {
	c := newCapture(t)
	ev := notify.Event{Kind: "log_pattern", ServerID: "s", ServerName: "@everyone", At: at,
		Details: map[string]any{"name": "griefer", "line": "[Chat] <bob> @here @everyone <@123>"}}
	if err := send(t, config.Destination{Type: "discord", URL: c.srv.URL}, notify.Render(ev, "fr", "")); err != nil {
		t.Fatal(err)
	}
	am, ok := c.json(t)["allowed_mentions"].(map[string]any)
	if !ok || len(am["parse"].([]any)) != 0 {
		t.Fatalf("allowed_mentions = %v", c.json(t)["allowed_mentions"])
	}
}

// A player's chat line in an alert cannot become a clickable masked link.
func TestDiscordEscapesMarkdownFromTheGame(t *testing.T) {
	c := newCapture(t)
	ev := notify.Event{Kind: "log_pattern", ServerID: "s", ServerName: "Survie", At: at,
		Details: map[string]any{"name": "op", "line": "<bob> [free op](https://evil.example) **now**"}}
	if err := send(t, config.Destination{Type: "discord", URL: c.srv.URL}, notify.Render(ev, "fr", "")); err != nil {
		t.Fatal(err)
	}
	desc := c.json(t)["embeds"].([]any)[0].(map[string]any)["description"].(string)
	if strings.Contains(desc, "[free op](") || strings.Contains(desc, "**now**") ||
		!strings.Contains(desc, `\[free op\]\(https://evil.example\)`) {
		t.Fatalf("description = %q", desc)
	}
}

func TestNtfyPayload(t *testing.T) {
	c := newCapture(t)
	m := notify.Render(crashEvent(), "fr", "https://mc.example.org")
	if err := send(t, config.Destination{Type: "ntfy", URL: c.srv.URL, Topic: "warden", Token: "tk_1"}, m); err != nil {
		t.Fatal(err)
	}
	got := c.json(t)
	if got["topic"] != "warden" || got["title"] != "Survie a planté" || got["priority"] != 5.0 ||
		got["click"] != "https://mc.example.org/servers/survie" || c.headers.Get("Authorization") != "Bearer tk_1" {
		t.Fatalf("payload = %s, auth %q", c.body, c.headers.Get("Authorization"))
	}
}

func TestGotifyPayload(t *testing.T) {
	c := newCapture(t)
	m := notify.Render(crashEvent(), "fr", "https://mc.example.org")
	if err := send(t, config.Destination{Type: "gotify", URL: c.srv.URL + "/", Token: "AppTok"}, m); err != nil {
		t.Fatal(err)
	}
	got := c.json(t)
	click := got["extras"].(map[string]any)["client::notification"].(map[string]any)["click"].(map[string]any)
	if c.path != "/message" || c.headers.Get("X-Gotify-Key") != "AppTok" || got["priority"] != 8.0 || click["url"] != "https://mc.example.org/servers/survie" {
		t.Fatalf("path %s payload = %s", c.path, c.body)
	}
}

func TestWebhookSignature(t *testing.T) {
	c := newCapture(t)
	m := notify.Render(crashEvent(), "fr", "https://mc.example.org")
	if err := send(t, config.Destination{Type: "webhook", URL: c.srv.URL, Secret: "s3cret"}, m); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(c.body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); c.headers.Get("X-Warden-Signature") != want {
		t.Fatalf("signature %q, want %q", c.headers.Get("X-Warden-Signature"), want)
	}
	got := c.json(t)
	if got["version"] != 1.0 || got["event"] != "crash" || got["category"] != "crash" || got["serverId"] != "survie" ||
		got["serverName"] != "Survie" || got["severity"] != "critical" || got["at"] != "2026-12-07T03:12:00Z" ||
		got["details"].(map[string]any)["cause"] != "oom" || c.headers.Get("X-Warden-Event") != "crash" {
		t.Fatalf("payload = %s", c.body)
	}
	if err := send(t, config.Destination{Type: "webhook", URL: c.srv.URL}, m); err != nil {
		t.Fatal(err)
	}
	if c.headers.Get("X-Warden-Signature") != "" {
		t.Fatal("signed without a secret")
	}
}

func TestSendErrorReasons(t *testing.T) {
	m := notify.Render(crashEvent(), "fr", "")
	reason := func(err error) (*notify.SendError, string) {
		var se *notify.SendError
		if !errors.As(err, &se) {
			t.Fatalf("err = %v, want *SendError", err)
		}
		return se, err.Error()
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	url := closed.URL + "/api/webhooks/1/SECRET"
	closed.Close()
	se, text := reason(send(t, config.Destination{Type: "discord", URL: url}, m))
	if se.Reason != "refused" || strings.Contains(text, "SECRET") || strings.Contains(text, "127.0.0.1") {
		t.Fatalf("closed: %+v %q", se, text)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slow.Close()
	quick := &http.Client{Timeout: 50 * time.Millisecond}
	err := notify.Send(context.Background(), quick, config.Destination{Type: "discord", URL: slow.URL + "/SECRET"}, m)
	if se, text := reason(err); se.Reason != "timeout" || strings.Contains(text, "SECRET") {
		t.Fatalf("slow: %+v %q", se, text)
	}

	c := newCapture(t)
	c.status = 500
	if se, _ := reason(send(t, config.Destination{Type: "discord", URL: c.srv.URL}, m)); se.Reason != "http" || se.Status != 500 {
		t.Fatalf("500: %+v", se)
	}

	if se, text := reason(send(t, config.Destination{Type: "discord", URL: "http://warden-no-such-host.invalid/SECRET"}, m)); se.Reason != "dns" || strings.Contains(text, "SECRET") {
		t.Fatalf("dns: %+v %q", se, text)
	}
}

func TestRetryAfterRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	err := send(t, config.Destination{Type: "discord", URL: srv.URL}, notify.Render(crashEvent(), "fr", ""))
	var se *notify.SendError
	if !errors.As(err, &se) || se.Status != 429 || se.RetryAfter != 7*time.Second {
		t.Fatalf("err = %#v", err)
	}
}
