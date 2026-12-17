package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"warden/internal/mcconfig"
	"warden/internal/servers"
)

func (e *env) propsPath() string {
	return filepath.Join(e.dataDir, "servers", "survie", "data", "server.properties")
}

func (e *env) withRealProperties(t *testing.T) {
	t.Helper()
	b, err := os.ReadFile("../mcconfig/testdata/server.properties.mc263")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.propsPath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func createdServer(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	return e
}

func TestConfigWhenFileMissing(t *testing.T) {
	e := createdServer(t)
	c, err := e.svc.GetConfig(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Missing || c.Values["difficulty"] != "easy" || len(c.Fields) != 69 {
		t.Fatalf("missing=%v difficulty=%q fields=%d", c.Missing, c.Values["difficulty"], len(c.Fields))
	}
}

func TestConfigReadsFileAndHidesSecrets(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	_ = os.WriteFile(e.propsPath(), append(mustRead(t, e.propsPath()), []byte("my-plugin-flag=on\n")...), 0o644)
	c, err := e.svc.GetConfig(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if c.Missing || c.Values["level-type"] != "minecraft:normal" {
		t.Fatalf("%+v", c.Values)
	}
	if _, ok := c.Values["rcon.password"]; ok {
		t.Fatal("secret value sent to the browser")
	}
	if strings.Join(c.Unknown, ",") != "my-plugin-flag" || c.Values["my-plugin-flag"] != "on" {
		t.Fatalf("unknown = %v", c.Unknown)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUpdateConfigOnlyChangesGivenKeys(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	before := strings.Split(string(mustRead(t, e.propsPath())), "\n")
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard", "max-players": "7"}); err != nil {
		t.Fatal(err)
	}
	after := strings.Split(string(mustRead(t, e.propsPath())), "\n")
	changed := 0
	for i := range before {
		if before[i] != after[i] {
			changed++
		}
	}
	if changed != 2 || len(before) != len(after) {
		t.Fatalf("%d lines changed (len %d→%d)", changed, len(before), len(after))
	}
	if string(mustRead(t, e.propsPath()+".bak")) != strings.Join(before, "\n") {
		t.Fatal(".bak is not the previous version")
	}
}

// Minecraft reads the prompt as a JSON text and drops anything else.
func TestUpdateConfigWritesThePackPromptAsJSON(t *testing.T) {
	e := createdServer(t)
	for in, want := range map[string]string{
		"Pack \"requis\" é":               `"Pack \"requis\" é"`,
		"123":                             `"123"`,
		`"déjà"`:                          `"déjà"`,
		`{"text":"Pack","color":"green"}`: `{"text":"Pack","color":"green"}`,
		"":                                "",
	} {
		c, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"resource-pack-prompt": in})
		if err != nil || c.Values["resource-pack-prompt"] != want {
			t.Errorf("%q written as %q, want %q (%v)", in, c.Values["resource-pack-prompt"], want, err)
		}
	}
}

// These settings silence the ping mc-health relies on: a container made before
// Warden had another way to check must be rebuilt.
func TestUpdateConfigHidingTheStatusRebuildsTheContainer(t *testing.T) {
	e := createdServer(t)
	pending := func() (n int) {
		_ = e.svc.DB.QueryRow(`SELECT recreate_pending FROM servers WHERE id = 'survie'`).Scan(&n)
		return n
	}
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"motd": "x"}); err != nil || pending() != 0 {
		t.Fatalf("pending = %d, err = %v", pending(), err)
	}
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"enable-status": "false"}); err != nil || pending() != 1 {
		t.Fatalf("pending = %d, err = %v", pending(), err)
	}
}

func TestUpdateConfigSurvivesRewriteBetweenReadAndWrite(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	if _, err := e.svc.GetConfig(ctx(), "survie"); err != nil { // the form loads
		t.Fatal(err)
	}
	// Minecraft restarts and rewrites the file: new timestamp, and an admin edit made in-game.
	rewritten := strings.Replace(string(mustRead(t, e.propsPath())), "spawn-protection=16", "spawn-protection=0", 1)
	rewritten = strings.Replace(rewritten, "#Wed Dec 02 15:33:06 UTC 2026", "#Thu Dec 03 09:00:00 UTC 2026", 1)
	_ = os.WriteFile(e.propsPath(), []byte(rewritten), 0o644)
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard"}); err != nil {
		t.Fatal(err)
	}
	p, _ := mcconfig.ParseProperties(mustRead(t, e.propsPath()))
	if v, _ := p.Get("spawn-protection"); v != "0" {
		t.Fatalf("lost the in-game change: spawn-protection=%s", v)
	}
	if v, _ := p.Get("difficulty"); v != "hard" {
		t.Fatalf("difficulty=%s", v)
	}
}

