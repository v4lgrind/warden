package servers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"warden/internal/curseforge"
	"warden/internal/mcversions"
	"warden/internal/mods"
)

// Version change events.
const (
	EventVersionChanged    = "version_changed"     // {from, to, backupId}
	EventVersionRolledBack = "version_rolled_back" // {from, to}
	EventVersionFailed     = "version_failed"      // {to, reason}
)

// ErrNoVersionChange: nothing to go back to (code no_version_change).
var ErrNoVersionChange = errors.New("servers: no version change to undo")

// ErrImagePull: the image of the new version could not be downloaded.
var ErrImagePull = errors.New("servers: image pull failed")

// VersionTarget is where a server goes: a Minecraft version, or for a
// modpack server a pack version (CurseForge also needs its Minecraft version).
type VersionTarget struct {
	MCVersion   string
	PackVersion string
}

// VersionPreview tells the admin what a version change will do.
type VersionPreview struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Downgrade  bool   `json:"downgrade"`
	RollbackTo string `json:"rollbackTo,omitempty"`
	// Mods: what happens to each mod; Unreachable: mod sites that did not answer.
	Mods        []ModCompat `json:"mods"`
	Unreachable []string    `json:"unreachable"`
}

// VersionChange is the last change that can be undone.
type VersionChange struct {
	ID       int64     `json:"-"`
	Kind     string    `json:"kind"` // version | mods
	From     string    `json:"from"`
	To       string    `json:"to"`
	At       time.Time `json:"at"`
	BackupID int64     `json:"backupId"`

	fromVersion string // Minecraft version before
	fromImage   string
	fromPack    sql.NullString
	modsBefore  string
}

// versionPlan is a validated target.
type versionPlan struct {
	to    string // Minecraft version
	image string
	pack  *PackInfo // new pack (modpack servers)
	label string    // what the admin sees: "26.3" or the pack version
	from  string
	mods  compatPlan // what happens to the mods (ChangeVersion only)
}

func (s *Service) planVersion(ctx context.Context, sv Server, t VersionTarget) (versionPlan, error) {
	p := versionPlan{to: t.MCVersion, from: sv.MCVersion}
	if sv.Pack != nil {
		p.from = packLabel(sv.Pack, sv.MCVersion)
		if t.PackVersion == "" {
			return p, FieldError{"packVersion", "version_unknown"}
		}
		np := *sv.Pack
		np.File = "" // a version change downloads the pack again
		switch sv.Pack.Source {
		case mods.Modrinth:
			pv, err := s.modrinthClient().PackVersion(ctx, sv.Pack.Ref, t.PackVersion)
			if err != nil {
				return p, FieldError{"packVersion", "version_unknown"}
			}
			np.Version, np.VersionLabel, p.to = pv.VersionID, pv.VersionNumber, pv.MCVersion
		case mods.CurseForge:
			if !cfFileID(t.PackVersion) {
				return p, FieldError{"packVersion", "version_unknown"}
			}
			np.Version, np.VersionLabel = t.PackVersion, t.PackVersion
			if cf := s.CurseForgeClient(); cf != nil {
				m, err := cf.Pack(ctx, sv.Pack.Ref)
				if err != nil {
					return p, err
				}
				if !m.AllowDistribution {
					return p, FieldError{"packVersion", "pack_not_distributable"}
				}
				v, err := curseForgeFile(ctx, cf, m.ID, t.PackVersion)
				if errors.Is(err, curseforge.ErrNotFound) {
					return p, FieldError{"packVersion", "version_unknown"}
				}
				if err != nil {
					return p, err
				}
				np.VersionLabel = v.Label
				if v.MCVersion != "" {
					p.to = v.MCVersion
				}
			}
			if p.to == "" {
				return p, FieldError{"mcVersion", "version_unknown"}
			}
		}
		if np.Version == sv.Pack.Version && sv.Pack.File == "" {
			return p, FieldError{"packVersion", "version_same"}
		}
		p.pack, p.label = &np, packLabel(&np, p.to)
	} else {
		p.label = p.to
		if p.to == sv.MCVersion && p.to != "" {
			return p, FieldError{"mcVersion", "version_same"}
		}
		if sv.Type != "vanilla" {
			_, list, err := s.Catalog.ListFor(ctx, sv.Type, false)
			if err != nil {
				return p, err
			}
			if !slices.ContainsFunc(list, func(v mcversions.Version) bool { return v.ID == p.to }) {
				return p, FieldError{"mcVersion", "version_unknown"}
			}
		}
	}
	major, err := s.Catalog.JavaMajor(ctx, p.to)
	if errors.Is(err, mcversions.ErrUnknownVersion) || p.to == "" {
		return p, FieldError{"mcVersion", "version_unknown"}
	}
	if err != nil {
		return p, err
	}
	p.image = mcversions.ImageFor(major)
	return p, nil
}

