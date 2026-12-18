package servers

import (
	"archive/zip"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"warden/internal/curseforge"
	"warden/internal/modrinth"
	"warden/internal/mods"
	"warden/internal/remotezip"
)

// PackMod is one mod of a modpack, as the pack's manifest lists it.
type PackMod struct {
	ProjectID   string `json:"projectId"`
	FileID      string `json:"fileId"` // CurseForge file id, Modrinth version id
	FileName    string `json:"fileName"`
	SHA1        string `json:"-"` // Modrinth
	Fingerprint uint32 `json:"-"` // CurseForge
	Name        string `json:"name"`
	PageURL     string `json:"pageUrl"`
	ClientOnly  bool   `json:"clientOnly"` // Modrinth env.server "unsupported": the image skips it
	Bundled     bool   `json:"bundled"`    // carried in the pack's zip (overrides): left out by file name
}

// key names the mod in an exclusion: its project, or the file of a bundled jar.
func (m PackMod) key() string {
	if m.Bundled {
		return m.FileName
	}
	return m.ProjectID
}

const (
	maxPackManifest = 8 << 20
	cfClassMods     = 6
)

var (
	packHTTP     = &http.Client{Timeout: 2 * time.Minute}
	mrFileURLRe  = regexp.MustCompile(`/data/([^/]+)/versions/([^/]+)/`)
	errNoPackURL = errors.New("the pack file has no download address")
)

// PackContent lists the mods of a modpack server's pack: nil for another
// server, or while Warden cannot tell which version of the pack to read.
// The list is cached per pack version.
func (s *Service) PackContent(ctx context.Context, id string) ([]PackMod, error) {
	sv, err := s.load(ctx, id)
	if err != nil || sv.Pack == nil {
		return nil, err
	}
	key, version, err := s.packKey(sv)
	if err != nil || key == "" {
		return nil, err
	}
	var cached string
	if err := s.DB.QueryRowContext(ctx, `SELECT pack_files_key FROM servers WHERE id = ?`, id).Scan(&cached); err != nil {
		return nil, err
	}
	if cached == key {
		return s.cachedPackMods(ctx, id)
	}
	if f, ok := s.packFailed.Load(id); ok && f.(packFailure).key == key && time.Since(f.(packFailure).at) < packRetryAfter {
		return nil, f.(packFailure).err
	}
	// One read per server and version: the Mods tab and the server page ask together.
	got, err, _ := s.packFlight.Do(id+"\x00"+key, func() (any, error) {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), packReadTimeout)
		defer cancel()
		list, err := s.readPack(rctx, sv, version)
		if err == nil {
			err = s.cachePackMods(rctx, id, key, list)
		}
		switch {
		case err == nil:
			s.packFailed.Delete(id)
		case !errors.Is(err, curseforge.ErrKeyMissing): // a key can come at any time
			s.packFailed.Store(id, packFailure{key: key, at: time.Now(), err: err})
		}
		return list, err
	})
	list, _ := got.([]PackMod)
	return list, err
}

type packFailure struct {
	key string
	at  time.Time
	err error
}

const (
	packReadTimeout = 20 * time.Second // the page waits for it
	packRetryAfter  = time.Minute      // a failed read is not retried before
)

func (s *Service) readPack(ctx context.Context, sv Server, version string) ([]PackMod, error) {
	switch sv.Pack.Source {
	case mods.Modrinth:
		return s.readModrinthPack(ctx, sv, version)
	case mods.CurseForge:
		return s.readCurseForgePack(ctx, sv, version)
	}
	return nil, nil
}

// packKey names the pack version to list ("" when unknown) and returns it.
func (s *Service) packKey(sv Server) (key, version string, err error) {
	p := sv.Pack
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = root.Close() }()
	if p.File != "" {
		f, info, err := openRegular(root, p.File)
		if err != nil {
			return "", "", err
		}
		_ = f.Close()
		return fmt.Sprintf("file:%s:%d:%d", p.File, info.Size(), info.ModTime().UnixNano()), "", nil
	}
	version = p.Version
	if version == "" && p.Source == mods.CurseForge {
		// Created without a CurseForge key: the image chose the version.
		var m struct {
			FileID int64 `json:"fileId"`
		}
		if f, _, err := openRegular(root, ".curseforge-manifest.json"); err == nil {
			if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&m) == nil && m.FileID > 0 {
				version = strconv.FormatInt(m.FileID, 10)
			}
			_ = f.Close()
		}
	}
	if version == "" {
		return "", "", nil
	}
	return p.Source + ":" + p.Ref + ":" + version, version, nil
}

