package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"warden/internal/config"
)

// SendError says why a destination did not take a message, without its URL
// (a Discord webhook URL is a secret).
type SendError struct {
	Reason     string // timeout | dns | refused | tls | network | http
	Status     int    // for "http"
	RetryAfter time.Duration
}

func (e *SendError) Error() string {
	if e.Reason == "http" {
		return fmt.Sprintf("notify: http %d", e.Status)
	}
	return "notify: " + e.Reason
}

// Permanent reports whether trying again cannot help (a client error other
// than a timeout or a rate limit: deleted webhook, bad token).
func (e *SendError) Permanent() bool {
	return e.Reason == "http" && e.Status >= 400 && e.Status < 500 && e.Status != 408 && e.Status != 429
}

// Sign returns the X-Warden-Signature value of a webhook body.
func Sign(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

var colors = map[string]int{"critical": 0xb23a2e, "warning": 0x946012, "info": 0x276b43}

// markdownChars are what Discord reads as formatting or a masked link.
var markdownChars = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `~`, `\~`, "`", "\\`",
	`|`, `\|`, `[`, `\[`, `]`, `\]`, `(`, `\(`, `)`, `\)`, `>`, `\>`, `#`, `\#`)

// escapeMarkdown keeps text from the game (chat, log lines) literal in Discord.
func escapeMarkdown(s string) string { return markdownChars.Replace(s) }

// Send delivers m to d.
func Send(ctx context.Context, c *http.Client, d config.Destination, m Message) error {
	url := d.URL
	headers := map[string]string{"Content-Type": "application/json"}
	var payload any
	switch d.Type {
	case "discord":
		embed := map[string]any{"title": m.Title, "description": escapeMarkdown(m.Body), "color": colors[m.Severity],
			"timestamp": m.Event.At.UTC().Format(time.RFC3339)}
		if m.URL != "" {
			embed["url"] = m.URL
		}
		payload = map[string]any{"embeds": []any{embed}, "allowed_mentions": map[string]any{"parse": []string{}}}
	case "ntfy":
		p := map[string]any{"topic": d.Topic, "title": m.Title, "message": m.Body,
			"priority": map[string]int{"critical": 5, "warning": 4}[m.Severity], "tags": []string{"warden", m.Category}}
		if p["priority"] == 0 {
			p["priority"] = 3
		}
		if m.URL != "" {
			p["click"] = m.URL
		}
		payload = p
		if d.Token != "" {
			headers["Authorization"] = "Bearer " + d.Token
		}
	case "gotify":
		url = strings.TrimRight(d.URL, "/") + "/message"
		p := map[string]any{"title": m.Title, "message": m.Body, "priority": map[string]int{"critical": 8, "warning": 5, "info": 2}[m.Severity]}
		if m.URL != "" {
			p["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]any{"url": m.URL}}}
		}
		payload = p
		headers["X-Gotify-Key"] = d.Token
	case "webhook":
		details := m.Event.Details
		if details == nil {
			details = map[string]any{}
		}
		payload = map[string]any{"version": 1, "event": m.Event.Kind, "category": m.Category, "serverId": m.Event.ServerID,
			"serverName": m.Event.ServerName, "title": m.Title, "message": m.Body, "severity": m.Severity,
			"at": m.Event.At.UTC().Format(time.RFC3339), "url": m.URL, "details": details}
		headers["X-Warden-Event"] = m.Event.Kind
	default:
		return &SendError{Reason: "network"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if d.Type == "webhook" && d.Secret != "" {
		headers["X-Warden-Signature"] = Sign([]byte(d.Secret), body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return &SendError{Reason: "network"}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", "warden")
	res, err := c.Do(req)
	if err != nil {
		return &SendError{Reason: reasonOf(err)}
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	se := &SendError{Reason: "http", Status: res.StatusCode}
	if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
		se.RetryAfter = time.Duration(s) * time.Second
	}
	return se
}

// reasonOf reduces a transport error to its cause: the Go error text names
// the URL, which must not be stored.
func reasonOf(err error) string {
	var dnsErr *net.DNSError
	var netErr net.Error
	var certErr *tls.CertificateVerificationError
	switch {
	case errors.As(err, &dnsErr):
		return "dns"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.As(err, &certErr), strings.Contains(err.Error(), "tls:"), strings.Contains(err.Error(), "x509:"):
		return "tls"
	}
	return "network"
}
