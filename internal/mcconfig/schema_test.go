package mcconfig_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"warden/internal/mcconfig"
)

func keysOf(fs []mcconfig.Field) map[string]mcconfig.Field {
	m := map[string]mcconfig.Field{}
	for _, f := range fs {
		m[f.Key] = f
	}
	return m
}

func TestSchemaMatchesRealFile(t *testing.T) {
	b, _ := os.ReadFile("testdata/server.properties.mc263")
	p, _ := mcconfig.ParseProperties(b)
	schema := keysOf(mcconfig.Schema("26.3"))
	if len(schema) != 69 {
		t.Fatalf("26.3 schema has %d keys, want 69", len(schema))
	}
	for _, k := range p.Keys() {
		if _, ok := schema[k]; !ok {
			t.Errorf("key %q of a real 26.3 file is missing from the schema", k)
		}
	}
}

func TestSchemaHidesFutureKeys(t *testing.T) {
	if _, ok := keysOf(mcconfig.Schema("26.3"))["enable-legacy-status"]; ok {
		t.Fatal("26.4 key shown for 26.3")
	}
	if len(mcconfig.Schema("26.4")) != 73 {
		t.Fatal("26.4 should have all 73 keys")
	}
	if _, ok := keysOf(mcconfig.Schema("1.21.11"))["enable-legacy-status"]; ok {
		t.Fatal("26.4 key shown for 1.21.11")
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"26.3", "26.4", -1}, {"26.4", "26.4", 0}, {"26.10", "26.9", 1}, {"1.21.11", "26.1", -1},
		{"1.21", "1.21.1", -1}, {"26.1.2", "26.1", 1}, {"1.9", "1.10", -1},
	} {
		if got := mcconfig.CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	s := keysOf(mcconfig.Schema("26.4"))
	for _, c := range []struct {
		key, value, code string
	}{
		{"max-players", "10", ""},
		{"max-players", "dix", "config.not_a_number"},
		{"max-players", "-1", "config.out_of_range"},
		{"view-distance", "33", "config.out_of_range"},
		{"view-distance", "3", ""},
		{"difficulty", "hard", ""},
		{"difficulty", "3", "config.not_allowed"},
		{"online-mode", "true", ""},
		{"online-mode", "yes", "config.not_allowed"},
		{"motd", "§aSalut : là", ""},
		{"server-port", "25566", "config.managed"},
		{"rcon.password", "x", "config.managed"},
		{"pause-when-empty-seconds", "-1", ""},
	} {
		err := mcconfig.Validate(s[c.key], c.value)
		var ve *mcconfig.ValueError
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%s=%q: unexpected %v", c.key, c.value, err)
		case c.code != "" && (!errors.As(err, &ve) || ve.Code != c.code):
			t.Errorf("%s=%q: err %v, want %s", c.key, c.value, err, c.code)
		}
	}
}

func TestWriteFileAtomicKeepsBak(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	_ = os.WriteFile(path, []byte("a=1\n"), 0o644)
	if err := mcconfig.WriteFileAtomic(path, []byte("a=2\n")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	bak, _ := os.ReadFile(path + ".bak")
	if string(got) != "a=2\n" || string(bak) != "a=1\n" {
		t.Fatalf("file %q bak %q", got, bak)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode changed to %o", st.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.tmp*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}
