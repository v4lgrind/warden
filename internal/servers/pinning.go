package servers

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"warden/internal/modres"
	"warden/internal/mods"
)

// PinServer moves a server from before J6 to pinned versions: each mod asked
// for is pinned to the jar it already runs (found by its fingerprint), or
// resolved like a new add when it was never installed; the dependencies the
// image had pulled in become pinned dependencies. Jars copied by hand are
// only recorded in jar_ids. Nothing is written when a site does not answer.
// mods_pinned is set once every entry is pinned; a CurseForge entry without
// a key stays as it was, and a later pass tries again.
func (s *Service) PinServer(ctx context.Context, id string) error {
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	var done bool
	if err := s.DB.QueryRowContext(ctx, `SELECT mods_pinned FROM servers WHERE id = ?`, id).Scan(&done); err != nil || done {
		return err
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return err
	}
	srcs := s.Sources(ctx)
	var need []int // indexes of entries to pin now
	complete := true
	for i, e := range entries {
		if e.Kind == "dependency" || e.VersionID != "" {
			continue
		}
		if _, ok := srcs[e.Source]; !ok {
			complete = false
			continue
		}
		need = append(need, i)
	}
	if modLoader(sv) == "" || len(need) == 0 {
		if !complete {
			return nil
		}
		_, err := s.DB.ExecContext(ctx, `UPDATE servers SET mods_pinned = 1 WHERE id = ?`, id)
		return err
	}

	files, err := s.scanJars(sv)
	if err != nil {
		return err
	}
	jars := classify(sv, entries, files, s.packJarsOf(ctx, sv, files))
	known, err := s.identifyJars(ctx, files)
	if err != nil {
		return err
	}

	onCF, err := s.curseForgeFilesOf(ctx, need, entries, files, jars, known)
	if err != nil {
		return err
	}

	// The wanted entries: at the installed version when the jar is known.
	var wants []modres.Want
	for _, i := range need {
		e := entries[i]
		w := wantOfEntry(e)
		for j, f := range files {
			if jars[j].EntryID != e.ID {
				continue
			}
			c, ok := known[f.sum.SHA1]
			if cf, isCF := onCF[f.sum.SHA1]; isCF {
				c, ok = cf, true
			}
			if ok && c.Source == e.Source {
				w = modres.Want{Source: c.Source, Project: c.ProjectID, VersionID: c.VersionID}
			}
		}
		wants = append(wants, w)
	}
	// Kept as they are: entries already pinned or not pinnable now, and the
	// dependency jars the image installed (pinned to the installed version).
	have := []modres.Candidate{}
	for i, e := range entries {
		if e.Kind != "dependency" && !slices.Contains(need, i) {
			have = append(have, asCandidate(e))
		}
	}
	installedDeps := map[string]modres.Candidate{}
	for j, f := range files {
		if jars[j].Origin != OriginDependency {
			continue
		}
		if c, ok := known[f.sum.SHA1]; ok {
			full, err := srcs[c.Source].Exact(ctx, c.ProjectID, c.VersionID)
			if err != nil {
				return resolveErr(err, c.ProjectID)
			}
			installedDeps[full.Key()] = full
			have = append(have, full)
		}
	}
	plan, err := modres.Resolve(ctx, srcs, wants, have, modLoader(sv), sv.MCVersion)
	if err != nil {
		return resolveErr(err, "")
	}
	linkInstalledDeps(&plan, installedDeps)

	extra := map[string]ModEntry{}
	for k, i := range need {
		c := plan.Picked[k]
		entries[i].ProjectID = c.ProjectID // so writePlan updates this row
		extra[c.Key()] = ModEntry{Label: entries[i].Label, Fixed: entries[i].Fixed, Kind: "entry"}
	}
	_, err = s.writePlan(ctx, id, entries, plan, extra, nil, func(tx *sql.Tx) error {
		if err := s.recordJarIDs(ctx, tx, id, files, jars, known); err != nil {
			return err
		}
		// The running container still has the old download settings: rebuild it at
		// the next start, without asking for a restart (the jars are the same).
		pinnedSQL := `UPDATE servers SET recreate_pending = 1 WHERE id = ?`
		if complete {
			pinnedSQL = `UPDATE servers SET mods_pinned = 1, recreate_pending = 1 WHERE id = ?`
		}
		_, err := tx.ExecContext(ctx, pinnedSQL, id)
		return err
	})
	return err
}

// wantOfEntry is what to resolve for an entry asked for before J6.
func wantOfEntry(e ModEntry) modres.Want {
	ref := mods.Ref{Source: e.Source, Value: e.Ref}
	if strings.Contains(e.Ref, "://") {
		ref.Slug = e.Ref[strings.LastIndex(e.Ref, "/")+1:]
	}
	return wantOf(ref)
}

// linkInstalledDeps adds the installed dependencies that something needs to
// the plan, and links their own dependencies among them.
func linkInstalledDeps(plan *modres.Plan, installed map[string]modres.Candidate) {
	queue := []string{}
	for k := range installed {
		if len(plan.RequiredBy[k]) > 0 {
			queue = append(queue, k)
		}
	}
	slices.Sort(queue) // a stable order for the rows, hence for the image's list
	added := map[string]bool{}
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		if added[k] {
			continue
		}
		added[k] = true
		c := installed[k]
		plan.Deps = append(plan.Deps, c)
		for _, d := range c.Deps {
			dk := c.Source + ":" + d
			if _, ok := installed[dk]; !ok {
				continue
			}
			if !slices.Contains(plan.RequiredBy[dk], k) {
				plan.RequiredBy[dk] = append(plan.RequiredBy[dk], k)
			}
			queue = append(queue, dk)
		}
	}
}

