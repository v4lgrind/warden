package servers

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"warden/internal/modrinth"
	"warden/internal/mods"
)

// PackInput is the modpack part of the create form.
type PackInput struct {
	Source    string // modrinth | curseforge
	Ref       string // link, slug or id (CurseForge: required even with a zip)
	Version   string // optional: Modrinth version id or number, CurseForge file id
	MCVersion string // CurseForge only: the pack's Minecraft version (picks the Java image)
	Upload    string // token of a .mrpack or .zip staged with StagePackFile
}

// PackInfo is what Warden remembers of a server's modpack (servers.pack).
type PackInfo struct {
	Source       string `json:"source"`
	Ref          string `json:"ref"`
	Version      string `json:"version"` // passed to the image ("" lets it take the latest)
	Name         string `json:"name"`
	VersionLabel string `json:"versionLabel"`
	Loader       string `json:"loader"`
	PageURL      string `json:"pageUrl"`
	File         string `json:"file,omitempty"` // uploaded pack, relative to data/ (".warden/pack.mrpack")
	// Exclude: pack mods the image must leave out; kept when the pack changes version.
	Exclude []PackExclusion `json:"exclude,omitempty"`
}

// PackExclusion is a pack mod left out. FileName is its file when excluded
// (Modrinth excludes by file name; the pack's current one is preferred).
type PackExclusion struct {
	ProjectID string `json:"projectId"` // CurseForge id or slug, Modrinth id
	Name      string `json:"name"`
	FileName  string `json:"fileName,omitempty"`
	// Bundled: a jar carried in the pack's zip, left out by its file name
	// (ProjectID is "").
	Bundled bool `json:"bundled,omitempty"`
}

// Key names the excluded mod: its project, or the file of a bundled jar.
func (x PackExclusion) Key() string {
	if x.Bundled {
		return x.FileName
	}
	return x.ProjectID
}

const (
	maxPackUpload     = 512 << 20
	packDir           = ".warden"
	containerDownload = "/downloads"
)

var (
	tokenRe        = regexp.MustCompile(`^[0-9a-f]{32}\.(mrpack|zip)$`)
	startVersionRe = regexp.MustCompile(`Starting minecraft server version (\S+)`)
	versionIDRe    = regexp.MustCompile(`^[0-9A-Za-z._+-]{1,32}$`)
)

func (s *Service) modrinthClient() *modrinth.Client {
	if s.Modrinth != nil {
		return s.Modrinth
	}
	return &modrinth.Client{BaseURL: "https://api.modrinth.com", UserAgent: "warden"}
}

var cfFileIDRe = regexp.MustCompile(`^[0-9]{1,12}$`)

// cfFileID: a CurseForge file id is a number (it goes in CF_FILE_ID).
func cfFileID(v string) bool { return cfFileIDRe.MatchString(v) }

func (s *Service) uploadsDir() string { return filepath.Join(s.DataDir, "uploads") }

// stagedPackTTL: a pack sent for a server that was never created is kept this long.
const stagedPackTTL = 24 * time.Hour

// purgeStagedPacks removes staged packs and import folders older than
// stagedPackTTL (only Warden's own names).
func (s *Service) purgeStagedPacks() {
	entries, err := os.ReadDir(s.uploadsDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < stagedPackTTL {
			continue
		}
		switch {
		case info.Mode().IsRegular() && tokenRe.MatchString(e.Name()):
			_ = os.Remove(filepath.Join(s.uploadsDir(), e.Name()))
		case info.IsDir() && strings.HasPrefix(e.Name(), "import-"): // left by an import cut short
			_ = os.RemoveAll(filepath.Join(s.uploadsDir(), e.Name()))
		}
	}
}

