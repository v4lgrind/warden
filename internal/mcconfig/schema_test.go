package mcconfig_test

import (
	"errors"
	"os"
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

// First release whose --initSettings writes each key, read from the real server
// jars (1.16.5 to 26.4). An older server ignores the key: it must not be offered.
func TestSchemaHidesKeysTheVersionIgnores(t *testing.T) {
	for _, c := range []struct {
		before, first string
		keys          []string
	}{
		{"1.16.5", "1.17", []string{"require-resource-pack", "resource-pack-prompt"}},
		{"1.17.1", "1.18", []string{"hide-online-players", "simulation-distance"}},
		{"1.18.2", "1.19", []string{"enforce-secure-profile", "max-chained-neighbor-updates"}},
		{"1.19.2", "1.19.3", []string{"initial-enabled-packs", "initial-disabled-packs"}},
		{"1.20.1", "1.20.2", []string{"log-ips"}},
		{"1.20.2", "1.20.3", []string{"resource-pack-id"}},
		{"1.20.4", "1.20.5", []string{"accepts-transfers", "region-file-compression"}},
		{"1.20.6", "1.21", []string{"bug-report-link"}},
		{"1.21.1", "1.21.2", []string{"pause-when-empty-seconds", "text-filtering-version"}},
		{"1.21.8", "1.21.9", []string{"enable-code-of-conduct", "management-server-enabled", "management-server-host", "management-server-port",
			"management-server-secret", "management-server-tls-enabled", "management-server-tls-keystore",
			"management-server-tls-keystore-password", "status-heartbeat-interval"}},
		{"1.21.10", "1.21.11", []string{"management-server-allowed-origins"}},
		{"26.1.2", "26.2", []string{"chat-spam-threshold-seconds", "command-spam-threshold-seconds"}},
	} {
		before, first := keysOf(mcconfig.Schema(c.before)), keysOf(mcconfig.Schema(c.first))
		for _, k := range c.keys {
			if _, ok := before[k]; ok {
				t.Errorf("%s offered for %s, which ignores it", k, c.before)
			}
			if _, ok := first[k]; !ok {
				t.Errorf("%s missing for %s", k, c.first)
			}
		}
	}
}

func TestSchemaUsesTheOldWorldTypeNames(t *testing.T) {
	old := keysOf(mcconfig.Schema("1.18.2"))["level-type"]
	if old.Default != "default" || mcconfig.Validate(old, "largeBiomes") != nil || mcconfig.Validate(old, "minecraft:flat") == nil {
		t.Fatalf("1.18.2: %+v", old)
	}
	if f := keysOf(mcconfig.Schema("1.19"))["level-type"]; f.Default != "minecraft:normal" || mcconfig.Validate(f, "minecraft:flat") != nil {
		t.Fatalf("1.19: %+v", f)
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
		// Java's parseInt rejects spaces: the value would silently fall back to the default.
		{"max-players", " 5", "config.not_a_number"},
		{"max-players", "5 ", "config.not_a_number"},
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

func TestValidateNumberRejectsNaNAndInf(t *testing.T) {
	var f mcconfig.Field
	for _, p := range mcconfig.PaperSchema() {
		if p.Type == "number" {
			f = p
		}
	}
	for _, v := range []string{"NaN", "Inf", "-Inf", " 0.5", "1e400"} {
		if err := mcconfig.Validate(f, v); err == nil {
			t.Errorf("%s=%q accepted", f.Key, v)
		}
	}
	if err := mcconfig.Validate(f, "0.5"); err != nil {
		t.Fatal(err)
	}
}
