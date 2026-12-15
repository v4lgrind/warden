package servers

import (
	"context"
	"strings"
	"unicode/utf8"
)

// SettingsInput changes what Warden itself knows about a server. Nil fields stay as they are.
type SettingsInput struct {
	Name      *string
	MemoryMB  *int
	Autostart *bool
}

// UpdateSettings renames a server, changes its memory (applied at the next
// start, the container is then recreated) or its autostart option.
func (s *Service) UpdateSettings(ctx context.Context, id string, in SettingsInput) (View, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return View{}, err
	}
	if err := s.checkNotBackingUp(id); err != nil {
		return View{}, err
	}
	changed := map[string]any{}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		switch {
		case name == "":
			return View{}, FieldError{"name", "name_required"}
		case utf8.RuneCountInString(name) > maxNameLen:
			return View{}, FieldError{"name", "name_too_long"}
		}
		if name != sv.Name {
			changed["name"] = name
		}
	}
	if in.MemoryMB != nil {
		if *in.MemoryMB < minMemoryMB || *in.MemoryMB > maxMemoryMB {
			return View{}, FieldError{"memoryMb", "memory_invalid"}
		}
		if *in.MemoryMB != sv.MemoryMB {
			changed["memoryMb"] = *in.MemoryMB
		}
	}
	if in.Autostart != nil && *in.Autostart != sv.Autostart {
		changed["autostart"] = *in.Autostart
	}
	if len(changed) == 0 {
		return s.view(ctx, sv)
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if name, ok := changed["name"]; ok {
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET name = ? WHERE id = ?`, name, id); err != nil {
			if strings.Contains(err.Error(), "servers.name") {
				return View{}, FieldError{"name", "name_taken"}
			}
			return View{}, err
		}
	}
	if mem, ok := changed["memoryMb"]; ok {
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET memory_mb = ?, recreate_pending = 1 WHERE id = ?`, mem, id); err != nil {
			return View{}, err
		}
	}
	if auto, ok := changed["autostart"]; ok {
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET autostart = ? WHERE id = ?`, auto, id); err != nil {
			return View{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return View{}, err
	}
	if _, ok := changed["memoryMb"]; ok {
		if err := s.markConfigChanged(ctx, id, []string{"warden.memory"}); err != nil {
			return View{}, err
		}
	}
	s.record(ctx, "server.settings", id, changed)
	return s.Get(ctx, id)
}

// recreatePending reports whether the container must be rebuilt before the next start.
func (s *Service) recreatePending(ctx context.Context, id string) bool {
	var p bool
	_ = s.DB.QueryRowContext(ctx, `SELECT recreate_pending FROM servers WHERE id = ?`, id).Scan(&p)
	return p
}

// RebuildAll rebuilds every container at its next start, without asking for a
// restart: the CurseForge key changed, and containers keep the env they were
// created with.
func (s *Service) RebuildAll(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET recreate_pending = 1`)
	return err
}
