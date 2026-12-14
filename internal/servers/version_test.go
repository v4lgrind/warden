package servers_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"warden/internal/mcversions"
	"warden/internal/servers"
)

// versionsEnv: a catalog with 26.3, 26.2 (Java 25) and 1.20.4 (Java 17),
// and a running Fabric 26.2 server "survie" asking for sodium.
func versionsEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mc/game/version_manifest_v2.json":
			_, _ = fmt.Fprintf(w, `{"latest":{"release":"26.3","snapshot":"26.3"},"versions":[
				{"id":"26.3","type":"release","url":"%[1]s/v/25.json","releaseTime":"2026-09-15T10:00:00Z"},
				{"id":"26.2","type":"release","url":"%[1]s/v/25.json","releaseTime":"2026-06-15T10:00:00Z"},
				{"id":"1.20.4","type":"release","url":"%[1]s/v/17.json","releaseTime":"2023-12-07T10:00:00Z"}]}`, srv.URL)
		case "/v/25.json":
			_, _ = fmt.Fprint(w, `{"javaVersion":{"majorVersion":25}}`)
		case "/v/17.json":
			_, _ = fmt.Fprint(w, `{"javaVersion":{"majorVersion":17}}`)
		case "/fabric":
			_, _ = fmt.Fprint(w, `[{"version":"26.3","stable":true},{"version":"26.2","stable":true},{"version":"1.20.4","stable":true}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e.svc.Catalog = &mcversions.Catalog{BaseURL: srv.URL, HTTP: srv.Client(), FabricURL: srv.URL + "/fabric",
		PaperURL: srv.URL + "/none", NeoForgeURL: srv.URL + "/none"}
	in := valid()
	in.Type, in.Version = "fabric", "26.2"
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	world(t, e, "survie")
	if _, err := e.svc.AddMod(ctx(), "survie", ref(t, "sodium"), "Sodium"); err != nil {
		t.Fatal(err)
	}
	return e
}

func target(mc string) servers.VersionTarget { return servers.VersionTarget{MCVersion: mc} }

func TestPreviewListsFixedAndManualMods(t *testing.T) {
	e := versionsEnv(t)
	_, _ = e.svc.AddMod(ctx(), "survie", ref(t, "https://modrinth.com/mod/lithium/version/AbCd1234"), "Lithium")
	putJar(t, e, "warden-manual.jar", fabricJar(t, "wardenmanual", "Warden Manual", ""))
	p, err := e.svc.PreviewVersion(ctx(), "survie", target("26.3"))
	if err != nil {
		t.Fatal(err)
	}
	if p.From != "26.2" || p.To != "26.3" || p.Downgrade || !slices.Equal(p.FixedMods, []string{"Lithium"}) ||
		!slices.Equal(p.ManualMods, []string{"Warden Manual"}) || p.RollbackTo != "" {
		t.Fatalf("preview = %+v", p)
	}
	for _, bad := range []struct{ v, code string }{{"26.2", "version_same"}, {"9.9", "version_unknown"}, {"", "version_unknown"}} {
		if _, err := e.svc.PreviewVersion(ctx(), "survie", target(bad.v)); fieldErr(t, err).Code != bad.code {
			t.Errorf("%q: %v", bad.v, err)
		}
	}
}

func TestChangeVersionBacksUpAndRecreates(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	var kind string
	if err := e.svc.DB.QueryRow(`SELECT kind FROM backups WHERE server_id = 'survie' ORDER BY id DESC LIMIT 1`).Scan(&kind); err != nil || kind != "upgrade" {
		t.Fatalf("backup kind = %q, %v", kind, err)
	}
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	// Task 13 re-pins mods on a version change; here sodium only has to stay listed.
	if v.MCVersion != "26.3" || c.Spec.Env["VERSION"] != "26.3" || !c.State.Running || !strings.HasPrefix(c.Spec.Env["MODRINTH_PROJECTS"], "sodium:") {
		t.Fatalf("version=%s env=%v running=%v", v.MCVersion, c.Spec.Env, c.State.Running)
	}
	if v.VersionChange == nil || v.VersionChange.From != "26.2" || v.VersionChange.To != "26.3" {
		t.Fatalf("versionChange = %+v", v.VersionChange)
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'version_changed'`).Scan(&n)
	if n != 1 {
		t.Fatalf("version_changed events = %d", n)
	}
	// A version that needs another Java image gets it.
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.ChangeVersion(ctx(), "survie", target("1.20.4")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if c, _ := e.eng.Container("warden-survie"); !strings.HasSuffix(c.Spec.Image, ":java17") || c.Spec.Env["VERSION"] != "1.20.4" {
		t.Fatalf("image=%s env=%v", c.Spec.Image, c.Spec.Env)
	}
}

