package servers_test

import (
	"archive/tar"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"warden/internal/docker"
	"warden/internal/servers"
)

func TestDeriveStateTable(t *testing.T) {
	type h = servers.StateHints
	cases := []struct {
		name string
		st   docker.State
		h    h
		want string
	}{
		{"stopping wins", docker.State{Exists: true, Running: true, Health: "healthy"}, h{Transition: "stopping"}, "stopping"},
		{"starting during pull", docker.State{}, h{Transition: "starting"}, "starting"},
		{"absent no error", docker.State{}, h{}, "stopped"},
		{"absent with error", docker.State{}, h{LastError: "image_pull_failed"}, "crashed"},
		{"running healthy", docker.State{Exists: true, Running: true, Health: "healthy"}, h{}, "online"},
		{"running starting", docker.State{Exists: true, Running: true, Health: "starting"}, h{}, "starting"},
		{"running no health yet", docker.State{Exists: true, Running: true}, h{}, "starting"},
		{"unhealthy after being online", docker.State{Exists: true, Running: true, Health: "unhealthy"}, h{EverHealthy: true}, "unresponsive"},
		{"unhealthy never online (slow start)", docker.State{Exists: true, Running: true, Health: "unhealthy"}, h{}, "starting"},
		{"exited non-zero", docker.State{Exists: true, ExitCode: 1}, h{}, "crashed"},
		{"exited non-zero, handled as not a crash", docker.State{Exists: true, ExitCode: 137}, h{ExitHandled: true}, "stopped"},
		{"oom killed", docker.State{Exists: true, ExitCode: 0, OOMKilled: true}, h{}, "crashed"},
		{"gave up", docker.State{Exists: true, ExitCode: 1}, h{LastError: "exited:1", ExitHandled: true}, "crashed"},
		{"exited cleanly", docker.State{Exists: true, ExitCode: 0}, h{}, "stopped"},
		{"created never started with error", docker.State{Exists: true}, h{LastError: "port_in_use"}, "crashed"},
	}
	for _, c := range cases {
		if got := servers.DeriveState(c.st, c.h); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestCrashReason(t *testing.T) {
	for _, c := range []struct {
		st      docker.State
		lastErr string
		want    string
	}{
		{docker.State{}, "image_pull_failed", "image_pull_failed"},
		{docker.State{Exists: true, ExitCode: 137}, "", "exited:137"},
		{docker.State{Exists: true, OOMKilled: true, ExitCode: 137}, "", "oom"},
		{docker.State{Exists: true, Running: true, Health: "unhealthy"}, "", "unhealthy"},
		{docker.State{Exists: true, Running: true, Health: "healthy"}, "", ""},
	} {
		if got := servers.CrashReason(c.st, c.lastErr); got != c.want {
			t.Errorf("CrashReason(%+v, %q) = %q, want %q", c.st, c.lastErr, got, c.want)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Survie des potes !":    "survie-des-potes",
		"Créatif":               "creatif",
		"":                      "server",
		"!!!":                   "server",
		"Modded — Create":       "modded-create",
		strings.Repeat("a", 50): strings.Repeat("a", 32),
		"Ünïcödé  SPACES--x":    "unicode-spaces-x",
	} {
		if got := servers.Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseList(t *testing.T) {
	cases := []struct {
		out  string
		want servers.Players
		ok   bool
	}{
		{"There are 0 of a max of 20 players online: \n", servers.Players{Online: 0, Max: 20}, true},
		{"There are 2 of a max of 20 players online: Alex, Noor\n", servers.Players{Online: 2, Max: 20, Names: []string{"Alex", "Noor"}}, true},
		{"§6There are §c1§6 of a max of §c10§6 players online: §fSteve", servers.Players{Online: 1, Max: 10, Names: []string{"Steve"}}, true},
		{"Unknown command", servers.Players{}, false},
	}
	for _, c := range cases {
		got, ok := servers.ParseList(c.out)
		if ok != c.ok || got.Online != c.want.Online || got.Max != c.want.Max || strings.Join(got.Names, ",") != strings.Join(c.want.Names, ",") {
			t.Errorf("ParseList(%q) = %+v %v, want %+v %v", c.out, got, ok, c.want, c.ok)
		}
	}
}

func TestArchiveRoundTrip(t *testing.T) {
	src := filepath.Join(t.TempDir(), "survie")
	if err := os.MkdirAll(filepath.Join(src, "data", "world"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(src, "data", "world", "level.dat"), []byte("LEVEL"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "data", "server.properties"), []byte("motd=hi\n"), 0o644)
	dst := filepath.Join(t.TempDir(), "backups", "survie", "survie.tar.zst")

	if err := servers.Archive(src, dst); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			files[h.Name] = string(b)
		}
	}
	if files["data/world/level.dat"] != "LEVEL" || files["data/server.properties"] != "motd=hi\n" {
		t.Fatalf("archive content = %v", files)
	}
}