// StagePackFile keeps an uploaded .mrpack or .zip until a server is created
// from it; the returned token goes in PackInput.Upload.
func (s *Service) StagePackFile(_ context.Context, name string, r io.Reader) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".mrpack" && ext != ".zip" {
		return "", FieldError{"file", "pack_file_invalid"}
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b) + ext
	if err := os.MkdirAll(s.uploadsDir(), 0o700); err != nil {
		return "", err
	}
	s.purgeStagedPacks()
	if err := writeBounded(filepath.Join(s.uploadsDir(), token), r, maxPackUpload); err != nil {
		return "", err
	}
	return token, nil
}

// writeBounded writes r to path, failing (and removing the file) past max bytes.
func writeBounded(path string, r io.Reader, max int64) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = FieldError{"file", "file_too_large"}
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// resolvePack checks the modpack part of the form and finds the pack's
// Minecraft version. The staged upload, if any, is returned as a path.
func (s *Service) resolvePack(ctx context.Context, in *PackInput) (PackInfo, string, string, error) {
	if in == nil {
		return PackInfo{}, "", "", FieldError{"pack.ref", "pack_required"}
	}
	var staged string
	if in.Upload != "" {
		if !tokenRe.MatchString(in.Upload) {
			return PackInfo{}, "", "", FieldError{"pack.upload", "pack_file_missing"}
		}
		staged = filepath.Join(s.uploadsDir(), in.Upload)
		if _, err := os.Stat(staged); err != nil {
			return PackInfo{}, "", "", FieldError{"pack.upload", "pack_file_missing"}
		}
	}
	switch in.Source {
	case mods.Modrinth:
		if strings.HasSuffix(staged, ".mrpack") {
			p, mc, err := readMrpack(staged)
			return p, mc, staged, err
		}
		ref, err := mods.ParsePackRef(in.Ref, mods.Modrinth)
		if err != nil || ref.Source != mods.Modrinth {
			return PackInfo{}, "", "", FieldError{"pack.ref", "pack_ref_invalid"}
		}
		version := ref.Version
		if in.Version != "" {
			version = in.Version
		}
		pv, err := s.modrinthClient().PackVersion(ctx, ref.Ref, version)
		switch {
		case errors.Is(err, modrinth.ErrNotFound):
			return PackInfo{}, "", "", FieldError{"pack.ref", "pack_not_found"}
		case err != nil:
			return PackInfo{}, "", "", FieldError{"pack.ref", "modrinth_unavailable"}
		}
		// Pinned to the version resolved now: the image would otherwise move to
		// the latest one on a later start, behind Warden's back.
		return PackInfo{Source: mods.Modrinth, Ref: pv.ProjectSlug, Version: pv.VersionID, Name: pv.ProjectTitle,
			VersionLabel: pv.VersionNumber, Loader: pv.Loader, PageURL: "https://modrinth.com/modpack/" + pv.ProjectSlug}, pv.MCVersion, "", nil
	case mods.CurseForge:
		ref, err := mods.ParsePackRef(in.Ref, mods.CurseForge)
		if err != nil || ref.Source != mods.CurseForge {
			return PackInfo{}, "", "", FieldError{"pack.ref", "pack_ref_invalid"}
		}
		if staged != "" && !strings.HasSuffix(staged, ".zip") {
			return PackInfo{}, "", "", FieldError{"pack.upload", "pack_file_invalid"}
		}
		if staged != "" {
			if err := checkCurseForgeZip(staged); err != nil {
				return PackInfo{}, "", "", err
			}
		}
		cf := s.CurseForgeClient()
		if in.MCVersion == "" && cf == nil {
			return PackInfo{}, "", "", FieldError{"pack.mcVersion", "version_unknown"}
		}
		version := ref.Version
		if in.Version != "" {
			if !cfFileID(in.Version) {
				return PackInfo{}, "", "", FieldError{"pack.version", "version_unknown"}
			}
			version = in.Version
		}
		p, mc := PackInfo{Source: mods.CurseForge, Ref: ref.Ref, Version: version, Name: ref.Ref, VersionLabel: version,
			PageURL: ref.PageURL}, in.MCVersion
		if cf != nil {
			p, mc, err = s.resolveCurseForgePack(ctx, cf, p, mc, staged != "")
		}
		return p, mc, staged, err
	}
	return PackInfo{}, "", "", FieldError{"pack.source", "pack_source_invalid"}
}

