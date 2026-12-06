package servers_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"warden/internal/servers"
)

func fabricJar(t *testing.T, id, name, depends string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write([]byte(`{"id":"` + id + `","name":"` + name + `","version":"1.0","icon":"i.png","depends":{` + depends + `}}`))
	w, _ = zw.Create("i.png")
	_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nxxxx"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func putJar(t *testing.T, e *env, name string, b []byte) {
	t.Helper()
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func installed(t *testing.T, e *env) map[string]servers.InstalledMod {
	t.Helper()
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]servers.InstalledMod{}
	for _, m := range v.Installed {
		out[m.File] = m
	}
	return out
}

// moddedServer: chunky asked for, fabric-api pulled in as its dependency,
// "wardenmanual" copied by hand.
func moddedServer(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	fabric(t, e)
	if _, err := e.svc.AddMod(ctx(), "survie", ref(t, "chunky"), "Chunky"); err != nil {
		t.Fatal(err)
	}
	putJar(t, e, "Chunky-Fabric-1.5.66.jar", fabricJar(t, "chunky", "Chunky", `"fabric-api":"*","minecraft":"*"`))
	putJar(t, e, "fabric-api-0.150.0.jar", fabricJar(t, "fabric-api", "Fabric API", `"fabricloader":"*"`))
	putJar(t, e, "warden-manual.jar", fabricJar(t, "wardenmanual", "Warden Manual", ""))
	putJar(t, e, "broken.jar", []byte("not a zip"))
	return e
}

func TestInstalledOriginsAndDependents(t *testing.T) {
	e := moddedServer(t)
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil || v.Folder != "mods" || len(v.Entries) != 1 || len(v.Installed) != 4 {
		t.Fatalf("v = %+v err = %v", v, err)
	}
	got := installed(t, e)
	chunky, api, manual, broken := got["Chunky-Fabric-1.5.66.jar"], got["fabric-api-0.150.0.jar"], got["warden-manual.jar"], got["broken.jar"]
	if chunky.Origin != "entry" || chunky.EntryID != v.Entries[0].ID || chunky.Name != "Chunky" || !chunky.Enabled || !chunky.HasIcon {
		t.Fatalf("chunky = %+v", chunky)
	}
	if api.Origin != "dependency" || !slices.Equal(api.DependencyOf, []string{"Chunky"}) {
		t.Fatalf("fabric-api = %+v", api)
	}
	if manual.Origin != "manual" || manual.ID != "wardenmanual" {
		t.Fatalf("manual = %+v", manual)
	}
	if broken.Origin != "manual" || !broken.Unreadable {
		t.Fatalf("broken = %+v", broken)
	}
	icon, err := e.svc.ModIcon(ctx(), "survie", "Chunky-Fabric-1.5.66.jar")
	if err != nil || !bytes.HasPrefix(icon, []byte("\x89PNG")) {
		t.Fatalf("icon = %q err = %v", icon, err)
	}
	if _, err := e.svc.ModIcon(ctx(), "survie", "warden-manual.jar/../x"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("bad name: %v", err)
	}
}

func TestInstalledSkipsSymlinks(t *testing.T) {
	e := moddedServer(t)
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "mods")
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "x.jar")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.jar"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := installed(t, e)
	if _, ok := got["x.jar"]; ok {
		t.Fatal("symlink listed")
	}
	if _, ok := got["dir.jar"]; ok {
		t.Fatal("directory listed")
	}
	if err := e.svc.DeleteFile(ctx(), "survie", "x.jar"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("delete symlink: %v", err)
	}
	if _, err := os.Stat("/etc/passwd"); err != nil {
		t.Fatal(err)
	}
}

func TestManualFileDisableEnableDelete(t *testing.T) {
	e := moddedServer(t)
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "mods")
	if err := e.svc.SetFileEnabled(ctx(), "survie", "warden-manual.jar", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "warden-manual.jar.disabled")); err != nil {
		t.Fatal(err)
	}
	m := installed(t, e)["warden-manual.jar.disabled"]
	if m.Enabled || m.Origin != "manual" || m.Name != "Warden Manual" {
		t.Fatalf("disabled = %+v", m)
	}
	if v := e.state(t, "survie"); !slices.Contains(v.PendingChanges, "mods.Warden Manual") {
		t.Fatalf("pending = %v", v.PendingChanges)
	}
	if err := e.svc.SetFileEnabled(ctx(), "survie", "warden-manual.jar.disabled", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "warden-manual.jar")); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteFile(ctx(), "survie", "warden-manual.jar"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "warden-manual.jar")); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	for _, bad := range []string{"../warden.db", "mods/x.jar", ".", "", "readme.txt"} {
		if err := e.svc.DeleteFile(ctx(), "survie", bad); !errors.Is(err, servers.ErrNotFound) {
			t.Errorf("DeleteFile(%q) = %v", bad, err)
		}
	}
}

