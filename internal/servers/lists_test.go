package servers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"warden/internal/mojang"
	"warden/internal/servers"
)

func (e *env) withMojang(t *testing.T, up bool) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !up:
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.EqualFold(r.URL.Path, "/users/profiles/minecraft/notch"):
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	e.svc.Mojang = &mojang.Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

func (e *env) listFile(t *testing.T, name string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dataDir, "servers", "survie", "data", name))
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, b)
	}
	return out
}

// stoppedServer: list edits go to the JSON files only while the container is down.
func stoppedServer(t *testing.T) *env {
	t.Helper()
	e := createdServer(t)
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateStopped {
		t.Fatalf("state = %s", v.State)
	}
	return e
}

func TestListEditWhileStartingIsBusy(t *testing.T) {
	e := createdServer(t) // running, health "starting": the game may already have read its lists
	e.withMojang(t, true)
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", ""); !errors.Is(err, servers.ErrBusy) {
		t.Fatalf("add while starting: %v", err)
	}
	if err := e.svc.RemoveFromList(ctx(), "survie", servers.Whitelist, "Notch"); !errors.Is(err, servers.ErrBusy) {
		t.Fatalf("remove while starting: %v", err)
	}
}

func TestListFileSymlinkRefused(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, true)
	outside := filepath.Join(e.dataDir, "warden.yaml")
	_ = os.WriteFile(outside, []byte("secret: keep\n"), 0o600)
	_ = os.MkdirAll(e.data(""), 0o755)
	if err := os.Symlink(outside, e.data("whitelist.json")); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", ""); err == nil {
		t.Fatal("list written through a symlink")
	}
	if _, err := e.svc.ListEntries(ctx(), "survie", servers.Whitelist); err == nil {
		t.Fatal("list read through a symlink")
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret: keep\n" {
		t.Fatalf("outside file changed: %q", b)
	}
}

func TestBanReasonDoesNotFakeNotFound(t *testing.T) {
	e := createdServer(t)
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		return "Banned Notch: " + strings.TrimPrefix(cmd[2], "ban Notch ") + "\n", nil
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Bans, "Notch", "base not found anywhere"); err != nil {
		t.Fatalf("ban with a reason mentioning 'not found': %v", err)
	}
}

func TestAddWhitelistOfflineWritesJSON(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, true)
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "notch", ""); err != nil {
		t.Fatal(err)
	}
	got := e.listFile(t, "whitelist.json")
	if len(got) != 1 || got[0]["name"] != "Notch" || got[0]["uuid"] != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
		t.Fatalf("%v", got)
	}
	// Adding twice is a no-op.
	_ = e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", "")
	if len(e.listFile(t, "whitelist.json")) != 1 {
		t.Fatal("duplicate entry")
	}
	entries, err := e.svc.ListEntries(ctx(), "survie", servers.Whitelist)
	if err != nil || len(entries) != 1 || entries[0].Name != "Notch" {
		t.Fatalf("%v %v", entries, err)
	}
}

func TestBanFileFormat(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, true)
	if err := e.svc.AddToList(ctx(), "survie", servers.Bans, "Notch", "griefing"); err != nil {
		t.Fatal(err)
	}
	b := e.listFile(t, "banned-players.json")[0]
	if b["uuid"] != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || b["name"] != "Notch" || b["reason"] != "griefing" ||
		b["source"] != "Warden" || b["expires"] != "forever" ||
		!regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} [+-]\d{4}$`).MatchString(b["created"].(string)) {
		t.Fatalf("%v", b)
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.IPBans, "203.0.113.7", ""); err != nil {
		t.Fatal(err)
	}
	if ip := e.listFile(t, "banned-ips.json")[0]; ip["ip"] != "203.0.113.7" || ip["reason"] != "Banned by Warden" {
		t.Fatalf("%v", ip)
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Ops, "Notch", ""); err != nil {
		t.Fatal(err)
	}
	if op := e.listFile(t, "ops.json")[0]; op["level"] != 4.0 || op["bypassesPlayerLimit"] != false {
		t.Fatalf("%v", op)
	}
}

func TestOfflineModeUsesOfflineUUID(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, false) // Mojang unreachable must not matter
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"online-mode": "false"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", ""); err != nil {
		t.Fatal(err)
	}
	if w := e.listFile(t, "whitelist.json")[0]; w["uuid"] != "b50ad385-829d-3141-a216-7e7d7539ba7f" {
		t.Fatalf("%v", w)
	}
}

func TestPlayerNotFoundAndMojangUnavailable(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, true)
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "nobody_here", ""); !fieldCode(err, "player_not_found") {
		t.Fatalf("err = %v", err)
	}
	e.withMojang(t, false)
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "someone", ""); !errors.Is(err, servers.ErrMojangUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie", "data", "whitelist.json")); !os.IsNotExist(err) {
		t.Fatal("a failed add wrote the file")
	}
}

func fieldCode(err error, code string) bool {
	var fe servers.FieldError
	return errors.As(err, &fe) && fe.Code == code
}

func TestInvalidNameRejected(t *testing.T) {
	e := createdServer(t)
	for _, c := range []struct {
		kind servers.ListKind
		name string
	}{
		{servers.Whitelist, "bad name"}, {servers.Whitelist, "x;stop"}, {servers.Ops, strings.Repeat("a", 17)},
		{servers.IPBans, "999.1.1.1"}, {servers.Bans, ""},
	} {
		if err := e.svc.AddToList(ctx(), "survie", c.kind, c.name, ""); !fieldCode(err, "name_invalid") {
			t.Errorf("%s %q: err = %v", c.kind, c.name, err)
		}
	}
}

func TestAddWhitelistOnlineUsesRcon(t *testing.T) {
	e := createdServer(t)
	e.eng.SetHealth("warden-survie", "healthy")
	var cmds []string
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		cmds = append(cmds, strings.Join(cmd, " "))
		if strings.Contains(cmd[2], "nobody_here") {
			return "That player does not exist\n", nil
		}
		return "Added Notch to the whitelist\n", nil
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Bans, "Notch", "griefing again"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveFromList(ctx(), "survie", servers.Ops, "Notch"); err != nil {
		t.Fatal(err)
	}
	want := []string{"rcon-cli -- whitelist add Notch", "rcon-cli -- ban Notch griefing again", "rcon-cli -- deop Notch"}
	for _, w := range want {
		found := false
		for _, c := range cmds {
			found = found || c == w
		}
		if !found {
			t.Errorf("missing %q in %q", w, cmds)
		}
	}
	if err := e.svc.AddToList(ctx(), "survie", servers.Whitelist, "nobody_here", ""); !fieldCode(err, "player_not_found") {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveOffline(t *testing.T) {
	e := stoppedServer(t)
	e.withMojang(t, true)
	_ = e.svc.AddToList(ctx(), "survie", servers.Whitelist, "Notch", "")
	if err := e.svc.RemoveFromList(ctx(), "survie", servers.Whitelist, "notch"); err != nil {
		t.Fatal(err)
	}
	if got := e.listFile(t, "whitelist.json"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestListMissingFileIsEmpty(t *testing.T) {
	e := createdServer(t)
	entries, err := e.svc.ListEntries(ctx(), "survie", servers.Ops)
	if err != nil || len(entries) != 0 {
		t.Fatalf("%v %v", entries, err)
	}
}