func TestChangeVersionFailureLeavesServerAsBefore(t *testing.T) {
	e := versionsEnv(t)
	c0, _ := e.eng.Container("warden-survie")
	var calls atomic.Int32
	// Enough room when asked first, a full disk once the server is stopped.
	e.svc.DiskUsage = func(string) (uint64, uint64, error) {
		if calls.Add(1) == 1 {
			return 1 << 40, 1 << 40, nil
		}
		return 10, 1 << 40, nil
	}
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	if v.MCVersion != "26.2" || c.Spec.Image != c0.Spec.Image || !c.State.Running || v.VersionChange != nil {
		t.Fatalf("version=%s image=%s running=%v change=%+v", v.MCVersion, c.Spec.Image, c.State.Running, v.VersionChange)
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) != 1 {
		t.Fatalf("mods = %+v", list)
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'version_failed'`).Scan(&details)
	if !strings.Contains(details, `"reason":"disk_full"`) {
		t.Fatalf("version_failed = %q", details)
	}
	// Refused up front when the disk is already full: nothing stops.
	e.eng.SetHealth("warden-survie", "healthy")
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 10, 1 << 40, nil }
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); !errors.Is(err, servers.ErrDiskFull) {
		t.Fatalf("err = %v", err)
	}
}

func TestRollbackRestoresWorldVersionAndMods(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	// Played on 26.3: the world changed and sodium was removed.
	marker := filepath.Join(e.dataDir, "servers", "survie", "data", "world", "played-on-26.3")
	_ = os.WriteFile(marker, []byte("x"), 0o644)
	list, _ := e.svc.ModEntries(ctx(), "survie")
	_ = e.svc.RemoveMod(ctx(), "survie", list[0].ID)
	if p, _ := e.svc.PreviewVersion(ctx(), "survie", target("26.2")); !p.Downgrade || p.RollbackTo != "26.2" {
		t.Fatalf("preview back = %+v", p)
	}
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	if v.MCVersion != "26.2" || c.Spec.Env["VERSION"] != "26.2" || !c.State.Running || c.Spec.Env["MODRINTH_PROJECTS"] != "sodium:sod-262" {
		t.Fatalf("version=%s env=%v running=%v", v.MCVersion, c.Spec.Env, c.State.Running)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("world not restored: %v", err)
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) != 1 || list[0].Ref != "sodium:sod-262" {
		t.Fatalf("mods = %+v", list)
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'version_rolled_back'`).Scan(&n)
	if n != 1 || v.VersionChange != nil {
		t.Fatalf("rolled_back events=%d change=%+v", n, v.VersionChange)
	}
}

func TestRollbackOnlyLastChange(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.Rollback(ctx(), "survie"); !errors.Is(err, servers.ErrNoVersionChange) {
		t.Fatalf("no change yet: %v", err)
	}
	for _, v := range []string{"26.3", "1.20.4"} {
		if err := e.svc.ChangeVersion(ctx(), "survie", target(v)); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		e.eng.SetHealth("warden-survie", "healthy")
	}
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.MCVersion != "26.3" {
		t.Fatalf("after rollback: %s", v.MCVersion)
	}
	if err := e.svc.Rollback(ctx(), "survie"); !errors.Is(err, servers.ErrNoVersionChange) {
		t.Fatalf("second rollback: %v", err)
	}
}

