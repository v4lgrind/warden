package servers

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"warden/internal/modres"
	"warden/internal/mods"
)

// ErrCheckTooSoon: "Vérifier maintenant" at most once a minute (code mods_check_too_soon).
var ErrCheckTooSoon = errors.New("servers: mods checked less than a minute ago")

const manualCheckGap = time.Minute

// foundUpdate is a newer version for one row ("" VersionID: none).
type foundUpdate struct {
	VersionID, Label string
	Date             time.Time
}

// newer says which version, if any, should replace current: the newest
// release (or beta, when current is a beta) different from current.
func newer(cands []modres.Candidate, currentID, currentType string, incompatible bool) foundUpdate {
	pick, ok := modres.Pick(cands, currentType == "beta")
	if !ok || pick.VersionID == currentID {
		return foundUpdate{}
	}
	if !incompatible {
		for _, c := range cands {
			if c.VersionID == currentID && !pick.Date.After(c.Date) {
				return foundUpdate{}
			}
		}
	}
	return foundUpdate{VersionID: pick.VersionID, Label: pick.Label, Date: pick.Date}
}

// CheckModUpdates looks for newer versions of the server's pinned mods, of
// the jars Warden recognised, and of its modpack. A site that fails leaves
// what was found for it before untouched.
func (s *Service) CheckModUpdates(ctx context.Context, id string, manual bool) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if manual {
		var at sql.NullString
		_ = s.DB.QueryRowContext(ctx, `SELECT mods_checked_at FROM servers WHERE id = ?`, id).Scan(&at)
		if t, err := time.Parse(time.RFC3339Nano, at.String); err == nil && s.now().Sub(t) < manualCheckGap {
			return ErrCheckTooSoon
		}
	}
	loader := modLoader(sv)
	srcs := s.Sources(ctx)
	failed := map[string]bool{}
	cache := map[string][]modres.Candidate{}
	candidates := func(source, project string) ([]modres.Candidate, bool) {
		k := source + ":" + project
		if c, ok := cache[k]; ok {
			return c, true
		}
		src := srcs[source]
		if src == nil || failed[source] {
			return nil, false
		}
		c, err := src.Candidates(ctx, project, loader, sv.MCVersion)
		if err != nil {
			slog.Warn("mods: update check failed", "server", id, "source", source, "error", resolveErr(err, project))
			failed[source] = true
			return nil, false
		}
		cache[k] = c
		return c, true
	}

	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return err
	}
	entryUpdates := map[int64]foundUpdate{}
	for _, e := range entries {
		if e.Kind == "dependency" || e.VersionID == "" || e.ProjectID == "" {
			continue
		}
		if cands, ok := candidates(e.Source, e.ProjectID); ok {
			entryUpdates[e.ID] = newer(cands, e.VersionID, e.VersionType, e.IncompatibleFor != "")
		}
	}
	type jarRow struct{ sha1, source, project, version string }
	var jarRows []jarRow
	rows, err := s.DB.QueryContext(ctx, `SELECT sha1, source, project_id, version_id FROM jar_ids WHERE server_id = ? AND project_id != ''`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r jarRow
		if rows.Scan(&r.sha1, &r.source, &r.project, &r.version) == nil {
			jarRows = append(jarRows, r)
		}
	}
	_ = rows.Close()
	jarUpdates := map[string]foundUpdate{}
	for _, r := range jarRows {
		if cands, ok := candidates(r.source, r.project); ok {
			jarUpdates[r.sha1] = newer(cands, r.version, "release", false)
		}
	}
	packNew, packOK := s.packUpdate(ctx, sv)
	if !packOK && sv.Pack != nil {
		failed[sv.Pack.Source] = true
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for eid, u := range entryUpdates {
		if _, err := tx.ExecContext(ctx, `UPDATE mod_entries SET update_version_id = ?, update_label = ?, update_date = ? WHERE id = ?`,
			u.VersionID, u.Label, dateText(u.Date), eid); err != nil {
			return err
		}
	}
	for sha, u := range jarUpdates {
		if _, err := tx.ExecContext(ctx, `UPDATE jar_ids SET update_version_id = ?, update_label = ?, update_date = ? WHERE server_id = ? AND sha1 = ?`,
			u.VersionID, u.Label, dateText(u.Date), id, sha); err != nil {
			return err
		}
	}
	if packOK {
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET pack_new_version = ? WHERE id = ?`, packNew, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE servers SET mods_checked_at = ? WHERE id = ?`, s.now().UTC().Format(time.RFC3339Nano), id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(failed) > 0 {
		return ErrModsUnreachable
	}
	return nil
}

func dateText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// packUpdate returns the label of a newer modpack release ("" for none);
// ok is false when the site could not say. A pack following the latest
// version (no version pinned) or uploaded as a file has no update.
func (s *Service) packUpdate(ctx context.Context, sv Server) (string, bool) {
	p := sv.Pack
	if p == nil || p.Version == "" || p.File != "" {
		return "", true
	}
	switch p.Source {
	case mods.Modrinth:
		v, err := s.modrinthClient().PackVersion(ctx, p.Ref, "")
		if err != nil {
			return "", false
		}
		if v.VersionID != p.Version && v.VersionNumber != p.Version {
			return v.VersionNumber, true
		}
		return "", true
	case mods.CurseForge:
		cf := s.CurseForgeClient()
		if cf == nil {
			return "", true
		}
		m, err := cf.Mod(ctx, p.Ref)
		if err != nil {
			return "", false
		}
		files, err := cf.Files(ctx, m.ID, "", "")
		if err != nil {
			return "", false
		}
		var cands []modres.Candidate
		for _, f := range files {
			cands = append(cands, modres.Candidate{VersionID: strconv.FormatInt(f.ID, 10), Label: f.DisplayName,
				Type: map[int]string{1: "release", 2: "beta", 3: "alpha"}[f.ReleaseType], Date: f.Date})
		}
		return newer(cands, p.Version, "release", false).Label, true
	}
	return "", true
}

// checkAllMods checks every server that has pinned mods, recognised jars or a modpack.
func (s *Service) checkAllMods(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM servers WHERE pack IS NOT NULL
		OR EXISTS (SELECT 1 FROM mod_entries WHERE server_id = servers.id AND version_id != '')
		OR EXISTS (SELECT 1 FROM jar_ids WHERE server_id = servers.id AND project_id != '')`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := s.CheckModUpdates(ctx, id, false); err != nil && !errors.Is(err, ErrModsUnreachable) {
			slog.Warn("mods: update check failed", "server", id, "error", err)
		}
	}
}
