package api_test

import (
	"strings"
	"sync"
	"testing"
)

// onlinePlayersEnv runs a healthy server where Steve and Alex are connected;
// it records every game command.
func onlinePlayersEnv(t *testing.T, reply func(cmd string) string) (*serversEnv, func() []string) {
	t.Helper()
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	var mu sync.Mutex
	var cmds []string
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		c := cmd[len(cmd)-1]
		mu.Lock()
		cmds = append(cmds, c)
		mu.Unlock()
		if c == "list" {
			return "There are 2 of a max of 20 players online: Steve, Alex", nil
		}
		if reply != nil {
			return reply(c), nil
		}
		return "", nil
	}
	return e, func() []string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for _, c := range cmds {
			if c != "list" && !strings.HasPrefix(c, "data get") {
				out = append(out, c)
			}
		}
		cmds = nil
		return out
	}
}

func TestPlayerActionRoutes(t *testing.T) {
	e, sent := onlinePlayersEnv(t, nil)
	for _, c := range []struct{ path, body, want string }{
		{"/api/servers/survie/players/Steve/message", `{"text":"coucou"}`, "tell Steve coucou"},
		{"/api/servers/survie/players/Steve/gamemode", `{"mode":"spectator"}`, "gamemode spectator Steve"},
		{"/api/servers/survie/players/Steve/teleport", `{"target":"Alex"}`, "tp Steve Alex"},
		{"/api/servers/survie/players/Alex/kick", `{"text":"triche"}`, "kick Alex triche"},
		{"/api/servers/survie/players/Alex/ban", `{"text":"triche"}`, "ban Alex triche"},
		{"/api/servers/survie/players/Alex/op", `{}`, "op Alex"},
		{"/api/servers/survie/players/Alex/deop", `{}`, "deop Alex"},
		{"/api/servers/survie/players/Alex/whitelist", `{}`, "whitelist add Alex"},
	} {
		sent()
		if code, obj, _ := e.do(t, "POST", c.path, c.body); code != 204 {
			t.Fatalf("%s: %d %v", c.path, code, obj)
		}
		if got := sent(); len(got) != 1 || got[0] != c.want {
			t.Fatalf("%s sent %q, want %q", c.path, got, c.want)
		}
	}
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/players/Alex/explode", `{}`); code != 422 || obj["error"].(map[string]any)["code"] != "action_invalid" {
		t.Fatalf("unknown action: %d %v", code, obj)
	}
}

func TestOnlinePlayersRoute(t *testing.T) {
	e, _ := onlinePlayersEnv(t, func(c string) string {
		if c == "data get entity Steve Health" {
			return "Steve has the following entity data: 20.0f"
		}
		return "No entity was found"
	})
	code, _, arr := e.do(t, "GET", "/api/servers/survie/players/online", "")
	if code != 200 || len(arr) != 2 {
		t.Fatalf("%d %v", code, arr)
	}
	steve := arr[0].(map[string]any)
	if steve["name"] != "Steve" || steve["health"] != 20.0 || steve["gameMode"] != nil {
		t.Fatalf("steve = %v", steve)
	}
}

func TestPrivateMessageNotInAudit(t *testing.T) {
	e, _ := onlinePlayersEnv(t, nil)
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/players/Steve/message", `{"text":"mot de passe secret"}`); code != 204 {
		t.Fatalf("message %d", code)
	}
	var n int
	if err := e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE details LIKE '%secret%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("private message text written to the audit")
	}
	var details string
	if err := e.svc.DB.QueryRow(`SELECT details FROM audit_events WHERE action = 'server.player_action'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, `"action":"message"`) || !strings.Contains(details, `"player":"Steve"`) {
		t.Fatalf("audit details = %s", details)
	}
}

func TestPlayerActionOfflineServer(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	if err := e.svc.Stop(t.Context(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	for _, p := range []string{"/api/servers/survie/players/online"} {
		if code, obj, _ := e.do(t, "GET", p, ""); code != 409 || obj["error"].(map[string]any)["code"] != "server_not_running" {
			t.Fatalf("%s: %d %v", p, code, obj)
		}
	}
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/players/Steve/kick", `{}`); code != 409 || obj["error"].(map[string]any)["code"] != "server_not_running" {
		t.Fatalf("kick: %d %v", code, obj)
	}
}

func TestBanFromOnlineNeedsConnectedPlayer(t *testing.T) {
	e, sent := onlinePlayersEnv(t, nil)
	sent()
	code, obj, _ := e.do(t, "POST", "/api/servers/survie/players/Notch/ban", `{}`)
	if code != 422 || obj["error"].(map[string]any)["code"] != "player_offline" {
		t.Fatalf("%d %v", code, obj)
	}
	if got := sent(); len(got) != 0 {
		t.Fatalf("sent %q for an offline player", got)
	}
	code, obj, _ = e.do(t, "POST", "/api/servers/survie/players/Alex/ban", `{"text":"a\u0007b"}`)
	if code != 422 || obj["error"].(map[string]any)["code"] != "text_invalid" {
		t.Fatalf("control char in ban reason: %d %v", code, obj)
	}
}

func TestPlayerLeftBetweenReads(t *testing.T) {
	e, _ := onlinePlayersEnv(t, func(c string) string {
		if strings.HasPrefix(c, "gamemode") {
			return "No player was found"
		}
		return ""
	})
	code, obj, _ := e.do(t, "POST", "/api/servers/survie/players/Steve/gamemode", `{"mode":"creative"}`)
	if code != 422 || obj["error"].(map[string]any)["code"] != "player_offline" {
		t.Fatalf("%d %v", code, obj)
	}
	var n int
	if err := e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'server.player_action'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed action written to the audit")
	}
}
