package mcconfig_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/mcconfig"
)

func corpus(t *testing.T) map[string][]byte {
	t.Helper()
	files, _ := filepath.Glob("testdata/server.properties.*")
	if len(files) < 3 {
		t.Fatalf("corpus incomplete: %v", files)
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[f] = b
	}
	return out
}

func parse(t *testing.T, b []byte) *mcconfig.Properties {
	t.Helper()
	p, err := mcconfig.ParseProperties(b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRoundTripIdentical(t *testing.T) {
	for name, b := range corpus(t) {
		if got := parse(t, b).Bytes(); !bytes.Equal(got, b) {
			t.Errorf("%s: round trip changed the file:\n%s", name, got)
		}
	}
}

func TestGetUnescapes(t *testing.T) {
	p := parse(t, corpus(t)["testdata/server.properties.handmade"])
	for k, want := range map[string]string{
		"motd":              "§aBienvenue : chez nous = ok",
		"difficulty":        "hard",
		"gamemode":          "creative",
		"level-seed":        "12345",
		"custom-plugin-key": "garde-moi",
		"long-value":        "première partie seconde partie",
		"path":              `C:\Serveurs\monde`,
		"empty":             "",
		"unicode":           "Привет ✓",
	} {
		if got, ok := p.Get(k); !ok || got != want {
			t.Errorf("Get(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	mc := parse(t, corpus(t)["testdata/server.properties.mc263"])
	if v, _ := mc.Get("level-type"); v != "minecraft:normal" {
		t.Errorf("level-type = %q", v)
	}
	if len(mc.Keys()) != 69 {
		t.Errorf("mc263 keys = %d, want 69", len(mc.Keys()))
	}
}

func TestSetChangesOnlyThatLine(t *testing.T) {
	src := corpus(t)["testdata/server.properties.mc263"]
	p := parse(t, src)
	p.Set("difficulty", "hard")
	got := strings.Split(string(p.Bytes()), "\n")
	want := strings.Split(string(src), "\n")
	if len(got) != len(want) {
		t.Fatalf("line count %d → %d", len(want), len(got))
	}
	diff := 0
	for i := range got {
		if got[i] != want[i] {
			diff++
			if got[i] != "difficulty=hard" {
				t.Errorf("line %d = %q", i+1, got[i])
			}
		}
	}
	if diff != 1 {
		t.Fatalf("%d lines changed, want 1", diff)
	}
}

func TestSetKeepsSeparatorStyleAndCRLF(t *testing.T) {
	p := parse(t, corpus(t)["testdata/server.properties.crlf"])
	p.Set("b", "trois")
	if got := string(p.Bytes()); got != "a=1\r\nb=trois\r\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSetContinuationLineCollapses(t *testing.T) {
	p := parse(t, corpus(t)["testdata/server.properties.handmade"])
	p.Set("long-value", "court")
	out := string(p.Bytes())
	if !strings.Contains(out, "long-value=court\nunicode=") && !strings.Contains(out, "long-value=court\npath=") {
		t.Fatalf("continuation not replaced:\n%s", out)
	}
	if strings.Contains(out, "seconde partie") {
		t.Fatal("old continuation line left behind")
	}
}

func TestEscapesRoundTrip(t *testing.T) {
	for _, v := range []string{"§aBonjour : « là » = ok\\", "#pas un commentaire", "!non plus", "a\nb", "  espaces devant", "tab\there", "Привет"} {
		p := parse(t, []byte("motd=x\n"))
		p.Set("motd", v)
		back := parse(t, p.Bytes())
		if got, _ := back.Get("motd"); got != v {
			t.Errorf("Set/Get %q → %q (file %q)", v, got, p.Bytes())
		}
	}
}

func TestSetNewKeyAppends(t *testing.T) {
	p := parse(t, []byte("a=1\n"))
	p.Set("b", "2")
	if got := string(p.Bytes()); got != "a=1\nb=2\n" {
		t.Fatalf("got %q", got)
	}
	p = parse(t, []byte("a=1")) // no trailing newline
	p.Set("b", "2")
	if got := string(p.Bytes()); got != "a=1\nb=2\n" {
		t.Fatalf("no-newline case: got %q", got)
	}
}

func TestUnknownKeysAndCommentsKept(t *testing.T) {
	p := parse(t, corpus(t)["testdata/server.properties.handmade"])
	p.Set("difficulty", "easy")
	out := string(p.Bytes())
	for _, want := range []string{"# Fichier édité à la main", "! commentaire Java alternatif", "custom-plugin-key=garde-moi", "gamemode:creative", "level-seed     12345"} {
		if !strings.Contains(out, want) {
			t.Errorf("lost %q", want)
		}
	}
}