func packLabel(p *PackInfo, mc string) string {
	if p.VersionLabel != "" {
		return p.VersionLabel
	}
	return mc
}

// older reports whether Minecraft version a was released before b (catalog order).
func (s *Service) older(ctx context.Context, a, b string) bool {
	_, all, err := s.Catalog.List(ctx, true)
	if err != nil {
		return false
	}
	ia := slices.IndexFunc(all, func(v mcversions.Version) bool { return v.ID == a })
	ib := slices.IndexFunc(all, func(v mcversions.Version) bool { return v.ID == b })
	return ia >= 0 && ib >= 0 && ia > ib // newest first
}

// PreviewVersion says what changing to t would do.
func (s *Service) PreviewVersion(ctx context.Context, id string, t VersionTarget) (VersionPreview, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return VersionPreview{}, err
	}
	plan, err := s.planVersion(ctx, sv, t)
	if err != nil {
		return VersionPreview{}, err
	}
	p := VersionPreview{From: plan.from, To: plan.label, Downgrade: s.older(ctx, plan.to, sv.MCVersion)}
	c, err := s.modsCompat(ctx, sv, plan.to)
	if err != nil {
		return VersionPreview{}, err
	}
	p.Mods, p.Unreachable = c.report, c.unreachable
	if last, err := s.LastVersionChange(ctx, id); err == nil && last != nil && last.From == plan.label {
		p.RollbackTo = last.From
	}
	return p, nil
}

// ChangeVersion moves the server to another version in the background:
// stop, "upgrade" backup, new version and image, start again if it ran.
func (s *Service) ChangeVersion(ctx context.Context, id string, t VersionTarget) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	plan, err := s.planVersion(ctx, sv, t)
	if err != nil {
		return err
	}
	if err := s.lockBackup(id); err != nil {
		return err
	}
	if err := s.readyForVersionWork(ctx, sv); err != nil {
		s.unlockBackup(id)
		return err
	}
	if plan.mods, err = s.modsCompat(ctx, sv, plan.to); err != nil {
		s.unlockBackup(id)
		return err
	}
	s.record(ctx, "server.version", id, map[string]any{"from": plan.from, "to": plan.label})
	bg := context.WithoutCancel(ctx)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer s.unlockBackup(id)
		if err := s.changeVersion(bg, sv, plan); err != nil {
			s.event(bg, id, EventVersionFailed, map[string]any{"to": plan.label, "reason": restoreReason(err)})
		}
	}()
	return nil
}

// readyForVersionWork refuses now what would fail once the server is stopped.
func (s *Service) readyForVersionWork(ctx context.Context, sv Server) error {
	state, err := s.stateOf(ctx, sv)
	if err != nil {
		return err
	}
	if state != StateOnline && state != StateStopped && state != StateCrashed {
		return ErrBusy
	}
	return s.checkSpace(ctx, sv.ID)
}

// stopForVersion stops a running server; it reports whether it was running.
func (s *Service) stopForVersion(ctx context.Context, id string) (bool, error) {
	st, err := s.Engine.Inspect(ctx, containerName(id))
	if err != nil || !st.Running {
		return false, err
	}
	s.cancelJob(id)
	s.expectStop(id)
	s.setTransition(id, StateStopping)
	err = s.Engine.Stop(ctx, containerName(id), stopTimeout)
	s.setTransition(id, "")
	return err == nil, err
}

