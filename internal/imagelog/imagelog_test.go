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
		{"cf_file_missing_dependency.log", imagelog.Failure{Code: "missing_dependency", Subject: "Craftable Smithing Templates", Needs: "fabric-api"}},
		{"cf_pack_missing_dependency.log", imagelog.Failure{Code: "missing_dependency", Subject: "Enchancement", Needs: "enchdesc"}},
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

// Every file the pack cannot download is named, with its download page.
func TestClassifyManualDownloads(t *testing.T) {
	got, ok := imagelog.Classify(lines(t, "manual_download.log"))
	want := []imagelog.File{
		{Mod: "Toast Manager", File: "ToastManager-1.18.2-1.0.1.jar", URL: "https://www.curseforge.com/minecraft/mc-mods/toast-manager/download/3743216"},
		{Mod: "Display Case", File: "displaycase-1.0.6.jar", URL: "https://www.curseforge.com/minecraft/mc-mods/display-case/download/3709814"},
	}
	if !ok || got.Code != "manual_download_needed" || got.Subject != "Toast Manager" || len(got.Files) != 2 {
		t.Fatalf("%+v, %v", got, ok)
	}
	for i := range want {
		if got.Files[i] != want[i] {
			t.Errorf("file %d = %+v, want %+v", i, got.Files[i], want[i])
		}
	}
}

// Without the summary table, the per-mod warnings still name the files.
func TestClassifyManualDownloadsFromWarningsOnly(t *testing.T) {
	var warn []string
	for _, l := range lines(t, "manual_download.log") {
		if strings.Contains(l, "WARN") {
			warn = append(warn, l)
		}
	}
	got, ok := imagelog.Classify(warn)
	if !ok || got.Code != "manual_download_needed" || len(got.Files) != 2 ||
		got.Files[1] != (imagelog.File{Mod: "Display Case", File: "Display Case 1.0.6", URL: "https://www.curseforge.com/minecraft/mc-mods/display-case"}) {
		t.Fatalf("%+v, %v", got, ok)
	}
}