// imageFailed leaves survie as the supervisor does after an image failure:
// container exited, cause recorded, still wanted running.
func imageFailed(t *testing.T, e *env) {
	t.Helper()
	e.eng.Exit("warden-survie", 2)
	if _, err := e.svc.DB.Exec(`UPDATE servers SET last_error = 'image:no_compatible_version' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackAfterImageFailureRelaunches(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	imageFailed(t, e)
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	if v.MCVersion != "26.2" || !c.State.Running || v.ImageFailure != nil || v.Crash != "" {
		t.Fatalf("version=%s running=%v image=%+v crash=%q", v.MCVersion, c.State.Running, v.ImageFailure, v.Crash)
	}
}

func TestChangeVersionAfterImageFailureRelaunches(t *testing.T) {
	e := versionsEnv(t)
	imageFailed(t, e)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	if v.MCVersion != "26.3" || !c.State.Running || v.ImageFailure != nil || v.Crash != "" {
		t.Fatalf("version=%s running=%v image=%+v crash=%q", v.MCVersion, c.State.Running, v.ImageFailure, v.Crash)
	}
}

func TestChangeVersionOfStoppedServerStaysStopped(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if c, _ := e.eng.Container("warden-survie"); c.State.Running {
		t.Fatal("a server the admin stopped was started by a version change")
	}
}

func TestChangeVersionPullFailureLeavesServerAsBefore(t *testing.T) {
	e := versionsEnv(t)
	c0, _ := e.eng.Container("warden-survie")
	e.eng.PullErr = errors.New("no network")
	if err := e.svc.ChangeVersion(ctx(), "survie", target("1.20.4")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	c, _ := e.eng.Container("warden-survie")
	if v.MCVersion != "26.2" || c.Spec.Image != c0.Spec.Image || !c.State.Running || v.VersionChange != nil {
		t.Fatalf("version=%s image=%s running=%v change=%+v", v.MCVersion, c.Spec.Image, c.State.Running, v.VersionChange)
	}
	if e.eng.CallCount("stop warden-survie") != 0 {
		t.Fatal("stopped the server although the new image could not be pulled")
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'version_failed'`).Scan(&n)
	var backups int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM backups WHERE kind = 'upgrade'`).Scan(&backups)
	if n != 1 || backups != 0 {
		t.Fatalf("version_failed=%d upgrade backups=%d", n, backups)
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'version_failed'`).Scan(&details)
	if !strings.Contains(details, `"reason":"image_pull_failed"`) {
		t.Fatalf("version_failed = %q", details)
	}
}

// Once its "upgrade" backup is deleted, a version change cannot be undone:
// "Revenir à" is no longer offered (and the preview does not suggest it).
func TestNoRollbackOnceItsBackupIsDeleted(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	if v.VersionChange == nil {
		t.Fatal("no version change")
	}
	if err := e.svc.DeleteBackup(ctx(), "survie", v.VersionChange.BackupID); err != nil {
		t.Fatal(err)
	}
	if v := e.state(t, "survie"); v.VersionChange != nil {
		t.Fatalf("still offered: %+v", v.VersionChange)
	}
	if p, _ := e.svc.PreviewVersion(ctx(), "survie", target("26.2")); p.RollbackTo != "" {
		t.Fatalf("preview suggests %q", p.RollbackTo)
	}
	if err := e.svc.Rollback(ctx(), "survie"); !errors.Is(err, servers.ErrNoVersionChange) {
		t.Fatalf("rollback: %v", err)
	}
}

