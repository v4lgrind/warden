package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/coder/websocket"

	"warden/internal/console"
	"warden/internal/servers"
)

const (
	consoleBacklog = 200
	maxCommandLen  = 256
)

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
