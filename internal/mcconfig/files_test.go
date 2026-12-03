package mcconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"warden/internal/mcconfig"
)

// serverDir returns a server data folder opened as a root, plus a file outside
// it that a hostile container would like Warden to overwrite (warden.yaml).
func serverDir(t *testing.T) (*os.Root, string, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "warden.yaml")
	if err := os.WriteFile(outside, []byte("secret: keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root, dir, outside
}

func untouched(t *testing.T, outside string) {
	t.Helper()
	if b, _ := os.ReadFile(outside); string(b) != "secret: keep\n" {
		t.Fatalf("file outside the server folder changed: %q", b)
	}
}

func TestWriteFileAtomicKeepsBak(t *testing.T) {
	root, dir, _ := serverDir(t)
	path := filepath.Join(dir, "server.properties")
	_ = os.WriteFile(path, []byte("a=1\n"), 0o640)
	if err := mcconfig.WriteFileAtomic(root, "server.properties", []byte("a=2\n")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	bak, _ := os.ReadFile(path + ".bak")
	if string(got) != "a=2\n" || string(bak) != "a=1\n" {
		t.Fatalf("file %q bak %q", got, bak)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %o", st.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.tmp*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
	// A file that does not exist yet is created, in a subfolder too.
	if err := mcconfig.WriteFileAtomic(root, "config/new.yml", []byte("a: 1\n")); err != nil {
		t.Fatal(err)
	}
}

func TestWriteFileAtomicDoesNotFollowBakSymlink(t *testing.T) {
	root, dir, outside := serverDir(t)
	_ = os.WriteFile(filepath.Join(dir, "server.properties"), []byte("evil=1\n"), 0o644)
	if err := os.Symlink(outside, filepath.Join(dir, "server.properties.bak")); err != nil {
		t.Fatal(err)
	}
	if err := mcconfig.WriteFileAtomic(root, "server.properties", []byte("a=2\n")); err != nil {
		t.Fatal(err)
	}
	untouched(t, outside)
	if st, _ := os.Lstat(filepath.Join(dir, "server.properties.bak")); st.Mode()&os.ModeSymlink != 0 {
		t.Fatal(".bak is still a symlink")
	}
}

func TestSymlinkedFilesAreRefused(t *testing.T) {
	root, dir, outside := serverDir(t)
	if err := os.Symlink(outside, filepath.Join(dir, "server.properties")); err != nil {
		t.Fatal(err)
	}
	if _, err := mcconfig.ReadFile(root, "server.properties"); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("read through symlink: %v", err)
	}
	if err := mcconfig.WriteFileAtomic(root, "server.properties", []byte("a=1\n")); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("write through symlink: %v", err)
	}
	untouched(t, outside)
	// A symlinked folder pointing outside cannot be walked through either.
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "config")); err != nil {
		t.Fatal(err)
	}
	if _, err := mcconfig.ReadFile(root, "config/warden.yaml"); err == nil {
		t.Fatal("read through a symlinked folder")
	}
	if err := mcconfig.WriteFileAtomic(root, "config/warden.yaml", []byte("x")); err == nil {
		t.Fatal("write through a symlinked folder")
	}
	untouched(t, outside)
}

func TestReadFileMissingAndSpecial(t *testing.T) {
	root, dir, _ := serverDir(t)
	if _, err := mcconfig.ReadFile(root, "nope.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mcconfig.ReadFile(root, "pipe.txt"); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("fifo: %v", err)
	}
}
