package servers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cachedFor(id string) int {
	jarMetas.mu.Lock()
	defer jarMetas.mu.Unlock()
	n := 0
	for k := range jarMetas.m {
		if strings.HasPrefix(k, id+"\x00") {
			n++
		}
	}
	return n
}

// The metadata cache keeps only the jars of the last scan: replaced or
// deleted jars do not pile up.
func TestJarMetaCacheForgetsOldFiles(t *testing.T) {
	s := &Service{DataDir: t.TempDir()}
	sv := Server{ID: "cache-test", Type: "fabric"}
	dir := filepath.Join(s.dataPath(sv.ID), "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, content := range []string{"a", "bb", "ccc"} {
		_ = os.WriteFile(filepath.Join(dir, "lithium.jar"), []byte(content), 0o644)
		if i == 2 {
			_ = os.Remove(filepath.Join(dir, "lithium.jar"))
			_ = os.WriteFile(filepath.Join(dir, "sodium.jar"), []byte(content), 0o644)
		}
		if _, err := s.scanJars(sv); err != nil {
			t.Fatal(err)
		}
	}
	if n := cachedFor(sv.ID); n != 1 {
		t.Fatalf("%d cached entries, want 1", n)
	}
}

// Counting the jars at a start opens none of them (a modpack can hold hundreds).
func TestCountJarsReadsNoMetadata(t *testing.T) {
	s := &Service{DataDir: t.TempDir()}
	sv := Server{ID: "count-test", Type: "fabric"}
	dir := filepath.Join(s.dataPath(sv.ID), "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.jar", "b.jar", "c.jar.disabled", "notes.txt"} {
		_ = os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644)
	}
	if n := s.countJars(sv); n != 2 {
		t.Fatalf("count = %d", n)
	}
	if n := cachedFor(sv.ID); n != 0 {
		t.Fatalf("%d jars read", n)
	}
}

// An upload over the limit is refused and leaves no partial file.
func TestWriteBoundedRefusesTooLarge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pack.zip")
	err := writeBounded(path, strings.NewReader("0123456789x"), 10)
	if fe, ok := err.(FieldError); !ok || fe.Code != "file_too_large" {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("partial file kept: %v", err)
	}
	if err := writeBounded(path, strings.NewReader("0123456789"), 10); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
}
