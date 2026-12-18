package servers

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"warden/internal/curseforge"
	"warden/internal/modmeta"
)

// Where a jar comes from.
const (
	OriginEntry      = "entry"      // a mod the admin asked for
	OriginDependency = "dependency" // pulled in by one of those
	OriginPack       = "pack"       // part of the modpack
	OriginManual     = "manual"     // copied by hand
)

// InstalledMod is a jar found in the server's mods (or plugins) folder.
type InstalledMod struct {
	File         string   `json:"file"`
	Enabled      bool     `json:"enabled"` // .jar (true) or .jar.disabled (false)
	Origin       string   `json:"origin"`
	EntryID      int64    `json:"entryId,omitempty"`
	DependencyOf []string `json:"dependencyOf"`
	Unreadable   bool     `json:"unreadable"`
	HasIcon      bool     `json:"hasIcon"`
	// Project: what a hand-copied jar is, recognised by its fingerprint or linked by hand.
	Project *JarProject `json:"project"`
	// Pinned is the version Warden pinned for an entry's jar; PinDiffers when
	// the file on disk is not that version's file (it changes at the next start).
	Pinned     string `json:"pinned,omitempty"`
	PinDiffers bool   `json:"pinDiffers"`
	modmeta.Meta
	sha1 string
}

// JarProject is the project a hand-copied jar belongs to.
type JarProject struct {
	Source       string     `json:"source"`
	ProjectID    string     `json:"projectId"`
	Title        string     `json:"title"`
	VersionLabel string     `json:"versionLabel"` // "" when linked by hand
	Linked       bool       `json:"linked"`
	Update       *ModUpdate `json:"update"`
}

// ModsView is the Mods tab: what was asked for and what is on disk.
type ModsView struct {
	Entries   []ModEntry     `json:"entries"`
	Installed []InstalledMod `json:"installed"`
	Pending   int            `json:"pending"` // requested since the last start: not running yet
	LastStart *time.Time     `json:"lastStart"`
	Folder    string         `json:"folder"`    // mods | plugins
	CheckedAt *time.Time     `json:"checkedAt"` // last update check (nil: never)
	CFKey     bool           `json:"cfKey"`     // a CurseForge key is set
	Pack      *PackView      `json:"pack"`      // modpack servers only
}

// ErrNotManual: the image manages this file; change the request instead (code mod_managed).
var ErrNotManual = errors.New("servers: file managed by the image")

const disabledSuffix = ".disabled"

// metaCache remembers what a jar declares, keyed by server, name, size and mtime.
type metaCache struct {
	mu sync.Mutex
	m  map[string]cachedMeta
}

type cachedMeta struct {
	meta modmeta.Meta
	err  error
	sum  jarSums
}

// jarSums are the fingerprints mod sites know a file by.
type jarSums struct {
	SHA1        string // Modrinth
	Fingerprint uint32 // CurseForge (murmur2)
}

// maxHashed: larger files are not fingerprinted (no mod is that big).
const maxHashed = 256 << 20

var jarMetas = &metaCache{m: map[string]cachedMeta{}}

func modsFolder(sv Server) string {
	if sv.Type == "paper" {
		return "plugins"
	}
	return "mods"
}

// jarName reports whether name is a plain jar file name Warden lists.
func jarName(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return false
	}
	return strings.HasSuffix(name, ".jar") || strings.HasSuffix(name, ".jar"+disabledSuffix)
}

// Mods lists the requested mods and the jars on disk.
func (s *Service) Mods(ctx context.Context, id string) (ModsView, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return ModsView{}, err
	}
	entries, err := s.modEntries(ctx, id)
	if err != nil {
		return ModsView{}, err
	}
	files, err := s.scanJars(sv)
	if err != nil {
		return ModsView{}, err
	}
	v := ModsView{Entries: entries, Folder: modsFolder(sv)}
	var last sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT last_start_at FROM servers WHERE id = ?`, id).Scan(&last)
	since := time.Time{}
	if t, err := time.Parse(time.RFC3339Nano, last.String); err == nil {
		v.LastStart, since = &t, t
	}
	var packJars map[string]bool
	v.Pack, packJars = s.packView(ctx, sv, files, v.LastStart != nil)
	v.Installed = classify(sv, entries, files, packJars)
	if err := s.attachJarProjects(ctx, id, v.Installed); err != nil {
		return ModsView{}, err
	}
	v.CFKey = s.CurseForgeClient() != nil
	var checked sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT mods_checked_at FROM servers WHERE id = ?`, id).Scan(&checked)
	if t, err := time.Parse(time.RFC3339Nano, checked.String); err == nil {
		v.CheckedAt = &t
	}
	for _, m := range entries {
		if m.Enabled && m.AddedAt.After(since) {
			v.Pending++
		}
	}
	return v, nil
}

