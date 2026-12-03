package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"warden/internal/servers"
)

func (e *env) data(rel string) string {
	return filepath.Join(e.dataDir, "servers", "survie", "data", rel)
}

func (e *env) put(t *testing.T, rel, content string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(e.data(rel)), 0o755)
	if err := os.WriteFile(e.data(rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func filesServer(t *testing.T) *env {
	t.Helper()
	e := createdServer(t)
	e.put(t, "server.properties", "motd=x\n")
	e.put(t, "config/sodium.json", `{"a": 1}`)
	e.put(t, "config/create-common.toml", "[worldgen]\nenabled = true\n")
	e.put(t, "plugins/Essentials/config.yml", "ops-name-color: '4'\n")
	e.put(t, "world/level.dat", "LEVEL")
	e.put(t, "world/data/raids.json", "{}")
	e.put(t, "logs/latest.log", "log")
	e.put(t, "libraries/x/y.json", "{}")
	e.put(t, ".rcon-cli.env", "password=secret")
	e.put(t, "paper.jar", "jar")
	return e
}

func paths(fs []servers.FileInfo) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Path)
	}
	return strings.Join(out, ",")
}

func TestListSkipsExcludedDirs(t *testing.T) {
	e := filesServer(t)
	fs, err := e.svc.ConfigFiles(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(fs); got != "config/create-common.toml,config/sodium.json,plugins/Essentials/config.yml" {
		t.Fatalf("files = %s", got)
	}
}

func codeOf(err error) string {
	var fe servers.FieldError
	if errors.As(err, &fe) {
		return fe.Code
	}
	return ""
}

func TestTraversalRefused(t *testing.T) {
	e := filesServer(t)
	_ = os.WriteFile(filepath.Join(e.dataDir, "warden.yaml.txt"), []byte("outside"), 0o644)
	for _, p := range []string{"../../warden.yaml.txt", "/etc/passwd", "config/../../x.txt", "", ".", "a\x00b.txt"} {
		if _, err := e.svc.ReadFile(ctx(), "survie", p); codeOf(err) != "path_invalid" {
			t.Errorf("ReadFile(%q) err = %v", p, err)
		}
		if err := e.svc.WriteFile(ctx(), "survie", p, []byte("x")); codeOf(err) != "path_invalid" {
			t.Errorf("WriteFile(%q) err = %v", p, err)
		}
	}
}

func TestForbiddenFiles(t *testing.T) {
	e := filesServer(t)
	for _, p := range []string{".rcon-cli.env", "world/data/raids.json", "logs/latest.log", "paper.jar", "libraries/x/y.json"} {
		if _, err := e.svc.ReadFile(ctx(), "survie", p); codeOf(err) != "path_forbidden" {
			t.Errorf("ReadFile(%q) err = %v", p, err)
		}
	}
}

func TestSymlinkRefused(t *testing.T) {
	e := filesServer(t)
	outside := filepath.Join(t.TempDir(), "secret.yml")
	_ = os.WriteFile(outside, []byte("secret: 1\n"), 0o644)
	if err := os.Symlink(outside, e.data("config/evil.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), e.data("plugins/linkdir")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"config/evil.yml", "plugins/linkdir/secret.yml"} {
		if _, err := e.svc.ReadFile(ctx(), "survie", p); codeOf(err) != "path_forbidden" {
			t.Errorf("ReadFile(%q) err = %v", p, err)
		}
	}
	if fs, _ := e.svc.ConfigFiles(ctx(), "survie"); strings.Contains(paths(fs), "evil") || strings.Contains(paths(fs), "linkdir") {
		t.Fatal("symlinks listed")
	}
}

func TestTooLarge(t *testing.T) {
	e := filesServer(t)
	e.put(t, "config/huge.txt", strings.Repeat("x", 2<<20))
	if _, err := e.svc.ReadFile(ctx(), "survie", "config/huge.txt"); codeOf(err) != "file_too_large" {
		t.Fatalf("read err = %v", err)
	}
	if err := e.svc.WriteFile(ctx(), "survie", "config/sodium.json", []byte(strings.Repeat(" ", 2<<20))); codeOf(err) != "file_too_large" {
		t.Fatalf("write err = %v", err)
	}
}

func TestSyntaxErrorWithLine(t *testing.T) {
	e := filesServer(t)
	for _, c := range []struct {
		path, content string
		line          int
	}{
		{"plugins/Essentials/config.yml", "a: 1\nb: c: d\n", 2},
		{"config/sodium.json", "{\n  \"a\": 1,\n  oops\n}", 3},
		{"config/create-common.toml", "[worldgen]\nenabled = \n", 2},
	} {
		err := e.svc.WriteFile(ctx(), "survie", c.path, []byte(c.content))
		var se *servers.SyntaxError
		if !errors.As(err, &se) || se.Line != c.line {
			t.Errorf("%s: err = %v, want syntax error at line %d", c.path, err, c.line)
		}
	}
	if b, _ := os.ReadFile(e.data("config/sodium.json")); string(b) != `{"a": 1}` {
		t.Fatal("invalid content was written")
	}
}

func TestWriteAtomicWithBak(t *testing.T) {
	e := filesServer(t)
	if err := e.svc.WriteFile(ctx(), "survie", "config/sodium.json", []byte(`{"a": 2}`)); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(e.data("config/sodium.json"))
	bak, _ := os.ReadFile(e.data("config/sodium.json.bak"))
	if string(got) != `{"a": 2}` || string(bak) != `{"a": 1}` {
		t.Fatalf("file %q bak %q", got, bak)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	if v := e.state(t, "survie"); !slices.Contains(v.PendingChanges, "file.config/sodium.json") {
		t.Fatalf("pending = %v", v.PendingChanges)
	}
	b, err := e.svc.ReadFile(ctx(), "survie", "config/sodium.json")
	if err != nil || string(b) != `{"a": 2}` {
		t.Fatalf("%q %v", b, err)
	}
	if err := e.svc.WriteFile(ctx(), "survie", "config/new.yml", []byte("a: 1\n")); codeOf(err) != "not_found" {
		t.Fatalf("creating a file: %v", err)
	}
}

func TestServerPropertiesNotInEditor(t *testing.T) {
	e := filesServer(t) // server.properties holds rcon.password and Warden-managed ports: the form edits it
	if _, err := e.svc.ReadFile(ctx(), "survie", "server.properties"); codeOf(err) != "path_forbidden" {
		t.Fatalf("read: %v", err)
	}
	if err := e.svc.WriteFile(ctx(), "survie", "server.properties", []byte("enable-rcon=false\n")); codeOf(err) != "path_forbidden" {
		t.Fatalf("write: %v", err)
	}
}