// packManifest reads name from the uploaded pack, or from the pack at url,
// and names the jars the pack carries in its zip.
func (s *Service) packManifest(ctx context.Context, sv Server, url, name string) ([]byte, []string, error) {
	if sv.Pack.File == "" {
		zr, err := remotezip.Open(ctx, packHTTP, url)
		if err != nil {
			return nil, nil, err
		}
		raw, err := remotezip.Read(zr, name, maxPackManifest)
		return raw, bundledJars(zr), err
	}
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	f, info, err := openRegular(root, sv.Pack.File)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, nil, err
	}
	raw, err := remotezip.Read(zr, name, maxPackManifest)
	return raw, bundledJars(zr), err
}

// bundledJars are the jars a pack carries in its zip: the image copies them
// into mods/, unless the overrides exclusions name them.
func bundledJars(zr *zip.Reader) []string {
	var names []string
	for _, f := range zr.File {
		dir, base := path.Split(f.Name)
		// Both folders land in mods/: a name in both is one jar.
		if (dir == "overrides/mods/" || dir == "server-overrides/mods/") && strings.HasSuffix(base, ".jar") && jarName(base) && !slices.Contains(names, base) {
			names = append(names, base)
		}
	}
	return names
}

// withBundled adds the bundled jars to a pack's list.
func withBundled(list []PackMod, bundled []string) []PackMod {
	for _, name := range bundled {
		list = append(list, PackMod{FileName: name, Name: strings.TrimSuffix(name, ".jar"), Bundled: true})
	}
	return list
}

// openRegular opens a regular file of data/, which the container can write:
// a FIFO there would block the read, a link would point elsewhere.
func openRegular(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s: not a regular file", name)
	}
	f, err := root.Open(name)
	return f, info, err
}

