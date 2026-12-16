//go:build integration

package servers_test

// J6 on real Docker, real Modrinth (and real CurseForge with a key): pinned
// versions are exactly what the image installs, an update and its rollback,
// a version change that disables a mod with no version for the target.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/mods"
	"warden/internal/servers"
)

const (
	j6From = "26.3"
	j6To   = "26.4"
)

type mrVersion struct {
	ID     string `json:"id"`
	Number string `json:"version_number"`
	Type   string `json:"version_type"`
}

// modrinthVersions lists a project's Fabric versions for one Minecraft version, newest first.
func modrinthVersions(t *testing.T, project, mc string) []mrVersion {
	t.Helper()
	q := url.Values{"loaders": {`["fabric"]`}, "game_versions": {fmt.Sprintf(`["%s"]`, mc)}}
	req, _ := http.NewRequest(http.MethodGet, "https://api.modrinth.com/v2/project/"+project+"/version?"+q.Encode(), nil)
	req.Header.Set("User-Agent", "warden-integration-tests")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out []mrVersion
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// olderRelease is the second newest release: something to update from.
func olderRelease(t *testing.T, project, mc string) mrVersion {
	t.Helper()
	var rel []mrVersion
	for _, v := range modrinthVersions(t, project, mc) {
		if v.Type == "release" {
			rel = append(rel, v)
		}
	}
	if len(rel) < 2 {
		t.Skipf("%s has fewer than two releases for %s", project, mc)
	}
	return rel[1]
}

// asked stops the server, asks for the mods (refs as typed in the UI) and starts it again.
func asked(t *testing.T, svc *servers.Service, id, source string, refs ...string) {
	t.Helper()
	ctx := audit.WithActor(context.Background(), "integration")
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)
	for _, r := range refs {
		ref, err := mods.ParseRef(r, source)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddMod(ctx, id, ref, ""); err != nil {
			t.Fatalf("add %s: %v", r, err)
		}
	}
	restart(t, svc, id)
}

func restart(t *testing.T, svc *servers.Service, id string) {
	t.Helper()
	ctx := audit.WithActor(context.Background(), "integration")
	v, err := svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.State == servers.StateStopped {
		err = svc.Start(ctx, id)
	} else {
		err = svc.Restart(ctx, id)
	}
	if err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 8*time.Minute, "online", func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed: %+v\n%s", v, logTail(svc, id))
		}
		return v.State == servers.StateOnline && !v.NeedsRestart
	})
}

// logTail is the end of Minecraft's log, to tell why a server crashed.
func logTail(svc *servers.Service, id string) string {
	b, _ := os.ReadFile(filepath.Join(svc.DataDir, "servers", id, "data", "logs", "latest.log"))
	lines := strings.Split(string(b), "\n")
	return strings.Join(lines[max(0, len(lines)-40):], "\n")
}

// jarFiles lists the enabled jars in the mods folder.
func jarFiles(t *testing.T, svc *servers.Service, id string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(svc.DataDir, "servers", id, "data", "mods"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jar") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

func entryList(t *testing.T, svc *servers.Service, id string) []servers.ModEntry {
	t.Helper()
	list, err := svc.ModEntries(audit.WithActor(context.Background(), "integration"), id)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func entryBySlug(t *testing.T, list []servers.ModEntry, slug string) servers.ModEntry {
	t.Helper()
	for _, e := range list {
		if strings.HasPrefix(e.Ref, slug+":") {
			return e
		}
	}
	t.Fatalf("no entry %s in %+v", slug, list)
	return servers.ModEntry{}
}

// The image installs exactly the pinned files: the mod at its old version,
// and each dependency Warden pinned, nothing else.
func TestPinnedModsInstallExactly(t *testing.T) {
	old := olderRelease(t, "waystones", j6From)
	svc, id := fabricOnline(t, j6From)
	asked(t, svc, id, mods.Modrinth, "https://modrinth.com/mod/waystones/version/"+old.ID)

	list := entryList(t, svc, id)
	if w := entryBySlug(t, list, "waystones"); w.VersionID != old.ID || !w.Fixed {
		t.Fatalf("waystones = %+v", w)
	}
	var want []string
	deps := 0
	for _, e := range list {
		want = append(want, e.FileName)
		if e.Kind == "dependency" {
			deps++
		}
	}
	slices.Sort(want)
	if deps == 0 {
		t.Fatalf("no dependency pinned: %+v", list)
	}
	if got := jarFiles(t, svc, id); !slices.Equal(got, want) {
		t.Fatalf("installed %v, pinned %v", got, want)
	}
}

// "Mettre à jour" installs the newer version at the next start, and the
// rollback brings the old one back.
func TestModUpdateThenRollback(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	old := olderRelease(t, "lithium", j6From)
	svc, id := fabricOnline(t, j6From)
	asked(t, svc, id, mods.Modrinth, "https://modrinth.com/mod/lithium/version/"+old.ID)
	lith := entryBySlug(t, entryList(t, svc, id), "lithium")
	if !slices.Contains(jarFiles(t, svc, id), lith.FileName) {
		t.Fatalf("old lithium %s not installed: %v", lith.FileName, jarFiles(t, svc, id))
	}

	if err := svc.CheckModUpdates(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	lith = entryBySlug(t, entryList(t, svc, id), "lithium")
	if lith.Update == nil {
		t.Fatalf("no update found for %+v", lith)
	}
	if err := svc.UpdateMods(ctx, id, []int64{lith.ID}); err != nil {
		t.Fatal(err)
	}
	restart(t, svc, id)
	updated := entryBySlug(t, entryList(t, svc, id), "lithium")
	if updated.VersionID == old.ID || !slices.Contains(jarFiles(t, svc, id), updated.FileName) || slices.Contains(jarFiles(t, svc, id), lith.FileName) {
		t.Fatalf("after update: %+v, jars %v", updated, jarFiles(t, svc, id))
	}

	if err := svc.Rollback(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 10*time.Minute, "back online", func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed after the rollback: %+v", v)
		}
		return v.State == servers.StateOnline && entryBySlug(t, entryList(t, svc, id), "lithium").VersionID == old.ID
	})
	if jars := jarFiles(t, svc, id); !slices.Contains(jars, lith.FileName) {
		t.Fatalf("old lithium not back: %v", jars)
	}
}

// A mod with no version for the target is disabled by the change; the others follow.
func TestVersionChangeDisablesIncompatible(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	stuck := ""
	for _, p := range []string{"appleskin", "noisium", "midnightlib", "cloth-config"} {
		if len(modrinthVersions(t, p, j6From)) > 0 && len(modrinthVersions(t, p, j6To)) == 0 {
			stuck = p
			break
		}
	}
	if stuck == "" {
		t.Skipf("no candidate mod stops at %s any more", j6From)
	}
	svc, id := fabricOnline(t, j6From)
	asked(t, svc, id, mods.Modrinth, "lithium", stuck)

	p, err := svc.PreviewVersion(ctx, id, servers.VersionTarget{MCVersion: j6To})
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, m := range p.Mods {
		status[strings.ToLower(m.Name)] = m.Status
	}
	if status["lithium"] != servers.CompatFollows {
		t.Fatalf("preview = %+v", p.Mods)
	}

	if err := svc.ChangeVersion(ctx, id, servers.VersionTarget{MCVersion: j6To}); err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 10*time.Minute, "online on "+j6To, func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed after the change: %+v", v)
		}
		return v.MCVersion == j6To && v.State == servers.StateOnline
	})
	list := entryList(t, svc, id)
	off := entryBySlug(t, list, stuck)
	if off.Enabled || off.IncompatibleFor != j6To {
		t.Fatalf("%s = %+v", stuck, off)
	}
	lith := entryBySlug(t, list, "lithium")
	jars := jarFiles(t, svc, id)
	if !strings.Contains(lith.VersionLabel, j6To) && !slices.Contains(jars, lith.FileName) {
		t.Fatalf("lithium %+v not installed for %s: %v", lith, j6To, jars)
	}
	if slices.Contains(jars, off.FileName) {
		t.Fatalf("disabled %s still installed: %v", stuck, jars)
	}
}

