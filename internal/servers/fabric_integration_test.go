//go:build integration

package servers_test

// Real Modrinth (and real CurseForge with a key): mods pinned with their
// dependencies, an update and a version change with their rollbacks, then
// what stops a modded server for good.

import (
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

	"warden/internal/mods"
	"warden/internal/servers"
)

// Fabric versions both supported by Lithium (one file per Minecraft version) and Chunky.
const (
	mcFrom = "26.3"
	mcTo   = "26.4"
	// A light Modrinth modpack (31 mods, Fabric) that starts in a few minutes.
	lightPack = "vanilla-perfected"
	// spark 1.10.187-fabric: up to 26.3; it crashes 26.4, and one of its threads keeps the JVM alive.
	sparkFor263 = "https://modrinth.com/mod/spark/version/e3hsPc1o"
)

func fabricServer() servers.CreateInput {
	off := ""
	return servers.CreateInput{Type: "fabric", Version: mcFrom, MemoryMB: 2048, BackupSchedule: &off}
}

func TestFabricWorld(t *testing.T) {
	t.Parallel()
	ctx := asAdmin()
	// Modrinth's catalogue moves: a step whose example is gone is skipped, not failed.
	oldWaystones, oldLithium := olderRelease(t, "waystones"), olderRelease(t, "lithium")
	stuck := stuckMod(t)
	refs := []string{"chunky", "lithium"}
	if oldLithium != "" {
		refs[1] = "https://modrinth.com/mod/lithium/version/" + oldLithium
	}
	if oldWaystones != "" {
		refs = append(refs, "https://modrinth.com/mod/waystones/version/"+oldWaystones)
	}
	if stuck != "" {
		refs = append(refs, stuck)
	}

	svc, id := online(t, fabricServer())
	stop(t, svc, id)
	ask(t, svc, id, mods.Modrinth, refs...)
	restart(t, svc, id)

	// The image installs exactly the pinned files, dependencies included, nothing else.
	step(t, "pinned mods and dependencies", func(t *testing.T) {
		list := entryList(t, svc, id)
		var want []string
		for _, e := range list {
			want = append(want, e.FileName)
		}
		slices.Sort(want)
		if got := jarFiles(t, svc, id); !slices.Equal(got, want) {
			t.Fatalf("installed %v, pinned %v", got, want)
		}
		by := installedBy(t, svc, id)
		fileOf(t, by["entry"], "chunky")
		fileOf(t, by["dependency"], "fabric-api")
		for _, m := range by["dependency"] {
			if m.ID == "fabric-api" && (m.Name == "" || len(m.DependencyOf) == 0) {
				t.Fatalf("fabric-api read without name or dependent: %+v", m)
			}
		}
		if oldWaystones == "" {
			t.Skip("waystones has fewer than two releases")
		}
		if w := entryBySlug(t, list, "waystones"); w.VersionID != oldWaystones || !w.Fixed {
			t.Fatalf("waystones = %+v", w)
		}
	})

	step(t, "mod update and rollback", func(t *testing.T) {
		if oldLithium == "" {
			t.Skip("lithium has fewer than two releases")
		}
		if err := svc.CheckModUpdates(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		old := entryBySlug(t, entryList(t, svc, id), "lithium")
		if old.VersionID != oldLithium || old.Update == nil {
			t.Fatalf("no update found for %+v", old)
		}
		if err := svc.UpdateMods(ctx, id, []int64{old.ID}); err != nil {
			t.Fatal(err)
		}
		restart(t, svc, id)
		updated, jars := entryBySlug(t, entryList(t, svc, id), "lithium"), jarFiles(t, svc, id)
		if updated.VersionID == oldLithium || !slices.Contains(jars, updated.FileName) || slices.Contains(jars, old.FileName) {
			t.Fatalf("after update: %+v, jars %v", updated, jars)
		}

		if err := svc.Rollback(ctx, id); err != nil {
			t.Fatal(err)
		}
		backOnline(t, svc, id, func(servers.View) bool {
			return entryBySlug(t, entryList(t, svc, id), "lithium").VersionID == oldLithium
		})
		if jars := jarFiles(t, svc, id); !slices.Contains(jars, old.FileName) {
			t.Fatalf("old lithium not back: %v", jars)
		}
	})

	// Mods follow the version; one with no file for it is disabled. The
	// rollback brings back the version, the mods and the world.
	step(t, "version change and rollback", func(t *testing.T) {
		forget(t, svc, id, "waystones", "lithium") // locked on a version made for mcFrom
		ask(t, svc, id, mods.Modrinth, "lithium")
		p, err := svc.PreviewVersion(ctx, id, servers.VersionTarget{MCVersion: mcTo})
		if err != nil {
			t.Fatal(err)
		}
		if got := previewStatus(p, "lithium"); got != servers.CompatFollows {
			t.Fatalf("lithium %q in %+v", got, p.Mods)
		}
		marker := filepath.Join(svc.DataDir, "servers", id, "data", "world", "warden-marker.txt")
		if err := os.WriteFile(marker, []byte("before"), 0o644); err != nil {
			t.Fatal(err)
		}
		backups := countBackups(t, svc, id, servers.BackupUpgrade)

		if err := svc.ChangeVersion(ctx, id, servers.VersionTarget{MCVersion: mcTo}); err != nil {
			t.Fatal(err)
		}
		backOnline(t, svc, id, func(v servers.View) bool { return v.MCVersion == mcTo })
		if n := countBackups(t, svc, id, servers.BackupUpgrade); n != backups+1 {
			t.Fatalf("%d upgrade backups, want %d", n, backups+1)
		}
		if f := fileOf(t, installedBy(t, svc, id)["entry"], "lithium"); !strings.Contains(f, "mc"+mcTo) {
			t.Fatalf("lithium not downloaded again for %s: %s", mcTo, f)
		}
		if stuck != "" {
			off := entryBySlug(t, entryList(t, svc, id), stuck)
			if off.Enabled || off.IncompatibleFor != mcTo || slices.Contains(jarFiles(t, svc, id), off.FileName) {
				t.Fatalf("%s = %+v, jars %v", stuck, off, jarFiles(t, svc, id))
			}
		}
		if err := os.WriteFile(marker, []byte("after"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := svc.Rollback(ctx, id); err != nil {
			t.Fatal(err)
		}
		backOnline(t, svc, id, func(v servers.View) bool { return v.MCVersion == mcFrom })
		if f := fileOf(t, installedBy(t, svc, id)["entry"], "lithium"); !strings.Contains(f, "mc"+mcFrom) {
			t.Fatalf("lithium after rollback: %s", f)
		}
		if got, err := os.ReadFile(marker); err != nil || string(got) != "before" {
			t.Fatalf("world after rollback: %q, %v (want the world from before the change)", got, err)
		}
		if stuck == "" {
			t.Skipf("no candidate mod stops at %s any more: disabling not checked", mcFrom)
		}
	})

	svc.SweepEvery = time.Second // the next steps wait for what the supervisor decides, or does not do
	supervise(t, svc)

	// The report warns before the change; the crash that leaves the JVM alive
	// is stopped instead of staying "starting".
	step(t, "locked mod crashes the new version", func(t *testing.T) {
		ask(t, svc, id, mods.Modrinth, sparkFor263)
		p, err := svc.PreviewVersion(ctx, id, servers.VersionTarget{MCVersion: mcTo})
		if err != nil {
			t.Fatal(err)
		}
		if got := previewStatus(p, "spark"); got != servers.CompatLockedRisky {
			t.Fatalf("spark %q in %+v", got, p.Mods)
		}
		if err := svc.ChangeVersion(ctx, id, servers.VersionTarget{MCVersion: mcTo}); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, svc, id, servers.EventCrash, 12*time.Minute)
		// Cancels the relaunch under way.
		if err := svc.Stop(ctx, id); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
		var details string
		if err := svc.DB.QueryRow(`SELECT details FROM events WHERE server_id = ? AND kind = ? ORDER BY id LIMIT 1`, id, servers.EventCrash).Scan(&details); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(details, `"cause":"crash_report"`) {
			t.Fatalf("another crash: %s", details)
		}
		forget(t, svc, id, "spark", "chunky", "lithium", stuck)
	})

	// The image stops before Minecraft opens its log, with a message Warden does not know.
	step(t, "image failure without a known message", func(t *testing.T) {
		ask(t, svc, id, mods.Modrinth, "https://www.curseforge.com/minecraft/mc-mods/warden-does-not-exist-xyz")
		imageFails(t, svc, id, "setup_failed")
	})

	step(t, "image failure with a known message", func(t *testing.T) {
		// Phosphor stopped at Minecraft 1.19. AddMod refuses it; an entry from
		// before pinned versions still lets the image look for one, and fail.
		for _, q := range []string{
			`DELETE FROM mod_entries WHERE server_id = ?`,
			`INSERT INTO mod_entries(server_id, source, ref, label, enabled, added_at) VALUES (?, 'modrinth', 'phosphor', '', 1, '2026-06-01T00:00:00Z')`,
			`UPDATE servers SET mod_sources = 'modrinth', mods_pinned = 0, recreate_pending = 1 WHERE id = ?`,
		} {
			if _, err := svc.DB.Exec(q, id); err != nil {
				t.Fatal(err)
			}
		}
		imageFails(t, svc, id, "no_compatible_version")
	})
}

// imageFails starts the server: the image gives up with this code, which is
// told once and is not a crash to retry.
func imageFails(t *testing.T, svc *servers.Service, id, code string) {
	t.Helper()
	crashes, failures := countEvents(t, svc, id, servers.EventCrash), countEvents(t, svc, id, servers.EventImageFailed)
	if err := svc.Start(asAdmin(), id); err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 6*time.Minute, "image failure "+code, func(v servers.View) bool {
		return v.State == servers.StateCrashed && v.ImageFailure != nil && v.ImageFailure.Code == code
	})
	// A relaunch would come 5 s after the failure; the supervisor sweeps every second.
	time.Sleep(10 * time.Second)
	if v, err := svc.Get(asAdmin(), id); err != nil || v.State != servers.StateCrashed {
		t.Fatalf("relaunched after an image failure: %s %v", v.State, err)
	}
	if n := countEvents(t, svc, id, servers.EventCrash) - crashes; n != 0 {
		t.Fatalf("%d crash events: an image failure is not a crash to retry", n)
	}
	if n := countEvents(t, svc, id, servers.EventImageFailed) - failures; n != 1 {
		t.Fatalf("%d image_failed events, want 1", n)
	}
}

func TestModpackWorld(t *testing.T) {
	t.Parallel()
	ctx := asAdmin()
	off := ""
	svc, id := online(t, servers.CreateInput{Type: "modpack", MemoryMB: 3072, BackupSchedule: &off,
		Pack: &servers.PackInput{Source: "modrinth", Ref: lightPack}})

	pack := installedBy(t, svc, id)["pack"]
	if len(pack) == 0 {
		t.Fatal("no mod with origin pack")
	}
	got, err := svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pack == nil || got.Pack.Name == "" || got.MCVersion == "" {
		t.Fatalf("pack not remembered: %+v", got)
	}
}

// CurseForge with a real key (local only): the pinned file is installed, and
// a dependency Modrinth already brings is not installed a second time.
func TestCurseForgePinned(t *testing.T) {
	key := os.Getenv("WARDEN_TEST_CURSEFORGE_API_KEY")
	if key == "" {
		t.Skip("WARDEN_TEST_CURSEFORGE_API_KEY not set")
	}
	t.Parallel()
	svc, id := online(t, fabricServer(), "WARDEN_CURSEFORGE_API_KEY="+key)
	ask(t, svc, id, mods.Modrinth, "waystones")
	ask(t, svc, id, mods.CurseForge, "curseforge:jei")
	restart(t, svc, id)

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

// olderRelease is the id of the second newest release for mcFrom: something to
// update from ("": there is none).
func olderRelease(t *testing.T, project string) string {
	t.Helper()
	var rel []mrVersion
	for _, v := range modrinthVersions(t, project, mcFrom) {
		if v.Type == "release" {
			rel = append(rel, v)
		}
	}
	if len(rel) < 2 {
		return ""
	}
	return rel[1].ID
}

// stuckMod is a mod with a file for mcFrom and none for mcTo ("": none left).
func stuckMod(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"appleskin", "noisium", "midnightlib", "cloth-config"} {
		if len(modrinthVersions(t, p, mcFrom)) > 0 && len(modrinthVersions(t, p, mcTo)) == 0 {
			return p
		}
	}
	return ""
}

// ask adds mods (refs as typed in the UI), for the next start.
func ask(t *testing.T, svc *servers.Service, id, source string, refs ...string) {
	t.Helper()
	for _, r := range refs {
		ref, err := mods.ParseRef(r, source)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddMod(asAdmin(), id, ref, ""); err != nil {
			t.Fatalf("add %s: %v", r, err)
		}
	}
}

// forget removes the mods that are in the list, for the next start.
func forget(t *testing.T, svc *servers.Service, id string, slugs ...string) {
	t.Helper()
	for _, slug := range slugs {
		for _, e := range entryList(t, svc, id) {
			if strings.HasPrefix(e.Ref, slug+":") && e.Kind != "dependency" {
				if err := svc.RemoveMod(asAdmin(), id, e.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func previewStatus(p servers.VersionPreview, name string) string {
	for _, m := range p.Mods {
		if strings.EqualFold(m.Name, name) {
			return m.Status
		}
	}
	return ""
}

// backOnline waits until the server is online and ok says so; a crash fails at once.
func backOnline(t *testing.T, svc *servers.Service, id string, ok func(servers.View) bool) {
	t.Helper()
	waitView(t, svc, id, 10*time.Minute, "back online", func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed: %+v\n%s", v, logTail(svc, id))
		}
		return v.State == servers.StateOnline && ok(v)
	})
}

func restart(t *testing.T, svc *servers.Service, id string) {
	t.Helper()
	ctx := asAdmin()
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
	backOnline(t, svc, id, func(v servers.View) bool { return !v.NeedsRestart })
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
	list, err := svc.ModEntries(asAdmin(), id)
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

// installedBy returns the mod files read from the mods folder, by origin.
func installedBy(t *testing.T, svc *servers.Service, id string) map[string][]servers.InstalledMod {
	t.Helper()
	mv, err := svc.Mods(asAdmin(), id)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string][]servers.InstalledMod{}
	for _, m := range mv.Installed {
		by[m.Origin] = append(by[m.Origin], m)
	}
	return by
}

func fileOf(t *testing.T, mods []servers.InstalledMod, id string) string {
	t.Helper()
	for _, m := range mods {
		if m.ID == id {
			return m.File
		}
	}
	t.Fatalf("mod %s not in %+v", id, mods)
	return ""
}