func (s *Service) readModrinthPack(ctx context.Context, sv Server, version string) ([]PackMod, error) {
	mr := s.modrinthClient()
	var url string
	if sv.Pack.File == "" {
		v, err := mr.Version(ctx, version)
		if err != nil {
			return nil, err
		}
		url = v.URL
	}
	raw, bundled, err := s.packManifest(ctx, sv, url, "modrinth.index.json")
	if err != nil {
		return nil, err
	}
	var idx struct {
		Files []struct {
			Path      string            `json:"path"`
			Hashes    map[string]string `json:"hashes"`
			Env       map[string]string `json:"env"`
			Downloads []string          `json:"downloads"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, err
	}
	list := []PackMod{}
	var ids []string
	for _, f := range idx.Files {
		if !strings.HasPrefix(f.Path, "mods/") || !strings.HasSuffix(f.Path, ".jar") {
			continue // shaders, resource packs, configs
		}
		m := PackMod{FileName: path.Base(f.Path), SHA1: f.Hashes["sha1"], Name: path.Base(f.Path), ClientOnly: f.Env["server"] == "unsupported"}
		for _, u := range f.Downloads {
			if g := mrFileURLRe.FindStringSubmatch(u); g != nil {
				m.ProjectID, m.FileID = g[1], g[2]
				ids = append(ids, g[1])
				break
			}
		}
		list = append(list, m)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	var projects []modrinth.Project
	for chunk := range slices.Chunk(ids, 100) { // the ids go in the URL
		got, err := mr.Projects(ctx, chunk)
		if err != nil {
			return nil, err
		}
		projects = append(projects, got...)
	}
	for i := range list {
		for _, p := range projects {
			if p.ID == list[i].ProjectID {
				list[i].Name, list[i].PageURL = p.Title, p.PageURL
			}
		}
	}
	return withBundled(list, bundled), nil
}

func (s *Service) readCurseForgePack(ctx context.Context, sv Server, version string) ([]PackMod, error) {
	cf := s.CurseForgeClient()
	if cf == nil {
		return nil, curseforge.ErrKeyMissing
	}
	var url string
	if sv.Pack.File == "" {
		id, err := strconv.ParseInt(version, 10, 64)
		if err != nil {
			return nil, err
		}
		files, err := cf.FilesByIDs(ctx, []int64{id})
		if err != nil {
			return nil, err
		}
		if len(files) == 0 || files[0].DownloadURL == "" {
			return nil, errNoPackURL
		}
		url = files[0].DownloadURL
	}
	raw, bundled, err := s.packManifest(ctx, sv, url, "manifest.json")
	if err != nil {
		return nil, err
	}
	var man struct {
		Minecraft struct {
			ModLoaders []struct {
				ID string `json:"id"` // "neoforge-21.1.77"
			} `json:"modLoaders"`
		} `json:"minecraft"`
		Files []struct {
			ProjectID int64 `json:"projectID"`
			FileID    int64 `json:"fileID"`
			Required  bool  `json:"required"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, err
	}
	if l := man.Minecraft.ModLoaders; sv.Pack.Loader == "" && len(l) > 0 {
		s.setPackLoader(ctx, sv.ID, strings.Split(l[0].ID, "-")[0])
	}
	var fileIDs, projectIDs []int64
	for _, f := range man.Files {
		if f.Required { // the image leaves optional files out
			fileIDs, projectIDs = append(fileIDs, f.FileID), append(projectIDs, f.ProjectID)
		}
	}
	if len(fileIDs) == 0 {
		return withBundled([]PackMod{}, bundled), nil
	}
	files, err := cf.FilesByIDs(ctx, fileIDs)
	if err != nil {
		return nil, err
	}
	projects, err := cf.Mods(ctx, projectIDs)
	if err != nil {
		return nil, err
	}
	byFile := map[int64]curseforge.File{}
	for _, f := range files {
		byFile[f.ID] = f
	}
	byProject := map[int64]curseforge.Mod{}
	for _, m := range projects {
		byProject[m.ID] = m
	}
	list := []PackMod{}
	for i, fid := range fileIDs {
		p, f := byProject[projectIDs[i]], byFile[fid]
		if p.ClassID != 0 && p.ClassID != cfClassMods {
			continue // resource packs, shaders
		}
		m := PackMod{ProjectID: strconv.FormatInt(projectIDs[i], 10), FileID: strconv.FormatInt(fid, 10), FileName: f.FileName,
			Fingerprint: f.Fingerprint, Name: p.Name, PageURL: p.PageURL}
		if m.PageURL == "" && p.Slug != "" {
			m.PageURL = "https://www.curseforge.com/minecraft/mc-mods/" + p.Slug
		}
		m.Name = cmp.Or(m.Name, f.FileName, m.ProjectID)
		list = append(list, m)
	}
	return withBundled(list, bundled), nil
}

// setPackLoader records the loader of a CurseForge pack created without it
// (no key, or a pack file that does not name it): without one, the server is
// taken for vanilla and takes no mods.
func (s *Service) setPackLoader(ctx context.Context, id, loader string) {
	if !slices.Contains([]string{"fabric", "neoforge", "forge", "quilt"}, loader) {
		return
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET pack = json_set(pack, '$.loader', ?)
		WHERE id = ? AND IFNULL(json_extract(pack, '$.loader'), '') = ''`, loader, id); err != nil {
		slog.Warn("mods: modpack loader not recorded", "server", id, "error", err)
	}
}

func (s *Service) cachedPackMods(ctx context.Context, id string) ([]PackMod, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT project_id, file_id, file_name, sha1, fingerprint, name, page_url, client_only, bundled
		FROM pack_files WHERE server_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []PackMod{}
	for rows.Next() {
		var m PackMod
		if err := rows.Scan(&m.ProjectID, &m.FileID, &m.FileName, &m.SHA1, &m.Fingerprint, &m.Name, &m.PageURL, &m.ClientOnly, &m.Bundled); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Service) cachePackMods(ctx context.Context, id, key string, list []PackMod) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM pack_files WHERE server_id = ?`, id); err != nil {
		return err
	}
	for i, m := range list {
		if _, err := tx.ExecContext(ctx, `INSERT INTO pack_files (server_id, position, project_id, file_id, file_name, sha1, fingerprint, name, page_url, client_only, bundled)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, i, m.ProjectID, m.FileID, m.FileName, m.SHA1, m.Fingerprint, m.Name, m.PageURL, m.ClientOnly, m.Bundled); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE servers SET pack_files_key = ? WHERE id = ?`, key, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound // deleted meanwhile: leave no rows behind
	}
	return tx.Commit()
}

// PackView is the modpack card of the Mods tab.
type PackView struct {
	Mods []PackModView `json:"mods"`
	// Unavailable says why Mods is empty: cf_key (no CurseForge key), unknown
	// (the version the image will install is not known before it starts),
	// error (the pack could not be read).
	Unavailable string `json:"unavailable,omitempty"`
	// Excluded: the mods left out, listed even when Mods cannot be.
	Excluded []PackExclusion `json:"excluded"`
}

// Status of a pack mod.
const (
	PackInstalled = "installed" // its jar is on disk
	PackFailed    = "failed"    // the image could not download it (last start)
	PackPending   = "pending"   // the server has not started since it was made
	PackSkipped   = "skipped"   // the image left it out (a client mod, or removed by hand)
	PackMissing   = "missing"   // absent after the image failed, for no reason the log gives
	PackReady     = "ready"     // imported into downloads/: the image takes it at the next start
	PackExcluded  = "excluded"  // left out on request (its jar, if any, goes at the next start)
)

// PackModView is a pack mod and what became of it.
type PackModView struct {
	PackMod
	Status string `json:"status"`
	File   string `json:"file,omitempty"` // its jar on disk
}

// matchPack finds the jar of each pack mod: by hash, else by file name.
func matchPack(list []PackMod, files []jarFile) []string {
	out := make([]string, len(list))
	taken := map[string]bool{}
	for pass := range 2 {
		for i, m := range list {
			if out[i] != "" {
				continue
			}
			for _, f := range files {
				byHash := pass == 0 && (m.SHA1 != "" && m.SHA1 == f.sum.SHA1 || m.Fingerprint != 0 && m.Fingerprint == f.sum.Fingerprint)
				byName := pass == 1 && strings.TrimSuffix(f.name, disabledSuffix) == m.FileName
				if !taken[f.name] && (byHash || byName) {
					out[i], taken[f.name] = f.name, true
					break
				}
			}
		}
	}
	return out
}

// packView builds the pack card; packJars are the jars that belong to the
// pack (nil when the pack's content is unknown).
func (s *Service) packView(ctx context.Context, sv Server, files []jarFile, started bool) (*PackView, map[string]bool) {
	if sv.Pack == nil {
		return nil, nil
	}
	excluded := append([]PackExclusion{}, sv.Pack.Exclude...)
	list, err := s.PackContent(ctx, sv.ID)
	switch {
	case errors.Is(err, curseforge.ErrKeyMissing):
		return &PackView{Mods: []PackModView{}, Excluded: excluded, Unavailable: "cf_key"}, nil
	case err != nil:
		slog.Warn("mods: modpack content unavailable", "server", sv.ID, "error", err)
		return &PackView{Mods: []PackModView{}, Excluded: excluded, Unavailable: "error"}, nil
	case list == nil && sv.Pack.Source == mods.CurseForge && s.CurseForgeClient() == nil:
		return &PackView{Mods: []PackModView{}, Excluded: excluded, Unavailable: "cf_key"}, nil // even once started
	case list == nil:
		return &PackView{Mods: []PackModView{}, Excluded: excluded, Unavailable: "unknown"}, nil
	}
	// Since an exclusion or a pack version change, the last start says nothing of what is missing.
	var sync int
	_ = s.DB.QueryRowContext(ctx, `SELECT pack_sync FROM servers WHERE id = ?`, sv.ID).Scan(&sync)
	started = started && sync == packSyncDone
	failed := map[string]bool{}
	imageFailed := s.imageFailure(ctx, sv)
	if f := imageFailed; f != nil {
		for _, file := range f.Files {
			failed[file.File] = true
		}
	}
	jars := matchPack(list, files)
	waiting := map[string]bool{}
	if entries, err := os.ReadDir(s.downloadsDir(sv.ID)); err == nil {
		for _, d := range entries {
			waiting[d.Name()] = d.Type().IsRegular()
		}
	}
	v := &PackView{Mods: make([]PackModView, len(list)), Excluded: excluded}
	packJars := map[string]bool{}
	for i, m := range list {
		pm := PackModView{PackMod: m, File: jars[i]}
		switch {
		case slices.ContainsFunc(excluded, func(x PackExclusion) bool { return x.Key() == m.key() }):
			pm.Status = PackExcluded
			if pm.File != "" {
				packJars[pm.File] = true
			}
		case pm.File != "":
			pm.Status, packJars[pm.File] = PackInstalled, true
		case waiting[m.FileName] && !m.Bundled:
			pm.Status = PackReady
		case failed[m.FileName]:
			pm.Status = PackFailed
		case m.ClientOnly:
			pm.Status = PackSkipped
		case imageFailed != nil:
			pm.Status = PackMissing // the install stopped before reaching it, perhaps
		case started:
			pm.Status = PackSkipped
		default:
			pm.Status = PackPending
		}
		v.Mods[i] = pm
	}
	return v, packJars
}

// packJarsOf names the jars the pack lists, nil when its content is unknown.
func (s *Service) packJarsOf(ctx context.Context, sv Server, files []jarFile) map[string]bool {
	if sv.Pack == nil {
		return nil
	}
	list, err := s.PackContent(ctx, sv.ID)
	if err != nil || list == nil {
		return nil
	}
	jars := map[string]bool{}
	for _, f := range matchPack(list, files) {
		if f != "" {
			jars[f] = true
		}
	}
	return jars
}

// cfSlugRe: what CF_EXCLUDE_MODS takes when the pack cannot be listed (a
// project id or slug typed by hand); nothing that would break its list.
var cfSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// SetPackExclusion leaves a pack mod out (or puts it back) from the next start.
// key is the mod's project, or the file name of a jar carried in the zip.
func (s *Service) SetPackExclusion(ctx context.Context, id, key string, excluded bool) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if sv.Pack == nil {
		return FieldError{"projectId", "not_a_pack"}
	}
	var x PackExclusion
	if excluded { // may read the pack over the network: before the lock
		if x, err = s.packExclusion(ctx, sv, key); err != nil {
			return err
		}
	}
	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	if sv, err = s.load(ctx, id); err != nil {
		return err
	}
	if sv.Pack == nil {
		return FieldError{"projectId", "not_a_pack"}
	}
	p := *sv.Pack
	i := slices.IndexFunc(p.Exclude, func(x PackExclusion) bool { return x.Key() == key })
	if excluded == (i >= 0) {
		return nil
	}
	var name, action string
	field := "project"
	if excluded {
		p.Exclude = append(slices.Clone(p.Exclude), x)
		name, action = x.Name, "pack_exclude"
	} else {
		x = p.Exclude[i]
		name, action = x.Name, "pack_include"
		p.Exclude = slices.Delete(slices.Clone(p.Exclude), i, i+1)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET pack = ?, pack_sync = ?, recreate_pending = 1 WHERE id = ?`, string(b), packSyncWanted, id); err != nil {
		return err
	}
	if err := s.markConfigChanged(ctx, id, []string{"mods." + name}); err != nil {
		return err
	}
	if x.Bundled {
		field = "file"
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": action, "source": p.Source, field: key, "name": name})
	return nil
}

// packExclusion finds the pack mod to leave out; a pack that cannot be
// listed (no CurseForge key) takes an id or slug as typed.
func (s *Service) packExclusion(ctx context.Context, sv Server, key string) (PackExclusion, error) {
	projectID := key
	list, err := s.PackContent(ctx, sv.ID)
	if err == nil && list != nil {
		for _, m := range list {
			if key != "" && m.key() == key {
				if !m.Bundled && strings.ContainsAny(m.FileName, ",\r\n") { // MODRINTH_EXCLUDE_FILES is split on them
					return PackExclusion{}, FieldError{"projectId", "pack_mod_unexcludable"}
				}
				return PackExclusion{ProjectID: m.ProjectID, Name: m.Name, FileName: m.FileName, Bundled: m.Bundled}, nil
			}
		}
		return PackExclusion{}, FieldError{"projectId", "pack_mod_unknown"}
	}
	if sv.Pack.Source == mods.CurseForge && cfSlugRe.MatchString(projectID) {
		return PackExclusion{ProjectID: projectID, Name: projectID}, nil
	}
	return PackExclusion{}, FieldError{"projectId", "pack_mod_unknown"}
}

// packEnvFor adds the exclusions to the image's variables, and a forced
// resynchronisation when they changed since the last start that worked.
func (s *Service) packEnvFor(ctx context.Context, sv Server) map[string]string {
	env := map[string]string{}
	if sv.Pack == nil {
		return env
	}
	var state int
	_ = s.DB.QueryRowContext(ctx, `SELECT pack_sync FROM servers WHERE id = ?`, sv.ID).Scan(&state)
	sync := state != packSyncDone
	var names, bundled []string
	for _, x := range sv.Pack.Exclude {
		if x.Bundled {
			// shortcut: matched by exact file name, so a pack version that renames the jar brings it back; match by mod id from the jar's metadata if users hit it.
			bundled = append(bundled, "mods/"+overridesPattern(x.FileName)) // where the image copies overrides/mods/
		}
	}
	switch sv.Pack.Source {
	case mods.CurseForge:
		for _, x := range sv.Pack.Exclude {
			if !x.Bundled {
				names = append(names, x.ProjectID)
			}
		}
		if len(bundled) > 0 {
			env["CF_OVERRIDES_EXCLUSIONS"] = strings.Join(bundled, ",")
		}
		if len(names) > 0 {
			env["CF_EXCLUDE_MODS"] = strings.Join(names, ",")
		}
		if sync {
			env["CF_FORCE_SYNCHRONIZE"] = "true"
		}
	case mods.Modrinth:
		list, err := s.PackContent(ctx, sv.ID) // the pack's current file names, else the ones recorded
		if err != nil {
			slog.Warn("mods: modpack content unavailable, excluding by recorded file names", "server", sv.ID, "error", err)
		}
		if len(bundled) > 0 {
			env["MODRINTH_OVERRIDES_EXCLUSIONS"] = strings.Join(bundled, ",")
		}
		for _, x := range sv.Pack.Exclude {
			if x.Bundled {
				continue
			}
			name := x.FileName
			if i := slices.IndexFunc(list, func(m PackMod) bool { return m.ProjectID == x.ProjectID }); i >= 0 {
				name = list[i].FileName
			}
			if name != "" && !strings.ContainsAny(name, ",\r\n") {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			env["MODRINTH_EXCLUDE_FILES"] = strings.Join(names, ",")
		}
		if sync {
			env["MODRINTH_FORCE_SYNCHRONIZE"] = "true"
		}
	}
	return env
}

// overridesPattern matches one file in the image's overrides exclusions:
// probed on the image, a "+" in the pattern matches nothing, and "," splits
// the list. Any character but letters, digits and "._ -" becomes "?", one
// per Java (UTF-16) character. A "?" may also match a sibling differing
// only there ("a+1.jar" and "a-1.jar"): accepted, packs do not ship both.
func overridesPattern(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._ -", r)):
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("??") // a surrogate pair
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

// servers.pack_sync: an exclusion changed (wanted), the container was made
// with the forced resynchronisation (built), or nothing to do (done). An
// exclusion made while a container starts sets it back to wanted: that
// start does not count.
const (
	packSyncDone   = 0
	packSyncWanted = 1
	packSyncBuilt  = 2
)

// packSyncContainer: the container now carries the forced resynchronisation.
// pack is the servers.pack the container was made from: a change since then
// keeps the resynchronisation wanted.
func (s *Service) packSyncContainer(ctx context.Context, id string, pack sql.NullString) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET pack_sync = ? WHERE id = ? AND pack_sync = ? AND pack IS ?`, packSyncBuilt, id, packSyncWanted, pack)
}

// packSynced: Minecraft started from a container made with the forced
// resynchronisation; the next start rebuilds it without.
func (s *Service) packSynced(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET pack_sync = ?, recreate_pending = 1 WHERE id = ? AND pack_sync = ?`, packSyncDone, id, packSyncBuilt)
}
