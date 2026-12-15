//go:build integration

package servers_test

// J4 on real Docker and real Modrinth: mods with their dependencies, a version
// change and its rollback, a modpack, an image failure, and compose.yaml.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/mods"
	"warden/internal/servers"
)

// Fabric versions both supported by the mods below when these tests were
// written: Lithium ships one file per Minecraft version, Chunky one file for both.
const (
	j4From = "26.2"
	j4To   = "26.3"
	// A light Modrinth modpack (31 mods, Fabric) that starts in a few minutes.
	j4Pack = "vanilla-perfected"
)

// fabricOnline creates a Fabric server on version and waits until it is online.
func fabricOnline(t *testing.T, version string, extra ...string) (*servers.Service, string) {
	t.Helper()
	ctx := audit.WithActor(context.Background(), "integration")
	svc, eng, port, _ := realEnv(t, extra...)
	name := fmt.Sprintf("J4 %.20s %d", strings.TrimPrefix(t.Name(), "Test"), time.Now().UnixNano()%1e6)
	off := ""
	v, err := svc.Create(ctx, servers.CreateInput{Name: name, Type: "fabric", Version: version, MemoryMB: 2048, Port: port, EULA: true, BackupSchedule: &off})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Remove(context.Background(), servers.ContainerName(v.ID)) })
	waitState(t, svc, v.ID, servers.StateOnline, 8*time.Minute)
	return svc, v.ID
}

// addMods stops the server, asks for the mods and starts it again.
func addMods(t *testing.T, svc *servers.Service, id string, refs ...string) {
	t.Helper()
	ctx := audit.WithActor(context.Background(), "integration")
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)
	for _, r := range refs {
		ref, err := mods.ParseRef(r, mods.Modrinth)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddMod(ctx, id, ref, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateOnline, 8*time.Minute)
}

// waitView polls the server until ok says so.
func waitView(t *testing.T, svc *servers.Service, id string, within time.Duration, what string, ok func(servers.View) bool) servers.View {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		v, err := svc.Get(audit.WithActor(context.Background(), "integration"), id)
		if err != nil {
			t.Fatal(err)
		}
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", what, v)
		}
		time.Sleep(3 * time.Second)
	}
}

