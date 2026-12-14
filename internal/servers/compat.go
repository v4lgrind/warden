package servers

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sort"

	"warden/internal/modres"
)

// ModCompat says what a version change does to one mod.
type ModCompat struct {
	Name    string `json:"name"`
	EntryID int64  `json:"entryId,omitempty"` // a mod of Warden's list
	File    string `json:"file,omitempty"`    // a jar copied by hand
	From    string `json:"from"`
	To      string `json:"to"`
	// Status: follows (a version exists for the target), none (no version:
	// the mod is disabled), locked (pinned by the admin: stays), unchecked
	// (Warden cannot tell), unreachable (its site did not answer: stays).
	Status string `json:"status"`
}

// Compatibility statuses.
const (
	CompatFollows     = "follows"
	CompatNone        = "none"
	CompatLocked      = "locked"
	CompatUnchecked   = "unchecked"
	CompatUnreachable = "unreachable"
)

// compatPlan is what a version change does to the mod list.
type compatPlan struct {
	report      []ModCompat
	unreachable []string
	mc          string
	entries     []ModEntry // the list it was computed from
	plan        modres.Plan
	follow      map[int64]bool // entries moved to their new version
	disable     []int64        // entries with no version for the target
	rl          relinked
}

// modsCompat checks every mod against the target Minecraft version. A site
// that does not answer marks its mods unreachable: they keep their version.
func (s *Service) modsCompat(ctx context.Context, sv Server, mc string) (compatPlan, error) {
	c := compatPlan{report: []ModCompat{}, unreachable: []string{}, mc: mc, follow: map[int64]bool{}}
	loader := modLoader(sv)
	if loader == "" {
		return c, nil
	}
	entries, err := s.modEntries(ctx, sv.ID)
	if err != nil {
		return c, err
	}
	c.entries = entries
	srcs := s.Sources(ctx)
	down := map[string]bool{}
	// latest finds the version to follow; ok false: none; err: the site is down.
	latest := func(source, project string) (modres.Candidate, bool, error) {
		src := srcs[source]
		if src == nil || down[source] {
			down[source] = true
			return modres.Candidate{}, false, ErrModsUnreachable
		}
		cands, err := src.Candidates(ctx, project, loader, mc)
		if err != nil {
			if err = resolveErr(err, project); errors.Is(err, ErrModsUnreachable) {
				down[source] = true
				return modres.Candidate{}, false, err
			}
			var none modres.ErrNoCompatible
			if errors.As(err, &none) {
				return modres.Candidate{}, false, nil
			}
			return modres.Candidate{}, false, err
		}
		pick, ok := modres.Pick(cands, false)
		return pick, ok, nil
	}
	var wants []modres.Want
	for _, e := range entries {
		if e.Kind == "dependency" {
			continue
		}
		line := ModCompat{Name: modName(e), EntryID: e.ID, From: e.VersionLabel}
		switch {
		case e.Fixed:
			line.Status = CompatLocked
		case e.VersionID == "":
			line.Status = CompatUnchecked
		default:
			pick, ok, err := latest(e.Source, e.ProjectID)
			switch {
			case errors.Is(err, ErrModsUnreachable):
				line.Status = CompatUnreachable
			case err != nil:
				return c, err
			case !ok:
				line.Status = CompatNone
				if e.Enabled {
					c.disable = append(c.disable, e.ID)
				}
			default:
				line.Status, line.To = CompatFollows, pick.Label
				wants = append(wants, modres.Want{Source: e.Source, Project: e.ProjectID, VersionID: pick.VersionID})
				c.follow[e.ID] = true
			}
		}
		// Disabled by the admin: followed quietly, not reported.
		if e.Enabled || e.IncompatibleFor != "" {
			c.report = append(c.report, line)
		}
	}
	if len(wants) > 0 {
		have := []modres.Candidate{}
		for _, e := range entries {
			if e.Kind != "dependency" && !c.follow[e.ID] && !slices.Contains(c.disable, e.ID) {
				have = append(have, asCandidate(e))
			}
		}
		c.plan, err = modres.ResolveWith(ctx, srcs, wants, have, installedDeps(entries), loader, mc)
		if err != nil {
			return c, resolveErr(err, "")
		}
		c.rl = relink(entries, c.follow, c.plan)
	}
	if err := s.jarsCompat(ctx, sv, entries, latest, &c); err != nil {
		return c, err
	}
	for src := range down {
		c.unreachable = append(c.unreachable, src)
	}
	sort.Strings(c.unreachable)
	return c, nil
}

// jarsCompat reports on the enabled jars copied by hand: those Warden
// recognised or that were linked are checked, the others cannot be.
func (s *Service) jarsCompat(ctx context.Context, sv Server, entries []ModEntry,
	latest func(source, project string) (modres.Candidate, bool, error), c *compatPlan) error {
	files, err := s.scanJars(sv)
	if err != nil {
		return nil // no mods folder yet
	}
	jars := classify(sv, entries, files)
	if err := s.attachJarProjects(ctx, sv.ID, jars); err != nil {
		return err
	}
	for _, j := range jars {
		if j.Origin != OriginManual || !j.Enabled {
			continue
		}
		line := ModCompat{Name: displayName(j), File: j.File, Status: CompatUnchecked}
		if p := j.Project; p != nil {
			line.Name, line.From = p.Title, p.VersionLabel
			pick, ok, err := latest(p.Source, p.ProjectID)
			switch {
			case errors.Is(err, ErrModsUnreachable):
				line.Status = CompatUnreachable
			case err != nil:
				return err
			case !ok:
				line.Status = CompatNone
			default:
				line.Status, line.To = CompatFollows, pick.Label
			}
		}
		c.report = append(c.report, line)
	}
	return nil
}

// applyCompat writes a version change's mod plan in the change's transaction:
// followers move to their new version (an entry disabled by an earlier
// change comes back), mods with no version are disabled.
func (s *Service) applyCompat(ctx context.Context, tx *sql.Tx, id string, c compatPlan) error {
	if len(c.follow) > 0 {
		for _, rid := range c.rl.rebuilt {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ?`, rid); err != nil {
				return err
			}
		}
		for eid := range c.follow {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ?`, eid); err != nil {
				return err
			}
		}
		extra := map[string]ModEntry{}
		for _, e := range c.entries {
			if c.follow[e.ID] {
				extra[projectKey(e)] = ModEntry{Label: e.Label, Kind: "entry"}
			}
		}
		if _, err := s.writePlanTx(ctx, tx, id, c.entries, c.plan, extra); err != nil {
			return err
		}
		for eid := range c.follow {
			if _, err := tx.ExecContext(ctx, `UPDATE mod_entries SET enabled = 1, incompatible_for = '' WHERE id = ? AND incompatible_for != ''`, eid); err != nil {
				return err
			}
		}
		for _, rid := range c.rl.removed {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_requires WHERE entry_id = ? OR dependency_id = ?`, rid, rid); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM mod_entries WHERE id = ?`, rid); err != nil {
				return err
			}
		}
	}
	for _, eid := range c.disable {
		if _, err := tx.ExecContext(ctx, `UPDATE mod_entries SET enabled = 0, incompatible_for = ?, update_version_id = '', update_label = '',
			update_date = '' WHERE id = ?`, c.mc, eid); err != nil {
			return err
		}
	}
	return nil
}