// CurseForge with a real key (local only): the pinned file is installed, and
// a dependency Modrinth already brings is not installed a second time.
func TestCurseForgePinned(t *testing.T) {
	key := os.Getenv("WARDEN_TEST_CURSEFORGE_API_KEY")
	if key == "" {
		t.Skip("WARDEN_TEST_CURSEFORGE_API_KEY not set")
	}
	svc, id := fabricOnline(t, j6From, "WARDEN_CURSEFORGE_API_KEY="+key)
	asked(t, svc, id, mods.Modrinth, "waystones")
	asked(t, svc, id, mods.CurseForge, "curseforge:jei")

	list := entryList(t, svc, id)
	jei := entryBySlug(t, list, "jei")
	if jei.Source != mods.CurseForge || jei.VersionID == "" {
		t.Fatalf("jei = %+v", jei)
	}
	jars := jarFiles(t, svc, id)
	if !slices.Contains(jars, jei.FileName) {
		t.Fatalf("jei %s not installed: %v", jei.FileName, jars)
	}
	fabricAPI := 0
	for _, j := range jars {
		if strings.HasPrefix(strings.ToLower(j), "fabric-api") {
			fabricAPI++
		}
	}
	if fabricAPI != 1 {
		t.Fatalf("%d Fabric API jars: %v", fabricAPI, jars)
	}
}

// A mod locked on a version made for j6From only: the report warns before the
// change, and when it crashes Minecraft on j6To while one of its threads keeps
// the JVM alive, Warden stops the server instead of leaving it "starting".
func TestLockedModCrashOnNewVersionIsStopped(t *testing.T) {
	const sparkFor263 = "e3hsPc1o" // spark 1.10.187-fabric: up to 26.3, crashes on 26.4 without exiting
	ctx := audit.WithActor(context.Background(), "integration")
	svc, id := fabricOnline(t, j6From)
	supervise(t, svc)
	asked(t, svc, id, mods.Modrinth, "fabric-api", "https://modrinth.com/mod/spark/version/"+sparkFor263)

	p, err := svc.PreviewVersion(ctx, id, servers.VersionTarget{MCVersion: j6To})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Mods {
		if strings.EqualFold(m.Name, "spark") && m.Status != servers.CompatLockedRisky {
			t.Fatalf("spark = %+v", m)
		}
	}

	if err := svc.ChangeVersion(ctx, id, servers.VersionTarget{MCVersion: j6To}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(12 * time.Minute)
	for {
		var details string
		_ = svc.DB.QueryRow(`SELECT details FROM events WHERE server_id = ? AND kind = ? ORDER BY id LIMIT 1`, id, servers.EventCrash).Scan(&details)
		if strings.Contains(details, `"cause":"crash_report"`) {
			// Cancels the relaunch under way: it would recreate the container after cleanup.
			if err := svc.Stop(ctx, id); err != nil {
				t.Fatal(err)
			}
			svc.Wait()
			return
		}
		if details != "" {
			t.Fatalf("another crash: %s", details)
		}
		if time.Now().After(deadline) {
			v, _ := svc.Get(ctx, id)
			t.Fatalf("still %s, no crash recorded", v.State)
		}
		time.Sleep(5 * time.Second)
	}
}