// A deleted server takes its mods and version history with it: a new server
// with the same name (same id) starts clean.
func TestDeleteForgetsModsAndVersionHistory(t *testing.T) {
	e := versionsEnv(t)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) == 0 {
		t.Fatal("no mod to forget")
	}
	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	for _, table := range []string{"mod_entries", "version_changes"} {
		var n int
		_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE server_id = 'survie'`).Scan(&n)
		if n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
}

func TestModEntryRoundTrip(t *testing.T) {
	e := versionsEnv(t)
	list, _ := e.svc.ModEntries(ctx(), "survie")
	id := list[0].ID
	if _, err := e.svc.DB.Exec(`UPDATE mod_entries SET project_id = 'AANobbMI', version_id = 'WpLMZKBh', version_label = '0.9.4',
		version_type = 'beta', incompatible_for = '26.4', update_version_id = 'NEW', update_label = '0.9.5', update_date = '2026-12-01T00:00:00Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	res, _ := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, kind, version_id, added_at) VALUES ('survie', 'modrinth', 'fabric-api:X', 'dependency', 'X', '2026-01-01T00:00:00Z')`)
	dep, _ := res.LastInsertId()
	_, _ = e.svc.DB.Exec(`INSERT INTO mod_requires(dependency_id, entry_id) VALUES (?, ?)`, dep, id)
	list, err := e.svc.ModEntries(ctx(), "survie")
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	m, d := list[0], list[1]
	if m.Kind != "entry" || m.ProjectID != "AANobbMI" || m.VersionID != "WpLMZKBh" || m.VersionLabel != "0.9.4" || m.VersionType != "beta" ||
		m.IncompatibleFor != "26.4" || m.Update == nil || m.Update.VersionID != "NEW" || m.Update.Label != "0.9.5" || m.Update.Date.IsZero() {
		t.Fatalf("entry = %+v", m)
	}
	if d.Kind != "dependency" || len(d.RequiredBy) != 1 || d.RequiredBy[0] != id || len(m.RequiredBy) != 0 {
		t.Fatalf("dep = %+v", d)
	}
}

func TestModsBeforeIncludesPins(t *testing.T) {
	e := versionsEnv(t)
	list, _ := e.svc.ModEntries(ctx(), "survie")
	id := list[0].ID
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET ref = 'sodium:OLD', version_id = 'OLD', version_label = '0.9.3' WHERE id = ?`, id)
	res, _ := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, kind, version_id, added_at) VALUES ('survie', 'modrinth', 'fabric-api:D', 'dependency', 'D', '2026-01-01T00:00:00Z')`)
	dep, _ := res.LastInsertId()
	_, _ = e.svc.DB.Exec(`INSERT INTO mod_requires(dependency_id, entry_id) VALUES (?, ?)`, dep, id)
	if err := e.svc.ChangeVersion(ctx(), "survie", target("26.3")); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	// After the change the pins moved and the dependency went away.
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET ref = 'sodium:NEW', version_id = 'NEW' WHERE id = ?`, id)
	_, _ = e.svc.DB.Exec(`DELETE FROM mod_requires`)
	_, _ = e.svc.DB.Exec(`DELETE FROM mod_entries WHERE id = ?`, dep)
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	list, _ = e.svc.ModEntries(ctx(), "survie")
	if len(list) != 2 || list[0].VersionID != "OLD" || list[0].VersionLabel != "0.9.3" || list[0].Ref != "sodium:OLD" ||
		list[1].Kind != "dependency" || len(list[1].RequiredBy) != 1 || list[1].RequiredBy[0] != list[0].ID {
		t.Fatalf("restored = %+v", list)
	}
}

func TestDeleteAndRemoveForgetPins(t *testing.T) {
	e := versionsEnv(t)
	list, _ := e.svc.ModEntries(ctx(), "survie")
	id := list[0].ID
	res, _ := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, kind, added_at) VALUES ('survie', 'modrinth', 'fabric-api:D', 'dependency', 'x')`)
	dep, _ := res.LastInsertId()
	_, _ = e.svc.DB.Exec(`INSERT INTO mod_requires(dependency_id, entry_id) VALUES (?, ?)`, dep, id)
	_, _ = e.svc.DB.Exec(`INSERT INTO jar_ids(server_id, sha1, checked_at) VALUES ('survie', 'abc', 'x')`)
	if err := e.svc.RemoveMod(ctx(), "survie", id); err != nil {
		t.Fatal(err)
	}
	count := func(q string) (n int) { _ = e.svc.DB.QueryRow(q).Scan(&n); return }
	if n := count(`SELECT COUNT(*) FROM mod_requires`); n != 0 {
		t.Fatalf("mod_requires after remove: %d", n)
	}
	e.svc.Wait()
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM jar_ids`) + count(`SELECT COUNT(*) FROM mod_entries`); n != 0 {
		t.Fatalf("rows left after delete: %d", n)
	}
}