// installed returns the mod files read from the mods folder, by origin.
func installedBy(t *testing.T, svc *servers.Service, id string) map[string][]servers.InstalledMod {
	t.Helper()
	mv, err := svc.Mods(audit.WithActor(context.Background(), "integration"), id)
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

func TestModWithDependenciesOnRealFabric(t *testing.T) {
	svc, id := fabricOnline(t, j4To)
	addMods(t, svc, id, "chunky")

	by := installedBy(t, svc, id)
	if f := fileOf(t, by["entry"], "chunky"); !strings.HasSuffix(f, ".jar") {
		t.Fatalf("chunky file %q", f)
	}
	fileOf(t, by["dependency"], "fabric-api")
	for _, m := range by["dependency"] {
		if m.ID == "fabric-api" && (m.Name == "" || len(m.DependencyOf) == 0) {
			t.Fatalf("fabric-api read without name or dependent: %+v", m)
		}
	}
}

func TestUpgradeThenRollbackOnRealFabric(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	svc, id := fabricOnline(t, j4From)
	addMods(t, svc, id, "lithium", "chunky")
	before := fileOf(t, installedBy(t, svc, id)["entry"], "lithium")
	if !strings.Contains(before, "mc"+j4From) {
		t.Fatalf("lithium for %s: %s", j4From, before)
	}

	marker := filepath.Join(svc.DataDir, "servers", id, "data", "world", "warden-marker.txt")
	if err := os.WriteFile(marker, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := svc.ChangeVersion(ctx, id, servers.VersionTarget{MCVersion: j4To}); err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 10*time.Minute, "online on "+j4To, func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed after the change: %+v", v)
		}
		return v.MCVersion == j4To && v.State == servers.StateOnline
	})
	list, err := svc.ListBackups(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := false
	for _, b := range list {
		upgrade = upgrade || b.Kind == "upgrade"
	}
	if !upgrade {
		t.Fatalf("no upgrade backup: %+v", list)
	}
	if f := fileOf(t, installedBy(t, svc, id)["entry"], "lithium"); !strings.Contains(f, "mc"+j4To) {
		t.Fatalf("lithium not downloaded again for %s: %s", j4To, f)
	}
	if err := os.WriteFile(marker, []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := svc.Rollback(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitView(t, svc, id, 10*time.Minute, "back online on "+j4From, func(v servers.View) bool {
		if v.State == servers.StateCrashed {
			t.Fatalf("crashed after the rollback: %+v", v)
		}
		return v.MCVersion == j4From && v.State == servers.StateOnline
	})
	if f := fileOf(t, installedBy(t, svc, id)["entry"], "lithium"); !strings.Contains(f, "mc"+j4From) {
		t.Fatalf("lithium after rollback: %s", f)
	}
	got, err := os.ReadFile(marker)
	if err != nil || string(got) != "before" {
		t.Fatalf("world after rollback: %q, %v (want the world from before the change)", got, err)
	}
}

func TestLightModrinthModpack(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	svc, eng, port, _ := realEnv(t)
	off := ""
	v, err := svc.Create(ctx, servers.CreateInput{Name: "J4 pack", Type: "modpack", MemoryMB: 3072, Port: port, EULA: true,
		BackupSchedule: &off, Pack: &servers.PackInput{Source: "modrinth", Ref: j4Pack}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Remove(context.Background(), servers.ContainerName(v.ID)) })
	waitState(t, svc, v.ID, servers.StateOnline, 12*time.Minute)

	pack := installedBy(t, svc, v.ID)["pack"]
	if len(pack) == 0 {
		t.Fatal("no mod with origin pack")
	}
	got, err := svc.Get(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pack == nil || got.Pack.Name == "" || got.MCVersion == "" {
		t.Fatalf("pack not remembered: %+v", got)
	}
}

func TestImageFailureOnRealServer(t *testing.T) {
	svc, id := fabricOnline(t, j4To)
	supervise(t, svc)
	ctx := audit.WithActor(context.Background(), "integration")
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)
	// Phosphor stopped at Minecraft 1.19: no version for this one. Since J6
	// AddMod refuses it; an entry from before J6 (no pinned version) still
	// lets the image look for one, and fail.
	if _, err := svc.DB.Exec(`INSERT INTO mod_entries(server_id, source, ref, label, enabled, added_at) VALUES (?, 'modrinth', 'phosphor', '', 1, '2026-06-01T00:00:00Z')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DB.Exec(`UPDATE servers SET mod_sources = 'modrinth', mods_pinned = 0, recreate_pending = 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	v := waitView(t, svc, id, 6*time.Minute, "image failure", func(v servers.View) bool { return v.ImageFailure != nil })
	if v.ImageFailure.Code != "no_compatible_version" || v.State != servers.StateCrashed {
		t.Fatalf("image failure: %+v in state %s", v.ImageFailure, v.State)
	}
	// Not relaunched: still crashed after more than one supervisor sweep and a crash delay.
	time.Sleep(75 * time.Second)
	if got := waitView(t, svc, id, time.Second, "still crashed", func(servers.View) bool { return true }); got.State != servers.StateCrashed {
		t.Fatalf("relaunched after an image failure: %s", got.State)
	}
	if n := countEvents(t, svc, id, servers.EventCrash); n != 0 {
		t.Fatalf("%d crash events: an image failure is not a crash to retry", n)
	}
	if n := countEvents(t, svc, id, servers.EventImageFailed); n != 1 {
		t.Fatalf("%d image_failed events, want 1", n)
	}
}

func TestComposeRunsWithoutWarden(t *testing.T) {
	svc, id := fabricOnline(t, j4To)
	ctx := audit.WithActor(context.Background(), "integration")
	world := filepath.Join(svc.DataDir, "servers", id, "data", "world", "warden-marker.txt")
	if err := os.WriteFile(world, []byte("same world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)

	file := filepath.Join(svc.DataDir, "servers", id, "compose.yaml")
	project := "warden-compose-test-" + id
	compose := func(args ...string) string {
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", file}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker compose %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	// Warden's own stopped container holds the name: compose must not need it.
	if err := svc.Engine.Remove(context.Background(), servers.ContainerName(id)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = exec.Command("docker", "compose", "-p", project, "-f", file, "down").Run()
	})
	compose("up", "-d")

	deadline := time.Now().Add(6 * time.Minute)
	for {
		out := compose("ps", "--format", "{{.Health}}")
		if strings.Contains(out, "healthy") && !strings.Contains(out, "unhealthy") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("compose server not healthy: %s\n%s", out, compose("logs", "--tail", "40"))
		}
		time.Sleep(5 * time.Second)
	}
	got, err := os.ReadFile(world)
	if err != nil || string(got) != "same world" {
		t.Fatalf("world under compose: %q, %v", got, err)
	}
	logs := compose("logs")
	if !strings.Contains(logs, "Preparing level \"world\"") {
		t.Fatalf("compose server did not load the world:\n%s", logs)
	}
	compose("down")
}

// An image failure whose message Warden does not know is still one: the
// container stops before Minecraft opens its log, and is not relaunched.
func TestSetupFailureWithoutKnownMessageOnRealServer(t *testing.T) {
	svc, id := fabricOnline(t, j4To)
	supervise(t, svc)
	ctx := audit.WithActor(context.Background(), "integration")
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)
	ref, err := mods.ParseRef("https://www.curseforge.com/minecraft/mc-mods/warden-does-not-exist-xyz", mods.Modrinth)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddMod(ctx, id, ref, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	v := waitView(t, svc, id, 6*time.Minute, "image failure", func(v servers.View) bool { return v.ImageFailure != nil })
	if v.ImageFailure.Code != "setup_failed" || v.State != servers.StateCrashed {
		t.Fatalf("image failure: %+v in state %s", v.ImageFailure, v.State)
	}
	time.Sleep(75 * time.Second)
	if n := countEvents(t, svc, id, servers.EventCrash); n != 0 {
		t.Fatalf("%d crash events: relaunched", n)
	}
}