type jarFile struct {
	name    string
	enabled bool
	meta    modmeta.Meta
	err     error
	sum     jarSums
}

// scanJars reads the regular jar files of the mods folder; links and
// anything else are ignored.
func (s *Service) scanJars(sv Server) ([]jarFile, error) {
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	folder := modsFolder(sv)
	dir, err := root.Open(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names, err := dir.Readdirnames(-1)
	_ = dir.Close()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	var out []jarFile
	seen := map[string]bool{}
	defer func() { jarMetas.keep(sv.ID, seen) }()
	for _, name := range names {
		if !jarName(name) {
			continue
		}
		info, err := root.Lstat(folder + "/" + name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		jf := jarFile{name: name, enabled: strings.HasSuffix(name, ".jar")}
		key := metaKey(sv.ID, folder+"/"+name, info)
		seen[key] = true
		jf.meta, jf.sum, jf.err = s.jarMeta(root, key, folder+"/"+name, info)
		out = append(out, jf)
	}
	return out, nil
}

func metaKey(id, rel string, info fs.FileInfo) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d", id, rel, info.Size(), info.ModTime().UnixNano())
}

// keep drops the server's entries that its last scan did not see.
func (c *metaCache) keep(id string, seen map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if strings.HasPrefix(k, id+"\x00") && !seen[k] {
			delete(c.m, k)
		}
	}
}

func (s *Service) jarMeta(root *os.Root, key, rel string, info fs.FileInfo) (modmeta.Meta, jarSums, error) {
	jarMetas.mu.Lock()
	c, ok := jarMetas.m[key]
	jarMetas.mu.Unlock()
	if ok {
		return c.meta, c.sum, c.err
	}
	f, err := root.Open(rel)
	if err != nil {
		return modmeta.Meta{}, jarSums{}, err
	}
	defer func() { _ = f.Close() }()
	c.meta, c.err = modmeta.Read(f, info.Size(), modmeta.DefaultLimits)
	if info.Size() <= maxHashed {
		if sum, err := jarSumsOf(io.NewSectionReader(f, 0, info.Size())); err == nil {
			c.sum = sum
		}
	}
	jarMetas.mu.Lock()
	jarMetas.m[key] = c
	jarMetas.mu.Unlock()
	return c.meta, c.sum, c.err
}

// jarSumsOf reads the jar twice, in constant memory: SHA-1, then CurseForge's
// fingerprint (which needs its own pass).
func jarSumsOf(r io.ReadSeeker) (jarSums, error) {
	h := sha1.New()
	if _, err := io.Copy(h, r); err != nil {
		return jarSums{}, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return jarSums{}, err
	}
	fp, err := curseforge.Fingerprint(r)
	if err != nil {
		return jarSums{}, err
	}
	return jarSums{SHA1: hex.EncodeToString(h.Sum(nil)), Fingerprint: fp}, nil
}

