// Package config loads Warden's instance configuration from
// <data dir>/warden.yaml, applies WARDEN_* environment overrides and
// validates the result. Load never rewrites an existing file.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ExampleYAML is the commented template written on first start. It is also
// the single source of default values.
//
//go:embed warden.example.yaml
var ExampleYAML []byte

// ServerTypes lists the server types that take a default memory (a modpack is one).
var ServerTypes = []string{"vanilla", "paper", "fabric", "neoforge", "modpack"}

// Config mirrors warden.yaml.
type Config struct {
	Server struct {
		Listen    string `yaml:"listen"`
		PublicURL string `yaml:"public_url"`
		// TrustedProxies are the peers whose X-Forwarded-* headers are believed:
		// addresses and networks, comma separated. Empty: any private address.
		TrustedProxies string `yaml:"trusted_proxies"`
	} `yaml:"server"`
	Data struct {
		UID int `yaml:"uid"`
		GID int `yaml:"gid"`
	} `yaml:"data"`
	Ports struct {
		Min int `yaml:"min"`
		Max int `yaml:"max"`
	} `yaml:"ports"`
	Defaults struct {
		MemoryMB        map[string]int `yaml:"memory_mb"`
		BackupRetention int            `yaml:"backup_retention"`
	} `yaml:"defaults"`
	CurseForge struct {
		APIKey string `yaml:"api_key"`
	} `yaml:"curseforge"`
	OIDC struct {
		Enabled        bool   `yaml:"enabled"`
		Issuer         string `yaml:"issuer"`
		ClientID       string `yaml:"client_id"`
		ClientSecret   string `yaml:"client_secret"`
		AllowedSubject string `yaml:"allowed_subject"`
		// DisplayName names the provider on the login page ("Pocket ID").
		DisplayName string `yaml:"display_name"`
	} `yaml:"oidc"`
	// Discord is the J0 single webhook, kept for files that still have it:
	// EffectiveDestinations turns it into a destination.
	Discord struct {
		WebhookURL string `yaml:"webhook_url"`
	} `yaml:"discord"`
	Notifications struct {
		Language     string        `yaml:"language"` // fr | en
		Destinations []Destination `yaml:"destinations"`
	} `yaml:"notifications"`
	Monitoring struct {
		ModUpdateInterval time.Duration `yaml:"mod_update_interval"`
	} `yaml:"monitoring"`
	Journal struct {
		RetentionDays int `yaml:"retention_days"`
	} `yaml:"journal"`
}

// Destination is where notifications go. URL, Token and Secret are secrets
// for some types: they never leave Warden.
type Destination struct {
	ID     string   `yaml:"id" json:"id"`
	Name   string   `yaml:"name" json:"name"`
	Type   string   `yaml:"type" json:"type"`               // discord | ntfy | gotify | webhook
	URL    string   `yaml:"url" json:"url"`                 // discord: the webhook (secret); ntfy, gotify: the server; webhook: the target
	Topic  string   `yaml:"topic,omitempty" json:"topic"`   // ntfy
	Token  string   `yaml:"token,omitempty" json:"token"`   // ntfy (optional), gotify (required)
	Secret string   `yaml:"secret,omitempty" json:"secret"` // webhook (optional): signs the body
	Events []string `yaml:"events,omitempty" json:"events"` // empty: DefaultNotifyCategories
}

// DestinationTypes are the services Warden can notify.
var DestinationTypes = []string{"discord", "ntfy", "gotify", "webhook"}

// NotifyCategories are what a destination can choose to hear about.
var NotifyCategories = []string{
	"crash", "gave_up", "image_failed", "backup_failed", "backup_done", "restore_failed", "version_failed",
	"log_pattern", "started", "stopped", "lag", "log_error", "task_failed",
}

// DefaultNotifyCategories: the problems only.
var DefaultNotifyCategories = []string{"crash", "gave_up", "image_failed", "backup_failed", "restore_failed", "version_failed", "log_pattern"}

