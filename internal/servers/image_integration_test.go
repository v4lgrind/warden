//go:build integration

package servers_test

// Facts about the itzg image that its documentation does not give, checked on
// real Docker and real Modrinth/CurseForge. What the image installs is checked
// with SETUP_ONLY: it prepares everything and exits without starting Minecraft.
// WARDEN_RECORD_IMAGE_LOGS=1 rewrites internal/imagelog/testdata/*.log.

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/docker"
	"warden/internal/mcversions"
)

const imageTestVersion = "26.3" // Fabric's latest stable when these facts were recorded

type imageRun struct {
	eng     docker.Engine
	name    string
	dataDir string
	port    int
	image   string
}

func newImageRun(t *testing.T) *imageRun {
	t.Helper()
	eng, err := docker.NewMoby()
	if err != nil {
		t.Fatal(err)
	}
	major, err := catalog.JavaMajor(context.Background(), imageTestVersion)
	if err != nil {
		t.Fatal(err)
	}
	r := &imageRun{eng: eng, name: fmt.Sprintf("warden-imgtest-%d", time.Now().UnixNano()%1e9),
		dataDir: t.TempDir(), port: freeMinecraftPort(t), image: mcversions.ImageFor(major)}
	if err := os.MkdirAll(filepath.Join(r.dataDir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Remove(context.Background(), r.name) })
	return r
}

// start (re)creates the container with extra env and waits until it is healthy
// or has exited. It returns whether it became healthy, the exit code and the log.
func (r *imageRun) start(t *testing.T, extra map[string]string) (healthy bool, exit int, log string) {
	t.Helper()
	ctx := context.Background()
	_ = r.eng.Remove(ctx, r.name)
	env := map[string]string{"EULA": "TRUE", "TYPE": "FABRIC", "VERSION": imageTestVersion, "MEMORY": "1536M",
		"UID": fmt.Sprint(os.Getuid()), "GID": fmt.Sprint(os.Getgid())}
	for k, v := range extra {
		env[k] = v
	}
	if err := r.eng.EnsureImage(ctx, r.image); err != nil {
		t.Fatal(err)
	}
	spec := docker.ContainerSpec{Name: r.name, Image: r.image, Env: env, HostPort: r.port, ContainerPort: 25565,
		DataDir: r.dataDir, MemoryLimitMB: 2048,
		Health: &docker.HealthSpec{Cmd: []string{"CMD-SHELL", "mc-health"}, Interval: 5 * time.Second, StartPeriod: 300 * time.Second, Retries: 3}}
	if err := r.eng.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.Start(ctx, r.name); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(7 * time.Minute)
	for {
		st, err := r.eng.Inspect(ctx, r.name)
		if err != nil {
			t.Fatal(err)
		}
		if st.Health == "healthy" || !st.Running || time.Now().After(deadline) {
			healthy, exit = st.Health == "healthy", st.ExitCode
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	rc, err := r.eng.Logs(ctx, r.name, 400, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if healthy {
		_ = r.eng.Stop(ctx, r.name, 60*time.Second)
	}
	return healthy, exit, string(b)
}

// prepare lets the image install what env asks for, without Minecraft.
func (r *imageRun) prepare(t *testing.T, env map[string]string) {
	t.Helper()
	env["SETUP_ONLY"] = "TRUE"
	if _, exit, log := r.start(t, env); exit != 0 {
		t.Fatalf("%v: exit %d\n%s", env, exit, tail(log, 40))
	}
}

func (r *imageRun) jars(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(r.dataDir, "mods"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jar") {
			out = append(out, e.Name())
		}
	}
	return out
}

func hasJar(jars []string, prefix string) bool {
	for _, j := range jars {
		if strings.HasPrefix(strings.ToLower(j), prefix) {
			return true
		}
	}
	return false
}

func recordImageLog(t *testing.T, name, log string) {
	t.Helper()
	t.Logf("%s (last lines):\n%s", name, tail(log, 40))
	if os.Getenv("WARDEN_RECORD_IMAGE_LOGS") != "1" {
		return
	}
	if err := os.WriteFile(filepath.Join("..", "imagelog", "testdata", name), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// manualJar is a minimal Fabric mod, as an admin would copy into mods/.
func manualJar(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write([]byte(`{"schemaVersion":1,"id":"wardenmanual","version":"1.0.0","name":"Warden Manual","environment":"*"}`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageKeepsManualJars(t *testing.T) {
	t.Parallel()
	r := newImageRun(t)
	if err := os.WriteFile(filepath.Join(r.dataDir, "mods", "warden-manual.jar"), manualJar(t), 0o644); err != nil {
		t.Fatal(err)
	}
	r.prepare(t, map[string]string{"MODRINTH_PROJECTS": "lithium"})
	if j := r.jars(t); !hasJar(j, "lithium") || !hasJar(j, "warden-manual") {
		t.Fatalf("after adding lithium: %v", j)
	}
	r.prepare(t, map[string]string{"MODRINTH_PROJECTS": ""})
	j := r.jars(t)
	if hasJar(j, "lithium") {
		t.Errorf("FACT: an emptied MODRINTH_PROJECTS does not remove lithium: %v", j)
	}
	if !hasJar(j, "warden-manual") {
		t.Fatalf("FACT CONTRADICTS THE DESIGN: the image removed a manual jar: %v", j)
	}
}

func TestImageDependenciesRequired(t *testing.T) {
	t.Parallel()
	r := newImageRun(t)
	// chunky requires fabric-api (Modrinth project P7dR8mSH).
	r.prepare(t, map[string]string{"MODRINTH_PROJECTS": "chunky", "MODRINTH_DOWNLOAD_DEPENDENCIES": "required"})
	if j := r.jars(t); !hasJar(j, "chunky") || !hasJar(j, "fabric-api") {
		t.Fatalf("jars: %v", j)
	}
}

func TestImageNoCompatibleVersion(t *testing.T) {
	t.Parallel()
	r := newImageRun(t)
	// phosphor stops at Minecraft 1.19.4.
	ok, exit, log := r.start(t, map[string]string{"MODRINTH_PROJECTS": "phosphor"})
	t.Logf("FACT: no compatible version → healthy=%v exit=%d", ok, exit)
	recordImageLog(t, "no_compatible_version.log", log)
}

func TestImageUnknownProject(t *testing.T) {
	t.Parallel()
	r := newImageRun(t)
	ok, exit, log := r.start(t, map[string]string{"MODRINTH_PROJECTS": "warden-does-not-exist-xyz"})
	t.Logf("FACT: unknown project → healthy=%v exit=%d", ok, exit)
	recordImageLog(t, "unknown_project.log", log)
}

func TestImageCurseForgeByLink(t *testing.T) {
	t.Parallel()
	r := newImageRun(t)
	r.prepare(t, map[string]string{"CURSEFORGE_FILES": "https://www.curseforge.com/minecraft/mc-mods/lithium"})
	if j := r.jars(t); !hasJar(j, "lithium") {
		t.Fatalf("jars: %v", j)
	}
	// chunky needs fabric-api, which CURSEFORGE_FILES does not resolve.
	r2 := newImageRun(t)
	ok, exit, log := r2.start(t, map[string]string{"CURSEFORGE_FILES": "https://www.curseforge.com/minecraft/mc-mods/chunky-pregenerator"})
	t.Logf("FACT: CurseForge missing dependency → healthy=%v exit=%d jars=%v", ok, exit, r2.jars(t))
	recordImageLog(t, "cf_missing_dependency.log", log)
}