// checkCurseForgeZip refuses a zip without the manifest the image installs
// from, such as the "server pack" offered on the same page.
func checkCurseForgeZip(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return FieldError{"pack.upload", "pack_file_invalid"}
	}
	defer func() { _ = zr.Close() }()
	if !slices.ContainsFunc(zr.File, func(f *zip.File) bool { return f.Name == "manifest.json" }) {
		return FieldError{"pack.upload", "pack_zip_server"}
	}
	return nil
}

// readMrpack reads modrinth.index.json from an uploaded .mrpack.
func readMrpack(path string) (PackInfo, string, error) {
	bad := FieldError{"pack.upload", "pack_file_invalid"}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return PackInfo{}, "", bad
	}
	defer func() { _ = zr.Close() }()
	f, err := zr.Open("modrinth.index.json")
	if err != nil {
		return PackInfo{}, "", bad
	}
	defer func() { _ = f.Close() }()
	var idx struct {
		Name         string            `json:"name"`
		VersionID    string            `json:"versionId"`
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&idx); err != nil || idx.Dependencies["minecraft"] == "" {
		return PackInfo{}, "", bad
	}
	p := PackInfo{Source: mods.Modrinth, Name: idx.Name, VersionLabel: idx.VersionID, File: packDir + "/pack.mrpack"}
	for dep, loader := range map[string]string{"fabric-loader": "fabric", "neoforge": "neoforge", "forge": "forge", "quilt-loader": "quilt"} {
		if idx.Dependencies[dep] != "" {
			p.Loader = loader
		}
	}
	return p, idx.Dependencies["minecraft"], nil
}

// installPack moves the staged upload into the server's data folder.
func (s *Service) installPack(id string, p *PackInfo, staged string) error {
	if staged == "" {
		return nil
	}
	name := "pack.mrpack"
	if strings.HasSuffix(staged, ".zip") {
		name = "pack.zip"
	}
	// Through os.Root: a link planted in the data folder cannot send the pack elsewhere.
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(packDir, 0o755); err != nil {
		return err
	}
	src, err := os.Open(staged)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := root.OpenFile(packDir+"/"+name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = os.Remove(staged)
	p.File = packDir + "/" + name
	return nil
}

// packEnv is the image environment for a modpack server.
func packEnv(p PackInfo) map[string]string {
	env := map[string]string{}
	switch p.Source {
	case mods.Modrinth:
		env["TYPE"] = "MODRINTH"
		if p.File != "" {
			env["MODRINTH_MODPACK"] = "/data/" + p.File
		} else {
			env["MODRINTH_MODPACK"] = p.Ref
			if p.Version != "" {
				env["MODRINTH_VERSION"] = p.Version
			}
		}
	case mods.CurseForge:
		env["TYPE"] = "AUTO_CURSEFORGE"
		env["CF_SLUG"] = p.Ref
		if p.Version != "" {
			env["CF_FILE_ID"] = p.Version
		}
		if p.File != "" {
			env["CF_MODPACK_ZIP"] = "/data/" + p.File
		}
	}
	return env
}

func (s *Service) downloadsDir(id string) string { return filepath.Join(s.serverDir(id), "downloads") }

// learnPackVersion records the Minecraft version a modpack server actually
// runs, read from the start of its log.
func (s *Service) learnPackVersion(ctx context.Context, sv Server) {
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open("logs/latest.log")
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(io.LimitReader(f, 1<<20))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		if m := startVersionRe.FindStringSubmatch(sc.Text()); m != nil {
			if m[1] != sv.MCVersion && versionIDRe.MatchString(m[1]) {
				_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET mc_version = ? WHERE id = ?`, m[1], sv.ID)
			}
			return
		}
	}
}
