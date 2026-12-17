package mcconfig_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"warden/internal/mcconfig"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func changedLines(a, b []byte) []string {
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	var out []string
	for i := range la {
		if i < len(lb) && la[i] != lb[i] {
			out = append(out, lb[i])
		}
	}
	return out
}

func TestYAMLGet(t *testing.T) {
	doc := readFixture(t, "handmade.yml")
	for path, want := range map[string]string{
		"settings.allow-end":                       "true",
		"spawn-limits.monsters":                    "70",
		"world-settings.default.merge-radius.item": "0.5",
		"world-settings.default.name":              "single quoted",
		"world-settings.default.title":             `double "quoted"`,
	} {
		if got, ok := mcconfig.YAMLGet(doc, strings.Split(path, ".")); !ok || got != want {
			t.Errorf("YAMLGet(%s) = %q, %v; want %q", path, got, ok, want)
		}
	}
	if _, ok := mcconfig.YAMLGet(doc, []string{"nope", "x"}); ok {
		t.Error("missing path found")
	}
}

func TestYAMLSetPreservesBytes(t *testing.T) {
	doc := readFixture(t, "handmade.yml")
	out, err := mcconfig.YAMLSet(doc, []string{"spawn-limits", "monsters"}, "35")
	if err != nil {
		t.Fatal(err)
	}
	if got := changedLines(doc, out); len(got) != 1 || got[0] != "  monsters: 35" {
		t.Fatalf("changed lines = %q", got)
	}
	out, err = mcconfig.YAMLSet(doc, []string{"settings", "allow-end"}, "false")
	if err != nil {
		t.Fatal(err)
	}
	if got := changedLines(doc, out); len(got) != 1 || got[0] != "  allow-end: false   # keep this comment" {
		t.Fatalf("comment lost: %q", got)
	}
}

func TestYAMLSetQuotedAndFlow(t *testing.T) {
	doc := readFixture(t, "handmade.yml")
	out, err := mcconfig.YAMLSet(doc, []string{"world-settings", "default", "merge-radius", "item"}, "2.5")
	if err != nil {
		t.Fatal(err)
	}
	if got := changedLines(doc, out); len(got) != 1 || got[0] != "    merge-radius: {item: 2.5, exp: -1.0}" {
		t.Fatalf("flow: %q", got)
	}
	out, err = mcconfig.YAMLSet(doc, []string{"world-settings", "default", "name"}, "l'été")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := mcconfig.YAMLGet(out, []string{"world-settings", "default", "name"}); v != "l'été" {
		t.Fatalf("single quoted round trip: %q in\n%s", v, out)
	}
	out, err = mcconfig.YAMLSet(doc, []string{"world-settings", "default", "title"}, `a "b" \c`)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := mcconfig.YAMLGet(out, []string{"world-settings", "default", "title"}); v != `a "b" \c` {
		t.Fatalf("double quoted round trip: %q", v)
	}
	out, err = mcconfig.YAMLSet(doc, []string{"world-settings", "default", "empty"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := mcconfig.YAMLGet(out, []string{"world-settings", "default", "empty"}); v != "x" {
		t.Fatalf("empty quoted: %q", v)
	}
}

func TestYAMLSetPlainStringThatNeedsQuotes(t *testing.T) {
	doc := []byte("motd: hello\n")
	out, err := mcconfig.YAMLSet(doc, []string{"motd"}, "a: b # c")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := mcconfig.YAMLGet(out, []string{"motd"}); v != "a: b # c" {
		t.Fatalf("got %q from %q", v, out)
	}
}

func TestYAMLSetRefusesMissingOrNonScalar(t *testing.T) {
	doc := readFixture(t, "handmade.yml")
	for _, path := range [][]string{{"nope"}, {"spawn-limits"}, {"list"}} {
		if _, err := mcconfig.YAMLSet(doc, path, "1"); !errors.Is(err, mcconfig.ErrNotScalar) && !errors.Is(err, mcconfig.ErrMissingKey) {
			t.Errorf("YAMLSet(%v) err = %v", path, err)
		}
	}
}

func TestPaperSchemaPathsExistInRealFiles(t *testing.T) {
	fields := mcconfig.PaperSchema()
	if len(fields) != 23 {
		t.Fatalf("paper schema has %d fields, want 14 and the 9 that moved in 26.4", len(fields))
	}
	for _, f := range fields {
		file, path := mcconfig.SplitPaperKey(f.Key)
		from := "paper/"
		if f.Replaces != "" {
			from = "paper264/"
		}
		doc := readFixture(t, from+file)
		v, ok := mcconfig.YAMLGet(doc, path)
		if !ok {
			t.Errorf("%s: path missing in the real %s file", f.Key, from)
			continue
		}
		if err := mcconfig.Validate(f, v); err != nil {
			t.Errorf("%s: real default %q fails validation: %v", f.Key, v, err)
		}
		// Changing it touches exactly one line.
		next := "1"
		if v == "1" {
			next = "2"
		}
		switch f.Type {
		case "bool":
			next = map[bool]string{true: "false", false: "true"}[v == "true"]
		case "enum":
			next = f.Values[len(f.Values)-1]
		case "number":
			next = "1.5"
		}
		out, err := mcconfig.YAMLSet(doc, path, next)
		if err != nil {
			t.Errorf("%s: %v", f.Key, err)
			continue
		}
		if got := changedLines(doc, out); len(got) != 1 {
			t.Errorf("%s: %d lines changed", f.Key, len(got))
		}
	}
}

func TestValidateNumber(t *testing.T) {
	f := mcconfig.Field{Key: "x", Type: "number"}
	if mcconfig.Validate(f, "0.5") != nil || mcconfig.Validate(f, "-1") != nil {
		t.Fatal("valid numbers refused")
	}
	if mcconfig.Validate(f, "demi") == nil {
		t.Fatal("non-number accepted")
	}
}
