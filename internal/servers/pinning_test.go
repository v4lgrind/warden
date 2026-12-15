package servers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"warden/internal/servers"
)

// legacyEntry adds a mod as Warden did before J6: no pinned version.
func legacyEntry(t *testing.T, e *env, source, ref string) int64 {
	t.Helper()
	res, err := e.svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, label, enabled, added_at) VALUES ('survie', ?, ?, '', 1, '2026-06-01T00:00:00Z')`, source, ref)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.DB.Exec(`UPDATE servers SET mod_sources = 'modrinth,curseforge', mods_pinned = 0`)
	id, _ := res.LastInsertId()
	return id
}

func pinned(t *testing.T, e *env) bool {
	t.Helper()
	var p bool
	_ = e.svc.DB.QueryRow(`SELECT mods_pinned FROM servers WHERE id = 'survie'`).Scan(&p)
	return p
}

// runningWaystones: waystones asked for before J6; the image installed older
// versions of it and of balm than the newest ones.
func runningWaystones(t *testing.T) (*env, int64) {
	t.Helper()
	e := newEnv(t)
	fabric(t, e)
	id := legacyEntry(t, e, "modrinth", "waystones")
	e.mods.jar(t, e, "waystones-fabric-26.3.0.2.jar", "ways-old", fabricJar(t, "waystones", "Waystones", `"balm":"*","fabric-api":"*"`))
	e.mods.jar(t, e, "balm-fabric-26.3.0.1.jar", "balm-old", fabricJar(t, "balm", "Balm", `"fabric-api":"*"`))
	e.mods.jar(t, e, "fabric-api-0.140.0.jar", "fapi-263", fabricJar(t, "fabric-api", "Fabric API", ""))
	return e, id
}

func TestPinKeepsRunningVersions(t *testing.T) {
	e, id := runningWaystones(t)
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	ways, balm, fapi := got["waystones:ways-old"], got["balm:balm-old"], got["fabric-api:fapi-263"]
	if len(got) != 3 || ways.ID != id || ways.Kind != "entry" || ways.VersionID != "ways-old" || balm.Kind != "dependency" || fapi.Kind != "dependency" {
		t.Fatalf("entries = %+v", got)
	}
	if !slices.Equal(balm.RequiredBy, []int64{id}) || !slices.Equal(fapi.RequiredBy, []int64{id}) {
		t.Fatalf("links: balm %v, fabric-api %v", balm.RequiredBy, fapi.RequiredBy)
	}
	env, _ := e.svc.ModEnvFor(ctx(), "survie")
	if env["MODRINTH_PROJECTS"] != "waystones:ways-old,balm:balm-old,fabric-api:fapi-263" || env["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "none" {
		t.Fatalf("env = %v", env)
	}
	if !pinned(t, e) {
		t.Fatal("mods_pinned not set")
	}
	if v := e.state(t, "survie"); v.NeedsRestart {
		t.Fatal("pinning the running versions asks for a restart")
	}
}

func TestPinNeverStartedResolves(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	legacyEntry(t, e, "modrinth", "waystones")
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	if len(got) != 3 || got["waystones:ways-new"].Kind != "entry" || got["balm:balm-new"].Kind != "dependency" || !pinned(t, e) {
		t.Fatalf("entries = %+v", got)
	}
}

func TestPinIdempotent(t *testing.T) {
	e, _ := runningWaystones(t)
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	before, calls := entriesByRef(t, e), e.mods.calls.Load()
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	if after := entriesByRef(t, e); len(after) != len(before) || e.mods.calls.Load() != calls {
		t.Fatalf("second pass changed things: %d → %d entries, %d → %d calls", len(before), len(after), calls, e.mods.calls.Load())
	}
}

func TestPinWithoutCFKeyLeavesCurseForge(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	legacyEntry(t, e, "modrinth", "sodium")
	legacyEntry(t, e, "curseforge", "jei")
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	got := entriesByRef(t, e)
	if got["sodium:sod-263"].VersionID != "sod-263" || got["jei"].VersionID != "" || pinned(t, e) {
		t.Fatalf("entries = %+v, pinned = %v", got, pinned(t, e))
	}
	env, _ := e.svc.ModEnvFor(ctx(), "survie")
	if env["CURSEFORGE_FILES"] != "jei" || env["MODRINTH_PROJECTS"] != "sodium:sod-263" {
		t.Fatalf("env = %v", env)
	}
}

func TestPinLeavesEnvUntilDone(t *testing.T) {
	e, _ := runningWaystones(t)
	before, _ := e.svc.ModEnvFor(ctx(), "survie")
	if before["MODRINTH_PROJECTS"] != "waystones" || before["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "required" {
		t.Fatalf("legacy env = %v", before)
	}
	e.mods.setDown("BALM0001")
	if err := e.svc.PinServer(ctx(), "survie"); !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if after, _ := e.svc.ModEnvFor(ctx(), "survie"); after["MODRINTH_PROJECTS"] != "waystones" || pinned(t, e) {
		t.Fatalf("env changed by a failed pass: %v", after)
	}
	e.mods.setDown()
	if err := e.svc.PinServer(ctx(), "survie"); err != nil || !pinned(t, e) {
		t.Fatalf("retry: %v", err)
	}
}

func TestPinUnreachableWritesNothing(t *testing.T) {
	e, _ := runningWaystones(t)
	e.mods.setDown("*")
	if err := e.svc.PinServer(ctx(), "survie"); !errors.Is(err, servers.ErrModsUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if got := entriesByRef(t, e); len(got) != 1 || got["waystones"].VersionID != "" ||
		countRows(t, e, `SELECT COUNT(*) FROM mod_requires`)+countRows(t, e, `SELECT COUNT(*) FROM jar_ids`) != 0 {
		t.Fatalf("written: %+v", got)
	}
}

func TestPinNeverTouchesManualJars(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	legacyEntry(t, e, "modrinth", "sodium")
	content := fabricJar(t, "lithium", "Lithium", "")
	e.mods.jar(t, e, "lithium-by-hand.jar", "lit-262", content)
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(e.dataDir, "servers", "survie", "data", "mods", "lithium-by-hand.jar"))
	if err != nil || !bytes.Equal(b, content) {
		t.Fatalf("manual jar changed: %v", err)
	}
	if _, ok := entriesByRef(t, e)["lithium:lit-262"]; ok {
		t.Fatal("manual jar turned into an entry")
	}
	var source, project, version string
	if err := e.svc.DB.QueryRow(`SELECT source, project_id, version_id FROM jar_ids WHERE server_id = 'survie'`).Scan(&source, &project, &version); err != nil ||
		source != "modrinth" || project != "gvQqBUqZ" || version != "lit-262" {
		t.Fatalf("jar_ids = %s %s %s, %v", source, project, version, err)
	}
}

func TestNewServerIsPinned(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	if !pinned(t, e) {
		t.Fatal("a server created after J6 has nothing to pin")
	}
}

func TestRunModsPinsLegacyServersAtStart(t *testing.T) {
	e, _ := runningWaystones(t)
	ctx, cancel := context.WithCancel(ctx())
	done := make(chan struct{})
	go func() { e.svc.RunMods(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for !pinned(t, e) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if !pinned(t, e) {
		t.Fatal("legacy server not pinned at start")
	}
}

func TestPinReachesTheContainerAtNextRestart(t *testing.T) {
	e, _ := runningWaystones(t)
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Restart(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_PROJECTS"] != "waystones:ways-old,balm:balm-old,fabric-api:fapi-263" || c.Spec.Env["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "none" {
		t.Fatalf("container env = %v", c.Spec.Env)
	}
}

// fakeCurseForge knows JEI (238222): file 111 is installed, 222 is newer.
// Every fingerprint asked for is file 111.
func fakeCurseForge(t *testing.T, e *env) {
	t.Helper()
	mod := `{"id":238222,"slug":"jei","name":"JEI","classId":6}`
	file := func(id int, day string) string {
		return fmt.Sprintf(`{"id":%d,"modId":238222,"isAvailable":true,"displayName":"jei-%d","fileName":"jei-%d.jar","releaseType":1,
			"fileDate":"2026-%sT00:00:00Z","gameVersions":["26.3","Fabric"],"dependencies":[]}`, id, id, id, day)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/fingerprints/432":
			var in struct{ Fingerprints []uint32 }
			_ = json.NewDecoder(r.Body).Decode(&in)
			var m []string
			for _, fp := range in.Fingerprints {
				f := strings.Replace(file(111, "06-01"), `"id":111,`, fmt.Sprintf(`"id":111,"fileFingerprint":%d,`, fp), 1)
				m = append(m, `{"file":`+f+`}`)
			}
			_, _ = fmt.Fprintf(w, `{"data":{"exactMatches":[%s]}}`, strings.Join(m, ","))
		case r.URL.Path == "/v1/mods/search":
			_, _ = fmt.Fprintf(w, `{"data":[%s]}`, mod)
		case r.URL.Path == "/v1/mods/238222":
			_, _ = fmt.Fprintf(w, `{"data":%s}`, mod)
		case r.URL.Path == "/v1/mods/238222/files/111":
			_, _ = fmt.Fprintf(w, `{"data":%s}`, file(111, "06-01"))
		case r.URL.Path == "/v1/mods/238222/files":
			_, _ = fmt.Fprintf(w, `{"data":[%s,%s]}`, file(222, "12-01"), file(111, "06-01"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e.svc.CurseForgeURL = srv.URL
	if err := e.svc.Config.Save(map[string]any{"curseforge.api_key": "test"}); err != nil {
		t.Fatal(err)
	}
}

func TestPinCurseForgeJarAlsoOnModrinthKeepsItsVersion(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	fakeCurseForge(t, e)
	legacyEntry(t, e, "curseforge", "jei")
	// Modrinth knows this jar too (as another project's file).
	e.mods.jar(t, e, "jei-111.jar", "chk-263", fabricJar(t, "jei", "JEI", ""))
	if err := e.svc.PinServer(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	for _, m := range entriesByRef(t, e) {
		if m.Source == "curseforge" && m.VersionID != "111" {
			t.Fatalf("jei pinned to file %s, the installed one is 111", m.VersionID)
		}
	}
}
