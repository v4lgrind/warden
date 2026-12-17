package servers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"warden/internal/mcconfig"
)

// ServerConfig is server.properties as the form sees it.
type ServerConfig struct {
	Values  map[string]string `json:"values"`
	Fields  []mcconfig.Field  `json:"fields"`
	Unknown []string          `json:"unknown"`
	// Missing is true before the server's first start generated the file.
	Missing bool `json:"missing"`
	// WorldExists: the world named by level-name was generated. Its worldgen
	// keys are then fixed: Minecraft reads them only when creating a world.
	WorldExists bool `json:"worldExists"`
}

func (s *Service) dataPath(id string, rel ...string) string {
	return filepath.Join(append([]string{s.serverDir(id), "data"}, rel...)...)
}

// dataRoot opens the server's data folder. Every configuration file access goes
// through it: the folder belongs to the game, and a symlink planted there must
// never lead Warden to read or write its own files.
func (s *Service) dataRoot(id string) (*os.Root, error) {
	dir := s.dataPath(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// GetConfig reads server.properties. Secret values are never returned.
func (s *Service) GetConfig(ctx context.Context, id string) (ServerConfig, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return ServerConfig{}, err
	}
	fields := mcconfig.Schema(sv.MCVersion)
	c := ServerConfig{Values: map[string]string{}, Fields: fields, Unknown: []string{}}
	known := map[string]mcconfig.Field{}
	for _, f := range fields {
		known[f.Key] = f
		if !f.Secret {
			c.Values[f.Key] = f.Default
		}
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return ServerConfig{}, err
	}
	defer func() { _ = root.Close() }()
	b, err := mcconfig.ReadFile(root, "server.properties")
	if errors.Is(err, os.ErrNotExist) {
		c.Missing = true
		c.WorldExists = worldExists(root, c.Values["level-name"])
		return c, nil
	}
	if err != nil {
		return ServerConfig{}, err
	}
	p, err := mcconfig.ParseProperties(b)
	if err != nil {
		return ServerConfig{}, err
	}
	for _, k := range p.Keys() {
		v, _ := p.Get(k)
		f, ok := known[k]
		switch {
		case !ok:
			c.Unknown = append(c.Unknown, k)
			c.Values[k] = v
		case !f.Secret:
			c.Values[k] = v
		}
	}
	sort.Strings(c.Unknown)
	c.WorldExists = worldExists(root, c.Values["level-name"])
	return c, nil
}

// worldExists reports whether the world folder named level (level-name) was
// generated, i.e. holds a level.dat.
func worldExists(root *os.Root, level string) bool {
	if level == "" {
		level = "world"
	}
	_, err := root.Stat(filepath.Join(level, "level.dat"))
	return err == nil
}

// UpdateConfig applies changes (key → value) to server.properties. The file is
// re-read right before writing, so only these keys change even if Minecraft
// rewrote the file since the form was loaded.
func (s *Service) UpdateConfig(ctx context.Context, id string, changes map[string]string) (ServerConfig, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return ServerConfig{}, err
	}
	known := map[string]mcconfig.Field{}
	for _, f := range mcconfig.Schema(sv.MCVersion) {
		known[f.Key] = f
	}
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if f, ok := known[k]; ok {
			if err := mcconfig.Validate(f, changes[k]); err != nil {
				return ServerConfig{}, FieldError{"props." + k, err.Error()}
			}
		} else if isSchemaKey(k) {
			// A key of a newer Minecraft version than this server runs.
			return ServerConfig{}, FieldError{"props." + k, "config.not_allowed"}
		}
	}

	if len(keys) == 0 {
		return s.GetConfig(ctx, id)
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return ServerConfig{}, err
	}
	defer func() { _ = root.Close() }()
	b, err := mcconfig.ReadFile(root, "server.properties")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ServerConfig{}, err
	}
	p, err := mcconfig.ParseProperties(b)
	if err != nil {
		return ServerConfig{}, err
	}
	// Worldgen keys are read only when a world is generated: once the world
	// they would apply to exists, changing them would do nothing.
	level, ok := changes["level-name"]
	if !ok {
		level, _ = p.Get("level-name")
	}
	if worldExists(root, level) {
		for _, k := range keys {
			if known[k].Worldgen {
				return ServerConfig{}, FieldError{"props." + k, "config.world_fixed"}
			}
		}
	}
	for _, k := range keys {
		v := changes[k]
		if k == "resource-pack-prompt" {
			v = jsonText(v)
		}
		p.Set(k, v)
	}
	if err := mcconfig.WriteFileAtomic(root, "server.properties", p.Bytes()); err != nil {
		return ServerConfig{}, err
	}
	if err := s.markConfigChanged(ctx, id, prefixed("props.", keys)); err != nil {
		return ServerConfig{}, err
	}
	// A container made before healthCmd existed only knows the status ping.
	if slices.Contains(keys, "enable-status") || slices.Contains(keys, "allowed-connection-ids") {
		if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET recreate_pending = 1 WHERE id = ?`, id); err != nil {
			return ServerConfig{}, err
		}
	}
	s.record(ctx, "server.config", id, map[string]any{"keys": keys})
	return s.GetConfig(ctx, id)
}

// jsonText returns v as the JSON text component Minecraft expects: it ignores
// a plain sentence. A component already written in JSON is kept.
func jsonText(v string) string {
	if v == "" || (strings.ContainsRune(`{["`, rune(v[0])) && json.Valid([]byte(v))) {
		return v
	}
	b, _ := json.Marshal(v) // a string always encodes
	return string(b)
}

func isSchemaKey(k string) bool {
	return slices.ContainsFunc(mcconfig.Schema("9999.0"), func(f mcconfig.Field) bool { return f.Key == k })
}

// maxPending bounds the stored list of changes; older ones are long applied.
const maxPending = 100

// pendingChange is one entry of servers.config_pending. Ref names what
// changed the way field errors do: "props.<key>", "paper.<key>", "file.<path>".
type pendingChange struct {
	Ref string    `json:"ref"`
	At  time.Time `json:"at"`
}

func prefixed(prefix string, keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = prefix + k
	}
	return out
}

