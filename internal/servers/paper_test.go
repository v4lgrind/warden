package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"warden/internal/mcconfig"
	"warden/internal/servers"
)

func paperServer(t *testing.T) *env {
	t.Helper()
	e := createdServer(t)
	if _, err := e.svc.DB.Exec(`UPDATE servers SET type = 'paper' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) withRealPaperFiles(t *testing.T) {
	t.Helper()
	e.copyPaperFiles(t, "paper", "bukkit.yml", "spigot.yml", "config/paper-world-defaults.yml")
}

func (e *env) copyPaperFiles(t *testing.T, from string, files ...string) {
	t.Helper()
	data := filepath.Join(e.dataDir, "servers", "survie", "data")
	for _, f := range files {
		b, err := os.ReadFile("../mcconfig/testdata/" + from + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Dir(filepath.Join(data, f)), 0o755)
		if err := os.WriteFile(filepath.Join(data, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPaperSettingsReadRealFiles(t *testing.T) {
	e := paperServer(t)
	e.withRealPaperFiles(t)
	ps, err := e.svc.PaperSettings(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps.Fields) != 14 || ps.Values["bukkit.yml:spawn-limits.monsters"] != "70" ||
		ps.Values["config/paper-world-defaults.yml:misc.redstone-implementation"] != "VANILLA" {
		t.Fatalf("fields=%d values=%v", len(ps.Fields), ps.Values)
	}
}

// Paper 26.4 dropped bukkit.yml and spigot.yml: their settings moved to
// config/paper-world-defaults.yml, under other names.
func TestPaperSettingsAfterBukkitAndSpigotFilesWereDropped(t *testing.T) {
	e := paperServer(t)
	e.copyPaperFiles(t, "paper264", "config/paper-world-defaults.yml")
	ps, err := e.svc.PaperSettings(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps.Fields) != 14 || ps.Values["config/paper-world-defaults.yml:entities.spawning.spawn-limits.monster"] != "70" {
		t.Fatalf("fields=%d values=%v", len(ps.Fields), ps.Values)
	}
	if _, err := e.svc.UpdatePaperSettings(ctx(), "survie", map[string]string{"config/paper-world-defaults.yml:entities.behavior.merge-radius.item": "2.5"}); err != nil {
		t.Fatal(err)
	}
}

func TestPaperSettingsOnlyExistingPaths(t *testing.T) {
	e := paperServer(t)
	e.withRealPaperFiles(t)
	p := filepath.Join(e.dataDir, "servers", "survie", "data", "config", "paper-world-defaults.yml")
	_ = os.Remove(p) // e.g. a Paper version that has not generated this file yet
	ps, err := e.svc.PaperSettings(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps.Fields) != 9 {
		t.Fatalf("fields = %d, want the 9 Bukkit/Spigot ones", len(ps.Fields))
	}
	_, err = e.svc.UpdatePaperSettings(ctx(), "survie", map[string]string{"config/paper-world-defaults.yml:anticheat.anti-xray.enabled": "true"})
	var fe servers.FieldError
	if !errors.As(err, &fe) || fe.Code != "config.missing_key" {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdatePaperSettings(t *testing.T) {
	e := paperServer(t)
	e.withRealPaperFiles(t)
	_, err := e.svc.UpdatePaperSettings(ctx(), "survie", map[string]string{
		"bukkit.yml:spawn-limits.monsters":                            "35",
		"config/paper-world-defaults.yml:anticheat.anti-xray.enabled": "true",
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(e.dataDir, "servers", "survie", "data", "bukkit.yml"))
	if v, _ := mcconfig.YAMLGet(b, []string{"spawn-limits", "monsters"}); v != "35" {
		t.Fatalf("monsters = %q", v)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie", "data", "bukkit.yml.bak")); err != nil {
		t.Fatal("no .bak")
	}
	_, err = e.svc.UpdatePaperSettings(ctx(), "survie", map[string]string{"bukkit.yml:spawn-limits.monsters": "-5"})
	var fe servers.FieldError
	if !errors.As(err, &fe) || fe.Field != "paper.bukkit.yml:spawn-limits.monsters" || fe.Code != "config.out_of_range" {
		t.Fatalf("err = %v", err)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	if v := e.state(t, "survie"); !v.NeedsRestart || !slices.Contains(v.PendingChanges, "paper.bukkit.yml:spawn-limits.monsters") {
		t.Fatalf("paper settings change should require a restart: %v", v.PendingChanges)
	}
}

func TestPaperSettingsNotPaper(t *testing.T) {
	e := createdServer(t) // vanilla
	if _, err := e.svc.PaperSettings(ctx(), "survie"); !errors.Is(err, servers.ErrNotPaper) {
		t.Fatalf("err = %v", err)
	}
}
