package servers

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"warden/internal/modres"
)

// ErrNotRecognized: Warden does not know which project this jar is (code mods_not_recognized).
var ErrNotRecognized = errors.New("servers: jar not recognised")

// attachJarProjects fills Project on the hand-copied jars Warden knows.
func (s *Service) attachJarProjects(ctx context.Context, id string, jars []InstalledMod) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT sha1, source, project_id, title, version_label, linked, update_version_id, update_label, update_date
		FROM jar_ids WHERE server_id = ? AND project_id != ''`, id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	known := map[string]*JarProject{}
	for rows.Next() {
		var sha, upID, upLabel, upDate string
		p := &JarProject{}
		if err := rows.Scan(&sha, &p.Source, &p.ProjectID, &p.Title, &p.VersionLabel, &p.Linked, &upID, &upLabel, &upDate); err != nil {
			return err
		}
		if upID != "" {
			p.Update = &ModUpdate{VersionID: upID, Label: upLabel}
			p.Update.Date, _ = time.Parse(time.RFC3339Nano, upDate)
		}
		known[sha] = p
	}
	for i := range jars {
		if p, ok := known[jars[i].sha1]; ok && jars[i].Origin == OriginManual && jars[i].sha1 != "" {
			jars[i].Project = p
		}
	}
	return rows.Err()
}

// recognizeJars asks the mod sites what the hand-copied jars not known yet
// are, and remembers the answers in jar_ids.
func (s *Service) recognizeJars(ctx context.Context, sv Server) error {
	entries, err := s.modEntries(ctx, sv.ID)
	if err != nil {
		return err
	}
	files, err := s.scanJars(sv)
	if err != nil {
		return err
	}
	jars := classify(sv, entries, files, s.packJarsOf(ctx, sv, files))
	done := map[string]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT sha1 FROM jar_ids WHERE server_id = ? AND (project_id != '' OR linked = 1)`, sv.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var sha string
		if rows.Scan(&sha) == nil {
			done[sha] = true
		}
	}
	_ = rows.Close()
	var unknown []jarFile
	for i, f := range files {
		if jars[i].Origin == OriginManual && f.sum.SHA1 != "" && !done[f.sum.SHA1] {
			unknown = append(unknown, f)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	known, err := s.identifyJars(ctx, unknown)
	if err != nil {
		return err
	}
	srcs := s.Sources(ctx)
	now := s.now().UTC().Format(time.RFC3339Nano)
	for sha, c := range known {
		src := srcs[c.Source]
		if src == nil {
			continue
		}
		full, err := src.Exact(ctx, c.ProjectID, c.VersionID)
		if isNoVersion(resolveErr(err, c.ProjectID)) {
			continue // this jar only: asked again at the next check
		}
		if err != nil {
			return resolveErr(err, c.ProjectID)
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO jar_ids(server_id, sha1, source, project_id, version_id, title, version_label, checked_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(server_id, sha1) DO UPDATE SET source = excluded.source, project_id = excluded.project_id,
			version_id = excluded.version_id, title = excluded.title, version_label = excluded.version_label, checked_at = excluded.checked_at
			WHERE jar_ids.linked = 0`, sv.ID, sha, full.Source, full.ProjectID, full.VersionID, full.Title, full.Label, now); err != nil {
			return err
		}
	}
	return nil
}

// manualJar finds a hand-copied jar by its file name.
func (s *Service) manualJar(ctx context.Context, id, file string) (Server, InstalledMod, error) {
	sv, m, err := s.installedFile(ctx, id, file)
	if err != nil {
		return sv, m, err
	}
	if m.Origin != OriginManual {
		return sv, m, ErrNotManual
	}
	if m.sha1 == "" {
		return sv, m, ErrNotRecognized
	}
	return sv, m, nil
}

// LinkJar says which project a hand-copied jar is, when Warden could not
// tell. Warden does not check that the jar really is that project.
func (s *Service) LinkJar(ctx context.Context, id, file, source, project string) error {
	_, m, err := s.manualJar(ctx, id, file)
	if err != nil {
		return err
	}
	src, ok := s.Sources(ctx)[source]
	if !ok {
		return modres.ErrSourceUnavailable
	}
	p, err := src.Identify(ctx, project)
	if err != nil {
		return resolveErr(err, project)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO jar_ids(server_id, sha1, source, project_id, version_id, title, version_label, linked, checked_at)
		VALUES (?, ?, ?, ?, '', ?, '', 1, ?) ON CONFLICT(server_id, sha1) DO UPDATE SET source = excluded.source, project_id = excluded.project_id,
		version_id = '', title = excluded.title, version_label = '', linked = 1, update_version_id = '', update_label = '', update_date = ''`,
		id, m.sha1, p.Source, p.ProjectID, p.Title, s.now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": "link-file", "file": file, "source": p.Source, "project": p.ProjectID})
	return nil
}

// UnlinkJar forgets a link made by hand.
func (s *Service) UnlinkJar(ctx context.Context, id, file string) error {
	_, m, err := s.manualJar(ctx, id, file)
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM jar_ids WHERE server_id = ? AND sha1 = ? AND linked = 1`, id, m.sha1); err != nil {
		return err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": "unlink-file", "file": file})
	return nil
}

// AdoptJar hands a recognised (or linked) jar over to Warden: the jar is
// disabled (never deleted) and the project is added as a pinned entry, at
// the update found for it, or else at its newest compatible version.
func (s *Service) AdoptJar(ctx context.Context, id, file string) error {
	sv, m, err := s.manualJar(ctx, id, file)
	if err != nil {
		return err
	}
	if m.Project == nil {
		return ErrNotRecognized
	}
	w := modres.Want{Source: m.Project.Source, Project: m.Project.ProjectID}
	if m.Project.Update != nil {
		w.VersionID = m.Project.Update.VersionID
	}
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return err
	}
	have := []modres.Candidate{}
	for _, e := range entries {
		if e.Kind != "dependency" {
			have = append(have, asCandidate(e))
		}
	}
	plan, err := modres.ResolveWith(ctx, s.Sources(ctx), []modres.Want{w}, have, installedDeps(entries), modLoader(sv), sv.MCVersion)
	if err != nil {
		return resolveErr(err, w.Project)
	}
	c := plan.Entries[0]
	if m.Enabled {
		if err := s.SetFileEnabled(ctx, id, file, false); err != nil {
			return err
		}
	}
	rows, err := s.writePlan(ctx, id, entries, plan, map[string]ModEntry{c.Key(): {Label: c.Title, Kind: "entry"}}, nil, nil)
	if err != nil {
		if m.Enabled {
			_ = s.SetFileEnabled(ctx, id, file+disabledSuffix, true)
		}
		return err
	}
	added, err := scanModEntry(s.DB.QueryRowContext(ctx, selectModEntry+` WHERE id = ?`, rows[c.Key()]))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.modsChanged(ctx, id, added, "adopt-file")
}