func (s *Service) changeVersion(ctx context.Context, sv Server, plan versionPlan) error {
	id := sv.ID
	// Downloaded while the server still runs: a failed pull changes nothing.
	if err := s.Engine.EnsureImage(ctx, plan.image); err != nil {
		return fmt.Errorf("%w: %v", ErrImagePull, err)
	}
	wasRunning, err := s.stopForVersion(ctx, id)
	if err != nil {
		return err
	}
	relaunch := func(err error) error {
		if wasRunning {
			_ = s.launch(ctx, id)
		}
		return err
	}
	sv, err = s.load(ctx, id) // stopped now: the backup is taken cold
	if err != nil {
		return relaunch(err)
	}
	backupID, err := s.backupLocked(ctx, sv, BackupUpgrade, "")
	if err != nil {
		return relaunch(err)
	}
	image, _, err := s.imageAndRcon(ctx, sv)
	if err != nil {
		return relaunch(err)
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return relaunch(err)
	}
	modsBefore, _ := json.Marshal(entries)
	var fromPack, toPack any
	if sv.Pack != nil {
		b, _ := json.Marshal(sv.Pack)
		fromPack = string(b)
	}
	if plan.pack != nil {
		b, _ := json.Marshal(plan.pack)
		toPack = string(b)
	} else {
		toPack = fromPack
	}
	// The mod list lock comes before the transaction: its other holders need
	// the database (one connection) while they hold it.
	err = s.withModsTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO version_changes(server_id, at, from_version, to_version, from_label, to_label,
		from_image, from_pack, mods_before, backup_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, s.now().UTC().Format(time.RFC3339Nano), sv.MCVersion, plan.to, plan.from, plan.label, image, fromPack, string(modsBefore), backupID); err != nil {
			return err
		}
		sync := packSyncDone
		if plan.pack != nil {
			toPack, sync = withCurrentExclusions(ctx, tx, id, plan.pack), packSyncWanted
		}
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET mc_version = ?, image = ?, pack = ?, pack_sync = MAX(pack_sync, ?), recreate_pending = 1, last_error = '' WHERE id = ?`,
			plan.to, plan.image, toPack, sync, id); err != nil {
			return err
		}
		return s.applyCompat(ctx, tx, id, plan.mods)
	})
	if err != nil {
		return relaunch(err)
	}
	s.event(ctx, id, EventVersionChanged, map[string]any{"from": plan.from, "to": plan.label, "backupId": backupID})
	if wasRunning || stoppedOnImage(sv) {
		return s.launch(ctx, id)
	}
	return nil
}

// withModsTx runs fn in a transaction under the mod list lock, taken first:
// the lock's other holders need the database (one connection) while they hold it.
func (s *Service) withModsTx(ctx context.Context, fn func(*sql.Tx) error) error {
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// stoppedOnImage: the admin wants it running but the image could not get a
// mod. A new version is the way out, so the server starts again on it.
func stoppedOnImage(sv Server) bool {
	return sv.DesiredState == "running" && strings.HasPrefix(sv.LastError, "image:")
}

// LastVersionChange returns the newest version change if it was not undone (nil otherwise).
func (s *Service) LastVersionChange(ctx context.Context, id string) (*VersionChange, error) {
	var c VersionChange
	var at string
	var rolledBack sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, kind, at, from_version, from_label, to_label, from_image, from_pack, mods_before, backup_id, rolled_back_at
		FROM version_changes WHERE server_id = ? ORDER BY id DESC LIMIT 1`, id).
		Scan(&c.ID, &c.Kind, &at, &c.fromVersion, &c.From, &c.To, &c.fromImage, &c.fromPack, &c.modsBefore, &c.BackupID, &rolledBack)
	if errors.Is(err, sql.ErrNoRows) || rolledBack.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Undoing restores the "upgrade" backup: without it, there is nothing to go back to.
	if b, err := s.backupByID(ctx, c.BackupID); err != nil || b.ServerID != id || b.Kind == BackupDeleted {
		return nil, nil
	}
	c.At, _ = time.Parse(time.RFC3339Nano, at)
	return &c, nil
}

