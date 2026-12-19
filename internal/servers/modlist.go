package servers

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"warden/internal/curseforge"
	"warden/internal/modrinth"
	"warden/internal/mods"
)

// ModEntry is a mod the admin asked for. The image downloads it at the next
// container (re)creation; Warden only keeps the list.
type ModEntry struct {
	ID      int64     `json:"id"`
	Source  string    `json:"source"`
	Ref     string    `json:"ref"`
	Label   string    `json:"label"`
	PageURL string    `json:"pageUrl"`
	Fixed   bool      `json:"fixed"`
	Enabled bool      `json:"enabled"`
	AddedAt time.Time `json:"addedAt"`
	// Kind is "entry" (asked for) or "dependency" (added for an entry).
	Kind string `json:"kind"`
	// ProjectID and VersionID pin the exact version ("" = not pinned yet).
	ProjectID    string `json:"projectId"`
	VersionID    string `json:"versionId"`
	VersionLabel string `json:"versionLabel"`
	VersionType  string `json:"versionType"` // release | beta
	FileName     string `json:"fileName"`
	// IncompatibleFor is the Minecraft version that disabled the mod ("" = none).
	IncompatibleFor string `json:"incompatibleFor"`
	// Update is the newer version found by the last check (nil: none).
	Update *ModUpdate `json:"update"`
	// RequiredBy lists the entries that need this dependency.
	RequiredBy []int64 `json:"requiredBy"`
}

// ModUpdate is a newer compatible version of a mod.
type ModUpdate struct {
	VersionID string    `json:"versionId"`
	Label     string    `json:"label"`
	Date      time.Time `json:"date"`
}

// ErrNotModdable: vanilla servers take no mods (code not_moddable).
var ErrNotModdable = errors.New("servers: vanilla servers take no mods")

const selectModEntry = `SELECT id, source, ref, label, page_url, fixed, enabled, added_at, kind, project_id, version_id,
	version_label, version_type, file_name, incompatible_for, update_version_id, update_label, update_date FROM mod_entries`

func scanModEntry(row interface{ Scan(...any) error }) (ModEntry, error) {
	var m ModEntry
	var added, upID, upLabel, upDate string
	if err := row.Scan(&m.ID, &m.Source, &m.Ref, &m.Label, &m.PageURL, &m.Fixed, &m.Enabled, &added, &m.Kind, &m.ProjectID,
		&m.VersionID, &m.VersionLabel, &m.VersionType, &m.FileName, &m.IncompatibleFor, &upID, &upLabel, &upDate); err != nil {
		return ModEntry{}, err
	}
	m.AddedAt, _ = time.Parse(time.RFC3339Nano, added)
	if upID != "" {
		m.Update = &ModUpdate{VersionID: upID, Label: upLabel}
		m.Update.Date, _ = time.Parse(time.RFC3339Nano, upDate)
	}
	m.RequiredBy = []int64{}
	return m, nil
}

