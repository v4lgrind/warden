package modmeta_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"warden/internal/modmeta"
)

var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

type file struct {
	name string
	data []byte
}

func jar(t *testing.T, files ...file) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(f.data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func read(t *testing.T, b []byte) (modmeta.Meta, error) {
	t.Helper()
	return modmeta.Read(bytes.NewReader(b), int64(len(b)), modmeta.DefaultLimits)
}

func TestReadFabric(t *testing.T) {
	b := jar(t,
		file{"fabric.mod.json", []byte(`{"schemaVersion":1,"id":"sodium","name":"Sodium","version":"0.6.0",
			"description":"Rendering engine","authors":["JellySquid",{"name":"IMS"}],
			"contact":{"homepage":"https://modrinth.com/mod/sodium"},"icon":"assets/sodium/icon.png",
			"depends":{"fabricloader":">=0.15","minecraft":"~1.21","java":">=21","fabric-api":"*","cloth-config":"*"}}`)},
		file{"assets/sodium/icon.png", png})
	m, err := read(t, b)
	if err != nil {
		t.Fatal(err)
	}
	if m.Loader != "fabric" || m.ID != "sodium" || m.Name != "Sodium" || m.Version != "0.6.0" || m.Description != "Rendering engine" ||
		!slices.Equal(m.Authors, []string{"JellySquid", "IMS"}) || m.Homepage != "https://modrinth.com/mod/sodium" ||
		!slices.Equal(m.Depends, []string{"cloth-config", "fabric-api"}) || !bytes.Equal(m.Icon, png) {
		t.Fatalf("m = %+v", m)
	}
	// Icon given per size: the largest that exists is taken.
	b = jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":{"16":"s.png","128":"l.png","256":"missing.png"}}`)},
		file{"s.png", png[:12]}, file{"l.png", png})
	if m, err := read(t, b); err != nil || !bytes.Equal(m.Icon, png) {
		t.Fatalf("sized icon: %v %d", err, len(m.Icon))
	}
}

func TestReadNeoForgeJarVersion(t *testing.T) {
	toml := `modLoader="javafml"
[[mods]]
modId="create"
displayName="Create"
version="${file.jarVersion}"
description='''Building tools'''
authors="simibubi, Tropheus"
displayURL="https://createmod.net"
logoFile="logo.png"
[[dependencies.create]]
modId="neoforge"
type="required"
[[dependencies.create]]
modId="minecraft"
type="required"
[[dependencies.create]]
modId="ponder"
type="required"
[[dependencies.create]]
modId="jei"
type="optional"
`
	b := jar(t, file{"META-INF/neoforge.mods.toml", []byte(toml)},
		file{"META-INF/MANIFEST.MF", []byte("Manifest-Version: 1.0\r\nImplementation-Version: 6.0.4\r\n")},
		file{"logo.png", png})
	m, err := read(t, b)
	if err != nil {
		t.Fatal(err)
	}
	if m.Loader != "neoforge" || m.ID != "create" || m.Name != "Create" || m.Version != "6.0.4" || m.Description != "Building tools" ||
		!slices.Equal(m.Authors, []string{"simibubi", "Tropheus"}) || m.Homepage != "https://createmod.net" ||
		!slices.Equal(m.Depends, []string{"ponder"}) || !bytes.Equal(m.Icon, png) {
		t.Fatalf("m = %+v", m)
	}
	// Older Forge layout: META-INF/mods.toml, mandatory=true.
	old := strings.ReplaceAll(strings.ReplaceAll(toml, `type="required"`, `mandatory=true`), `type="optional"`, `mandatory=false`)
	m, err = read(t, jar(t, file{"META-INF/mods.toml", []byte(old)}))
	if err != nil || m.Loader != "forge" || m.Version != "" || !slices.Equal(m.Depends, []string{"ponder"}) {
		t.Fatalf("forge: %+v %v", m, err)
	}
}

func TestReadPaperPlugin(t *testing.T) {
	b := jar(t, file{"plugin.yml", []byte("name: LuckPerms\nversion: 5.4.1\nmain: x.Y\ndescription: Permissions\nauthor: Luck\nauthors: [Turbo]\nwebsite: https://luckperms.net\ndepend: [Vault]\n")})
	m, err := read(t, b)
	if err != nil || m.Loader != "bukkit" || m.ID != "LuckPerms" || m.Name != "LuckPerms" || m.Version != "5.4.1" ||
		!slices.Equal(m.Authors, []string{"Luck", "Turbo"}) || m.Homepage != "https://luckperms.net" || !slices.Equal(m.Depends, []string{"Vault"}) {
		t.Fatalf("plugin.yml: %+v %v", m, err)
	}
	b = jar(t, file{"paper-plugin.yml", []byte("name: Chunky\nversion: 1.4\nmain: x.Y\ndependencies:\n  server:\n    Vault:\n      required: true\n    Dynmap:\n      required: false\n")},
		file{"plugin.yml", []byte("name: Ignored\n")})
	m, err = read(t, b)
	if err != nil || m.Loader != "paper" || m.Name != "Chunky" || !slices.Equal(m.Depends, []string{"Vault"}) {
		t.Fatalf("paper-plugin.yml: %+v %v", m, err)
	}
}

func TestReadUnknownJar(t *testing.T) {
	m, err := read(t, jar(t, file{"com/example/Main.class", []byte{0xCA, 0xFE}}))
	if err != nil || m.Loader != "" || m.ID != "" {
		t.Fatalf("m = %+v err = %v", m, err)
	}
}

func TestReadHostileJars(t *testing.T) {
	unreadable := map[string][]byte{
		"not a zip": []byte("hello"),
		"metadata bomb": jar(t, file{"fabric.mod.json", append([]byte(`{"id":"x","description":"`),
			bytes.Repeat([]byte(" "), 50<<20)...)}),
		"invalid json": jar(t, file{"fabric.mod.json", []byte(`{"id":`)}),
		"invalid toml": jar(t, file{"META-INF/neoforge.mods.toml", []byte(`[[mods]`)}),
		"invalid yaml": jar(t, file{"plugin.yml", []byte("name: [x\n")}),
	}
	var many []file
	for i := range 30000 {
		many = append(many, file{fmt.Sprintf("f%d", i), nil})
	}
	unreadable["30000 entries"] = jar(t, many...)
	for name, b := range unreadable {
		if _, err := read(t, b); !errors.Is(err, modmeta.ErrUnreadable) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := modmeta.Read(bytes.NewReader(nil), 300<<20, modmeta.DefaultLimits); !errors.Is(err, modmeta.ErrUnreadable) {
		t.Errorf("oversized jar: %v", err)
	}
	// Bad icons are dropped, the rest is read.
	icons := map[string][]byte{
		"escaping":   jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":"../../x.png"}`)}, file{"x.png", png}),
		"absolute":   jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":"/x.png"}`)}, file{"x.png", png}),
		"missing":    jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":"nope.png"}`)}),
		"not a png":  jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":"x.png"}`)}, file{"x.png", []byte("GIF89a")}),
		"icon bomb":  jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":"x.png"}`)}, file{"x.png", append(slices.Clone(png), make([]byte, 20<<20)...)}),
		"wrong type": jar(t, file{"fabric.mod.json", []byte(`{"id":"x","icon":42,"authors":[7],"depends":[]}`)}),
	}
	for name, b := range icons {
		m, err := read(t, b)
		if err != nil || m.ID != "x" || m.Icon != nil {
			t.Errorf("%s: id=%q icon=%d err=%v", name, m.ID, len(m.Icon), err)
		}
	}
}