// identifyJars asks Modrinth (and CurseForge with a key) which versions these
// jars are, by fingerprint. Keyed by SHA-1.
func (s *Service) identifyJars(ctx context.Context, files []jarFile) (map[string]modres.Candidate, error) {
	out := map[string]modres.Candidate{}
	var sha1s []string
	for _, f := range files {
		if f.sum.SHA1 != "" {
			sha1s = append(sha1s, f.sum.SHA1)
		}
	}
	if len(sha1s) == 0 {
		return out, nil
	}
	byHash, err := s.modrinthClient().ByHashes(ctx, sha1s)
	if err != nil {
		return nil, resolveErr(err, "")
	}
	for h, v := range byHash {
		out[h] = modres.Candidate{Source: mods.Modrinth, ProjectID: v.ProjectID, VersionID: v.ID}
	}
	cf := s.CurseForgeClient()
	if cf == nil {
		return out, nil
	}
	var fps []uint32
	bySum := map[uint32]string{}
	for _, f := range files {
		if _, ok := out[f.sum.SHA1]; !ok && f.sum.SHA1 != "" {
			fps = append(fps, f.sum.Fingerprint)
			bySum[f.sum.Fingerprint] = f.sum.SHA1
		}
	}
	if len(fps) == 0 {
		return out, nil
	}
	byFP, err := cf.ByFingerprints(ctx, fps)
	if err != nil {
		return nil, resolveErr(err, "")
	}
	for fp, f := range byFP {
		out[bySum[fp]] = modres.Candidate{Source: mods.CurseForge, ProjectID: strconv.FormatInt(f.ModID, 10), VersionID: strconv.FormatInt(f.ID, 10)}
	}
	return out, nil
}

// curseForgeFilesOf identifies on CurseForge the jars of CurseForge entries
// that Modrinth recognised first (a mod published on both sites). Keyed by SHA-1.
func (s *Service) curseForgeFilesOf(ctx context.Context, need []int, entries []ModEntry, files []jarFile,
	jars []InstalledMod, known map[string]modres.Candidate) (map[string]modres.Candidate, error) {
	out := map[string]modres.Candidate{}
	cf := s.CurseForgeClient()
	if cf == nil {
		return out, nil
	}
	bySum := map[uint32]string{}
	var fps []uint32
	for _, i := range need {
		if entries[i].Source != mods.CurseForge {
			continue
		}
		for j, f := range files {
			if c, ok := known[f.sum.SHA1]; ok && jars[j].EntryID == entries[i].ID && c.Source != mods.CurseForge {
				fps = append(fps, f.sum.Fingerprint)
				bySum[f.sum.Fingerprint] = f.sum.SHA1
			}
		}
	}
	if len(fps) == 0 {
		return out, nil
	}
	byFP, err := cf.ByFingerprints(ctx, fps)
	if err != nil {
		return nil, resolveErr(err, "")
	}
	for fp, f := range byFP {
		out[bySum[fp]] = modres.Candidate{Source: mods.CurseForge, ProjectID: strconv.FormatInt(f.ModID, 10), VersionID: strconv.FormatInt(f.ID, 10)}
	}
	return out, nil
}

// recordJarIDs remembers what the hand-copied jars are.
func (s *Service) recordJarIDs(ctx context.Context, tx *sql.Tx, id string, files []jarFile, jars []InstalledMod, known map[string]modres.Candidate) error {
	now := s.now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	for j, f := range files {
		if jars[j].Origin != OriginManual || f.sum.SHA1 == "" {
			continue
		}
		c := known[f.sum.SHA1]
		if _, err := tx.ExecContext(ctx, `INSERT INTO jar_ids(server_id, sha1, source, project_id, version_id, checked_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(server_id, sha1) DO UPDATE SET source = excluded.source, project_id = excluded.project_id,
			version_id = excluded.version_id, checked_at = excluded.checked_at WHERE jar_ids.linked = 0`,
			id, f.sum.SHA1, c.Source, c.ProjectID, c.VersionID, now); err != nil {
			return err
		}
	}
	return nil
}

// pinAll pins the modded servers still running as before J6, one by one, in
// the background. A server that fails is tried again on the next pass.
func (s *Service) pinAll(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM servers WHERE mods_pinned = 0`)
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
		if err := s.PinServer(ctx, id); err != nil {
			slog.Warn("mods: pinning failed, will retry", "server", id, "error", err)
		}
	}
}

// RunMods does the background mod work until ctx ends: pin the servers that
// still run as before J6, then look for mod updates every
// monitoring.mod_update_interval (each pass retries the pinning too).
func (s *Service) RunMods(ctx context.Context) {
	for {
		s.pinAll(ctx)
		s.checkAllMods(ctx)
		every := s.Config.Get().Monitoring.ModUpdateInterval
		if every <= 0 {
			every = 6 * time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
