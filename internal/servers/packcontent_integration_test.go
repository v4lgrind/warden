//go:build integration

package servers_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"warden/internal/servers"
)

// Two tiny Fabric 1.20.1 packs (Fabric API, FerriteCore, AppleSkin), sent as files; the
// CurseForge one adds Subtle Effects and what it needs (Fzzy Config, Kotlin, loader 0.20.1).
const (
	appleSkinMR = "EsAfCjCV"
	// The image leaves AppleSkin out of CurseForge packs (client mod): FerriteCore is left out instead.
	ferriteCoreCF = "459857"
	// Subtle Effects forbids third-party downloads: the image gets a 403 for it.
	subtleEffectsCF = "1023913"
	mrIndex         = `{"formatVersion":1,"game":"minecraft","versionId":"1.0","name":"Warden MR Test","files":[
{"path":"mods/fabric-api-0.92.13+1.20.1.jar","hashes":{"sha1":"075a98bb7ad393f2965f10a129302074e1d61074","sha512":"fbb0b2f252a5495a65a14f0a12ae850584b0504b0690aaf10442a22c518e1563456605b892889f334ac3b5c78d215c70ddb50483a463f59682689ad8997bf3ff"},"downloads":["https://cdn.modrinth.com/data/P7dR8mSH/versions/yrEIcolH/fabric-api-0.92.13%2B1.20.1.jar"],"fileSize":2137259,"env":{"client":"required","server":"required"}},
{"path":"mods/ferritecore-6.0.1-fabric.jar","hashes":{"sha1":"8fa3b84fc5860dbc30fdf8cced02af68dffcf3fa","sha512":"9b7dc686bfa7937815d88c7bbc6908857cd6646b05e7a96ddbdcada328a385bd4ba056532cd1d7df9d2d7f4265fd48bd49ff683f217f6d4e817177b87f6bc457"},"downloads":["https://cdn.modrinth.com/data/uXXizFIs/versions/unerR5MN/ferritecore-6.0.1-fabric.jar"],"fileSize":125197,"env":{"client":"required","server":"required"}},
{"path":"mods/appleskin-fabric-mc1.20.1-2.5.2.jar","hashes":{"sha1":"f859bb13130788ae2dc2e76a9c80c89e4bbbef5f","sha512":"712ca0f86050ab3c6dbdbe62c5d9fabe77837d70529d1cd686f915a5f09d3a4f71ad4d3866984fbdded63ae2eb1c1ceedfb3386253510ee3a54857f77677e4f4"},"downloads":["https://cdn.modrinth.com/data/EsAfCjCV/versions/N5XeV21r/appleskin-fabric-mc1.20.1-2.5.2.jar"],"fileSize":1097240,"env":{"client":"required","server":"required"}}],
"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.10"}}`
	cfManifest = `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"fabric-0.20.1","primary":true}]},
"manifestType":"minecraftModpack","manifestVersion":1,"name":"Warden Exclude Test","version":"1.0","author":"test","overrides":"overrides",
"files":[{"projectID":306612,"fileID":10034199,"required":true},{"projectID":248787,"fileID":7517366,"required":true},
{"projectID":459857,"fileID":4810977,"required":true},{"projectID":1023913,"fileID":10026576,"required":true},
{"projectID":1005914,"fileID":8883561,"required":true},{"projectID":308769,"fileID":9968262,"required":true}]}`
	// Both packs carry this jar in their zip (overrides/mods), as Homestead does.
	bundledJar = "memoryleakfix-fabric-1.17+-1.1.5.jar"
)

