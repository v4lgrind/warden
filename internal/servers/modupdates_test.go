package servers_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"warden/internal/servers"
)

// pinTo moves an entry to another version, as if it had been added earlier.
func pinTo(t *testing.T, e *env, entryID int64, slug, versionID, versionType string) {
	t.Helper()
	if _, err := e.svc.DB.Exec(`UPDATE mod_entries SET ref = ?, version_id = ?, version_type = ? WHERE id = ?`,
		slug+":"+versionID, versionID, versionType, entryID); err != nil {
		t.Fatal(err)
	}
}

func entry(t *testing.T, e *env, id int64) servers.ModEntry {
	t.Helper()
	list, _ := e.svc.ModEntries(ctx(), "survie")
	for _, m := range list {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("entry %d not found", id)
	return servers.ModEntry{}
}

func added(t *testing.T, e *env, r string) servers.ModEntry {
	t.Helper()
	m, err := e.svc.AddMod(ctx(), "survie", ref(t, r), "")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func check(t *testing.T, e *env) {
	t.Helper()
	if err := e.svc.CheckModUpdates(ctx(), "survie", false); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFindsNewerRelease(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "waystones")
	pinTo(t, e, m.ID, "waystones", "ways-old", "release")
	check(t, e)
	u := entry(t, e, m.ID).Update
	if u == nil || u.VersionID != "ways-new" || u.Label != "26.3.0.4" || u.Date.IsZero() {
		t.Fatalf("update = %+v", u)
	}
	var at string
	_ = e.svc.DB.QueryRow(`SELECT COALESCE(mods_checked_at, '') FROM servers WHERE id = 'survie'`).Scan(&at)
	if at == "" {
		t.Fatal("mods_checked_at not set")
	}
	// Dependencies get no badge of their own.
	for _, d := range entriesByRef(t, e) {
		if d.Kind == "dependency" && d.Update != nil {
			t.Fatalf("dependency with an update: %+v", d)
		}
	}
}

func TestCheckIgnoresBetaForReleasePin(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "sodium")
	if m.VersionID != "sod-263" {
		t.Fatalf("added = %+v", m)
	}
	check(t, e)
	if u := entry(t, e, m.ID).Update; u != nil {
		t.Fatalf("beta offered for a release: %+v", u)
	}
}

func TestCheckBetaPinSeesNewerBeta(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "sodium")
	pinTo(t, e, m.ID, "sodium", "sod-b0", "beta")
	check(t, e)
	if u := entry(t, e, m.ID).Update; u == nil || u.VersionID != "sod-b1" {
		t.Fatalf("update = %+v", u)
	}
}

func TestCheckClearsWhenUpToDate(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "waystones")
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET update_version_id = 'gone', update_label = 'x' WHERE id = ?`, m.ID)
	check(t, e)
	if u := entry(t, e, m.ID).Update; u != nil {
		t.Fatalf("stale update kept: %+v", u)
	}
}

func TestCheckKeepsCacheOnError(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "waystones")
	pinTo(t, e, m.ID, "waystones", "ways-old", "release")
	check(t, e)
	e.mods.setDown("*")
	e.svc.Modrinth = e.mods.client() // without the 5 min answer cache
	if err := e.svc.CheckModUpdates(ctx(), "survie", false); !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if u := entry(t, e, m.ID).Update; u == nil || u.VersionID != "ways-new" {
		t.Fatalf("cache lost: %+v", u)
	}
}

func TestCheckTooSoon(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	added(t, e, "sodium")
	if err := e.svc.CheckModUpdates(ctx(), "survie", true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.CheckModUpdates(ctx(), "survie", true); !errors.Is(err, servers.ErrCheckTooSoon) {
		t.Fatalf("second manual check: %v", err)
	}
	if err := e.svc.CheckModUpdates(ctx(), "survie", false); err != nil {
		t.Fatalf("background check limited: %v", err)
	}
}

func TestCheckIncompatibleBecomesAvailable(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "sodium")
	pinTo(t, e, m.ID, "sodium", "sod-262", "release")
	o := added(t, e, "https://modrinth.com/mod/oldmod/version/old-1204")
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET incompatible_for = '26.3', enabled = 0 WHERE id IN (?, ?)`, m.ID, o.ID)
	check(t, e)
	if u := entry(t, e, m.ID).Update; u == nil || u.VersionID != "sod-263" {
		t.Fatalf("sodium update = %+v", u)
	}
	if u := entry(t, e, o.ID).Update; u != nil {
		t.Fatalf("oldmod update = %+v", u)
	}
}