// classify decides where each jar comes from: asked for, a dependency of
// one of those, the modpack, or copied by hand. packJars are the jars the
// pack lists; nil when its content is unknown, then every other jar of a
// modpack server is taken for the pack's.
func classify(sv Server, entries []ModEntry, files []jarFile, packJars map[string]bool) []InstalledMod {
	out := make([]InstalledMod, len(files))
	for i, f := range files {
		m := f.meta
		hasIcon := m.Icon != nil
		m.Icon = nil
		out[i] = InstalledMod{File: f.name, Enabled: f.enabled, Unreadable: f.err != nil, HasIcon: hasIcon, Meta: m, DependencyOf: []string{}, sha1: f.sum.SHA1}
	}
	// The mod id says it best; the file name is the fallback (unreadable jar,
	// or a Modrinth slug that differs from the mod id). Warden never renames
	// an entry's jar: a .jar.disabled one was copied by hand (maybe handed
	// over to Warden since) and stays with those.
	for i := range out {
		if out[i].ID == "" || !out[i].Enabled {
			continue
		}
		for _, e := range entries {
			if slug := entrySlug(e); slug != "" && looseName(out[i].ID) == slug {
				out[i].Origin, out[i].EntryID = OriginEntry, e.ID
				break
			}
		}
	}
	for i := range out {
		if out[i].Origin != "" || !out[i].Enabled {
			continue
		}
		for _, e := range entries {
			if fileOfEntry(out[i].File, e) {
				out[i].Origin, out[i].EntryID = OriginEntry, e.ID
				break
			}
		}
	}
	// Dependencies of what was asked for, transitively.
	for changed := true; changed; {
		changed = false
		for i := range out {
			if out[i].Origin != "" || out[i].ID == "" || !out[i].Enabled {
				continue
			}
			for _, o := range out {
				if (o.Origin == OriginEntry || o.Origin == OriginDependency) && slices.Contains(o.Depends, out[i].ID) {
					out[i].Origin, changed = OriginDependency, true
					break
				}
			}
		}
	}
	// A jar of a dependency row Warden added for an entry is a dependency.
	for i := range out {
		for _, e := range entries {
			if out[i].Origin == OriginEntry && e.ID == out[i].EntryID && e.Kind == "dependency" {
				out[i].Origin = OriginDependency
			}
		}
	}
	for i := range out {
		if out[i].EntryID == 0 {
			continue
		}
		for _, e := range entries {
			if e.ID == out[i].EntryID && e.VersionID != "" {
				out[i].Pinned = e.VersionLabel
				out[i].PinDiffers = e.FileName != "" && strings.TrimSuffix(out[i].File, disabledSuffix) != e.FileName
			}
		}
	}
	for i := range out {
		if out[i].Origin == "" {
			out[i].Origin = OriginManual
			if sv.Type == "modpack" && (packJars == nil || packJars[out[i].File]) {
				out[i].Origin = OriginPack
			}
		}
		if out[i].ID == "" {
			continue
		}
		for _, o := range out {
			if o.Enabled && slices.Contains(o.Depends, out[i].ID) {
				out[i].DependencyOf = append(out[i].DependencyOf, displayName(o))
			}
		}
	}
	return out
}

func displayName(m InstalledMod) string {
	if m.Name != "" {
		return m.Name
	}
	return strings.TrimSuffix(strings.TrimSuffix(m.File, disabledSuffix), ".jar")
}

// entrySlug is the project slug an entry refers to, normalised ("" if only an id is known).
func entrySlug(e ModEntry) string {
	ref := e.Ref
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	ref, _, _ = strings.Cut(ref, ":")
	if ref == "" || strings.Trim(ref, "0123456789") == "" {
		return ""
	}
	return looseName(ref)
}

// fileOfEntry: the file name is the entry's slug followed by a version or a
// loader ("lithium-fabric-mc26.3-0.26.4.jar"), not by another word
// ("sodium-extra-0.6.jar" is not sodium).
func fileOfEntry(file string, e ModEntry) bool {
	ref := e.Ref
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	slug, _, _ := strings.Cut(strings.ToLower(ref), ":")
	if slug == "" || strings.Trim(slug, "0123456789") == "" {
		return false
	}
	name := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(file, ".disabled"), ".jar"))
	rest, ok := strings.CutPrefix(name, slug)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	if !strings.ContainsRune("-_+", rune(rest[0])) {
		return false
	}
	next := strings.FieldsFunc(rest[1:], func(r rune) bool { return r == '-' || r == '_' || r == '+' })
	if len(next) == 0 {
		return false
	}
	tok := next[0]
	switch {
	case tok[0] >= '0' && tok[0] <= '9':
		return true
	case len(tok) > 1 && (tok[0] == 'v' || strings.HasPrefix(tok, "mc")) && strings.ContainsAny(tok[1:], "0123456789"):
		return true
	}
	return slices.Contains([]string{"fabric", "neoforge", "forge", "quilt", "paper", "bukkit", "spigot"}, tok)
}

