package servers

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"warden/internal/modmeta"
	"warden/internal/mods"
)

// ImportedMod is a jar an import put in place.
type ImportedMod struct {
	File   string `json:"file"`
	Folder string `json:"folder"` // mods | plugins | downloads (a pack file the image could not get)
	// PackMod names the pack mod the jar stands for (Folder downloads).
	PackMod string `json:"packMod,omitempty"`
}

const (
	maxImportJars  = 100       // jars taken from one zip
	maxImportTotal = 512 << 20 // bytes taken from one zip
)

// importJar is an uploaded jar waiting in the import's temporary folder.
type importJar struct {
	name string // as uploaded (base name)
	path string
	sum  jarSums
	dest string // folder: mods/plugins, or downloads
	as   string // file name there
	pack string // pack mod it stands for
	// loader read from the jar ("" when unreadable): only a pack's own file,
	// known by its fingerprint, goes in without one.
	loader string
}

// ImportMod puts an uploaded .jar, or the jars of a .zip, in the server's
// mods folder. A jar that is a pack file missing from disk goes to
// downloads/ under the pack's file name: the image takes it from there
// instead of downloading it. Nothing is overwritten; the next start uses it.
func (s *Service) ImportMod(ctx context.Context, id, name string, r io.Reader) ([]ImportedMod, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if sv.Type == "vanilla" {
		return nil, ErrNotModdable
	}
	invalid := FieldError{"file", "mod_file_invalid"}
	base := lowerJar(filepath.Base(name))
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".jar" && ext != ".zip" || ext == ".jar" && !jarName(base) {
		return nil, invalid
	}
	if err := os.MkdirAll(s.uploadsDir(), 0o700); err != nil {
		return nil, err
	}
	s.purgeStagedPacks()
	tmp, err := os.MkdirTemp(s.uploadsDir(), "import-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	upload := filepath.Join(tmp, "upload")
	if err := writeBounded(upload, r, maxPackUpload); err != nil {
		return nil, importError(err)
	}
	jars := []importJar{{name: base, path: upload}}
	if ext == ".zip" {
		if jars, err = extractJars(upload, tmp); err != nil {
			return nil, err
		}
	}
	for i := range jars {
		if jars[i].sum, jars[i].loader, err = checkJar(jars[i].path); err != nil {
			return nil, err
		}
	}

	s.modsMu.Lock()
	defer s.modsMu.Unlock()
	if err := s.placeJars(ctx, sv, jars); err != nil {
		return nil, err
	}
	out := make([]ImportedMod, len(jars))
	names := make([]string, len(jars))
	for i, j := range jars {
		out[i] = ImportedMod{File: j.as, Folder: j.dest, PackMod: j.pack}
		names[i] = "mods." + strings.TrimSuffix(j.as, ".jar")
	}
	if err := s.markConfigChanged(ctx, id, names); err != nil {
		return nil, err
	}
	s.record(ctx, "server.mods", id, map[string]any{"action": "import", "files": out})
	return out, nil
}

// extractJars takes the jars out of a zip, flat: the path inside is ignored.
func extractJars(zipPath, dir string) ([]importJar, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, FieldError{"file", "mod_file_invalid"}
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) > maxImportEntries {
		return nil, tooLarge
	}
	var jars []importJar
	var total uint64
	seen := map[string]bool{}
	for _, f := range zr.File {
		name := lowerJar(path.Base(strings.ReplaceAll(f.Name, `\`, "/")))
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(name), ".jar") || !jarName(name) {
			continue
		}
		if seen[name] {
			return nil, FieldError{"file", "mod_file_exists"}
		}
		seen[name] = true
		if total += f.UncompressedSize64; len(jars) == maxImportJars || f.UncompressedSize64 > maxHashed || total > maxImportTotal {
			return nil, tooLarge
		}
		p := filepath.Join(dir, "jar-"+strconv.Itoa(len(jars)))
		if err := extractOne(f, p); err != nil {
			return nil, err
		}
		jars = append(jars, importJar{name: name, path: p})
	}
	if len(jars) == 0 {
		return nil, FieldError{"file", "mod_zip_empty"}
	}
	return jars, nil
}

// extractOne writes one zip entry, trusting its declared size no further
// than maxHashed.
func extractOne(f *zip.File, to string) error {
	rc, err := f.Open()
	if err != nil {
		return FieldError{"file", "mod_file_invalid"}
	}
	defer func() { _ = rc.Close() }()
	if err := writeBounded(to, rc, maxHashed); err != nil {
		var fe FieldError
		if errors.As(err, &fe) {
			return importError(err)
		}
		return FieldError{"file", "mod_file_invalid"}
	}
	return nil
}

// maxImportEntries caps a zip's entries: archive/zip keeps them all in memory.
const maxImportEntries = 10000

// tooLarge: file_too_large is the file editor's (1 MiB).
var tooLarge = FieldError{"file", "mod_file_too_large"}

func importError(err error) error {
	if fe := (FieldError{}); errors.As(err, &fe) && fe.Code == "file_too_large" {
		return tooLarge
	}
	return err
}

// lowerJar: "Foo.JAR" is taken as "Foo.jar".
func lowerJar(name string) string {
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".jar") {
		return strings.TrimSuffix(name, ext) + ".jar"
	}
	return name
}

// checkJar fingerprints a jar and reads its loader ("" when Warden cannot
// read it as a mod or plugin).
func checkJar(p string) (jarSums, string, error) {
	invalid := FieldError{"file", "mod_file_invalid"}
	f, err := os.Open(p)
	if err != nil {
		return jarSums{}, "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return jarSums{}, "", err
	}
	m, err := modmeta.Read(f, info.Size(), modmeta.DefaultLimits)
	if err != nil {
		m.Loader = "" // decided once the pack's missing files are known
	}
	sum, err := jarSumsOf(io.NewSectionReader(f, 0, info.Size()))
	if err != nil {
		return jarSums{}, "", invalid
	}
	return sum, m.Loader, nil
}

// loaderFits: a jar for that loader runs on that server ("" server: a pack
// whose loader is not known).
func loaderFits(server, jar string) bool {
	switch server {
	case "":
		return true
	case "paper":
		return jar == "paper" || jar == "bukkit"
	case "quilt":
		return jar == "fabric"
	case "neoforge": // NeoForge 1.20.1 still loads Forge mods
		return jar == "neoforge" || jar == "forge"
	}
	return jar == server
}

// placeJars decides where each jar goes, refuses a name already taken, then
// copies them in.
func (s *Service) placeJars(ctx context.Context, sv Server, jars []importJar) error {
	if files, err := s.scanJars(sv); err == nil {
		for _, f := range files {
			if f.sum.SHA1 != "" && slices.ContainsFunc(jars, func(j importJar) bool { return j.sum.SHA1 == f.sum.SHA1 }) {
				return FieldError{"file", "mod_already_installed"}
			}
		}
	}
	holes := s.packHoles(ctx, sv)
	for i := range jars {
		jars[i].dest, jars[i].as = modsFolder(sv), jars[i].name
		for _, m := range holes {
			byPrint := m.Fingerprint != 0 && m.Fingerprint == jars[i].sum.Fingerprint
			if byPrint || m.Fingerprint == 0 && m.FileName == jars[i].name && jars[i].loader != "" {
				jars[i].dest, jars[i].as, jars[i].pack = "downloads", m.FileName, m.Name
				break
			}
		}
		if jars[i].dest == "downloads" && jars[i].sum.Fingerprint != 0 && jars[i].loader == "" {
			continue // the pack's own file: whatever Warden can read of it
		}
		switch {
		case jars[i].loader == "":
			return FieldError{"file", "mod_file_invalid"}
		case !loaderFits(modLoader(sv), jars[i].loader):
			return FieldError{"file", "mod_wrong_loader"}
		}
	}
	root, err := s.dataRoot(sv.ID)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(modsFolder(sv), 0o755); err != nil {
		return err
	}
	var downloads *os.Root
	if len(holes) > 0 {
		if err := os.MkdirAll(s.downloadsDir(sv.ID), 0o755); err != nil {
			return err
		}
		if downloads, err = os.OpenRoot(s.downloadsDir(sv.ID)); err != nil {
			return err
		}
		defer func() { _ = downloads.Close() }()
	}
	in := func(j importJar) (*os.Root, string) {
		if j.dest == "downloads" {
			return downloads, j.as
		}
		return root, j.dest + "/" + j.as
	}
	targets := map[string]bool{}
	for _, j := range jars {
		r, p := in(j)
		if t := j.dest + "/" + j.as; targets[t] {
			return FieldError{"file", "mod_file_exists"} // two jars of a zip for one place
		} else {
			targets[t] = true
		}
		if _, err := r.Lstat(p); err == nil || !errors.Is(err, fs.ErrNotExist) {
			return FieldError{"file", "mod_file_exists"}
		}
		if _, err := r.Lstat(p + disabledSuffix); err == nil {
			return FieldError{"file", "mod_file_exists"}
		}
	}
	for i, j := range jars {
		r, p := in(j)
		if err := copyInto(r, p, j.path); err != nil {
			for _, done := range jars[:i] { // all or nothing
				r, p := in(done)
				_ = r.Remove(p)
			}
			return err
		}
	}
	return nil
}

// packHoles are the files of a CurseForge pack that are not on disk: the
// image takes them from downloads/ (Modrinth packs have no such folder).
func (s *Service) packHoles(ctx context.Context, sv Server) []PackMod {
	if sv.Pack == nil || sv.Pack.Source != mods.CurseForge {
		return nil
	}
	list, err := s.PackContent(ctx, sv.ID)
	if err == nil && len(list) > 0 {
		var files []jarFile
		if files, err = s.scanJars(sv); err == nil {
			return holesIn(sv, list, files)
		}
	}
	if err != nil {
		slog.Warn("mods: import without the pack's content, jars go to the mods folder", "server", sv.ID, "error", err)
	}
	return nil
}

func holesIn(sv Server, list []PackMod, files []jarFile) []PackMod {
	var holes []PackMod
	for i, jar := range matchPack(list, files) {
		left := slices.ContainsFunc(sv.Pack.Exclude, func(x PackExclusion) bool { return x.ProjectID == list[i].ProjectID })
		if jar == "" && !list[i].Bundled && !list[i].ClientOnly && !left && jarName(list[i].FileName) {
			holes = append(holes, list[i])
		}
	}
	return holes
}

// copyInto copies the file at from to name in r, never over an existing file.
func copyInto(r *os.Root, name, from string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := r.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return FieldError{"file", "mod_file_exists"}
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = r.Remove(name)
	}
	return err
}