func TestSummaryCountsUpdatesNotLocked(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	w := added(t, e, "waystones")
	pinTo(t, e, w.ID, "waystones", "ways-old", "release")
	l := added(t, e, "https://modrinth.com/mod/lithium/version/lit-262")
	if !l.Fixed {
		t.Fatalf("lithium not locked: %+v", l)
	}
	check(t, e)
	if u := entry(t, e, l.ID).Update; u == nil {
		t.Fatal("a locked mod still shows its update in the list")
	}
	if v := e.state(t, "survie"); v.Mods == nil || v.Mods.Updates != 1 {
		t.Fatalf("summary = %+v", v.Mods)
	}
}

func TestCheckJarIDs(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	_, _ = e.svc.DB.Exec(`INSERT INTO jar_ids(server_id, sha1, source, project_id, version_id, checked_at) VALUES ('survie', 'abc', 'modrinth', 'gvQqBUqZ', 'lit-262', 'x')`)
	check(t, e)
	var up string
	_ = e.svc.DB.QueryRow(`SELECT update_version_id FROM jar_ids WHERE sha1 = 'abc'`).Scan(&up)
	if up != "lit-263" {
		t.Fatalf("jar update = %q", up)
	}
}

func TestPackNewVersion(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "lightpack", Version: "vRel0001"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	check(t, e)
	if v := e.state(t, "survie"); v.Mods == nil || v.Mods.Pack == nil || v.Mods.Pack.NewVersion != "2.0" {
		t.Fatalf("summary = %+v", v.Mods)
	}
}

func TestCheckSkipsAProjectThatIsGone(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	// Listed first, so it is checked first: its project was deleted.
	if _, err := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, label, enabled, added_at, kind, project_id, version_id, version_type)
		VALUES ('survie', 'modrinth', 'gone:gone-1', 'Gone', 1, '2026-06-01T00:00:00Z', 'entry', 'GONE0001', 'gone-1', 'release')`); err != nil {
		t.Fatal(err)
	}
	m := added(t, e, "waystones")
	pinTo(t, e, m.ID, "waystones", "ways-old", "release")
	if err := e.svc.CheckModUpdates(ctx(), "survie", false); err != nil {
		t.Fatalf("a deleted project fails the whole check: %v", err)
	}
	if u := entry(t, e, m.ID).Update; u == nil || u.VersionID != "ways-new" {
		t.Fatalf("update = %+v", u)
	}
}

func TestCheckWithARefusedCurseForgeKeyStillChecksModrinth(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "waystones")
	pinTo(t, e, m.ID, "waystones", "ways-old", "release")
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(cf.Close)
	e.svc.CurseForgeURL = cf.URL
	if err := e.svc.Config.Save(map[string]any{"curseforge.api_key": "refused"}); err != nil {
		t.Fatal(err)
	}
	putJar(t, e, "mystery.jar", fabricJar(t, "mystery", "Mystery", "")) // unknown to Modrinth: asked to CurseForge
	if err := e.svc.CheckModUpdates(ctx(), "survie", false); !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if u := entry(t, e, m.ID).Update; u == nil || u.VersionID != "ways-new" {
		t.Fatalf("update = %+v", u)
	}
}