func TestImageFilesRefuseManualActions(t *testing.T) {
	e := moddedServer(t)
	for _, f := range []string{"Chunky-Fabric-1.5.66.jar", "fabric-api-0.150.0.jar"} {
		if err := e.svc.SetFileEnabled(ctx(), "survie", f, false); !errors.Is(err, servers.ErrNotManual) {
			t.Errorf("disable %s: %v", f, err)
		}
		if err := e.svc.DeleteFile(ctx(), "survie", f); !errors.Is(err, servers.ErrNotManual) {
			t.Errorf("delete %s: %v", f, err)
		}
	}
}

func TestDisableEntryLeavesManualJars(t *testing.T) {
	e := moddedServer(t)
	v, _ := e.svc.Mods(ctx(), "survie")
	if err := e.svc.SetModEnabled(ctx(), "survie", v.Entries[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveMod(ctx(), "survie", v.Entries[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := installed(t, e); len(got) != 4 {
		t.Fatalf("files touched: %v", got)
	}
}

func TestPendingCountsSinceLastStart(t *testing.T) {
	e := moddedServer(t)
	// chunky was asked for after the container started: not in it yet.
	if v, _ := e.svc.Mods(ctx(), "survie"); v.Pending != 1 || v.LastStart != nil {
		t.Fatalf("before a healthy start: pending=%d lastStart=%v", v.Pending, v.LastStart)
	}
	_ = e.svc.Restart(ctx(), "survie")
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	e.svc.Observe(ctx(), "survie")
	v, _ := e.svc.Mods(ctx(), "survie")
	if v.Pending != 0 || v.LastStart == nil {
		t.Fatalf("after restart: pending=%d lastStart=%v", v.Pending, v.LastStart)
	}
	time.Sleep(5 * time.Millisecond)
	_, _ = e.svc.AddMod(ctx(), "survie", ref(t, "lithium"), "")
	if v, _ := e.svc.Mods(ctx(), "survie"); v.Pending != 1 {
		t.Fatalf("after adding: pending=%d", v.Pending)
	}
}

// An add-on whose file name starts with an entry's slug is not that entry:
// "sodium-extra" next to "sodium", "create-*" add-ons next to "create".
func TestInstalledAddOnsAreNotTheirParentEntry(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	for _, r := range []string{"sodium", "create"} {
		if _, err := e.svc.AddMod(ctx(), "survie", ref(t, r), ""); err != nil {
			t.Fatal(err)
		}
	}
	putJar(t, e, "sodium-extra-fabric-0.6.jar", fabricJar(t, "sodium-extra", "Sodium Extra", `"sodium":"*"`))
	putJar(t, e, "sodium-fabric-0.6.1+mc26.3.jar", fabricJar(t, "sodium", "Sodium", ""))
	putJar(t, e, "create-enchantment-industry-2.0.jar", fabricJar(t, "create_enchantment_industry", "Create EI", ""))
	putJar(t, e, "create-fabric-6.0.jar", fabricJar(t, "create", "Create", ""))
	putJar(t, e, "noid-1.0.jar", []byte("not a zip"))
	got := installed(t, e)
	if m := got["sodium-fabric-0.6.1+mc26.3.jar"]; m.Origin != "entry" {
		t.Fatalf("sodium = %+v", m)
	}
	if m := got["create-fabric-6.0.jar"]; m.Origin != "entry" {
		t.Fatalf("create = %+v", m)
	}
	if m := got["sodium-extra-fabric-0.6.jar"]; m.Origin != "manual" || m.EntryID != 0 {
		t.Fatalf("sodium-extra = %+v", m)
	}
	if m := got["create-enchantment-industry-2.0.jar"]; m.Origin != "manual" || m.EntryID != 0 {
		t.Fatalf("create add-on = %+v", m)
	}
	// Disabling sodium names Sodium Extra, which needs it.
	if m := got["sodium-fabric-0.6.1+mc26.3.jar"]; !slices.Equal(m.DependencyOf, []string{"Sodium Extra"}) {
		t.Fatalf("sodium dependents = %+v", m.DependencyOf)
	}
}

// A jar without readable metadata still finds its entry by its file name.
func TestInstalledUnreadableJarMatchesByFileName(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	if _, err := e.svc.AddMod(ctx(), "survie", ref(t, "lithium"), ""); err != nil {
		t.Fatal(err)
	}
	putJar(t, e, "lithium-fabric-mc26.3-0.26.4.jar", []byte("not a zip"))
	putJar(t, e, "lithiumextra-1.0.jar", []byte("not a zip"))
	got := installed(t, e)
	if m := got["lithium-fabric-mc26.3-0.26.4.jar"]; m.Origin != "entry" {
		t.Fatalf("lithium = %+v", m)
	}
	if m := got["lithiumextra-1.0.jar"]; m.Origin != "manual" {
		t.Fatalf("lithiumextra = %+v", m)
	}
}
