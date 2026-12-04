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
