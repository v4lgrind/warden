package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"warden/internal/console"
	"warden/internal/servers"
)

const (
	consoleBacklog = 200
	maxCommandLen  = 256
	// closeUnauthenticated tells the client its session ended.
	closeUnauthenticated websocket.StatusCode = 4401
)

// pingEvery keeps idle sockets alive through proxies that drop silent
// connections (nginx closes them after 60 s by default). Each time, the
// session is checked too: a socket must not outlive it.
var pingEvery = 30 * time.Second

type consoleMsg struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Code string `json:"code,omitempty"`
}

// handleConsole upgrades to a WebSocket that streams the server output and
// runs the commands the client sends. websocket.Accept rejects cross-origin
// handshakes with 403.
func (d Deps) handleConsole(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := d.Servers.Get(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: d.allowedHosts(r)})
	if err != nil {
		return // Accept already answered (403 on a foreign Origin)
	}
	defer func() { _ = conn.CloseNow() }()

	// The request context ends when the handler returns; tie the session to the connection.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	send := func(m consoleMsg) error {
		b, _ := json.Marshal(m)
		return conn.Write(ctx, websocket.MessageText, b)
	}

	go func() {
		defer cancel()
		_ = console.Stream(ctx, d.Servers.Engine, servers.ContainerName(id), consoleBacklog,
			func(line string) error { return send(consoleMsg{Type: "line", Text: line}) })
	}()
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if d.sessionEnded(ctx, r) {
					_ = conn.Close(closeUnauthenticated, "session ended")
					cancel()
					return
				}
				if conn.Ping(ctx) != nil {
					cancel()
					return
				}
			}
		}
	}()

	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m consoleMsg
		if json.Unmarshal(b, &m) != nil || m.Type != "command" {
			continue
		}
		text := strings.TrimSpace(m.Text)
		if text == "" || utf8.RuneCountInString(text) > maxCommandLen {
			continue
		}
		// The handshake checked the session; check again so a logout or an
		// expired session also ends an already open console.
		if d.Auth == nil || d.Auth.Check(ctx, sessionToken(r)) != nil {
			_ = send(consoleMsg{Type: "error", Code: "unauthenticated"})
			_ = conn.Close(closeUnauthenticated, "session ended")
			return
		}
		out, err := d.Servers.Command(ctx, id, text)
		switch {
		case errors.Is(err, servers.ErrNotRunning):
			err = send(consoleMsg{Type: "error", Code: "server_not_running"})
		case err != nil:
			err = send(consoleMsg{Type: "error", Code: "command_failed"})
		default:
			err = send(consoleMsg{Type: "reply", Text: strings.TrimSpace(console.Clean(out))})
		}
		if err != nil {
			return
		}
	}
}
