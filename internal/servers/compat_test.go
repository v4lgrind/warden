package servers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"warden/internal/mods"
	"warden/internal/servers"
)

// compatEnv: Fabric 26.2 with sodium (follows to 26.3) and only262 (none on 26.3).
func compatEnv(t *testing.T) (*env, servers.ModEntry, servers.ModEntry) {
	t.Helper()
	e := versionsEnv(t)
	list, _ := e.svc.ModEntries(ctx(), "survie")
	only := added(t, e, "only262")
	return e, list[0], only
}

func byName(mods []servers.ModCompat) map[string]servers.ModCompat {
	out := map[string]servers.ModCompat{}
	for _, m := range mods {
		out[m.Name] = m
	}
	return out
}

func TestPreviewReportsFollowsAndNone(t *testing.T) {
	e, sod, only := compatEnv(t)
	e.mods.jar(t, e, "lithium-by-hand.jar", "lit-262", fabricJar(t, "lithium", "Lithium", ""))
	putJar(t, e, "mystery.jar", fabricJar(t, "mystery", "Mystery", ""))
	check(t, e)
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	got := byName(p.Mods)
	if m := got["Sodium"]; m.Status != "follows" || m.EntryID != sod.ID || m.From != "0.9.1" || m.To != "0.9.4" {
		t.Fatalf("sodium = %+v", m)
	}
	if m := got["Only 26.2"]; m.Status != "none" || m.EntryID != only.ID {
		t.Fatalf("only262 = %+v", m)
	}
	if m := got["Lithium"]; m.Status != "follows" || m.File != "lithium-by-hand.jar" || m.To != "0.15.2" {
		t.Fatalf("hand-copied lithium = %+v", m)
	}
	if m := got["Mystery"]; m.Status != "unchecked" || m.File != "mystery.jar" {
		t.Fatalf("mystery = %+v", m)
	}
	if len(p.Unreachable) != 0 {
		t.Fatalf("unreachable = %v", p.Unreachable)
	}
}

func TestPreviewLockedStays(t *testing.T) {
	e := versionsEnv(t)
	c := added(t, e, "https://modrinth.com/mod/chunky/version/chk-263") // made for 26.2 and 26.3
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	if m := byName(p.Mods)["Chunky"]; m.Status != "locked" || m.EntryID != c.ID || m.From != "1.5.0" {
		t.Fatalf("chunky = %+v", m)
	}
}

func TestPreviewWarnsWhenALockedVersionIsNotForTheTarget(t *testing.T) {
	e := versionsEnv(t)
	l := added(t, e, "https://modrinth.com/mod/lithium/version/lit-262") // made for 26.2 only
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	if m := byName(p.Mods)["Lithium"]; m.Status != "locked_risky" || m.EntryID != l.ID || m.From != "0.15.0" {
		t.Fatalf("lithium = %+v", m)
	}
	// Still kept: the admin locked it on purpose.
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := entry(t, e, l.ID); !m.Enabled || m.VersionID != "lit-262" {
		t.Fatalf("lithium after the change = %+v", m)
	}
}

func TestPreviewMarksUnreachableSource(t *testing.T) {
	e, sod, _ := compatEnv(t)
	e.mods.setDown("*")
	e.svc.Modrinth = e.mods.client()
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	if m := byName(p.Mods)["Sodium"]; m.Status != "unreachable" || !slices.Equal(p.Unreachable, []string{"modrinth"}) {
		t.Fatalf("preview = %+v", p)
	}
	// The change still goes through; the mods keep their version.
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.MCVersion != "26.3" || entry(t, e, sod.ID).VersionID != "sod-262" {
		t.Fatalf("version %s, sodium %s", v.MCVersion, entry(t, e, sod.ID).VersionID)
	}
}

func TestChangeVersionDisablesIncompatible(t *testing.T) {
	e, _, only := compatEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	m := entry(t, e, only.ID)
	if m.Enabled || m.IncompatibleFor != "26.3" || m.VersionID != "only-1" {
		t.Fatalf("only262 = %+v", m)
	}
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_PROJECTS"] != "sodium:sod-263" {
		t.Fatalf("env = %v", c.Spec.Env)
	}
}

func TestChangeVersionRepinsFollowers(t *testing.T) {
	e := versionsEnv(t)
	w := added(t, e, "waystones")
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got := entriesByRef(t, e)
	if got["sodium:sod-263"].Kind != "entry" || got["fabric-api:fapi-263"].Kind != "dependency" ||
		!slices.Equal(got["fabric-api:fapi-263"].RequiredBy, []int64{w.ID}) || len(got) != 4 {
		t.Fatalf("entries = %+v", got)
	}
}

func TestRollbackRestoresIncompatibleMods(t *testing.T) {
	e, sod, only := compatEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	m := entry(t, e, only.ID)
	if !m.Enabled || m.IncompatibleFor != "" || entry(t, e, sod.ID).VersionID != "sod-262" {
		t.Fatalf("only262 = %+v, sodium = %s", m, entry(t, e, sod.ID).VersionID)
	}
}

func TestReenableClearsIncompatible(t *testing.T) {
	e, _, only := compatEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetModEnabled(ctx(), "survie", only.ID, true); err != nil {
		t.Fatal(err)
	}
	if m := entry(t, e, only.ID); !m.Enabled || m.IncompatibleFor != "" {
		t.Fatalf("only262 = %+v", m)
	}
}

