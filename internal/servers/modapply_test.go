package servers_test

import (
	"errors"
	"slices"
	"testing"

	"warden/internal/modrinth"
	"warden/internal/servers"
)

// olderWaystones: waystones and balm pinned to older versions, update found.
func olderWaystones(t *testing.T) (*env, servers.ModEntry) {
	t.Helper()
	e := newEnv(t)
	fabric(t, e)
	e.eng.SetHealth("warden-survie", "healthy")
	world(t, e, "survie")
	w := added(t, e, "waystones")
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET ref = 'waystones:ways-old', version_id = 'ways-old', version_label = '26.3.0.2' WHERE id = ?`, w.ID)
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET ref = 'balm:balm-old', version_id = 'balm-old', version_label = '26.3.0.1' WHERE ref = 'balm:balm-new'`)
	check(t, e)
	return e, entry(t, e, w.ID)
}

func TestUpdateModChangesPinAndDeps(t *testing.T) {
	e, w := olderWaystones(t)
	p, err := e.svc.PreviewModUpdate(ctx(), "survie", []int64{w.ID})
	if err != nil {
		t.Fatal(err)
	}
	want := []servers.ModChange{{Name: "Waystones", From: "26.3.0.2", To: "26.3.0.4"}, {Name: "Balm", From: "26.3.0.1", To: "26.3.0.3"}}
	if !slices.Equal(p.Changes, want) || len(p.AddedDeps) != 0 || len(p.RemovedDeps) != 0 {
		t.Fatalf("preview = %+v", p)
	}
	if err := e.svc.UpdateMods(ctx(), "survie", []int64{w.ID}); err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	ways, balm := got["waystones:ways-new"], got["balm:balm-new"]
	if len(got) != 3 || ways.ID != w.ID || ways.Update != nil || ways.VersionLabel != "26.3.0.4" || balm.Kind != "dependency" ||
		!slices.Equal(balm.RequiredBy, []int64{w.ID}) {
		t.Fatalf("entries = %+v", got)
	}
	var kind, before string
	if err := e.svc.DB.QueryRow(`SELECT kind, mods_before FROM version_changes WHERE server_id = 'survie'`).Scan(&kind, &before); err != nil ||
		kind != "mods" || before == "" {
		t.Fatalf("version change = %q %q %v", kind, before, err)
	}
	if v := e.state(t, "survie"); !v.NeedsRestart {
		t.Fatal("no restart asked")
	}
}

func TestUpdateAllSkipsLocked(t *testing.T) {
	e, w := olderWaystones(t)
	l := added(t, e, "https://modrinth.com/mod/lithium/version/lit-262")
	check(t, e)
	if entry(t, e, l.ID).Update == nil {
		t.Fatal("lithium has no update to skip")
	}
	if err := e.svc.UpdateMods(ctx(), "survie", nil); err != nil {
		t.Fatal(err)
	}
	if entry(t, e, w.ID).VersionID != "ways-new" || entry(t, e, l.ID).VersionID != "lit-262" {
		t.Fatalf("waystones %s, lithium %s", entry(t, e, w.ID).VersionID, entry(t, e, l.ID).VersionID)
	}
}

func TestUpdateTakesBackupAtNextStart(t *testing.T) {
	e, w := olderWaystones(t)
	if err := e.svc.UpdateMods(ctx(), "survie", []int64{w.ID}); err != nil {
		t.Fatal(err)
	}
	upgrades := func() int { return countRows(t, e, `SELECT COUNT(*) FROM backups WHERE kind = 'upgrade'`) }
	if upgrades() != 0 || countRows(t, e, `SELECT mods_backup_pending FROM servers`) != 1 {
		t.Fatal("backup taken before the restart")
	}
	if v := e.state(t, "survie"); v.VersionChange != nil {
		t.Fatalf("nothing to undo before the backup: %+v", v.VersionChange)
	}
	if err := e.svc.Restart(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if upgrades() != 1 || countRows(t, e, `SELECT mods_backup_pending FROM servers`) != 0 {
		t.Fatalf("upgrade backups = %d", upgrades())
	}
	v := e.state(t, "survie")
	if v.VersionChange == nil || v.VersionChange.Kind != "mods" || v.VersionChange.BackupID == 0 {
		t.Fatalf("version change = %+v", v.VersionChange)
	}
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_PROJECTS"] != "waystones:ways-new,balm:balm-new,fabric-api:fapi-263" || !c.State.Running {
		t.Fatalf("env = %v", c.Spec.Env)
	}
}

func TestRollbackAfterModUpdateRestoresPins(t *testing.T) {
	e, w := olderWaystones(t)
	if err := e.svc.UpdateMods(ctx(), "survie", []int64{w.ID}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Restart(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got := entriesByRef(t, e)
	if got["waystones:ways-old"].ID != w.ID || got["balm:balm-old"].Kind != "dependency" || len(got) != 3 {
		t.Fatalf("after rollback = %+v", got)
	}
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_PROJECTS"] != "waystones:ways-old,balm:balm-old,fabric-api:fapi-263" {
		t.Fatalf("env = %v", c.Spec.Env)
	}
}

func TestUpdateUnreachableWritesNothing(t *testing.T) {
	e, w := olderWaystones(t)
	e.mods.setDown("*")
	e.svc.Modrinth = e.mods.client()
	if err := e.svc.UpdateMods(ctx(), "survie", []int64{w.ID}); !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if entry(t, e, w.ID).VersionID != "ways-old" || countRows(t, e, `SELECT COUNT(*) FROM version_changes`) != 0 ||
		countRows(t, e, `SELECT mods_backup_pending FROM servers`) != 0 {
		t.Fatal("something was written")
	}
}

// A Modrinth other than the public one (the e2e fake) reaches the image too,
// so the server downloads its mods from the same place Warden searched.
func TestCustomModrinthReachesTheImage(t *testing.T) {
	e, _ := olderWaystones(t)
	if err := e.svc.Restart(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if got := c.Spec.Env["MODRINTH_API_BASE_URL"]; got == "" || got != e.svc.Modrinth.BaseURL {
		t.Fatalf("MODRINTH_API_BASE_URL = %q, Warden uses %q", got, e.svc.Modrinth.BaseURL)
	}

	// The public Modrinth is the image's own default: nothing to pass.
	pub := newEnv(t)
	pub.svc.Modrinth = &modrinth.Client{BaseURL: modrinth.PublicURL}
	fabric(t, pub)
	c, ok := pub.eng.Container("warden-survie")
	if !ok {
		t.Fatal("no container")
	}
	if v, ok := c.Spec.Env["MODRINTH_API_BASE_URL"]; ok {
		t.Fatalf("public Modrinth still passed as %q", v)
	}
}