func (s *Service) pendingList(ctx context.Context, id string) []pendingChange {
	var raw sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT config_pending FROM servers WHERE id = ?`, id).Scan(&raw)
	var list []pendingChange
	_ = json.Unmarshal([]byte(raw.String), &list)
	return list
}

// markConfigChanged records that refs changed now: config_changed_at drives
// NeedsRestart, config_pending lets the restart banner name the changes.
func (s *Service) markConfigChanged(ctx context.Context, id string, refs []string) error {
	now := s.now().UTC()
	list := slices.DeleteFunc(s.pendingList(ctx, id), func(p pendingChange) bool { return slices.Contains(refs, p.Ref) })
	for _, r := range refs {
		list = append(list, pendingChange{Ref: r, At: now})
	}
	if len(list) > maxPending {
		list = list[len(list)-maxPending:]
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE servers SET config_changed_at = ?, config_pending = ? WHERE id = ?`,
		now.Format(time.RFC3339Nano), string(b), id)
	return err
}

// pendingSince returns what changed after t, oldest first.
func (s *Service) pendingSince(ctx context.Context, id string, t time.Time) []string {
	var out []string
	for _, p := range s.pendingList(ctx, id) {
		if p.At.After(t) {
			out = append(out, p.Ref)
		}
	}
	return out
}

// configChangedAt returns when the configuration last changed (zero if never).
func (s *Service) configChangedAt(ctx context.Context, id string) time.Time {
	var v sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT config_changed_at FROM servers WHERE id = ?`, id).Scan(&v)
	t, _ := time.Parse(time.RFC3339Nano, v.String)
	return t
}