// Rollback undoes the last version change: the world from its "upgrade"
// backup (after a safety backup), the version, image, pack and mod list.
func (s *Service) Rollback(ctx context.Context, id string) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	c, err := s.LastVersionChange(ctx, id)
	if err != nil {
		return err
	}
	if c == nil {
		return ErrNoVersionChange
	}
	var file string
	if err := s.DB.QueryRowContext(ctx, `SELECT file FROM backups WHERE id = ? AND kind != 'deleted'`, c.BackupID).Scan(&file); err != nil {
		return ErrBackupNotFound
	}
	if err := s.lockBackup(id); err != nil {
		return err
	}
	if err := s.readyForVersionWork(ctx, sv); err != nil {
		s.unlockBackup(id)
		return err
	}
	s.record(ctx, "server.version_rollback", id, map[string]any{"from": c.To, "to": c.From})
	bg := context.WithoutCancel(ctx)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer s.unlockBackup(id)
		if err := s.rollback(bg, sv, c, filepath.Join(s.backupsDir(), file)); err != nil {
			s.event(bg, id, EventVersionFailed, map[string]any{"to": c.From, "reason": restoreReason(err)})
		}
	}()
	return nil
}

func (s *Service) rollback(ctx context.Context, sv Server, c *VersionChange, archive string) error {
	id := sv.ID
	wasRunning, err := s.stopForVersion(ctx, id)
	if err != nil {
		return err
	}
	relaunch := func(err error) error {
		if wasRunning {
			_ = s.launch(ctx, id)
		}
		return err
	}
	// Stopped first, so restore (safety backup, extraction) does not restart it
	// on the newer version.
	if _, err := s.restore(ctx, sv, archive); err != nil {
		return relaunch(err)
	}
	var entries []ModEntry
	_ = json.Unmarshal([]byte(c.modsBefore), &entries)
	var pack any
	var from *PackInfo
	if c.fromPack.Valid {
		pack = c.fromPack.String
		if err := json.Unmarshal([]byte(c.fromPack.String), &from); err != nil {
			from = nil
		}
	}
	err = s.withModsTx(ctx, func(tx *sql.Tx) error {
		if err := replaceModEntries(ctx, tx, id, entries); err != nil {
			return err
		}
		sync := packSyncDone
		if from != nil { // the pack of before, with the exclusions of now
			pack, sync = withCurrentExclusions(ctx, tx, id, from), packSyncWanted
		}
		// A list from before J6 has entries without a pinned version.
		pinned := !slices.ContainsFunc(entries, func(m ModEntry) bool { return m.VersionID == "" })
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET mc_version = ?, image = ?, pack = ?, pack_sync = MAX(pack_sync, ?), mods_pinned = ?, recreate_pending = 1, last_error = '' WHERE id = ?`,
			c.fromVersion, c.fromImage, pack, sync, pinned, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE version_changes SET rolled_back_at = ? WHERE id = ?`, s.now().UTC().Format(time.RFC3339Nano), c.ID)
		return err
	})
	if err != nil {
		return relaunch(err)
	}
	s.event(ctx, id, EventVersionRolledBack, map[string]any{"from": c.To, "to": c.From})
	if wasRunning || stoppedOnImage(sv) {
		return s.launch(ctx, id)
	}
	return nil
}

// withCurrentExclusions is p (a pack version being switched to) with the
// exclusions the server has now: they outlive version changes both ways.
func withCurrentExclusions(ctx context.Context, tx *sql.Tx, id string, p *PackInfo) string {
	np := *p
	var raw sql.NullString
	var now PackInfo
	if tx.QueryRowContext(ctx, `SELECT pack FROM servers WHERE id = ?`, id).Scan(&raw) == nil && json.Unmarshal([]byte(raw.String), &now) == nil {
		np.Exclude = now.Exclude
	}
	b, _ := json.Marshal(np)
	return string(b)
}
