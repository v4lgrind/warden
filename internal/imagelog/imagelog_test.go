package imagelog_test

import (
	"os"
	"strings"
	"testing"

	"warden/internal/imagelog"
)

func lines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(b), "\n")
}

func TestClassifyRecordedLogs(t *testing.T) {
	cases := []struct {
		file string
		want imagelog.Failure
	}{
		{"no_compatible_version.log", imagelog.Failure{Code: "no_compatible_version", Subject: "Phosphor"}},
		{"unknown_project.log", imagelog.Failure{Code: "project_not_found", Subject: "warden-does-not-exist-xyz"}},
		{"cf_missing_dependency.log", imagelog.Failure{Code: "missing_dependency", Subject: "Chunky", Needs: "fabric-api"}},
	}
	for _, c := range cases {
		got, ok := imagelog.Classify(lines(t, c.file))
		if !ok || got.Code != c.want.Code || got.Subject != c.want.Subject || got.Needs != c.want.Needs {
			t.Errorf("%s: %+v, %v", c.file, got, ok)
		}
	}
}

func TestClassifyIgnoresOrdinaryCrash(t *testing.T) {
	crash := []string{
		"[12:00:01] [Server thread/INFO]: Done (3.2s)! For help, type \"help\"",
		"[12:05:00] [Server thread/ERROR]: Encountered an unexpected exception",
		"java.lang.NullPointerException: Cannot invoke \"net.minecraft.world.Entity.tick()\"",
		"\tat net.minecraft.server.MinecraftServer.tick(MinecraftServer.java:900)",
		"[12:05:00] [Server thread/ERROR]: This crash report has been saved to: /data/crash-reports/crash.txt",
	}
	if f, ok := imagelog.Classify(crash); ok {
		t.Fatalf("ordinary crash classified as %+v", f)
	}
	if _, ok := imagelog.Classify(nil); ok {
		t.Fatal("empty log classified")
	}
}