// insertModEntry writes an entry with its id (when set) and its pins.
func insertModEntry(ctx context.Context, tx *sql.Tx, server string, m ModEntry) (int64, error) {
	var id any
	if m.ID != 0 {
		id = m.ID
	}
	kind := m.Kind
	if kind == "" {
		kind = "entry"
	}
	var upID, upLabel, upDate string
	if m.Update != nil {
		upID, upLabel = m.Update.VersionID, m.Update.Label
		if !m.Update.Date.IsZero() {
			upDate = m.Update.Date.UTC().Format(time.RFC3339Nano)
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO mod_entries(id, server_id, source, ref, label, page_url, fixed, enabled, added_at,
		kind, project_id, version_id, version_label, version_type, file_name, incompatible_for, update_version_id, update_label, update_date)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, server, m.Source, m.Ref, m.Label, m.PageURL, m.Fixed, m.Enabled, m.AddedAt.UTC().Format(time.RFC3339Nano),
		kind, m.ProjectID, m.VersionID, m.VersionLabel, m.VersionType, m.FileName, m.IncompatibleFor, upID, upLabel, upDate)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// replaceModEntries swaps a server's whole mod list (entries, pins and who requires what).
func replaceModEntries(ctx context.Context, tx *sql.Tx, server string, entries []ModEntry) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id IN (SELECT id FROM mod_entries WHERE server_id = ?)
		OR dependency_id IN (SELECT id FROM mod_entries WHERE server_id = ?)`, server, server); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mod_entries WHERE server_id = ?`, server); err != nil {
		return err
	}
	// An id another server took since keeps nothing: the entry gets a new one.
	newID := map[int64]int64{}
	for _, m := range entries {
		old := m.ID
		var taken bool
		_ = tx.QueryRowContext(ctx, `SELECT 1 FROM mod_entries WHERE id = ?`, old).Scan(&taken)
		if taken {
			m.ID = 0
		}
		nid, err := insertModEntry(ctx, tx, server, m)
		if err != nil {
			return err
		}
		newID[old] = nid
	}
	for _, m := range entries {
		for _, by := range m.RequiredBy {
			if newID[by] == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mod_requires(dependency_id, entry_id) VALUES (?, ?)`, newID[m.ID], newID[by]); err != nil {
				return err
			}
		}
	}
	return nil
}

// ModEntries returns the requested mods, in the order they were added.
func (s *Service) ModEntries(ctx context.Context, id string) ([]ModEntry, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	return s.modEntries(ctx, id)
}

func (s *Service) modEntries(ctx context.Context, id string) ([]ModEntry, error) {
	rows, err := s.DB.QueryContext(ctx, selectModEntry+` WHERE server_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ModEntry{}
	for rows.Next() {
		m, err := scanModEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	req, err := s.DB.QueryContext(ctx, `SELECT r.dependency_id, r.entry_id FROM mod_requires r
		JOIN mod_entries e ON e.id = r.dependency_id WHERE e.server_id = ? ORDER BY r.entry_id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = req.Close() }()
	byID := make(map[int64]int, len(out))
	for i, m := range out {
		byID[m.ID] = i
	}
	for req.Next() {
		var dep, entry int64
		if err := req.Scan(&dep, &entry); err != nil {
			return nil, err
		}
		if i, ok := byID[dep]; ok {
			out[i].RequiredBy = append(out[i].RequiredBy, entry)
		}
	}
	return out, req.Err()
}

// addUnpinned asks for a mod without pinning it (CurseForge without a key):
// the image picks the version at each start, as before J6.
func (s *Service) addUnpinned(ctx context.Context, id string, ref mods.Ref, label string) (ModEntry, error) {
	now := s.now().UTC().Format(time.RFC3339Nano)
	// Two adds at once: the second finds the first's row instead of failing.
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO mod_entries(server_id, source, ref, label, page_url, fixed, enabled, added_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(server_id, source, ref) DO NOTHING`,
		id, ref.Source, ref.Value, label, ref.PageURL, ref.Fixed, now)
	if err != nil {
		return ModEntry{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE server_id = ? AND source = ? AND ref = ?`,
			id, ref.Source, ref.Value))
	}
	eid, _ := res.LastInsertId()
	if err := s.addSource(ctx, id, ref.Source); err != nil {
		return ModEntry{}, err
	}
	m, err := scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE id = ?`, eid))
	if err != nil {
		return ModEntry{}, err
	}
	return m, s.modsChanged(ctx, id, m, "add")
}

// addSource remembers that the image was given mods from this source.
func (s *Service) addSource(ctx context.Context, id, source string) error {
	sources := s.modSources(ctx, id)
	if slices.Contains(sources, source) {
		return nil
	}
	sources = append(sources, source)
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET mod_sources = ? WHERE id = ?`, strings.Join(sources, ","), id)
	return err
}

// SetModEnabled turns a requested mod on or off without forgetting it.
func (s *Service) SetModEnabled(ctx context.Context, id string, entryID int64, enabled bool) error {
	m, err := s.modEntry(ctx, id, entryID)
	if err != nil {
		return err
	}
	if m.Enabled == enabled {
		return nil
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE mod_entries SET enabled = ?,
		incompatible_for = CASE WHEN ? THEN '' ELSE incompatible_for END WHERE id = ?`, enabled, enabled, entryID); err != nil {
		return err
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	return s.modsChanged(ctx, id, m, action)
}

// RemoveMod forgets a requested mod, and the dependencies nobody else needs;
// the image removes their files at the next start.
func (s *Service) RemoveMod(ctx context.Context, id string, entryID int64) error {
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	m, err := s.modEntry(ctx, id, entryID)
	if err != nil {
		return err
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return err
	}
	if stillRequired(entries, entryID) {
		// Another mod needs it: it stays, as a dependency. Nothing to download again.
		if _, err := s.DB.ExecContext(ctx, `UPDATE mod_entries SET kind = 'dependency', fixed = 0 WHERE id = ?`, entryID); err != nil {
			return err
		}
		s.record(ctx, "server.mods", id, map[string]any{"action": "remove", "source": m.Source, "ref": m.Ref})
		return nil
	}
	gone := append([]int64{entryID}, entryIDs(orphans(entries, entryID))...)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, g := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ? OR dependency_id = ?`, g, g); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mod_entries WHERE id = ? AND server_id = ?`, g, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.modsChanged(ctx, id, m, "remove")
}

// PreviewRemove names the dependencies that would go with this entry.
func (s *Service) PreviewRemove(ctx context.Context, id string, entryID int64) ([]string, error) {
	if _, err := s.modEntry(ctx, id, entryID); err != nil {
		return nil, err
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return nil, err
	}
	names := []string{}
	if stillRequired(entries, entryID) {
		return names, nil
	}
	for _, m := range orphans(entries, entryID) {
		names = append(names, modName(m))
	}
	slices.Sort(names)
	return names, nil
}

// orphans are the dependencies left needed by nobody once removed is gone.
// stillRequired: another mod of the list requires this one.
func stillRequired(entries []ModEntry, entryID int64) bool {
	for _, m := range entries {
		if m.ID == entryID {
			return slices.ContainsFunc(m.RequiredBy, func(by int64) bool { return by != entryID })
		}
	}
	return false
}

func orphans(entries []ModEntry, removed int64) []ModEntry {
	gone := map[int64]bool{removed: true}
	for changed := true; changed; {
		changed = false
		for _, m := range entries {
			if gone[m.ID] || m.Kind != "dependency" || len(m.RequiredBy) == 0 {
				continue
			}
			if !slices.ContainsFunc(m.RequiredBy, func(by int64) bool { return !gone[by] }) {
				gone[m.ID], changed = true, true
			}
		}
	}
	out := []ModEntry{}
	for _, m := range entries {
		if gone[m.ID] && m.ID != removed {
			out = append(out, m)
		}
	}
	return out
}

func entryIDs(list []ModEntry) []int64 {
	out := make([]int64, 0, len(list))
	for _, m := range list {
		out = append(out, m.ID)
	}
	return out
}

func (s *Service) modEntry(ctx context.Context, id string, entryID int64) (ModEntry, error) {
	if _, err := s.load(ctx, id); err != nil {
		return ModEntry{}, err
	}
	m, err := scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE id = ? AND server_id = ?`, entryID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ModEntry{}, ErrNotFound
	}
	return m, err
}

// modsChanged: the container must be rebuilt with the new list, and the
// restart banner names the mod.
func (s *Service) modsChanged(ctx context.Context, id string, m ModEntry, action string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET recreate_pending = 1 WHERE id = ?`, id); err != nil {
		return err
	}
	if err := s.markConfigChanged(ctx, id, []string{"mods." + modName(m)}); err != nil {
		return err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": action, "source": m.Source, "ref": m.Ref})
	return nil
}

func modName(m ModEntry) string {
	if m.Label != "" {
		return m.Label
	}
	if slug, _, ok := strings.Cut(m.Ref, ":"); ok && !strings.Contains(m.Ref, "/") {
		return slug
	}
	if i := strings.LastIndex(m.Ref, "/"); i >= 0 {
		return m.Ref[i+1:]
	}
	return m.Ref
}

// modSources lists the sources ever passed to the image for this server.
func (s *Service) modSources(ctx context.Context, id string) []string {
	var raw string
	_ = s.DB.QueryRowContext(ctx, `SELECT mod_sources FROM servers WHERE id = ?`, id).Scan(&raw)
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// modEnvFor is the image environment for this server's requested mods.
func (s *Service) modEnvFor(ctx context.Context, id string) (map[string]string, error) {
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return nil, err
	}
	env := modEnv(entries, s.modSources(ctx, id))
	// Another Modrinth (the e2e fake): the image downloads from it too.
	if s.Modrinth != nil && s.Modrinth.BaseURL != "" && s.Modrinth.BaseURL != modrinth.PublicURL {
		env["MODRINTH_API_BASE_URL"] = s.Modrinth.BaseURL
	}
	if sv, err := s.load(ctx, id); err == nil {
		maps.Copy(env, s.packEnvFor(ctx, sv))
	}
	return env, nil
}

// modEnv turns the requested mods into the image's variables. A source that
// was used before but has no active entry left is passed empty, so the image
// removes the files it had downloaded.
func modEnv(entries []ModEntry, everUsed []string) map[string]string {
	active := activeEntries(entries)
	lists := map[string][]string{}
	pinned := true
	for i, m := range entries {
		if active[entryKey(m, i)] {
			lists[m.Source] = append(lists[m.Source], m.Ref)
			if m.Source == mods.Modrinth && m.VersionID == "" {
				pinned = false
			}
		}
	}
	env := map[string]string{}
	for source, key := range map[string]string{mods.Modrinth: "MODRINTH_PROJECTS", mods.CurseForge: "CURSEFORGE_FILES"} {
		if l := lists[source]; len(l) > 0 {
			env[key] = strings.Join(l, ",")
		} else if slices.Contains(everUsed, source) {
			env[key] = ""
		}
	}
	if len(lists[mods.Modrinth]) > 0 {
		// Pinned: Warden already listed every dependency, at an exact version.
		env["MODRINTH_DOWNLOAD_DEPENDENCIES"] = "required"
		if pinned {
			env["MODRINTH_DOWNLOAD_DEPENDENCIES"] = "none"
		}
	}
	return env
}

// activeEntries: enabled entries, and the enabled dependencies one of them
// (directly or through another dependency) still needs.
func activeEntries(entries []ModEntry) map[int64]bool {
	active := map[int64]bool{}
	for i, m := range entries {
		if m.Enabled && m.Kind != "dependency" {
			active[entryKey(m, i)] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for i, m := range entries {
			k := entryKey(m, i)
			if active[k] || !m.Enabled || m.Kind != "dependency" {
				continue
			}
			if len(m.RequiredBy) == 0 || slices.ContainsFunc(m.RequiredBy, func(by int64) bool { return active[by] }) {
				active[k], changed = true, true
			}
		}
	}
	return active
}

// entryKey: the entry's id, or a stand-in for entries built without one.
func entryKey(m ModEntry, i int) int64 {
	if m.ID != 0 {
		return m.ID
	}
	return int64(-1 - i)
}

// SearchHit is a search result from either site, marked when already asked for.
type SearchHit struct {
	Source string `json:"source"`
	modrinth.Hit
	// Distributable: false when the author forbids other tools to download it (CurseForge).
	Distributable bool `json:"distributable"`
	Added         bool `json:"added"`
}

// SearchMods searches Modrinth or CurseForge for mods (or plugins) that fit
// the server's loader and Minecraft version.
func (s *Service) SearchMods(ctx context.Context, id, source, query string, limit int) ([]SearchHit, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	loader := modLoader(sv)
	if loader == "" {
		return nil, ErrNotModdable
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var out []SearchHit
	switch source {
	case mods.CurseForge:
		cf := s.CurseForgeClient()
		if cf == nil {
			return nil, curseforge.ErrKeyMissing
		}
		found, err := cf.Search(ctx, query, loader, sv.MCVersion, loader == "paper", limit)
		if err != nil {
			return nil, err
		}
		for _, m := range found {
			out = append(out, curseForgeHit(m))
		}
	default:
		projectType := "mod"
		if loader == "paper" {
			projectType = "plugin"
		}
		hits, err := s.modrinthClient().Search(ctx, query, loader, sv.MCVersion, projectType, limit)
		if err != nil {
			return nil, err
		}
		for _, h := range hits {
			out = append(out, SearchHit{Source: mods.Modrinth, Hit: h, Distributable: true})
		}
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return nil, err
	}
	for i, h := range out {
		for _, m := range entries {
			if m.Source == h.Source && (m.ProjectID == h.ProjectID || entrySlug(m) == looseName(h.Slug) || strings.HasPrefix(m.Ref, h.ProjectID)) {
				out[i].Added = true
			}
		}
	}
	if out == nil {
		out = []SearchHit{}
	}
	return out, nil
}

// modLoader is the loader mods are searched for ("" for vanilla).
func modLoader(sv Server) string {
	switch {
	case sv.Pack != nil:
		return sv.Pack.Loader
	case sv.Type == "vanilla":
		return ""
	}
	return sv.Type
}

// ModsSummary is what a server card says about its mods.
type ModsSummary struct {
	Loader string `json:"loader"`
	Count  *int   `json:"count"` // active jars at the last start (nil: never counted)
	// Updates counts the mods asked for (not locked) with a newer version.
	Updates int       `json:"updates"`
	Pack    *PackLine `json:"pack"`
}

// PackLine is the modpack on a server card.
type PackLine struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	NewVersion string `json:"newVersion"` // newer version found by the last check ("" for none)
}

func (s *Service) modsSummary(ctx context.Context, sv Server) *ModsSummary {
	loader := modLoader(sv)
	if loader == "" && sv.Pack == nil {
		return nil
	}
	m := &ModsSummary{Loader: loader}
	var n sql.NullInt64
	_ = s.DB.QueryRowContext(ctx, `SELECT mod_count FROM servers WHERE id = ?`, sv.ID).Scan(&n)
	if n.Valid {
		c := int(n.Int64)
		m.Count = &c
	}
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM mod_entries WHERE server_id = ? AND kind = 'entry' AND fixed = 0
		AND update_version_id != ''`, sv.ID).Scan(&m.Updates)
	if sv.Pack != nil {
		m.Pack = &PackLine{Name: sv.Pack.Name, Version: sv.Pack.VersionLabel}
		_ = s.DB.QueryRowContext(ctx, `SELECT pack_new_version FROM servers WHERE id = ?`, sv.ID).Scan(&m.Pack.NewVersion)
	}
	return m
}

// CurseForgeClient talks to CurseForge with the key currently set; nil without a key.
func (s *Service) CurseForgeClient() *curseforge.Client {
	key := s.Config.Get().CurseForge.APIKey
	if key == "" {
		return nil
	}
	base := s.CurseForgeURL
	if base == "" {
		base = "https://api.curseforge.com"
	}
	return &curseforge.Client{BaseURL: base, Key: key}
}