var destinationID = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// EffectiveDestinations lists the destinations to notify, events filled in,
// with the old discord.webhook_url as one more.
func (c Config) EffectiveDestinations() []Destination {
	out := make([]Destination, 0, len(c.Notifications.Destinations)+1)
	for _, d := range c.Notifications.Destinations {
		if len(d.Events) == 0 {
			d.Events = slices.Clone(DefaultNotifyCategories)
		}
		out = append(out, d)
	}
	if c.Discord.WebhookURL != "" && !slices.ContainsFunc(out, func(d Destination) bool { return d.ID == "discord" }) {
		out = append(out, Destination{ID: "discord", Name: "Discord", Type: "discord", URL: c.Discord.WebhookURL,
			Events: slices.Clone(DefaultNotifyCategories)})
	}
	return out
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Loaded is a validated configuration and where it came from.
type Loaded struct {
	Config Config
	// Locked holds the dotted paths (e.g. "ports.min") forced by environment
	// variables. The UI shows them as read-only.
	Locked map[string]bool
	Path   string
}

// ValidationError points at the offending key. When the value was forced by
// an environment variable, Env names it and Line is 0; otherwise Line is the
// key's line in warden.yaml (0 if the key is absent and a default is wrong).
type ValidationError struct {
	Path string
	Line int
	Code string
	Env  string
	// Err is the YAML parser's own message, for a file that does not parse.
	Err error
}

func (e *ValidationError) Unwrap() error { return e.Err }

var yamlLine = regexp.MustCompile(`line (\d+):`)

// yamlError turns a parser error into a ValidationError carrying its line.
func yamlError(err error) error {
	ve := &ValidationError{Code: "config.yaml_invalid", Err: err}
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		ve.Line, _ = strconv.Atoi(m[1])
	}
	return ve
}

func (e *ValidationError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", fileName, e.Err)
	}
	if e.Env != "" {
		return fmt.Sprintf("%s: %s: %s", e.Env, e.Path, e.Code)
	}
	if e.Line > 0 {
		return fmt.Sprintf("warden.yaml:%d: %s: %s", e.Line, e.Path, e.Code)
	}
	return fmt.Sprintf("warden.yaml: %s: %s", e.Path, e.Code)
}

const fileName = "warden.yaml"

// Load reads dataDir/warden.yaml, creating it from ExampleYAML when absent,
// then applies environ (KEY=VALUE pairs) and validates.
func Load(dataDir string, environ []string) (*Loaded, error) {
	path := filepath.Join(dataDir, fileName)
	raw, err := readOrCreate(path)
	if err != nil {
		return nil, err
	}

	cfg, locked, err := parse(raw, environ)
	if err != nil {
		return nil, err
	}
	return &Loaded{Config: cfg, Locked: locked, Path: path}, nil
}

// parse reads raw over the defaults, applies environ and validates.
func parse(raw []byte, environ []string) (Config, map[string]bool, error) {
	cfg, err := defaults()
	if err != nil {
		return cfg, nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return cfg, nil, yamlError(err)
	}
	if doc.Kind != 0 {
		if err := doc.Decode(&cfg); err != nil {
			return cfg, nil, yamlError(err)
		}
	}
	locked, err := applyEnv(&cfg, environ)
	if err != nil {
		return cfg, nil, err
	}
	if err := validate(&cfg, &doc, locked); err != nil {
		return cfg, nil, err
	}
	return cfg, locked, nil
}

func readOrCreate(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		return raw, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(ExampleYAML); err != nil {
		_ = f.Close()
		return nil, err
	}
	return ExampleYAML, f.Close()
}

func defaults() (Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(ExampleYAML, &cfg); err != nil {
		return cfg, fmt.Errorf("embedded template: %w", err)
	}
	return cfg, nil
}

