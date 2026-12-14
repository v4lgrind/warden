package servers

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"warden/internal/curseforge"
	"warden/internal/modres"
	"warden/internal/modrinth"
	"warden/internal/mods"
)

// ErrModsUnreachable: Modrinth or CurseForge did not answer (code mods.api_unreachable).
var ErrModsUnreachable = errors.New("servers: mod site unreachable")

// Sources are the mod sites Warden can read: CurseForge only with a key.
func (s *Service) Sources(context.Context) map[string]modres.Source {
	srcs := map[string]modres.Source{mods.Modrinth: modres.NewModrinthSource(s.modrinthClient())}
	if c := s.CurseForgeClient(); c != nil {
		srcs[mods.CurseForge] = modres.NewCurseForgeSource(c)
	}
	return srcs
}

// wantOf turns a pasted reference into what to resolve.
func wantOf(ref mods.Ref) modres.Want {
	w := modres.Want{Source: ref.Source, Project: ref.Value}
	if strings.Contains(ref.Value, "://") {
		w.Project = ref.Slug
	} else if project, version, ok := strings.Cut(ref.Value, ":"); ok {
		w.Project, w.VersionID = project, version
	}
	return w
}

// resolveErr gives a resolution error its API meaning.
func resolveErr(err error, project string) error {
	switch {
	case errors.Is(err, modrinth.ErrUnavailable), errors.Is(err, curseforge.ErrUnavailable):
		return ErrModsUnreachable
	case errors.Is(err, modrinth.ErrNotFound), errors.Is(err, curseforge.ErrNotFound):
		return modres.ErrNoCompatible{Project: project}
	}
	return err
}

// projectKey identifies an entry's project across the list ("source:project").
func projectKey(m ModEntry) string {
	if m.ProjectID != "" {
		return m.Source + ":" + m.ProjectID
	}
	return m.Source + ":" + entrySlug(m)
}

// installedDeps are the dependency rows, for ResolveWith: one another source
// already provides is reused rather than installed twice.
func installedDeps(entries []ModEntry) []modres.Candidate {
	out := []modres.Candidate{}
	for _, e := range entries {
		if e.Kind == "dependency" {
			out = append(out, asCandidate(e))
		}
	}
	return out
}

// asCandidate describes an entry the resolution keeps as it is.
func asCandidate(m ModEntry) modres.Candidate {
	slug := m.Ref
	if i := strings.LastIndex(slug, "/"); i >= 0 {
		slug = slug[i+1:]
	}
	slug, _, _ = strings.Cut(slug, ":")
	_, project, _ := strings.Cut(projectKey(m), ":")
	return modres.Candidate{Source: m.Source, ProjectID: project, Slug: slug, VersionID: m.VersionID, Distributable: true}
}

// AddMod asks for a mod, pinned to its exact version with its required
// dependencies when the source can be read. Asking again for the same mod
// returns the existing entry. Nothing is written when a lookup fails.
func (s *Service) AddMod(ctx context.Context, id string, ref mods.Ref, label string) (ModEntry, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return ModEntry{}, err
	}
	if sv.Type == "vanilla" {
		return ModEntry{}, ErrNotModdable
	}
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	m, err := scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE server_id = ? AND source = ? AND ref = ?`,
		id, ref.Source, ref.Value))
	if err == nil {
		return m, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ModEntry{}, err
	}
	srcs := s.Sources(ctx)
	if _, ok := srcs[ref.Source]; !ok {
		return s.addUnpinned(ctx, id, ref, label)
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return ModEntry{}, err
	}
	have := []modres.Candidate{}
	for _, e := range entries {
		if e.Kind != "dependency" {
			have = append(have, asCandidate(e))
		}
	}
	w := wantOf(ref)
	plan, err := modres.ResolveWith(ctx, srcs, []modres.Want{w}, have, installedDeps(entries), modLoader(sv), sv.MCVersion)
	if err != nil {
		return ModEntry{}, resolveErr(err, w.Project)
	}
	c := plan.Entries[0]
	for _, e := range entries {
		if e.Kind != "dependency" && projectKey(e) == c.Key() {
			return e, nil
		}
	}
	if label == "" {
		label = c.Title
	}
	eid, err := s.writePlan(ctx, id, entries, plan, map[string]ModEntry{c.Key(): {Label: label, Fixed: ref.Fixed, Kind: "entry"}}, nil, nil)
	if err != nil {
		return ModEntry{}, err
	}
	m, err = scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE id = ?`, eid[c.Key()]))
	if err != nil {
		return ModEntry{}, err
	}
	return m, s.modsChanged(ctx, id, m, "add")
}

