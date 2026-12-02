package servers

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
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
}

func (s *Service) dataPath(id string, rel ...string) string {
	return filepath.Join(append([]string{s.serverDir(id), "data"}, rel...)...)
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
	b, err := os.ReadFile(s.dataPath(id, "server.properties"))
	if errors.Is(err, os.ErrNotExist) {
		c.Missing = true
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
	return c, nil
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

	path := s.dataPath(id, "server.properties")
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ServerConfig{}, err
	}
	p, err := mcconfig.ParseProperties(b)
	if err != nil {
		return ServerConfig{}, err
	}
	for _, k := range keys {
		p.Set(k, changes[k])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ServerConfig{}, err
	}
	if err := mcconfig.WriteFileAtomic(path, p.Bytes()); err != nil {
		return ServerConfig{}, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET config_changed_at = ? WHERE id = ?`,
		s.now().UTC().Format(time.RFC3339Nano), id); err != nil {
		return ServerConfig{}, err
	}
	s.record(ctx, "server.config", id, map[string]any{"keys": keys})
	return s.GetConfig(ctx, id)
}

func isSchemaKey(k string) bool {
	return slices.ContainsFunc(mcconfig.Schema("9999.0"), func(f mcconfig.Field) bool { return f.Key == k })
}

// configChangedAt returns when the configuration last changed (zero if never).
func (s *Service) configChangedAt(ctx context.Context, id string) time.Time {
	var v sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT config_changed_at FROM servers WHERE id = ?`, id).Scan(&v)
	t, _ := time.Parse(time.RFC3339Nano, v.String)
	return t
}
