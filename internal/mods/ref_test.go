package mods_test

import (
	"errors"
	"testing"

	"warden/internal/mods"
)

func TestParseRefTable(t *testing.T) {
	cf := "https://www.curseforge.com/minecraft/mc-mods/"
	ok := []struct {
		in, def string
		want    mods.Ref
	}{
		{"https://modrinth.com/mod/sodium", "modrinth", mods.Ref{Source: "modrinth", Value: "sodium", Slug: "sodium", PageURL: "https://modrinth.com/mod/sodium"}},
		{"  https://modrinth.com/plugin/luckperms/  ", "modrinth", mods.Ref{Source: "modrinth", Value: "luckperms", Slug: "luckperms", PageURL: "https://modrinth.com/plugin/luckperms"}},
		{"https://modrinth.com/datapack/terralith?tab=versions#top", "modrinth", mods.Ref{Source: "modrinth", Value: "terralith", Slug: "terralith", PageURL: "https://modrinth.com/datapack/terralith"}},
		{"modrinth.com/mod/lithium", "modrinth", mods.Ref{Source: "modrinth", Value: "lithium", Slug: "lithium", PageURL: "https://modrinth.com/mod/lithium"}},
		{"https://www.modrinth.com/mod/complementary", "modrinth", mods.Ref{Source: "modrinth", Value: "complementary", Slug: "complementary", PageURL: "https://modrinth.com/mod/complementary"}},
		{"HTTPS://Modrinth.com/Mod/Sodium/", "modrinth", mods.Ref{Source: "modrinth", Value: "sodium", Slug: "sodium", PageURL: "https://modrinth.com/mod/sodium"}},
		{"https://modrinth.com/mod/sodium/version/mc1.21.1-0.6.0+fabric", "modrinth", mods.Ref{Source: "modrinth", Value: "sodium:mc1.21.1-0.6.0+fabric", Slug: "sodium", Fixed: true, PageURL: "https://modrinth.com/mod/sodium"}},
		{"https://modrinth.com/mod/sodium/version/AbCd1234", "modrinth", mods.Ref{Source: "modrinth", Value: "sodium:AbCd1234", Slug: "sodium", Fixed: true, PageURL: "https://modrinth.com/mod/sodium"}},
		{"sodium", "modrinth", mods.Ref{Source: "modrinth", Value: "sodium", Slug: "sodium", PageURL: "https://modrinth.com/project/sodium"}},
		{"AANobbMI", "modrinth", mods.Ref{Source: "modrinth", Value: "AANobbMI", PageURL: "https://modrinth.com/project/AANobbMI"}},
		{cf + "jei", "modrinth", mods.Ref{Source: "curseforge", Value: cf + "jei", Slug: "jei", PageURL: cf + "jei"}},
		{"curseforge.com/minecraft/mc-mods/JEI/?x=1", "modrinth", mods.Ref{Source: "curseforge", Value: cf + "jei", Slug: "jei", PageURL: cf + "jei"}},
		{"https://www.curseforge.com/minecraft/bukkit-plugins/worldedit", "modrinth", mods.Ref{Source: "curseforge", Value: "https://www.curseforge.com/minecraft/bukkit-plugins/worldedit", Slug: "worldedit", PageURL: "https://www.curseforge.com/minecraft/bukkit-plugins/worldedit"}},
		{cf + "jei/files/4593548", "modrinth", mods.Ref{Source: "curseforge", Value: "jei:4593548", Slug: "jei", Fixed: true, PageURL: cf + "jei"}},
		{"curseforge:jei", "modrinth", mods.Ref{Source: "curseforge", Value: "jei", Slug: "jei"}},
		{"curseforge:238222", "modrinth", mods.Ref{Source: "curseforge", Value: "238222"}},
		{"jei", "curseforge", mods.Ref{Source: "curseforge", Value: "jei", Slug: "jei"}},
	}
	for _, c := range ok {
		got, err := mods.ParseRef(c.in, c.def)
		if err != nil || got != c.want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	bad := []string{
		// Not mods: they do not go in the mods folder.
		"https://modrinth.com/shader/complementary-reimagined", "https://modrinth.com/resourcepack/fresh-animations",
		// A bare value must start with a letter or digit: never a path or an option.
		"..", "../x", "--help", "-x", ".hidden", "curseforge:--x",
		"", "   ", "https://evil.example/mod/x", "https://modrinth.com/user/x", "https://modrinth.com/mod/",
		"https://modrinth.com/mod/sodium/gallery", "https://modrinth.com/mod/sodium/version/",
		"so dium", "x", "https://www.curseforge.com/minecraft/modpacks/atm9", cf + "jei/files/abc",
		"https://modrinth.com.evil.example/mod/sodium", "https://user@modrinth.com/mod/sodium",
		"curseforge:", "ftp://modrinth.com/mod/sodium", "../../etc/passwd", "sodium,lithium",
	}
	for _, in := range bad {
		if got, err := mods.ParseRef(in, "modrinth"); !errors.Is(err, mods.ErrRefInvalid) {
			t.Errorf("ParseRef(%q) = %+v, %v; want ErrRefInvalid", in, got, err)
		}
	}
}

func TestParsePackRef(t *testing.T) {
	cf := "https://www.curseforge.com/minecraft/modpacks/"
	ok := []struct {
		in, src string
		want    mods.PackRef
	}{
		{"https://modrinth.com/modpack/cobblemon-fabric", "curseforge", mods.PackRef{Source: "modrinth", Ref: "cobblemon-fabric", PageURL: "https://modrinth.com/modpack/cobblemon-fabric"}},
		{"modrinth.com/modpack/Cobblemon-Fabric/version/1.8.4?x#y", "modrinth", mods.PackRef{Source: "modrinth", Ref: "cobblemon-fabric", Version: "1.8.4", PageURL: "https://modrinth.com/modpack/cobblemon-fabric"}},
		{"cobblemon-fabric", "modrinth", mods.PackRef{Source: "modrinth", Ref: "cobblemon-fabric", PageURL: "https://modrinth.com/project/cobblemon-fabric"}},
		{"5FFgwNNP", "modrinth", mods.PackRef{Source: "modrinth", Ref: "5FFgwNNP", PageURL: "https://modrinth.com/project/5FFgwNNP"}},
		{cf + "all-the-mods-9/", "modrinth", mods.PackRef{Source: "curseforge", Ref: "all-the-mods-9", PageURL: cf + "all-the-mods-9"}},
		{cf + "all-the-mods-9/files/5555555", "curseforge", mods.PackRef{Source: "curseforge", Ref: "all-the-mods-9", Version: "5555555", PageURL: cf + "all-the-mods-9"}},
		{"all-the-mods-9", "curseforge", mods.PackRef{Source: "curseforge", Ref: "all-the-mods-9", PageURL: cf + "all-the-mods-9"}},
	}
	for _, c := range ok {
		if got, err := mods.ParsePackRef(c.in, c.src); err != nil || got != c.want {
			t.Errorf("ParsePackRef(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"", "https://modrinth.com/mod/sodium", "https://www.curseforge.com/minecraft/mc-mods/jei",
		"238222", "https://evil.example/modpack/x", cf + "atm9/files/abc", "a,b"} {
		src := "curseforge"
		if in == "" || in == "a,b" {
			src = "modrinth"
		}
		if got, err := mods.ParsePackRef(in, src); !errors.Is(err, mods.ErrRefInvalid) {
			t.Errorf("ParsePackRef(%q) = %+v, %v", in, got, err)
		}
	}
}
