package servers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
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
		s.record(ctx, "server.mods", id, map[string]any{"action": "check"})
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
			if err = resolveErr(err, project); isNoVersion(err) {
				return nil, false // this project only (deleted, no file for this loader)
			}
			slog.Warn("mods: update check failed", "server", id, "source", source, "error", err)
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
	jarErr := s.recognizeJars(ctx, sv)
	if jarErr != nil {
		slog.Warn("mods: jar recognition failed", "server", id, "error", jarErr)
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
	if len(failed) > 0 || jarErr != nil {
		return errors.Join(ErrModsUnreachable, jarErr) // the cause stays, e.g. a refused key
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

// ModChange is one version that an update moves.
type ModChange struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// UpdatePlan is what an update will do, shown before it is applied.
type UpdatePlan struct {
	Changes     []ModChange `json:"changes"`
	AddedDeps   []string    `json:"addedDeps"`
	RemovedDeps []string    `json:"removedDeps"`
}

// modUpdate is a planned update, ready to write.
type modUpdate struct {
	sv      Server
	entries []ModEntry
	targets map[int64]bool // entries moving to their new version
	plan    modres.Plan
	view    UpdatePlan
	removed []int64 // dependencies nobody needs any more
	rebuilt []int64 // rows whose requirement links are written again
}

// planModUpdate resolves the update of entryIDs (none: every entry, not
// locked, that has an update) with their dependencies at the newest version.
func (s *Service) planModUpdate(ctx context.Context, id string, entryIDs []int64) (modUpdate, error) {
	u := modUpdate{targets: map[int64]bool{}, view: UpdatePlan{Changes: []ModChange{}, AddedDeps: []string{}, RemovedDeps: []string{}}}
	sv, err := s.load(ctx, id)
	if err != nil {
		return u, err
	}
	u.sv = sv
	if u.entries, err = s.modEntries(ctx, id); err != nil {
		return u, err
	}
	byID := map[int64]ModEntry{}
	byKey := map[string]ModEntry{}
	for _, e := range u.entries {
		byID[e.ID] = e
		byKey[projectKey(e)] = e
	}
	for _, eid := range entryIDs {
		if _, ok := byID[eid]; !ok {
			return u, ErrNotFound
		}
	}
	var wants []modres.Want
	var targets []ModEntry
	for _, e := range u.entries {
		chosen := slices.Contains(entryIDs, e.ID) || len(entryIDs) == 0 && !e.Fixed
		if e.Kind == "dependency" || e.Update == nil || !chosen {
			continue
		}
		u.targets[e.ID] = true
		targets = append(targets, e)
		wants = append(wants, modres.Want{Source: e.Source, Project: e.ProjectID, VersionID: e.Update.VersionID})
	}
	if len(wants) == 0 {
		return u, nil
	}
	have := []modres.Candidate{}
	for _, e := range u.entries {
		if e.Kind != "dependency" && !u.targets[e.ID] {
			have = append(have, asCandidate(e))
		}
	}
	u.plan, err = modres.ResolveWith(ctx, s.Sources(ctx), wants, have, installedDeps(u.entries), modLoader(sv), sv.MCVersion)
	if err != nil {
		return u, resolveErr(err, "")
	}
	for i, t := range targets {
		u.view.Changes = append(u.view.Changes, ModChange{Name: modName(t), From: t.VersionLabel, To: u.plan.Picked[i].Label})
		u.rebuilt = append(u.rebuilt, t.ID)
	}
	rl := relink(u.entries, u.targets, u.plan)
	u.view.Changes = append(u.view.Changes, rl.changes...)
	u.view.AddedDeps, u.view.RemovedDeps = rl.added, rl.removedNames
	u.rebuilt, u.removed = append(u.rebuilt, rl.rebuilt...), rl.removed
	return u, nil
}

// relinked is what writing a plan does to the dependencies.
type relinked struct {
	rebuilt      []int64 // dependency rows re-resolved: their links are written again
	removed      []int64 // dependency rows nobody needs any more
	changes      []ModChange
	added        []string
	removedNames []string
}

// relink compares a plan for the targets with the current list: which
// dependencies change version, are new, or are left needed by nobody.
func relink(entries []ModEntry, targets map[int64]bool, plan modres.Plan) relinked {
	rl := relinked{changes: []ModChange{}, added: []string{}, removedNames: []string{}}
	byKey := map[string]ModEntry{}
	keyOf := map[int64]string{}
	for _, e := range entries {
		byKey[projectKey(e)] = e
		keyOf[e.ID] = projectKey(e)
	}
	planned := map[string]bool{}
	for _, c := range plan.Deps {
		planned[c.Key()] = true
		old, ok := byKey[c.Key()]
		switch {
		case !ok:
			rl.added = append(rl.added, c.Title)
		case old.VersionID != c.VersionID:
			rl.changes = append(rl.changes, ModChange{Name: modName(old), From: old.VersionLabel, To: c.Label})
		}
		if ok {
			rl.rebuilt = append(rl.rebuilt, old.ID)
		}
	}
	rebuilt := func(id int64) bool { return targets[id] || slices.Contains(rl.rebuilt, id) }
	// Who will still need each dependency once the links are rebuilt.
	needs := map[string]map[string]bool{}
	for _, e := range entries {
		for _, by := range e.RequiredBy {
			if !rebuilt(by) {
				addNeed(needs, keyOf[e.ID], keyOf[by])
			}
		}
	}
	for dep, by := range plan.RequiredBy {
		for _, b := range by {
			addNeed(needs, dep, b)
		}
	}
	gone := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, e := range entries {
			k := keyOf[e.ID]
			if e.Kind != "dependency" || gone[k] || planned[k] {
				continue
			}
			left := false
			for by := range needs[k] {
				if !gone[by] {
					left = true
				}
			}
			if !left {
				gone[k], changed = true, true
				rl.removed = append(rl.removed, e.ID)
				rl.removedNames = append(rl.removedNames, modName(e))
			}
		}
	}
	return rl
}

func addNeed(needs map[string]map[string]bool, dep, by string) {
	if needs[dep] == nil {
		needs[dep] = map[string]bool{}
	}
	needs[dep][by] = true
}

// PreviewModUpdate says what UpdateMods would change.
func (s *Service) PreviewModUpdate(ctx context.Context, id string, entryIDs []int64) (UpdatePlan, error) {
	u, err := s.planModUpdate(ctx, id, entryIDs)
	return u.view, err
}

// UpdateMods moves mods to their newer version, with their dependencies, in
// one transaction. The mod list before is kept so Rollback can bring it
// back; the backup it restores is taken when the server next starts.
func (s *Service) UpdateMods(ctx context.Context, id string, entryIDs []int64) error {
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	u, err := s.planModUpdate(ctx, id, entryIDs)
	if err != nil || len(u.targets) == 0 {
		return err
	}
	image, _, err := s.imageAndRcon(ctx, u.sv)
	if err != nil {
		return err
	}
	modsBefore, _ := json.Marshal(u.entries)
	var fromPack any
	if u.sv.Pack != nil {
		b, _ := json.Marshal(u.sv.Pack)
		fromPack = string(b)
	}
	extra := map[string]ModEntry{}
	for _, e := range u.entries {
		if u.targets[e.ID] {
			extra[projectKey(e)] = ModEntry{Label: e.Label, Fixed: e.Fixed, Kind: "entry"}
		}
	}
	before := func(tx *sql.Tx) error {
		for _, rid := range u.rebuilt {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ?`, rid); err != nil {
				return err
			}
		}
		return nil
	}
	after := func(tx *sql.Tx) error {
		for _, rid := range u.removed {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ? OR dependency_id = ?`, rid, rid); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_entries WHERE id = ?`, rid); err != nil {
				return err
			}
		}
		// Several updates before a start: the first one's "before" is what to go back to.
		var pending int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM version_changes WHERE server_id = ? AND kind = 'mods' AND backup_id = 0
			AND rolled_back_at IS NULL`, id).Scan(&pending)
		if pending == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO version_changes(server_id, kind, at, from_version, to_version, from_label, to_label,
				from_image, from_pack, mods_before, backup_id) VALUES (?, 'mods', ?, ?, ?, '', '', ?, ?, ?, 0)`,
				id, s.now().UTC().Format(time.RFC3339Nano), u.sv.MCVersion, u.sv.MCVersion, image, fromPack, string(modsBefore)); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE servers SET mods_backup_pending = 1 WHERE id = ?`, id)
		return err
	}
	if _, err := s.writePlan(ctx, id, u.entries, u.plan, extra, before, after); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET recreate_pending = 1 WHERE id = ?`, id); err != nil {
		return err
	}
	names := make([]string, 0, len(u.view.Changes))
	for _, c := range u.view.Changes {
		names = append(names, "mods."+c.Name)
	}
	if err := s.markConfigChanged(ctx, id, names); err != nil {
		return err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": "update", "changes": u.view.Changes})
	return nil
}

// modsBackupBeforeStart takes the "upgrade" backup a mod update waits for,
// cold, just before the server starts, and ties it to that update so it can
// be undone. A failed backup does not stop the start; the next one retries.
func (s *Service) modsBackupBeforeStart(ctx context.Context, sv Server) {
	var pending bool
	if err := s.DB.QueryRowContext(ctx, `SELECT mods_backup_pending FROM servers WHERE id = ?`, sv.ID).Scan(&pending); err != nil || !pending {
		return
	}
	if err := s.lockBackup(sv.ID); err != nil {
		return
	}
	defer s.unlockBackup(sv.ID)
	if err := s.checkSpace(ctx, sv.ID); err != nil {
		s.event(ctx, sv.ID, EventBackupFailed, map[string]any{"kind": BackupUpgrade, "reason": err.Error()})
		return
	}
	bid, err := s.archiveBackup(ctx, sv, BackupUpgrade, "", false)
	if err != nil {
		return
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE version_changes SET backup_id = ? WHERE id = (SELECT id FROM version_changes
		WHERE server_id = ? AND kind = 'mods' AND backup_id = 0 AND rolled_back_at IS NULL ORDER BY id DESC LIMIT 1)`, bid, sv.ID)
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET mods_backup_pending = 0 WHERE id = ?`, sv.ID)
}
