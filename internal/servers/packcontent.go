package servers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"warden/internal/curseforge"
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
	var list []PackMod
	switch sv.Pack.Source {
	case mods.Modrinth:
		list, err = s.readModrinthPack(ctx, sv, version)
	case mods.CurseForge:
		list, err = s.readCurseForgePack(ctx, sv, version)
	}
	if err != nil {
		return nil, err
	}
	return list, s.cachePackMods(ctx, id, key, list)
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
		info, err := root.Stat(p.File)
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf("file:%s:%d:%d", p.File, info.Size(), info.ModTime().UnixNano()), "", nil
	}
	version = p.Version
	if version == "" && p.Source == mods.CurseForge {
		// Created without a CurseForge key: the image chose the version.
		var m struct {
			FileID int64 `json:"fileId"`
		}
		if b, err := root.ReadFile(".curseforge-manifest.json"); err == nil && json.Unmarshal(b, &m) == nil && m.FileID > 0 {
			version = strconv.FormatInt(m.FileID, 10)
		}
	}
	if version == "" {
		return "", "", nil
	}
	return p.Source + ":" + p.Ref + ":" + version, version, nil
}

// packManifest reads name from the uploaded pack, or from the pack at url.
func (s *Service) packManifest(ctx context.Context, sv Server, url, name string) ([]byte, error) {
	if sv.Pack.File == "" {
		return remotezip.ReadFile(ctx, packHTTP, url, name, maxPackManifest)
	}
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(sv.Pack.File)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return remotezip.Entry(f, info.Size(), name, maxPackManifest)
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
	raw, err := s.packManifest(ctx, sv, url, "modrinth.index.json")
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
	var list []PackMod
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
	if len(ids) > 0 {
		projects, err := mr.Projects(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range list {
			for _, p := range projects {
				if p.ID == list[i].ProjectID {
					list[i].Name, list[i].PageURL = p.Title, p.PageURL
				}
			}
		}
	}
	return list, nil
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
	raw, err := s.packManifest(ctx, sv, url, "manifest.json")
	if err != nil {
		return nil, err
	}
	var man struct {
		Files []struct {
			ProjectID int64 `json:"projectID"`
			FileID    int64 `json:"fileID"`
			Required  bool  `json:"required"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, err
	}
	var fileIDs, projectIDs []int64
	for _, f := range man.Files {
		if f.Required { // the image leaves optional files out
			fileIDs, projectIDs = append(fileIDs, f.FileID), append(projectIDs, f.ProjectID)
		}
	}
	if len(fileIDs) == 0 {
		return nil, nil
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
	var list []PackMod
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
	return list, nil
}

func (s *Service) cachedPackMods(ctx context.Context, id string) ([]PackMod, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT project_id, file_id, file_name, sha1, fingerprint, name, page_url, client_only
		FROM pack_files WHERE server_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []PackMod
	for rows.Next() {
		var m PackMod
		if err := rows.Scan(&m.ProjectID, &m.FileID, &m.FileName, &m.SHA1, &m.Fingerprint, &m.Name, &m.PageURL, &m.ClientOnly); err != nil {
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO pack_files (server_id, position, project_id, file_id, file_name, sha1, fingerprint, name, page_url, client_only)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, i, m.ProjectID, m.FileID, m.FileName, m.SHA1, m.Fingerprint, m.Name, m.PageURL, m.ClientOnly); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE servers SET pack_files_key = ? WHERE id = ?`, key, id); err != nil {
		return err
	}
	return tx.Commit()
}
