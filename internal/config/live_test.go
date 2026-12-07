package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/config"
)

func liveFrom(t *testing.T, content string, environ []string) (*config.Live, string) {
	t.Helper()
	dir := t.TempDir()
	if content != "" {
		if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l, err := config.Load(dir, environ)
	if err != nil {
		t.Fatal(err)
	}
	return config.NewLive(l, environ), filepath.Join(dir, "warden.yaml")
}

func TestSavePreservesCommentsAndUnknownKeys(t *testing.T) {
	content := string(config.ExampleYAML) + "\n# my own note\nfoo:\n  bar: 1 # keep me\n"
	live, path := liveFrom(t, content, nil)
	if err := live.Save(map[string]any{"ports.max": 25600}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	before, after := strings.Split(content, "\n"), strings.Split(string(got), "\n")
	if len(before) != len(after) {
		t.Fatalf("line count %d → %d:\n%s", len(before), len(after), got)
	}
	var changed []string
	for i := range before {
		if before[i] != after[i] {
			changed = append(changed, before[i]+" → "+after[i])
		}
	}
	if len(changed) != 1 || !strings.Contains(changed[0], "25600") {
		t.Fatalf("changed lines = %q", changed)
	}
	if live.Get().Ports.Max != 25600 {
		t.Fatalf("live value = %d", live.Get().Ports.Max)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", fi.Mode())
	}
}

func TestSaveCreatesMissingKey(t *testing.T) {
	live, path := liveFrom(t, "ports:\n  min: 25565\n  max: 25600\n", nil)
	if err := live.Save(map[string]any{"server.public_url": "https://mc.example.org"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "public_url: https://mc.example.org") || live.Get().Server.PublicURL != "https://mc.example.org" {
		t.Fatalf("file:\n%s", got)
	}
}

func TestSaveRejectsInvalidAndKeepsFile(t *testing.T) {
	live, path := liveFrom(t, "", nil)
	before, _ := os.ReadFile(path)
	err := live.Save(map[string]any{"ports.min": 30000, "ports.max": 26000})
	if ve := asValidation(t, err); ve.Code != "ports.range_invalid" {
		t.Fatalf("code = %s", ve.Code)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || live.Get().Ports.Min == 30000 {
		t.Fatal("invalid change was applied")
	}
}

func TestSaveLockedPath(t *testing.T) {
	live, _ := liveFrom(t, "", []string{"WARDEN_PORTS_MIN=25570"})
	ve := asValidation(t, live.Save(map[string]any{"ports.min": 25000}))
	if ve.Code != "locked" || ve.Path != "ports.min" {
		t.Fatalf("got %+v", ve)
	}
	if live.Locked()["ports.min"] != "WARDEN_PORTS_MIN" {
		t.Fatalf("locked = %v", live.Locked())
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestReloadAppliesHandEdit(t *testing.T) {
	live, path := liveFrom(t, "", nil)
	go live.Watch(t.Context(), nil)
	time.Sleep(100 * time.Millisecond)
	raw, _ := os.ReadFile(path)
	edited := strings.Replace(string(raw), "retention_days: 30", "retention_days: 12", 1)
	if edited == string(raw) {
		t.Fatal("template has no retention_days: 30")
	}
	// Like an editor: write a temporary file, then rename it over.
	tmp := path + ".swp"
	if err := os.WriteFile(tmp, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	eventually(t, "reload", func() bool { return live.Get().Journal.RetentionDays == 12 })
}

func TestInvalidReloadKeepsPrevious(t *testing.T) {
	live, path := liveFrom(t, "", nil)
	go live.Watch(t.Context(), nil)
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(path, []byte("ports:\n  min: [oops\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "error", func() bool { return live.LastError() != nil })
	if live.Get().Ports.Min != 25565 {
		t.Fatalf("previous config lost: %+v", live.Get().Ports)
	}
	if err := os.WriteFile(path, config.ExampleYAML, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "recovery", func() bool { return live.LastError() == nil })
}

func TestRestartRequiredOnListenChange(t *testing.T) {
	live, _ := liveFrom(t, "", nil)
	if live.RestartRequired() {
		t.Fatal("restart required at start")
	}
	if err := live.Save(map[string]any{"journal.retention_days": 10}); err != nil {
		t.Fatal(err)
	}
	if live.RestartRequired() {
		t.Fatal("retention needs no restart")
	}
	if err := live.Save(map[string]any{"server.listen": ":9090"}); err != nil {
		t.Fatal(err)
	}
	if !live.RestartRequired() {
		t.Fatal("listen change needs a restart")
	}
}
