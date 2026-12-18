package servers_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"warden/internal/curseforge"
	"warden/internal/servers"
)

func zipFiles(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func modsDir(e *env) string { return filepath.Join(e.dataDir, "servers", "survie", "data", "mods") }

func TestImportJar(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	got, err := e.svc.ImportMod(ctx(), "survie", "Mine.jar", bytes.NewReader(fabricJar(t, "mine", "Mine", "")))
	if err != nil || len(got) != 1 || got[0].File != "Mine.jar" || got[0].Folder != "mods" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(modsDir(e), "Mine.jar")); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil || origin(t, v, "Mine.jar") != "manual" {
		t.Fatalf("view: %+v %v", v.Installed, err)
	}
	var audits int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'server.mods' AND target = 'survie'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit rows = %d", audits)
	}
	// Nothing is overwritten.
	if _, err := e.svc.ImportMod(ctx(), "survie", "Mine.jar", bytes.NewReader(fabricJar(t, "other", "Other", ""))); fieldErr(t, err).Code != "mod_file_exists" {
		t.Fatalf("same name: %v", err)
	}
}

func TestImportRefused(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	for _, c := range []struct {
		name string
		body []byte
		code string
	}{
		{"evil.exe", fabricJar(t, "x", "X", ""), "mod_file_invalid"},
		{"notamod.jar", []byte("not a zip at all"), "mod_file_invalid"},
		{".hidden.jar", fabricJar(t, "x", "X", ""), "mod_file_invalid"},
		{"docs.zip", zipFiles(t, map[string][]byte{"readme.txt": []byte("hi")}), "mod_zip_empty"},
		{"bad.zip", zipFiles(t, map[string][]byte{"a.jar": []byte("not a jar")}), "mod_file_invalid"},
	} {
		if _, err := e.svc.ImportMod(ctx(), "survie", c.name, bytes.NewReader(c.body)); fieldErr(t, err).Code != c.code {
			t.Errorf("%s: %v, want %s", c.name, err, c.code)
		}
	}
	many := map[string][]byte{}
	for i := range 101 {
		many[fmt.Sprintf("m%03d.jar", i)] = fabricJar(t, fmt.Sprintf("m%d", i), "M", "")
	}
	if _, err := e.svc.ImportMod(ctx(), "survie", "many.zip", bytes.NewReader(zipFiles(t, many))); fieldErr(t, err).Code != "mod_file_too_large" {
		t.Errorf("101 jars: %v", err)
	}
	forgeJar := zipFiles(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"x\"\nversion=\"1\"\n")})
	if _, err := e.svc.ImportMod(ctx(), "survie", "forge.jar", bytes.NewReader(forgeJar)); fieldErr(t, err).Code != "mod_wrong_loader" {
		t.Errorf("forge mod on fabric: %v", err)
	}
	if _, err := e.svc.ImportMod(ctx(), "survie", "twice.zip", bytes.NewReader(zipFiles(t, map[string][]byte{
		"a/x.jar": fabricJar(t, "x", "X", ""), "b/x.jar": fabricJar(t, "y", "Y", "")}))); fieldErr(t, err).Code != "mod_file_exists" {
		t.Errorf("same name twice in a zip: %v", err)
	}
	entries := map[string][]byte{"m.jar": fabricJar(t, "m", "M", "")}
	for i := range 10001 {
		entries[fmt.Sprintf("x/%d.txt", i)] = nil
	}
	if _, err := e.svc.ImportMod(ctx(), "survie", "crowded.zip", bytes.NewReader(zipFiles(t, entries))); fieldErr(t, err).Code != "mod_file_too_large" {
		t.Errorf("10,002 entries: %v", err)
	}
	if entries, _ := os.ReadDir(modsDir(e)); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dataDir, "uploads")); len(entries) != 0 {
		t.Fatalf("left in uploads/: %v", entries)
	}
	// A disabled jar of that name is taken too.
	putJar(t, e, "Mine.jar.disabled", fabricJar(t, "mine", "Mine", ""))
	if _, err := e.svc.ImportMod(ctx(), "survie", "Mine.jar", bytes.NewReader(fabricJar(t, "mine2", "Mine 2", ""))); fieldErr(t, err).Code != "mod_file_exists" {
		t.Errorf("disabled jar there: %v", err)
	}
	e2 := newEnv(t)
	if _, err := e2.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e2.svc.Wait()
	if _, err := e2.svc.ImportMod(ctx(), "survie", "Mine.jar", bytes.NewReader(fabricJar(t, "mine", "Mine", ""))); !errors.Is(err, servers.ErrNotModdable) {
		t.Fatalf("vanilla: %v", err)
	}
}

