package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/config"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func asValidation(t *testing.T, err error) *config.ValidationError {
	t.Helper()
	var ve *config.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	return ve
}

func TestLoadCreatesFileFromTemplate(t *testing.T) {
	dir := t.TempDir()
	l, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "warden.yaml")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(config.ExampleYAML) {
		t.Fatal("created file differs from embedded template")
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %o, want 600", st.Mode().Perm())
	}
	if l.Config.Ports.Min != 25565 || l.Config.Ports.Max != 25664 {
		t.Fatalf("ports = %+v", l.Config.Ports)
	}
	if l.Path != path {
		t.Fatalf("Path = %q", l.Path)
	}
}

func TestLoadNeverRewritesExistingFile(t *testing.T) {
	content := "# mon commentaire\nfoo_inconnu: 1\nports:\n  min: 26000\n  max: 26010\n"
	dir := writeFile(t, content)
	l, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "warden.yaml"))
	if string(got) != content {
		t.Fatalf("file was rewritten:\n%s", got)
	}
	if l.Config.Ports.Min != 26000 {
		t.Fatalf("Ports.Min = %d", l.Config.Ports.Min)
	}
}

func TestPartialFileGetsDefaults(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 26000\n  max: 26010\n")
	l, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Defaults.MemoryMB["neoforge"] != 4096 || l.Config.Defaults.MemoryMB["paper"] != 2048 {
		t.Fatalf("MemoryMB = %v", l.Config.Defaults.MemoryMB)
	}
	if l.Config.Server.Listen != ":8080" {
		t.Fatalf("Listen = %q", l.Config.Server.Listen)
	}
	if l.Config.Defaults.BackupRetention != 7 || l.Config.Data.UID != 1000 {
		t.Fatalf("defaults = %+v / %+v", l.Config.Defaults, l.Config.Data)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 26000\n  max: 28000\n")
	l, err := config.Load(dir, []string{"WARDEN_PORTS_MIN=27000", "WARDEN_SERVER_LISTEN=:9090", "WARDEN_DEFAULTS_MEMORY_MB_PAPER=3000"})
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Ports.Min != 27000 || l.Config.Server.Listen != ":9090" || l.Config.Defaults.MemoryMB["paper"] != 3000 {
		t.Fatalf("config = %+v", l.Config)
	}
	for _, p := range []string{"ports.min", "server.listen", "defaults.memory_mb.paper"} {
		if !l.Locked[p] {
			t.Errorf("Locked[%q] = false", p)
		}
	}
	if l.Locked["ports.max"] {
		t.Error("ports.max should not be locked")
	}
}

func TestEnvUnknownVariableIgnored(t *testing.T) {
	l, err := config.Load(t.TempDir(), []string{"WARDEN_DATA_DIR=/x", "WARDEN_NOPE=1", "PATH=/bin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Locked) != 0 {
		t.Fatalf("Locked = %v", l.Locked)
	}
}

func TestInvalidPortRange(t *testing.T) {
	dir := writeFile(t, "server:\n  listen: \":8080\"\nports:\n  min: 26010\n  max: 26000\n")
	_, err := config.Load(dir, nil)
	ve := asValidation(t, err)
	if ve.Path != "ports.min" || ve.Code != "ports.range_invalid" || ve.Line != 4 {
		t.Fatalf("ve = %+v", ve)
	}
	if !strings.Contains(ve.Error(), "warden.yaml:4") {
		t.Fatalf("Error() = %q", ve.Error())
	}
}

func TestPortOutOfRange(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 25565\n  max: 70000\n")
	_, err := config.Load(dir, nil)
	ve := asValidation(t, err)
	if ve.Path != "ports.max" || ve.Code != "ports.out_of_range" || ve.Line != 3 {
		t.Fatalf("ve = %+v", ve)
	}
}

func TestWrongTypeReportsLine(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: abc\n")
	_, err := config.Load(dir, nil)
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("err = %v", err)
	}
}

func TestSyntaxErrorReportsLine(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 1\n max: [\n")
	_, err := config.Load(dir, nil)
	if err == nil || !strings.Contains(err.Error(), "line") {
		t.Fatalf("err = %v", err)
	}
}

func TestEnvBadValue(t *testing.T) {
	_, err := config.Load(t.TempDir(), []string{"WARDEN_PORTS_MIN=abc"})
	ve := asValidation(t, err)
	if ve.Path != "ports.min" || ve.Code != "env.invalid_value" || ve.Env != "WARDEN_PORTS_MIN" {
		t.Fatalf("ve = %+v", ve)
	}
}

func TestEnvForcedValueBlamesTheVariable(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 25565\n  max: 25664\n")
	_, err := config.Load(dir, []string{"WARDEN_PORTS_MAX=70000"})
	ve := asValidation(t, err)
	if ve.Path != "ports.max" || ve.Code != "ports.out_of_range" || ve.Line != 0 || ve.Env != "WARDEN_PORTS_MAX" {
		t.Fatalf("ve = %+v", ve)
	}
	if !strings.Contains(ve.Error(), "WARDEN_PORTS_MAX") || strings.Contains(ve.Error(), "warden.yaml:") {
		t.Fatalf("Error() = %q", ve.Error())
	}
}

func TestInvertedRangeBlamesTheEnvForcedSide(t *testing.T) {
	dir := writeFile(t, "ports:\n  min: 25565\n  max: 25664\n")
	_, err := config.Load(dir, []string{"WARDEN_PORTS_MIN=30000"})
	ve := asValidation(t, err)
	if ve.Path != "ports.min" || ve.Code != "ports.range_invalid" || ve.Env != "WARDEN_PORTS_MIN" {
		t.Fatalf("ve = %+v", ve)
	}
	_, err = config.Load(dir, []string{"WARDEN_PORTS_MAX=2000"})
	ve = asValidation(t, err)
	if ve.Path != "ports.max" || ve.Code != "ports.range_invalid" || ve.Env != "WARDEN_PORTS_MAX" {
		t.Fatalf("ve = %+v", ve)
	}
}

func TestValidationOfOtherValues(t *testing.T) {
	cases := []struct {
		yaml, path, code string
		line             int
	}{
		{"server:\n  listen: banana\n", "server.listen", "server.listen_invalid", 2},
		{"data:\n  uid: -1\n", "data.uid", "data.id_negative", 2},
		{"data:\n  gid: -1\n", "data.gid", "data.id_negative", 2},
		{"defaults:\n  memory_mb:\n    paper: -5\n", "defaults.memory_mb.paper", "defaults.memory_invalid", 3},
		{"defaults:\n  backup_retention: 0\n", "defaults.backup_retention", "defaults.retention_invalid", 2},
		{"monitoring:\n  mod_update_interval: -1h\n", "monitoring.mod_update_interval", "monitoring.interval_invalid", 2},
		{"journal:\n  retention_days: 0\n", "journal.retention_days", "journal.retention_invalid", 2},
		// Without a scheme, every link Warden builds (SSO return, notifications) breaks.
		{"server:\n  public_url: warden.example.org\n", "server.public_url", "server.public_url_invalid", 2},
		{"server:\n  trusted_proxies: 10.0.0.0/8, caddy\n", "server.trusted_proxies", "server.trusted_proxies_invalid", 2},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			_, err := config.Load(writeFile(t, c.yaml), nil)
			ve := asValidation(t, err)
			if ve.Path != c.path || ve.Code != c.code || ve.Line != c.line {
				t.Fatalf("ve = %+v", ve)
			}
		})
	}
}