// A slow site while a mod is being added, and a version change meanwhile:
// both finish (the change waits for the mod list, never while holding the database).
func TestChangeVersionDuringASlowAddDoesNotDeadlock(t *testing.T) {
	e, _, _ := compatEnv(t)
	release := e.mods.hold("travelers")
	t.Cleanup(release)
	added := make(chan error, 1)
	go func() {
		ref, _ := mods.ParseRef("travelers", mods.Modrinth)
		_, err := e.svc.AddMod(ctx(), "survie", ref, "")
		added <- err
	}()
	time.Sleep(200 * time.Millisecond) // AddMod holds the mod list, waiting on the site
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // the change reaches the mod list
	release()
	done := make(chan struct{})
	go func() { e.svc.Wait(); close(done) }()
	select {
	case err := <-added:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("AddMod never finished: deadlock")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the version change never finished: deadlock")
	}
}

func TestPreviewDisablesAModWhoseDependencyHasNoVersion(t *testing.T) {
	e, sod, _ := compatEnv(t)
	needy := added(t, e, "needy") // requires only262, which has no 26.3 version
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	got := byName(p.Mods)
	if got["Needy"].Status != "none" || got["Sodium"].Status != "follows" {
		t.Fatalf("preview = %+v", p.Mods)
	}
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := entry(t, e, needy.ID); m.Enabled || m.IncompatibleFor != "26.3" {
		t.Fatalf("needy = %+v", m)
	}
	if m := entry(t, e, sod.ID); m.VersionID != "sod-263" {
		t.Fatalf("sodium = %+v", m)
	}
}

func TestPreviewDependencySiteDownKeepsTheMod(t *testing.T) {
	e, sod, _ := compatEnv(t)
	ways := added(t, e, "waystones")
	e.mods.setDown("balm")
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	got := byName(p.Mods)
	if got["Waystones"].Status != "unreachable" || got["Sodium"].Status != "follows" || !slices.Equal(p.Unreachable, []string{"modrinth"}) {
		t.Fatalf("preview = %+v", p)
	}
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := entry(t, e, ways.ID); !m.Enabled || m.VersionID != ways.VersionID {
		t.Fatalf("waystones = %+v", m)
	}
	if m := entry(t, e, sod.ID); m.VersionID != "sod-263" {
		t.Fatalf("sodium = %+v", m)
	}
}

func TestPreviewRefusedCurseForgeKeyMarksItUnreachable(t *testing.T) {
	e, _, _ := compatEnv(t)
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(cf.Close)
	e.svc.CurseForgeURL = cf.URL
	if err := e.svc.Config.Save(map[string]any{"curseforge.api_key": "refused"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, label, enabled, added_at, kind, project_id, version_id, version_label)
		VALUES ('survie', 'curseforge', 'jei:111', 'JEI', 1, '2026-06-01T00:00:00Z', 'entry', '238222', '111', '19.0')`); err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	got := byName(p.Mods)
	if got["JEI"].Status != "unreachable" || got["Sodium"].Status != "follows" || !slices.Equal(p.Unreachable, []string{"curseforge"}) {
		t.Fatalf("preview = %+v", p)
	}
}

func TestRemovingARequiredModKeepsItAsADependency(t *testing.T) {
	e := versionsEnv(t)
	balm := added(t, e, "balm")
	ways := added(t, e, "waystones")
	if err := e.svc.RemoveMod(ctx(), "survie", balm.ID); err != nil {
		t.Fatal(err)
	}
	if m := entry(t, e, balm.ID); m.Kind != "dependency" || !slices.Equal(m.RequiredBy, []int64{ways.ID}) {
		t.Fatalf("balm = %+v", m)
	}
}

func TestRollbackWhenAnotherServerTookAnEntryID(t *testing.T) {
	e, _, only := compatEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.RemoveMod(ctx(), "survie", only.ID); err != nil {
		t.Fatal(err)
	}
	in := valid()
	in.Name, in.Port, in.Type = "Autre", 25566, "fabric"
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m, err := e.svc.AddMod(ctx(), "autre", ref(t, "chunky"), ""); err != nil || m.ID != only.ID {
		t.Fatalf("the other server's mod got id %d (%v), want %d", m.ID, err, only.ID)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	list, _ := e.svc.ModEntries(ctx(), "survie")
	var v string
	_ = e.svc.DB.QueryRow(`SELECT mc_version FROM servers WHERE id = 'survie'`).Scan(&v)
	if len(list) != 2 || v != "26.2" {
		t.Fatalf("after rollback: version %s, entries %+v", v, list)
	}
}

func TestRollbackToAnUnpinnedListUnpinsTheServer(t *testing.T) {
	e, _, _ := compatEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	before, _ := json.Marshal([]servers.ModEntry{{ID: 99, Source: "modrinth", Ref: "sodium", Enabled: true, Kind: "entry"}})
	_, _ = e.svc.DB.Exec(`UPDATE version_changes SET mods_before = ? WHERE server_id = 'survie'`, string(before))
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	var p bool
	_ = e.svc.DB.QueryRow(`SELECT mods_pinned FROM servers WHERE id = 'survie'`).Scan(&p)
	if p {
		t.Fatal("a list from before J6 is restored on a server still marked pinned")
	}
}