// A zip's jars are taken out flat, wherever they sit in it; nothing else is.
func TestImportZip(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	body := zipFiles(t, map[string][]byte{
		"pack/a.jar":     fabricJar(t, "a", "A", ""),
		"b.jar":          fabricJar(t, "b", "B", ""),
		"../../evil.jar": fabricJar(t, "evil", "Evil", ""),
		"readme.txt":     []byte("hi"),
	})
	got, err := e.svc.ImportMod(ctx(), "survie", "bundle.zip", bytes.NewReader(body))
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v %v", got, err)
	}
	entries, _ := os.ReadDir(modsDir(e))
	var names []string
	for _, x := range entries {
		names = append(names, x.Name())
	}
	if len(names) != 3 || names[0] != "a.jar" || names[1] != "b.jar" || names[2] != "evil.jar" {
		t.Fatalf("mods/ = %v", names)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "evil.jar")); err == nil {
		t.Fatal("escaped the mods folder")
	}
}

// A jar that fills a hole of a CurseForge pack goes where the image looks for it, under the pack's file name.
func TestImportFillsPackHole(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	withCFKey(t, e, "test-key")
	jar := fabricJar(t, "subtle_effects", "Subtle Effects", "")
	fp, err := curseforge.Fingerprint(bytes.NewReader(jar))
	if err != nil {
		t.Fatal(err)
	}
	f.subtleFP.Store(fp)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.ImportMod(ctx(), "survie", "subtle-from-modrinth.jar", bytes.NewReader(jar))
	if err != nil || len(got) != 1 || got[0].Folder != "downloads" || got[0].File != "SubtleEffects-1.15.3.jar" || got[0].PackMod != "Subtle Effects" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie", "downloads", "SubtleEffects-1.15.3.jar")); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Subtle Effects"); m.Status != "ready" {
		t.Fatalf("subtle = %+v", m)
	}
}

// A pack mod already left out is no hole: its jar goes to mods/, where it runs.
func TestImportExcludedPackMod(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetPackExclusion(ctx(), "survie", "1023913", true); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.ImportMod(ctx(), "survie", "SubtleEffects-1.15.3.jar", bytes.NewReader(fabricJar(t, "subtle_effects", "Subtle Effects", "")))
	if err != nil || len(got) != 1 || got[0].Folder != "mods" {
		t.Fatalf("got %+v %v", got, err)
	}
}

// Two jars of a zip named like one hole: only the one with the pack's fingerprint fills it.
func TestImportZipTwoJarsOneHole(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	withCFKey(t, e, "test-key")
	jar := fabricJar(t, "subtle_effects", "Subtle Effects", "")
	fp, _ := curseforge.Fingerprint(bytes.NewReader(jar))
	f.subtleFP.Store(fp)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	body := zipFiles(t, map[string][]byte{"renamed.jar": jar, "SubtleEffects-1.15.3.jar": fabricJar(t, "subtle_effects", "Subtle Effects", `"x":"*"`)})
	got, err := e.svc.ImportMod(ctx(), "survie", "both.zip", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	folders := map[string]string{}
	for _, m := range got {
		folders[m.Folder] = m.File
	}
	if folders["downloads"] != "SubtleEffects-1.15.3.jar" || folders["mods"] != "SubtleEffects-1.15.3.jar" {
		t.Fatalf("got %+v", got)
	}
}

// A jar named like a pack file whose fingerprint is known, but different, is not taken for it.
func TestImportSameNameOtherFile(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.ImportMod(ctx(), "survie", "SubtleEffects-1.15.3.jar", bytes.NewReader(fabricJar(t, "other", "Other", "")))
	if err != nil || len(got) != 1 || got[0].Folder != "mods" {
		t.Fatalf("got %+v %v", got, err)
	}
}

// A zip's .JAR counts; a jar already there under another name is refused.
func TestImportUpperCaseAndDuplicate(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	jar := fabricJar(t, "big", "Big", "")
	got, err := e.svc.ImportMod(ctx(), "survie", "up.zip", bytes.NewReader(zipFiles(t, map[string][]byte{"Big.JAR": jar})))
	if err != nil || len(got) != 1 || got[0].File != "Big.jar" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := e.svc.ImportMod(ctx(), "survie", "Big-copy.jar", bytes.NewReader(jar)); fieldErr(t, err).Code != "mod_already_installed" {
		t.Fatalf("same jar again: %v", err)
	}
}

// The pack's own file goes in even when Warden cannot read it as a mod (an old
// Forge mod, a library): its fingerprint says what it is.
func TestImportUnreadablePackFile(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	withCFKey(t, e, "test-key")
	jar := zipFiles(t, map[string][]byte{"mcmod.info": []byte(`[{"modid":"subtle"}]`)})
	fp, _ := curseforge.Fingerprint(bytes.NewReader(jar))
	f.subtleFP.Store(fp)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.ImportMod(ctx(), "survie", "subtle.jar", bytes.NewReader(jar))
	if err != nil || len(got) != 1 || got[0].Folder != "downloads" {
		t.Fatalf("got %+v %v", got, err)
	}
	other := zipFiles(t, map[string][]byte{"mcmod.info": []byte(`[{"modid":"other"}]`)})
	if _, err := e.svc.ImportMod(ctx(), "survie", "other.jar", bytes.NewReader(other)); fieldErr(t, err).Code != "mod_file_invalid" {
		t.Fatalf("an unreadable jar that is no pack file: %v", err)
	}
}
