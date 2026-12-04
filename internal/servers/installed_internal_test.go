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