func validate(cfg *Config, doc *yaml.Node, locked map[string]bool) error {
	fail := func(path, code string) error {
		if locked[path] {
			return &ValidationError{Path: path, Code: code, Env: envNameOf(path)}
		}
		return &ValidationError{Path: path, Line: lineOf(doc, path), Code: code}
	}
	if _, _, err := net.SplitHostPort(cfg.Server.Listen); err != nil {
		return fail("server.listen", "server.listen_invalid")
	}
	if cfg.Server.PublicURL != "" && !validURL(cfg.Server.PublicURL) {
		return fail("server.public_url", "server.public_url_invalid")
	}
	if _, err := ParseProxies(cfg.Server.TrustedProxies); err != nil {
		return fail("server.trusted_proxies", "server.trusted_proxies_invalid")
	}
	if cfg.Data.UID < 0 {
		return fail("data.uid", "data.id_negative")
	}
	if cfg.Data.GID < 0 {
		return fail("data.gid", "data.id_negative")
	}
	for _, p := range []struct {
		path string
		v    int
	}{{"ports.min", cfg.Ports.Min}, {"ports.max", cfg.Ports.Max}} {
		if p.v < 1024 || p.v > 65535 {
			return fail(p.path, "ports.out_of_range")
		}
	}
	if cfg.Ports.Min > cfg.Ports.Max {
		// Blame the side an environment variable forced, if only one was.
		if locked["ports.max"] && !locked["ports.min"] {
			return fail("ports.max", "ports.range_invalid")
		}
		return fail("ports.min", "ports.range_invalid")
	}
	for _, t := range ServerTypes {
		if cfg.Defaults.MemoryMB[t] <= 0 {
			return fail("defaults.memory_mb."+t, "defaults.memory_invalid")
		}
	}
	if cfg.Journal.RetentionDays < 1 {
		return fail("journal.retention_days", "journal.retention_invalid")
	}
	if cfg.Defaults.BackupRetention < 1 {
		return fail("defaults.backup_retention", "defaults.retention_invalid")
	}
	if cfg.Monitoring.ModUpdateInterval <= 0 {
		return fail("monitoring.mod_update_interval", "monitoring.interval_invalid")
	}
	if l := cfg.Notifications.Language; l != "fr" && l != "en" {
		return fail("notifications.language", "notify_language_invalid")
	}
	seen := map[string]bool{}
	for i, d := range cfg.Notifications.Destinations {
		at := func(field string) string { return fmt.Sprintf("notifications.destinations.%d.%s", i, field) }
		switch {
		case !destinationID.MatchString(d.ID):
			return fail(at("id"), "notify_id_invalid")
		case seen[d.ID]:
			return fail(at("id"), "notify_id_duplicate")
		case !slices.Contains(DestinationTypes, d.Type):
			return fail(at("type"), "notify_type_invalid")
		case !validURL(d.URL):
			return fail(at("url"), "notify_url_invalid")
		case d.Type == "ntfy" && strings.TrimSpace(d.Topic) == "":
			return fail(at("topic"), "notify_topic_required")
		case d.Type == "gotify" && strings.TrimSpace(d.Token) == "":
			return fail(at("token"), "notify_token_required")
		}
		for _, e := range d.Events {
			if !slices.Contains(NotifyCategories, e) {
				return fail(at("events"), "notify_event_invalid")
			}
		}
		seen[d.ID] = true
	}
	return nil
}

// ParseProxies reads server.trusted_proxies ("172.18.0.1, 10.0.0.0/8").
func ParseProxies(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(f)
		if err != nil {
			a, err := netip.ParseAddr(f)
			if err != nil {
				return nil, err
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p)
	}
	return out, nil
}

// lineOf returns the line of the key at a dotted path, or 0 if absent.
func lineOf(doc *yaml.Node, path string) int {
	n := doc
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	line := 0
	for _, key := range strings.Split(path, ".") {
		if n.Kind == yaml.SequenceNode {
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(n.Content) {
				return 0
			}
			n, line = n.Content[i], n.Content[i].Line
			continue
		}
		if n.Kind != yaml.MappingNode {
			return 0
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				line, next = n.Content[i].Line, n.Content[i+1]
				break
			}
		}
		if next == nil {
			return 0
		}
		n = next
	}
	return line
}