// packZip is a pack file: its manifest, and bundledJar under overrides/mods/.
func packZip(t *testing.T, manifestName, manifest string) []byte {
	t.Helper()
	jar := modrinthFile(t, "https://cdn.modrinth.com/data/NRjRiSSD/versions/5xvCCRjJ/memoryleakfix-fabric-1.17%2B-1.1.5.jar")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		body []byte
	}{{manifestName, []byte(manifest)}, {"overrides/mods/" + bundledJar, jar}} {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(f.body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A Modrinth pack: a mod left out goes away, comes back when put back, and a
// jar imported by hand stays through it all.
func TestModpackContentModrinth(t *testing.T) {
	t.Parallel()
	off := ""
	svc, id := created(t, servers.CreateInput{Type: "modpack", MemoryMB: 2048, BackupSchedule: &off},
		func(svc *servers.Service, in *servers.CreateInput) {
			supervise(t, svc) // it tells image failures and marks the pack synchronised
			token, err := svc.StagePackFile(asAdmin(), "test.mrpack", bytes.NewReader(packZip(t, "modrinth.index.json", mrIndex)))
			if err != nil {
				t.Fatal(err)
			}
			in.Pack = &servers.PackInput{Source: "modrinth", Upload: token}
		})
	waitState(t, svc, id, servers.StateOnline, 12*time.Minute)
	packWorld(t, svc, id, appleSkinMR)
}

// A CurseForge pack with a mod the image cannot download: the start fails, its
// file imported under another name fills the gap, then the same exclusion
// story as on Modrinth.
func TestModpackContentCurseForge(t *testing.T) {
	key := os.Getenv("WARDEN_TEST_CURSEFORGE_API_KEY")
	if key == "" {
		t.Skip("WARDEN_TEST_CURSEFORGE_API_KEY not set")
	}
	t.Parallel()
	off := ""
	svc, id := created(t, servers.CreateInput{Type: "modpack", MemoryMB: 2048, BackupSchedule: &off},
		func(svc *servers.Service, in *servers.CreateInput) {
			supervise(t, svc) // it tells image failures and marks the pack synchronised
			token, err := svc.StagePackFile(asAdmin(), "test.zip", bytes.NewReader(packZip(t, "manifest.json", cfManifest)))
			if err != nil {
				t.Fatal(err)
			}
			// A real pack of that Minecraft version for the name; the content is the file's.
			in.Pack = &servers.PackInput{Source: "curseforge", Ref: "homestead-cozy", Upload: token}
		}, "WARDEN_CURSEFORGE_API_KEY="+key)

	step(t, "the refused download is told and listed", func(t *testing.T) {
		waitView(t, svc, id, 8*time.Minute, "image failure download_failed", func(v servers.View) bool {
			return v.ImageFailure != nil && v.ImageFailure.Code == "download_failed"
		})
		if st := packStatus(t, svc, id); st[subtleEffectsCF] != servers.PackFailed {
			t.Fatalf("statuses %v", st)
		}
	})
	step(t, "its file, under another name, fills the gap", func(t *testing.T) {
		jar := modrinthFile(t, "https://cdn.modrinth.com/data/4q8UOK1d/versions/ypVmqhwr/SubtleEffects-fabric-1.20.1-1.15.3.jar")
		got, err := svc.ImportMod(asAdmin(), id, "subtle.jar", bytes.NewReader(jar))
		if err != nil || len(got) != 1 || got[0].Folder != "downloads" || got[0].File != "SubtleEffects-fabric-1.20.1-1.15.3.jar" {
			t.Fatalf("import %+v %v", got, err)
		}
		if st := packStatus(t, svc, id); st[subtleEffectsCF] != servers.PackReady {
			t.Fatalf("statuses %v", st)
		}
		restart(t, svc, id)
		if st := packStatus(t, svc, id); st[subtleEffectsCF] != servers.PackInstalled {
			t.Fatalf("statuses %v", st)
		}
	})
	packWorld(t, svc, id, ferriteCoreCF)
}

// packWorld walks an online pack server through an import, an exclusion and a
// re-inclusion, of a mod the image downloads and of a jar carried in the zip.
func packWorld(t *testing.T, svc *servers.Service, id, project string) {
	t.Helper()
	ctx := asAdmin()
	var file string
	step(t, "every mod of the pack is installed, or left out by the image", func(t *testing.T) {
		mv, err := svc.Mods(ctx, id)
		if err != nil || mv.Pack == nil || len(mv.Pack.Mods) == 0 {
			t.Fatalf("pack view %+v %v", mv.Pack, err)
		}
		for _, m := range mv.Pack.Mods {
			if m.Status != servers.PackInstalled && m.Status != servers.PackSkipped {
				t.Fatalf("%s: %s", m.Name, m.Status)
			}
			if m.ProjectID == project {
				file = m.File
			}
		}
		if file == "" {
			t.Fatalf("%s not on disk", project)
		}
	})
	step(t, "an imported jar is a mod added by hand", func(t *testing.T) {
		jar := modrinthFile(t, "https://cdn.modrinth.com/data/gvQqBUqZ/versions/iEcXOkz4/lithium-fabric-mc1.20.1-0.11.4.jar")
		got, err := svc.ImportMod(ctx, id, "lithium.jar", bytes.NewReader(jar))
		if err != nil || len(got) != 1 || got[0].Folder != "mods" {
			t.Fatalf("import %+v %v", got, err)
		}
		restart(t, svc, id)
		if origin := originOf(t, svc, id, "lithium.jar"); origin != "manual" {
			t.Fatalf("lithium.jar: %q", origin)
		}
	})
	step(t, "a mod left out goes away at the next start", func(t *testing.T) {
		if err := svc.SetPackExclusion(ctx, id, project, true); err != nil {
			t.Fatal(err)
		}
		restart(t, svc, id)
		jars := jarFiles(t, svc, id)
		if slices.Contains(jars, file) || !slices.Contains(jars, "lithium.jar") {
			t.Fatalf("jars %v", jars)
		}
		if st := packStatus(t, svc, id); st[project] != servers.PackExcluded {
			t.Fatalf("statuses %v", st)
		}
	})
	step(t, "put back, it returns; the hand-added jar is still there", func(t *testing.T) {
		if err := svc.SetPackExclusion(ctx, id, project, false); err != nil {
			t.Fatal(err)
		}
		restart(t, svc, id)
		jars := jarFiles(t, svc, id)
		if !slices.Contains(jars, file) || !slices.Contains(jars, "lithium.jar") {
			t.Fatalf("jars %v", jars)
		}
		if st := packStatus(t, svc, id); st[project] != servers.PackInstalled {
			t.Fatalf("statuses %v", st)
		}
	})
	step(t, "a jar carried in the zip is left out by its file name", func(t *testing.T) {
		if !slices.Contains(jarFiles(t, svc, id), bundledJar) {
			t.Fatalf("%s not installed from the zip: %v", bundledJar, jarFiles(t, svc, id))
		}
		if err := svc.SetPackExclusion(ctx, id, bundledJar, true); err != nil {
			t.Fatal(err)
		}
		restart(t, svc, id)
		if jars := jarFiles(t, svc, id); slices.Contains(jars, bundledJar) || !slices.Contains(jars, "lithium.jar") {
			t.Fatalf("jars %v", jars)
		}
		if st := packStatus(t, svc, id); st[bundledJar] != servers.PackExcluded {
			t.Fatalf("statuses %v", st)
		}
	})
	step(t, "put back, the jar from the zip returns", func(t *testing.T) {
		if err := svc.SetPackExclusion(ctx, id, bundledJar, false); err != nil {
			t.Fatal(err)
		}
		restart(t, svc, id)
		if jars := jarFiles(t, svc, id); !slices.Contains(jars, bundledJar) {
			t.Fatalf("jars %v", jars)
		}
		if st := packStatus(t, svc, id); st[bundledJar] != servers.PackInstalled {
			t.Fatalf("statuses %v", st)
		}
	})
}

func packStatus(t *testing.T, svc *servers.Service, id string) map[string]string {
	t.Helper()
	mv, err := svc.Mods(asAdmin(), id)
	if err != nil || mv.Pack == nil {
		t.Fatalf("pack view %v", err)
	}
	out := map[string]string{}
	for _, m := range mv.Pack.Mods {
		if m.Bundled {
			out[m.FileName] = m.Status
		} else {
			out[m.ProjectID] = m.Status
		}
	}
	return out
}

func originOf(t *testing.T, svc *servers.Service, id, file string) string {
	t.Helper()
	mv, err := svc.Mods(asAdmin(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mv.Installed {
		if m.File == file {
			return m.Origin
		}
	}
	return ""
}

// modrinthFile downloads a jar from Modrinth's CDN; the test is skipped when it cannot.
func modrinthFile(t *testing.T, link string) []byte {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, link, nil)
	req.Header.Set("User-Agent", "warden-test")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Skipf("Modrinth unreachable: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Skipf("Modrinth: %s for %s", res.Status, link)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		t.Skipf("Modrinth: %v", err)
	}
	return b
}