func looseName(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '-', '_', ' ', '.':
			return -1
		}
		return r
	}, strings.ToLower(s))
}

// installedFile finds a listed jar by its exact name.
func (s *Service) installedFile(ctx context.Context, id, file string) (Server, InstalledMod, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return Server{}, InstalledMod{}, err
	}
	if !jarName(file) {
		return Server{}, InstalledMod{}, ErrNotFound
	}
	v, err := s.Mods(ctx, id)
	if err != nil {
		return Server{}, InstalledMod{}, err
	}
	for _, m := range v.Installed {
		if m.File == file {
			return sv, m, nil
		}
	}
	return Server{}, InstalledMod{}, ErrNotFound
}

// ModIcon returns a jar's icon (PNG).
func (s *Service) ModIcon(ctx context.Context, id, file string) ([]byte, error) {
	sv, m, err := s.installedFile(ctx, id, file)
	if err != nil {
		return nil, err
	}
	if !m.HasIcon {
		return nil, ErrNotFound
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	rel := modsFolder(sv) + "/" + file
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, ErrNotFound
	}
	meta, _, err := s.jarMeta(root, metaKey(id, rel, info), rel, info)
	if err != nil || meta.Icon == nil {
		return nil, ErrNotFound
	}
	return meta.Icon, nil
}

// SetFileEnabled turns a hand-copied jar on or off (renames it to or from .jar.disabled).
func (s *Service) SetFileEnabled(ctx context.Context, id, file string, enabled bool) error {
	sv, m, err := s.installedFile(ctx, id, file)
	if err != nil {
		return err
	}
	if m.Origin != OriginManual {
		return ErrNotManual
	}
	if m.Enabled == enabled {
		return nil
	}
	target := file + disabledSuffix
	action := "disable-file"
	if enabled {
		target, action = strings.TrimSuffix(file, disabledSuffix), "enable-file"
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	folder := modsFolder(sv)
	if _, err := root.Lstat(folder + "/" + target); err == nil {
		return fs.ErrExist
	}
	if err := root.Rename(folder+"/"+file, folder+"/"+target); err != nil {
		return err
	}
	return s.fileChanged(ctx, id, m, action)
}

// DeleteFile removes a hand-copied jar.
func (s *Service) DeleteFile(ctx context.Context, id, file string) error {
	sv, m, err := s.installedFile(ctx, id, file)
	if err != nil {
		return err
	}
	if m.Origin != OriginManual {
		return ErrNotManual
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.Remove(modsFolder(sv) + "/" + file); err != nil {
		return err
	}
	return s.fileChanged(ctx, id, m, "delete-file")
}

func (s *Service) fileChanged(ctx context.Context, id string, m InstalledMod, action string) error {
	if err := s.markConfigChanged(ctx, id, []string{"mods." + displayName(m)}); err != nil {
		return err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": action, "file": m.File})
	return nil
}

// noteStart records, once per container start, when it started and how many
// jars it runs with (for the Mods tab and the server cards).
// countJars counts the active jar files without opening them: it runs in the
// supervisor sweep, and a modpack can hold hundreds.
func (s *Service) countJars(sv Server) int {
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return 0
	}
	defer func() { _ = root.Close() }()
	folder := modsFolder(sv)
	dir, err := root.Open(folder)
	if err != nil {
		return 0
	}
	names, _ := dir.Readdirnames(-1)
	_ = dir.Close()
	n := 0
	for _, name := range names {
		if !jarName(name) || !strings.HasSuffix(name, ".jar") {
			continue
		}
		if info, err := root.Lstat(folder + "/" + name); err == nil && info.Mode().IsRegular() {
			n++
		}
	}
	return n
}

func (s *Service) noteStart(ctx context.Context, sv Server, startedAt time.Time) {
	stamp := startedAt.UTC().Format(time.RFC3339Nano)
	var last sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT last_start_at FROM servers WHERE id = ?`, sv.ID).Scan(&last)
	if last.String == stamp {
		return
	}
	n := s.countJars(sv)
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET last_start_at = ?, mod_count = ? WHERE id = ?`, stamp, n, sv.ID)
	if sv.Pack != nil {
		s.learnPackVersion(ctx, sv)
		s.packSynced(ctx, sv.ID)
	}
}
