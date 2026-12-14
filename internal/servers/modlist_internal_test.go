package servers

import (
	"maps"
	"testing"
)

func TestModEnvBuildsImageVariables(t *testing.T) {
	entries := []ModEntry{
		{Source: "modrinth", Ref: "sodium", Enabled: true},
		{Source: "curseforge", Ref: "https://www.curseforge.com/minecraft/mc-mods/jei", Enabled: true},
		{Source: "modrinth", Ref: "lithium", Enabled: false},
		{Source: "modrinth", Ref: "chunky:AbCd1234", Enabled: true},
		{Source: "curseforge", Ref: "appleskin:4593548", Enabled: true},
	}
	got := modEnv(entries, []string{"modrinth", "curseforge"})
	want := map[string]string{
		"MODRINTH_PROJECTS":              "sodium,chunky:AbCd1234",
		"MODRINTH_DOWNLOAD_DEPENDENCIES": "required",
		"CURSEFORGE_FILES":               "https://www.curseforge.com/minecraft/mc-mods/jei,appleskin:4593548",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("env = %v", got)
	}
	if got := modEnv(nil, nil); len(got) != 0 {
		t.Fatalf("no mods ever: env = %v", got)
	}
}

func TestModEnvEmptyListClearsWhatImageAdded(t *testing.T) {
	// Every Modrinth entry disabled, CurseForge never used: the image must be
	// told the Modrinth list is now empty, and hear nothing about CurseForge.
	got := modEnv([]ModEntry{{Source: "modrinth", Ref: "sodium", Enabled: false}}, []string{"modrinth"})
	want := map[string]string{"MODRINTH_PROJECTS": ""}
	if !maps.Equal(got, want) {
		t.Fatalf("env = %v", got)
	}
}

func TestModEnvPinned(t *testing.T) {
	entries := []ModEntry{
		{ID: 1, Source: "modrinth", Ref: "waystones:ways-new", VersionID: "ways-new", Kind: "entry", Enabled: true},
		{ID: 2, Source: "modrinth", Ref: "balm:balm-new", VersionID: "balm-new", Kind: "dependency", Enabled: true, RequiredBy: []int64{1}},
		{ID: 3, Source: "modrinth", Ref: "sodium:s1", VersionID: "s1", Kind: "entry", Enabled: false},
		{ID: 4, Source: "modrinth", Ref: "only-for-sodium:x", VersionID: "x", Kind: "dependency", Enabled: true, RequiredBy: []int64{3}},
		{ID: 5, Source: "curseforge", Ref: "waystones:10031505", VersionID: "10031505", Kind: "entry", Enabled: true},
		{ID: 6, Source: "curseforge", Ref: "balm:9999", VersionID: "9999", Kind: "dependency", Enabled: true, RequiredBy: []int64{5}},
	}
	got := modEnv(entries, []string{"modrinth", "curseforge"})
	want := map[string]string{
		"MODRINTH_PROJECTS":              "waystones:ways-new,balm:balm-new",
		"MODRINTH_DOWNLOAD_DEPENDENCIES": "none",
		"CURSEFORGE_FILES":               "waystones:10031505,balm:9999",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("env = %v", got)
	}
}

func TestModEnvMixedKeepsRequired(t *testing.T) {
	entries := []ModEntry{
		{ID: 1, Source: "modrinth", Ref: "waystones:ways-new", VersionID: "ways-new", Kind: "entry", Enabled: true},
		{ID: 2, Source: "modrinth", Ref: "sodium", Kind: "entry", Enabled: true},
	}
	if got := modEnv(entries, nil); got["MODRINTH_DOWNLOAD_DEPENDENCIES"] != "required" || got["MODRINTH_PROJECTS"] != "waystones:ways-new,sodium" {
		t.Fatalf("env = %v", got)
	}
}
