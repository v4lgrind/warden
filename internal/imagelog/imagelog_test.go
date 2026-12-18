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

// A pack file the CDN refuses (403): the retries run out and the install stops.
// The file is named deep in the stack trace, far from the end of the log.
func TestClassifyDownloadFailed(t *testing.T) {
	got, ok := imagelog.Classify(lines(t, "cf_download_403.log"))
	want := imagelog.File{Mod: "Subtle Effects", File: "SubtleEffects-fabric-1.20.1-1.15.3.jar"}
	if !ok || got.Code != "download_failed" || got.Subject != "Subtle Effects" || len(got.Files) != 1 || got.Files[0] != want {
		t.Fatalf("%+v, %v", got, ok)
	}
}

// A retry that ends up working is no failure.
func TestClassifyRetryThatWorked(t *testing.T) {
	log := []string{
		"[mc-image-helper] 08:44:54.540 WARN  : Retry #1 download of a.jar @ A:A 1.0 due to FailedRequestException: HTTP request of https://x/a.jar failed with 503",
		"[mc-image-helper] 08:44:55.000 INFO  : Downloaded mod file mods/a.jar",
	}
	if f, ok := imagelog.Classify(log); ok {
		t.Fatalf("classified as %+v", f)
	}
}

// A failed request that is not a pack file's download (an API, a loader's metadata) names no file.
func TestClassifyFailedRequestWithoutRetry(t *testing.T) {
	log := []string{
		"[mc-image-helper] 08:47:28.221 ERROR : 'install-curseforge' command failed. Version is 1.82.0",
		"Caused by: FailedRequestException(uri=https://api.curseforge.com/v1/mods/search?gameId=432, statusCode=403, body=Forbidden)",
	}
	if f, ok := imagelog.Classify(log); ok && f.Code == "download_failed" {
		t.Fatalf("classified as %+v", f)
	}
}
