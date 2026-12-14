package servers_test

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"warden/internal/servers"
)

func modsPath(e *env, file string) string {
	return filepath.Join(e.dataDir, "servers", "survie", "data", "mods", file)
}

func TestManualJarRecognized(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	e.mods.jar(t, e, "lithium-by-hand.jar", "lit-262", fabricJar(t, "lithium", "Lithium", ""))
	if p := installed(t, e)["lithium-by-hand.jar"].Project; p != nil {
		t.Fatalf("recognised before any check: %+v", p)
	}
	check(t, e)
	m := installed(t, e)["lithium-by-hand.jar"]
	p := m.Project
	if m.Origin != "manual" || p == nil || p.Source != "modrinth" || p.ProjectID != "gvQqBUqZ" || p.Title != "Lithium" ||
		p.VersionLabel != "0.15.0" || p.Linked || p.Update == nil || p.Update.VersionID != "lit-263" {
		t.Fatalf("jar = %+v, project = %+v", m, p)
	}
}

func TestLinkJarThenUnlink(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	putJar(t, e, "mystery.jar", fabricJar(t, "mystery", "Mystery", ""))
	if err := e.svc.LinkJar(ctx(), "survie", "mystery.jar", "modrinth", "lithium"); err != nil {
		t.Fatal(err)
	}
	p := installed(t, e)["mystery.jar"].Project
	if p == nil || !p.Linked || p.ProjectID != "gvQqBUqZ" || p.Title != "Lithium" || p.VersionLabel != "" {
		t.Fatalf("linked = %+v", p)
	}
	check(t, e)
	if p := installed(t, e)["mystery.jar"].Project; p == nil || p.Update == nil || p.Update.VersionID != "lit-263" {
		t.Fatalf("after check = %+v", p)
	}
	if err := e.svc.UnlinkJar(ctx(), "survie", "mystery.jar"); err != nil {
		t.Fatal(err)
	}
	if p := installed(t, e)["mystery.jar"].Project; p != nil {
		t.Fatalf("still linked: %+v", p)
	}
	if err := e.svc.LinkJar(ctx(), "survie", "nope.jar", "modrinth", "lithium"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("unknown file: %v", err)
	}
}

func TestAdoptJarDisablesFileAndAddsEntry(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	content := fabricJar(t, "lithium", "Lithium", "")
	e.mods.jar(t, e, "lithium-by-hand.jar", "lit-262", content)
	check(t, e)
	if err := e.svc.AdoptJar(ctx(), "survie", "lithium-by-hand.jar"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(modsPath(e, "lithium-by-hand.jar")); !os.IsNotExist(err) {
		t.Fatalf("jar still enabled: %v", err)
	}
	if b, err := os.ReadFile(modsPath(e, "lithium-by-hand.jar.disabled")); err != nil || !bytes.Equal(b, content) {
		t.Fatalf("disabled jar: %v", err)
	}
	if m := entriesByRef(t, e)["lithium:lit-263"]; m.Kind != "entry" || m.VersionID != "lit-263" {
		t.Fatalf("entries = %+v", entriesByRef(t, e))
	}
}

func TestAdoptUnknownJarRefused(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	putJar(t, e, "mystery.jar", fabricJar(t, "mystery", "Mystery", ""))
	check(t, e)
	if err := e.svc.AdoptJar(ctx(), "survie", "mystery.jar"); !errors.Is(err, servers.ErrNotRecognized) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(modsPath(e, "mystery.jar")); err != nil {
		t.Fatalf("jar touched: %v", err)
	}
}

func TestPackJarsNeverGetProject(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "lightpack"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	content := fabricJar(t, "lithium", "Lithium", "")
	putJar(t, e, "lithium.jar", content)
	_, _ = e.svc.DB.Exec(`INSERT INTO jar_ids(server_id, sha1, source, project_id, version_id, title, checked_at)
		SELECT 'survie', ?, 'modrinth', 'gvQqBUqZ', 'lit-262', 'Lithium', 'x'`, sha1hex(content))
	if m := installed(t, e)["lithium.jar"]; m.Origin != "pack" || m.Project != nil {
		t.Fatalf("pack jar = %+v", m)
	}
}

func TestInstalledDiffersFromPin(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	m := added(t, e, "lithium")
	putJar(t, e, "lithium-0.15.0.jar", fabricJar(t, "lithium", "Lithium", ""))
	j := installed(t, e)["lithium-0.15.0.jar"]
	if j.Origin != "entry" || j.EntryID != m.ID || j.Pinned != "0.15.2" || !j.PinDiffers {
		t.Fatalf("jar = %+v", j)
	}
	putJar(t, e, m.FileName, fabricJar(t, "lithium", "Lithium", ""))
	_ = os.Remove(modsPath(e, "lithium-0.15.0.jar"))
	if j := installed(t, e)[m.FileName]; j.PinDiffers {
		t.Fatalf("same file reported different: %+v", j)
	}
}

func sha1hex(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

func TestDependencyRowsJarsAreDependencies(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	w := added(t, e, "waystones")
	putJar(t, e, "waystones.jar", fabricJar(t, "waystones", "Waystones", `"balm":"*","fabric-api":"*"`))
	putJar(t, e, "balm.jar", fabricJar(t, "balm", "Balm", ""))
	putJar(t, e, "fabric-api.jar", fabricJar(t, "fabric-api", "Fabric API", ""))
	got := installed(t, e)
	if got["waystones.jar"].Origin != "entry" || got["waystones.jar"].EntryID != w.ID {
		t.Fatalf("waystones = %+v", got["waystones.jar"])
	}
	for _, f := range []string{"balm.jar", "fabric-api.jar"} {
		if m := got[f]; m.Origin != "dependency" || m.EntryID == 0 || len(m.DependencyOf) != 1 {
			t.Fatalf("%s = %+v", f, m)
		}
	}
}

// A jar copied by hand and handed over to Warden is renamed .disabled: it
// stays with the jars added by hand, not next to the entry that replaced it.
func TestDisabledHandJarOfAnEntryStaysManual(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	w := added(t, e, "waystones")
	putJar(t, e, "waystones.jar", fabricJar(t, "waystones", "Waystones", ""))
	putJar(t, e, "Waystones-old.jar.disabled", fabricJar(t, "waystones", "Waystones", ""))
	got := installed(t, e)
	if got["waystones.jar"].Origin != "entry" || got["waystones.jar"].EntryID != w.ID {
		t.Fatalf("waystones = %+v", got["waystones.jar"])
	}
	if m := got["Waystones-old.jar.disabled"]; m.Origin != "manual" || m.EntryID != 0 || m.Pinned != "" {
		t.Fatalf("old jar = %+v", m)
	}
}