// writePlan writes a resolved plan in one transaction: each entry and
// dependency is inserted, or updated in place when its project is already
// listed, and the requirement links are added. extra carries what the plan
// does not know for an entry (label, lock, kind). It returns the row id of
// every project key.
func (s *Service) writePlan(ctx context.Context, id string, entries []ModEntry, plan modres.Plan, extra map[string]ModEntry,
	before, also func(*sql.Tx) error) (map[string]int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if before != nil {
		if err := before(tx); err != nil {
			return nil, err
		}
	}
	rowOf, err := s.writePlanTx(ctx, tx, id, entries, plan, extra)
	if err != nil {
		return nil, err
	}
	if also != nil {
		if err := also(tx); err != nil {
			return nil, err
		}
	}
	return rowOf, tx.Commit()
}

// writePlanTx is writePlan inside the caller's transaction.
func (s *Service) writePlanTx(ctx context.Context, tx *sql.Tx, id string, entries []ModEntry, plan modres.Plan, extra map[string]ModEntry) (map[string]int64, error) {
	rowOf := map[string]int64{}
	existing := map[string]ModEntry{}
	for _, e := range entries {
		rowOf[projectKey(e)] = e.ID
		existing[projectKey(e)] = e
	}
	now := s.now().UTC()
	write := func(c modres.Candidate, kind string) error {
		m := ModEntry{Source: c.Source, Ref: c.Slug + ":" + c.VersionID, Label: c.Title, PageURL: c.PageURL, Enabled: true, AddedAt: now,
			Kind: kind, ProjectID: c.ProjectID, VersionID: c.VersionID, VersionLabel: c.Label, VersionType: c.Type, FileName: c.FileName}
		if x, ok := extra[c.Key()]; ok {
			m.Label, m.Fixed, m.Kind = x.Label, x.Fixed, x.Kind
		}
		if old, ok := existing[c.Key()]; ok {
			kind := old.Kind
			if m.Kind == "entry" {
				kind = "entry"
			}
			_, err := tx.ExecContext(ctx, `UPDATE mod_entries SET ref = ?, kind = ?, project_id = ?, version_id = ?, version_label = ?,
				version_type = ?, file_name = ?, page_url = ?, update_version_id = '', update_label = '', update_date = '' WHERE id = ?`,
				m.Ref, kind, m.ProjectID, m.VersionID, m.VersionLabel, m.VersionType, m.FileName, m.PageURL, old.ID)
			return err
		}
		rid, err := insertModEntry(ctx, tx, id, m)
		if err != nil {
			return err
		}
		rowOf[c.Key()] = rid
		return nil
	}
	for _, c := range plan.Entries {
		if err := write(c, "entry"); err != nil {
			return nil, err
		}
	}
	for _, c := range plan.Deps {
		if err := write(c, "dependency"); err != nil {
			return nil, err
		}
	}
	for dep, by := range plan.RequiredBy {
		for _, b := range by {
			if rowOf[dep] == 0 || rowOf[b] == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mod_requires(dependency_id, entry_id) VALUES (?, ?)`, rowOf[dep], rowOf[b]); err != nil {
				return nil, err
			}
		}
	}
	for _, c := range plan.Entries {
		if err := addSourceTx(ctx, tx, id, c.Source); err != nil {
			return nil, err
		}
	}
	return rowOf, nil
}

func addSourceTx(ctx context.Context, tx *sql.Tx, id, source string) error {
	var raw string
	_ = tx.QueryRowContext(ctx, `SELECT mod_sources FROM servers WHERE id = ?`, id).Scan(&raw)
	for _, s := range strings.Split(raw, ",") {
		if s == source {
			return nil
		}
	}
	if raw != "" {
		raw += ","
	}
	_, err := tx.ExecContext(ctx, `UPDATE servers SET mod_sources = ? WHERE id = ?`, raw+source, id)
	return err
}