func TestUpdateConfigValidation(t *testing.T) {
	e := createdServer(t)
	for _, c := range []struct{ key, value, code string }{
		{"max-players", "beaucoup", "config.not_a_number"},
		{"difficulty", "impossible", "config.not_allowed"},
		{"server-port", "1234", "config.managed"},
		{"enable-legacy-status", "true", "config.not_allowed"}, // 26.4 key on a 26.3 server
	} {
		_, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{c.key: c.value})
		var fe servers.FieldError
		if !errors.As(err, &fe) || fe.Field != "props."+c.key || fe.Code != c.code {
			t.Errorf("%s=%s: err %v, want props.%s/%s", c.key, c.value, err, c.key, c.code)
		}
	}
	if _, err := os.Stat(e.propsPath()); !os.IsNotExist(err) {
		t.Fatal("a rejected update wrote the file")
	}
}

func TestUpdateConfigCreatesMissingFile(t *testing.T) {
	e := createdServer(t)
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard"}); err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, e.propsPath())); got != "difficulty=hard\n" {
		t.Fatalf("file = %q", got)
	}
}

func TestUnknownKeyAcceptedAsString(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"my-plugin-flag": "off"}); err != nil {
		t.Fatal(err)
	}
	p, _ := mcconfig.ParseProperties(mustRead(t, e.propsPath()))
	if v, _ := p.Get("my-plugin-flag"); v != "off" {
		t.Fatalf("my-plugin-flag=%q", v)
	}
}

func TestNeedsRestart(t *testing.T) {
	e := createdServer(t)
	e.eng.SetHealth("warden-survie", "healthy")
	if v := e.state(t, "survie"); v.NeedsRestart {
		t.Fatal("needs restart before any change")
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard"}); err != nil {
		t.Fatal(err)
	}
	if v := e.state(t, "survie"); !v.NeedsRestart {
		t.Fatal("running server with newer config should need a restart")
	}
	// A second save adds to the pending list; saving a key again does not repeat it.
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"max-players": "7", "difficulty": "easy"}); err != nil {
		t.Fatal(err)
	}
	if v := e.state(t, "survie"); !slices.Equal(v.PendingChanges, []string{"props.difficulty", "props.max-players"}) {
		t.Fatalf("pending = %v", v.PendingChanges)
	}
	_ = e.svc.Restart(ctx(), "survie")
	e.svc.Wait()
	if v := e.state(t, "survie"); v.NeedsRestart || len(v.PendingChanges) != 0 {
		t.Fatalf("still needs restart after restarting: %v", v.PendingChanges)
	}
	// After the restart, only what changes next is pending.
	time.Sleep(10 * time.Millisecond)
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"motd": "Salut"}); err != nil {
		t.Fatal(err)
	}
	if v := e.state(t, "survie"); !slices.Equal(v.PendingChanges, []string{"props.motd"}) {
		t.Fatalf("pending after restart = %v", v.PendingChanges)
	}
}

func TestConfigBakSymlinkNotFollowed(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	outside := filepath.Join(e.dataDir, "warden.yaml")
	_ = os.WriteFile(outside, []byte("secret: keep\n"), 0o600)
	if err := os.Symlink(outside, e.propsPath()+".bak"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret: keep\n" {
		t.Fatalf("outside file overwritten through server.properties.bak: %q", b)
	}
}

func TestConfigSymlinkedPropertiesRefused(t *testing.T) {
	e := createdServer(t)
	outside := filepath.Join(e.dataDir, "warden.yaml")
	_ = os.WriteFile(outside, []byte("oidc_secret=abc\n"), 0o600)
	_ = os.MkdirAll(filepath.Dir(e.propsPath()), 0o755)
	if err := os.Symlink(outside, e.propsPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.GetConfig(ctx(), "survie"); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("GetConfig through symlink: %v", err)
	}
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"difficulty": "hard"}); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("UpdateConfig through symlink: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "oidc_secret=abc\n" {
		t.Fatalf("outside file changed: %q", b)
	}
}

func TestEmptyUpdateWritesNothing(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	e.eng.SetHealth("warden-survie", "healthy")
	if _, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.propsPath() + ".bak"); !os.IsNotExist(err) {
		t.Fatal("empty update rewrote the file")
	}
	if v := e.state(t, "survie"); v.NeedsRestart {
		t.Fatal("empty update asks for a restart")
	}
}
