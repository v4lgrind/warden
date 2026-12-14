package servers_test

import (
	"errors"
	"slices"
	"testing"

	"warden/internal/mods"
	"warden/internal/servers"
)

func fabric(t *testing.T, e *env) {
	t.Helper()
	in := valid()
	in.Type = "fabric"
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
}

func ref(t *testing.T, in string) mods.Ref {
	t.Helper()
	r, err := mods.ParseRef(in, "modrinth")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAddModMarksRecreateAndPending(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	e.eng.SetHealth("warden-survie", "healthy")
	m, err := e.svc.AddMod(ctx(), "survie", ref(t, "https://modrinth.com/mod/sodium"), "Sodium")
	if err != nil || m.ID == 0 || m.Ref != "sodium:sod-263" || m.Source != "modrinth" || !m.Enabled || m.Label != "Sodium" ||
		m.PageURL != "https://modrinth.com/mod/sodium" || m.AddedAt.IsZero() {
		t.Fatalf("m = %+v, err = %v", m, err)
	}
	var pending bool
	_ = e.svc.DB.QueryRow(`SELECT recreate_pending FROM servers WHERE id = 'survie'`).Scan(&pending)
	if !pending {
		t.Fatal("recreate_pending not set")
	}
	if v := e.state(t, "survie"); !v.NeedsRestart || !slices.Equal(v.PendingChanges, []string{"mods.Sodium"}) {
		t.Fatalf("needsRestart=%v pending=%v", v.NeedsRestart, v.PendingChanges)
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'server.mods' AND target = 'survie'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	list, err := e.svc.ModEntries(ctx(), "survie")
	if err != nil || len(list) != 1 || list[0].ID != m.ID {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if err := e.svc.SetModEnabled(ctx(), "survie", m.ID, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); list[0].Enabled {
		t.Fatal("still enabled")
	}
	if err := e.svc.RemoveMod(ctx(), "survie", m.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) != 0 {
		t.Fatalf("after remove: %+v", list)
	}
	if err := e.svc.RemoveMod(ctx(), "survie", m.ID); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("remove twice: %v", err)
	}
}

func TestAddModDuplicateReturnsExisting(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	a, _ := e.svc.AddMod(ctx(), "survie", ref(t, "sodium"), "")
	b, err := e.svc.AddMod(ctx(), "survie", ref(t, "https://modrinth.com/mod/sodium"), "Sodium")
	if err != nil || b.ID != a.ID {
		t.Fatalf("a=%+v b=%+v err=%v", a, b, err)
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
}

func TestVanillaTakesNoMods(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	if _, err := e.svc.AddMod(ctx(), "survie", ref(t, "sodium"), ""); !errors.Is(err, servers.ErrNotModdable) {
		t.Fatalf("err = %v", err)
	}
	if _, err := e.svc.AddMod(ctx(), "nope", ref(t, "sodium"), ""); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("unknown server: %v", err)
	}
}

func TestSpecCarriesModEnv(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	_, _ = e.svc.AddMod(ctx(), "survie", ref(t, "sodium"), "")
	cf, _ := e.svc.AddMod(ctx(), "survie", ref(t, "curseforge:jei"), "")
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_PROJECTS"] != "sodium:sod-263" || c.Spec.Env["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "none" ||
		c.Spec.Env["CURSEFORGE_FILES"] != "jei" {
		t.Fatalf("env = %v", c.Spec.Env)
	}
	// Removing the last CurseForge entry tells the image to clear what it added.
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	_ = e.svc.RemoveMod(ctx(), "survie", cf.ID)
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	c, _ = e.eng.Container("warden-survie")
	if v, ok := c.Spec.Env["CURSEFORGE_FILES"]; !ok || v != "" {
		t.Fatalf("CURSEFORGE_FILES = %q, %v", v, ok)
	}
}