func TestConfigJournalRetentionDefault30(t *testing.T) {
	l, err := config.Load(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Journal.RetentionDays != 30 {
		t.Fatalf("retention = %d", l.Config.Journal.RetentionDays)
	}
}

func TestDefaultModpackMemory(t *testing.T) {
	l, err := config.Load(writeFile(t, "ports:\n  min: 26000\n  max: 26010\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Config.Defaults.MemoryMB["modpack"]; got != 6144 {
		t.Fatalf("modpack default = %d, want 6144", got)
	}
	_, err = config.Load(writeFile(t, "defaults:\n  memory_mb:\n    modpack: 0\n"), nil)
	if ve := asValidation(t, err); ve.Path != "defaults.memory_mb.modpack" || ve.Code != "defaults.memory_invalid" {
		t.Fatalf("ve = %+v", ve)
	}
}

// A hand edit that breaks the YAML points to its line, like a bad value does.
func TestYAMLErrorsCarryTheirLine(t *testing.T) {
	cases := map[string]int{
		"server:\n  public_url: https://a.example\nports:\n  min: 25565\n   max: 25600\n": 5,
		"ports:\n  min: abc\n": 2,
	}
	for yml, line := range cases {
		_, err := config.Load(writeFile(t, yml), nil)
		ve := asValidation(t, err)
		if ve.Code != "config.yaml_invalid" || ve.Line != line {
			t.Errorf("%q: ve = %+v, want line %d", yml, ve, line)
		}
		if !strings.Contains(err.Error(), "warden.yaml") {
			t.Errorf("error lost its file name: %v", err)
		}
	}
}
