package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/config"
	"warden/internal/servers"
)

func composePath(e *env) string { return filepath.Join(e.dataDir, "servers", "survie", "compose.yaml") }

func TestComposeWrittenAfterCreate0600(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	info, err := os.Stat(composePath(e))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}
	b, _ := os.ReadFile(composePath(e))
	c, _ := e.eng.Container("warden-survie")
	if !strings.Contains(string(b), "image: "+c.Spec.Image) || !strings.Contains(string(b), c.Spec.Env["RCON_PASSWORD"]) ||
		!strings.Contains(string(b), filepath.Join(e.dataDir, "servers", "survie", "data")+":/data") {
		t.Fatalf("compose:\n%s", b)
	}
	// Rewritten when the container is recreated.
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	if _, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{MemoryMB: ptr(4096)}); err != nil {
		t.Fatal(err)
	}
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	if b, _ := os.ReadFile(composePath(e)); !strings.Contains(string(b), "MEMORY: 4096M") {
		t.Fatalf("not rewritten:\n%s", b)
	}
}

func TestComposeMasksSecrets(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	c, _ := e.eng.Container("warden-survie")
	pw := c.Spec.Env["RCON_PASSWORD"]
	masked, err := e.svc.Compose(ctx(), "survie", true)
	if err != nil || strings.Contains(string(masked), pw) || !strings.Contains(string(masked), "RCON_PASSWORD: \"••••••••\"") {
		t.Fatalf("masked (%v):\n%s", err, masked)
	}
	full, err := e.svc.Compose(ctx(), "survie", false)
	if err != nil || !strings.Contains(string(full), pw) {
		t.Fatalf("full (%v):\n%s", err, full)
	}
	if _, err := e.svc.Compose(ctx(), "nope", true); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestComposeGeneratedOnDemandForOldServers(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_ = os.Remove(composePath(e)) // a server created before J4
	b, err := e.svc.Compose(ctx(), "survie", true)
	if err != nil || !strings.Contains(string(b), "services:") {
		t.Fatalf("compose (%v):\n%s", err, b)
	}
	if info, err := os.Stat(composePath(e)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("not written: %v", err)
	}
}

const cfKey = "$2a$10$cfSECRETkey$with$dollars"

// withCFKey sets the CurseForge key as WARDEN_CURSEFORGE_API_KEY would.
func withCFKey(t *testing.T, e *env, key string) {
	t.Helper()
	environ := []string{"WARDEN_CURSEFORGE_API_KEY=" + key}
	cfg, err := config.Load(e.dataDir, environ)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Config = config.NewLive(cfg, environ)
}

func TestCFKeyWithDollarsPassedVerbatim(t *testing.T) {
	e := newEnv(t)
	withCFKey(t, e, cfKey)
	running(t, e)
	c, _ := e.eng.Container("warden-survie")
	if got := c.Spec.Env["CF_API_KEY"]; got != cfKey {
		t.Fatalf("CF_API_KEY = %q", got)
	}
}

func TestCFKeyNeverWritten(t *testing.T) {
	e := newEnv(t)
	withCFKey(t, e, cfKey)
	running(t, e)
	b, err := os.ReadFile(composePath(e))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "cfSECRETkey") || !strings.Contains(string(b), "CF_API_KEY: ${CF_API_KEY}") {
		t.Fatalf("compose.yaml:\n%s", b)
	}
	for _, masked := range []bool{true, false} {
		view, err := e.svc.Compose(ctx(), "survie", masked)
		if err != nil || strings.Contains(string(view), "cfSECRETkey") {
			t.Fatalf("view (masked=%v, %v):\n%s", masked, err, view)
		}
	}
	var leaks int
	_ = e.svc.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM audit_events WHERE COALESCE(details,'') LIKE '%cfSECRETkey%')
		+ (SELECT COUNT(*) FROM events WHERE COALESCE(details,'') LIKE '%cfSECRETkey%')`).Scan(&leaks)
	if leaks != 0 {
		t.Fatalf("key found in %d audit/event rows", leaks)
	}
}

func TestNoCFKeyNoVariable(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	c, _ := e.eng.Container("warden-survie")
	if _, ok := c.Spec.Env["CF_API_KEY"]; ok {
		t.Fatal("CF_API_KEY set without a key")
	}
	b, _ := os.ReadFile(composePath(e))
	if strings.Contains(string(b), "CF_API_KEY") {
		t.Fatalf("compose.yaml mentions CF_API_KEY:\n%s", b)
	}
}
