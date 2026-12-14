package servers_test

import (
	"errors"
	"slices"
	"testing"

	"warden/internal/modres"
	"warden/internal/servers"
)

func entriesByRef(t *testing.T, e *env) map[string]servers.ModEntry {
	t.Helper()
	list, err := e.svc.ModEntries(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]servers.ModEntry{}
	for _, m := range list {
		out[m.Ref] = m
	}
	return out
}

func countRows(t *testing.T, e *env, q string) (n int) {
	t.Helper()
	_ = e.svc.DB.QueryRow(q).Scan(&n)
	return n
}

func TestAddPinsExactVersionAndDeps(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m, err := e.svc.AddMod(ctx(), "survie", ref(t, "waystones"), "")
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != "entry" || m.Ref != "waystones:ways-new" || m.ProjectID != "WAYS0001" || m.VersionID != "ways-new" ||
		m.VersionLabel != "26.3.0.4" || m.VersionType != "release" || m.FileName != "waystones-26.3.0.4.jar" || m.Label != "Waystones" ||
		m.PageURL != "https://modrinth.com/mod/waystones" {
		t.Fatalf("entry = %+v", m)
	}
	got := entriesByRef(t, e)
	balm, fapi := got["balm:balm-new"], got["fabric-api:fapi-263"]
	if len(got) != 3 || balm.Kind != "dependency" || fapi.Kind != "dependency" || balm.Label != "Balm" ||
		!slices.Equal(balm.RequiredBy, []int64{m.ID}) || !slices.Equal(fapi.RequiredBy, []int64{m.ID}) {
		t.Fatalf("entries = %+v", got)
	}
	env, err := e.svc.ModEnvFor(ctx(), "survie")
	if err != nil || env["MODRINTH_PROJECTS"] != "waystones:ways-new,balm:balm-new,fabric-api:fapi-263" || env["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "none" {
		t.Fatalf("env = %v, %v", env, err)
	}
	// Asking again for the same mod changes nothing.
	again, err := e.svc.AddMod(ctx(), "survie", ref(t, "https://modrinth.com/mod/waystones"), "")
	if err != nil || again.ID != m.ID || countRows(t, e, `SELECT COUNT(*) FROM mod_entries`) != 3 {
		t.Fatalf("again = %+v, %v", again, err)
	}
}

func TestAddIsAtomicWhenADependencyFails(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	e.mods.setDown("BOOM0001")
	_, err := e.svc.AddMod(ctx(), "survie", ref(t, "broken"), "")
	if !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if n := countRows(t, e, `SELECT COUNT(*) FROM mod_entries`) + countRows(t, e, `SELECT COUNT(*) FROM mod_requires`); n != 0 {
		t.Fatalf("%d rows written", n)
	}
	if v := e.state(t, "survie"); v.NeedsRestart {
		t.Fatal("restart asked after a failed add")
	}
}

func TestAddNoCompatibleVersion(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	_, err := e.svc.AddMod(ctx(), "survie", ref(t, "oldmod"), "")
	var nc modres.ErrNoCompatible
	if !errors.As(err, &nc) || countRows(t, e, `SELECT COUNT(*) FROM mod_entries`) != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestAddCurseForgeWithoutKeyStaysUnpinned(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m, err := e.svc.AddMod(ctx(), "survie", ref(t, "curseforge:jei"), "JEI")
	if err != nil || m.VersionID != "" || m.Ref != "jei" || m.Kind != "entry" {
		t.Fatalf("m = %+v, %v", m, err)
	}
	if env, _ := e.svc.ModEnvFor(ctx(), "survie"); env["CURSEFORGE_FILES"] != "jei" {
		t.Fatalf("env = %v", env)
	}
}

func TestSharedDependencyKeptUntilLastUser(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	ways, err := e.svc.AddMod(ctx(), "survie", ref(t, "waystones"), "")
	if err != nil {
		t.Fatal(err)
	}
	trav, err := e.svc.AddMod(ctx(), "survie", ref(t, "travelers"), "")
	if err != nil {
		t.Fatal(err)
	}
	if b := entriesByRef(t, e)["balm:balm-new"]; !slices.Equal(b.RequiredBy, []int64{ways.ID, trav.ID}) || countRows(t, e, `SELECT COUNT(*) FROM mod_entries`) != 4 {
		t.Fatalf("balm = %+v", b)
	}
	if gone, err := e.svc.PreviewRemove(ctx(), "survie", ways.ID); err != nil || !slices.Equal(gone, []string{"Fabric API"}) {
		t.Fatalf("preview = %v, %v", gone, err)
	}
	if err := e.svc.RemoveMod(ctx(), "survie", ways.ID); err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	if len(got) != 2 || !slices.Equal(got["balm:balm-new"].RequiredBy, []int64{trav.ID}) {
		t.Fatalf("after first remove = %+v", got)
	}
	if gone, _ := e.svc.PreviewRemove(ctx(), "survie", trav.ID); !slices.Equal(gone, []string{"Balm"}) {
		t.Fatalf("preview = %v", gone)
	}
	if err := e.svc.RemoveMod(ctx(), "survie", trav.ID); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, e, `SELECT COUNT(*) FROM mod_entries`) + countRows(t, e, `SELECT COUNT(*) FROM mod_requires`); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

func TestPreviewRemoveListsOrphans(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	// Fabric API asked for by the user: it is an entry, never removed with waystones.
	if _, err := e.svc.AddMod(ctx(), "survie", ref(t, "fabric-api"), ""); err != nil {
		t.Fatal(err)
	}
	ways, err := e.svc.AddMod(ctx(), "survie", ref(t, "waystones"), "")
	if err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	if len(got) != 3 || got["fabric-api:fapi-263"].Kind != "entry" || !slices.Equal(got["fabric-api:fapi-263"].RequiredBy, []int64{ways.ID}) {
		t.Fatalf("entries = %+v", got)
	}
	if gone, err := e.svc.PreviewRemove(ctx(), "survie", ways.ID); err != nil || !slices.Equal(gone, []string{"Balm"}) {
		t.Fatalf("preview = %v, %v", gone, err)
	}
	if _, err := e.svc.PreviewRemove(ctx(), "survie", 9999); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("unknown entry: %v", err)
	}
}

func TestLockedLinkKeepsItsVersion(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	for _, link := range []string{"https://modrinth.com/mod/lithium/version/AbCd1234", "https://modrinth.com/mod/lithium/version/0.14.0"} {
		m, err := e.svc.AddMod(ctx(), "survie", ref(t, link), "")
		if err != nil || m.VersionID != "AbCd1234" || m.Ref != "lithium:AbCd1234" || !m.Fixed || m.VersionLabel != "0.14.0" {
			t.Fatalf("%s: m = %+v, %v", link, m, err)
		}
	}
	if n := countRows(t, e, `SELECT COUNT(*) FROM mod_entries`); n != 1 {
		t.Fatalf("%d entries", n)
	}
}
