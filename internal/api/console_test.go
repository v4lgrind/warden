package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type wsMsg struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Code string `json:"code,omitempty"`
}

func dialConsole(t *testing.T, e *serversEnv, id string, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)
	if headers == nil {
		headers = http.Header{}
	}
	if e.cookie != nil && headers.Get("Cookie") == "" {
		headers.Set("Cookie", e.cookie.Name+"="+e.cookie.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/servers/"+id+"/console",
		&websocket.DialOptions{HTTPHeader: headers})
}

func read(t *testing.T, c *websocket.Conn) wsMsg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m wsMsg
	_ = json.Unmarshal(b, &m)
	return m
}

func onlineServer(t *testing.T) *serversEnv {
	t.Helper()
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	return e
}

func TestConsoleSendsBacklogThenFollows(t *testing.T) {
	e := onlineServer(t)
	for _, l := range []string{"a", "b", "c"} {
		e.eng.Emit("warden-survie", l)
	}
	c, _, err := dialConsole(t, e, "survie", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	for _, want := range []string{"a", "b", "c"} {
		if m := read(t, c); m.Type != "line" || m.Text != want {
			t.Fatalf("got %+v, want line %q", m, want)
		}
	}
	e.eng.Emit("warden-survie", "d")
	if m := read(t, c); m.Text != "d" {
		t.Fatalf("got %+v", m)
	}
}

func TestConsoleCommandReply(t *testing.T) {
	e := onlineServer(t)
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		return "There are 0 of a max of 20 players online: \n", nil
	}
	c, _, err := dialConsole(t, e, "survie", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"command","text":"list"}`))
	m := read(t, c)
	if m.Type != "reply" || m.Text != "There are 0 of a max of 20 players online:" {
		t.Fatalf("got %+v", m)
	}
}

func TestConsoleCommandWhenStopped(t *testing.T) {
	e := onlineServer(t)
	e.eng.Exit("warden-survie", 0)
	c, _, err := dialConsole(t, e, "survie", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"command","text":"list"}`))
	if m := read(t, c); m.Type != "error" || m.Code != "server_not_running" {
		t.Fatalf("got %+v", m)
	}
}

func TestConsoleRejectsForeignOrigin(t *testing.T) {
	e := onlineServer(t)
	_, resp, err := dialConsole(t, e, "survie", http.Header{"Origin": {"https://evil.example"}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("err=%v resp=%v", err, resp)
	}
}

func TestConsoleRequiresSession(t *testing.T) {
	e := onlineServer(t)
	e.cookie = nil
	_, resp, err := dialConsole(t, e, "survie", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("err=%v resp=%v", err, resp)
	}
}

func TestConsoleUnknownServer(t *testing.T) {
	e := onlineServer(t)
	_, resp, err := dialConsole(t, e, "nope", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("err=%v resp=%v", err, resp)
	}
}

func TestConsoleClosesAfterLogout(t *testing.T) {
	e := onlineServer(t)
	c, _, err := dialConsole(t, e, "survie", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	if rec := send(t, e.h, req{method: "POST", path: "/api/auth/logout", cookie: e.cookie}); rec.Code != 204 {
		t.Fatalf("logout %d", rec.Code)
	}
	_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"command","text":"list"}`))
	if m := read(t, c); m.Type != "error" || m.Code != "unauthenticated" {
		t.Fatalf("got %+v", m)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != 4401 {
		t.Fatalf("socket not closed with 4401: %v", err)
	}
}
