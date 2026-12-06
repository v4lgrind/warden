// Package modmeta reads what a mod or plugin jar says about itself (name,
// version, authors, dependencies, icon). Jars come from the internet: every
// read is bounded and nothing outside the zip is ever touched.
package modmeta

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

// Meta is what a jar declares. Empty fields were not declared or not readable.
type Meta struct {
	Loader      string   `json:"loader"` // fabric | neoforge | forge | paper | bukkit | "" (unknown)
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Authors     []string `json:"authors"`
	Homepage    string   `json:"homepage"`
	Depends     []string `json:"depends"` // required mod ids, game and loader left out
	Icon        []byte   `json:"-"`       // PNG, nil if absent or too large
}

// Limits bound what Read accepts.
type Limits struct {
	MaxSize      int64 // whole jar
	MaxEntries   int
	MaxMetaBytes int // one metadata file, decompressed
	MaxIconBytes int
}

// DefaultLimits: 256 MiB jar, 20 000 entries, 1 MiB metadata file, 512 KiB icon.
var DefaultLimits = Limits{MaxSize: 256 << 20, MaxEntries: 20000, MaxMetaBytes: 1 << 20, MaxIconBytes: 512 << 10}

// ErrUnreadable: not a zip, too large, or broken metadata.
var ErrUnreadable = errors.New("modmeta: unreadable jar")

var errTooBig = errors.New("modmeta: entry too large")

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

type jar struct {
	files map[string]*zip.File
	lim   Limits
}

// Read reads a jar's metadata. A jar that declares nothing Warden knows is
// returned with an empty Loader and no error.
func Read(r io.ReaderAt, size int64, lim Limits) (Meta, error) {
	if size > lim.MaxSize {
		return Meta{}, ErrUnreadable
	}
	zr, err := zip.NewReader(r, size)
	if err != nil || len(zr.File) > lim.MaxEntries {
		return Meta{}, ErrUnreadable
	}
	j := jar{files: make(map[string]*zip.File, len(zr.File)), lim: lim}
	for _, f := range zr.File {
		if _, dup := j.files[f.Name]; !dup {
			j.files[f.Name] = f
		}
	}
	readers := []struct {
		name string
		read func([]byte) (Meta, error)
	}{
		{"fabric.mod.json", j.fabric},
		{"META-INF/neoforge.mods.toml", func(b []byte) (Meta, error) { return j.forge(b, "neoforge") }},
		{"META-INF/mods.toml", func(b []byte) (Meta, error) { return j.forge(b, "forge") }},
		{"paper-plugin.yml", func(b []byte) (Meta, error) { return plugin(b, "paper") }},
		{"plugin.yml", func(b []byte) (Meta, error) { return plugin(b, "bukkit") }},
	}
	for _, rd := range readers {
		if _, ok := j.files[rd.name]; !ok {
			continue
		}
		b, err := j.read(rd.name, lim.MaxMetaBytes)
		if err != nil {
			return Meta{}, ErrUnreadable
		}
		m, err := rd.read(b)
		if err != nil {
			return Meta{}, ErrUnreadable
		}
		return m, nil
	}
	return Meta{}, nil
}

// read returns an entry's content, failing past max bytes actually
// decompressed (the header's size is not trusted).
func (j jar) read(name string, max int) ([]byte, error) {
	f, ok := j.files[name]
	if !ok {
		return nil, errors.New("modmeta: no such entry")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, errTooBig
	}
	return b, nil
}

// icon returns a PNG stored in the jar at p, or nil.
func (j jar) icon(p string) []byte {
	p = strings.TrimPrefix(p, "./")
	if p == "" || strings.HasPrefix(p, "/") || slices.Contains(strings.Split(p, "/"), "..") || path.Clean(p) != p {
		return nil
	}
	b, err := j.read(p, j.lim.MaxIconBytes)
	if err != nil || !bytes.HasPrefix(b, pngMagic) {
		return nil
	}
	return b
}

// ---- Fabric ----

var fabricIgnored = []string{"fabricloader", "fabric-loader", "minecraft", "java", "fabric"}

func (j jar) fabric(b []byte) (Meta, error) {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return Meta{}, err
	}
	m := Meta{Loader: "fabric", ID: str(raw["id"]), Name: str(raw["name"]), Version: str(raw["version"]),
		Description: strings.TrimSpace(str(raw["description"]))}
	if list, ok := raw["authors"].([]any); ok {
		for _, a := range list {
			switch a := a.(type) {
			case string:
				m.Authors = appendNonEmpty(m.Authors, a)
			case map[string]any:
				m.Authors = appendNonEmpty(m.Authors, str(a["name"]))
			}
		}
	}
	if contact, ok := raw["contact"].(map[string]any); ok {
		m.Homepage = str(contact["homepage"])
	}
	if deps, ok := raw["depends"].(map[string]any); ok {
		for id := range deps {
			if !slices.Contains(fabricIgnored, id) {
				m.Depends = append(m.Depends, id)
			}
		}
		sort.Strings(m.Depends)
	}
	switch icon := raw["icon"].(type) {
	case string:
		m.Icon = j.icon(icon)
	case map[string]any:
		sizes := make([]int, 0, len(icon))
		for k := range icon {
			if n, err := strconv.Atoi(k); err == nil {
				sizes = append(sizes, n)
			}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(sizes)))
		for _, n := range sizes {
			if m.Icon = j.icon(str(icon[strconv.Itoa(n)])); m.Icon != nil {
				break
			}
		}
	}
	return m, nil
}

// ---- NeoForge / Forge ----

var forgeIgnored = []string{"minecraft", "neoforge", "forge", "java"}

func (j jar) forge(b []byte, loader string) (Meta, error) {
	var raw map[string]any
	if err := toml.Unmarshal(b, &raw); err != nil {
		return Meta{}, err
	}
	m := Meta{Loader: loader}
	mods, _ := raw["mods"].([]any)
	if len(mods) == 0 {
		return m, nil
	}
	first, _ := mods[0].(map[string]any)
	m.ID, m.Name = str(first["modId"]), str(first["displayName"])
	m.Description = strings.TrimSpace(str(first["description"]))
	m.Homepage = str(first["displayURL"])
	m.Version = str(first["version"])
	if strings.Contains(m.Version, "${file.jarVersion}") {
		m.Version = j.manifestVersion()
	}
	switch a := first["authors"].(type) {
	case string:
		for _, s := range strings.Split(a, ",") {
			m.Authors = appendNonEmpty(m.Authors, strings.TrimSpace(s))
		}
	case []any:
		for _, s := range a {
			m.Authors = appendNonEmpty(m.Authors, str(s))
		}
	}
	if logo := str(first["logoFile"]); logo != "" {
		m.Icon = j.icon(logo)
	}
	if deps, ok := raw["dependencies"].(map[string]any); ok {
		list, _ := deps[m.ID].([]any)
		for _, d := range list {
			d, _ := d.(map[string]any)
			id := str(d["modId"])
			required := strings.EqualFold(str(d["type"]), "required") || d["mandatory"] == true
			if id != "" && required && !slices.Contains(forgeIgnored, id) && !slices.Contains(m.Depends, id) {
				m.Depends = append(m.Depends, id)
			}
		}
		sort.Strings(m.Depends)
	}
	return m, nil
}

// manifestVersion reads Implementation-Version from the jar manifest.
func (j jar) manifestVersion() string {
	b, err := j.read("META-INF/MANIFEST.MF", j.lim.MaxMetaBytes)
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Implementation-Version:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ---- Paper / Bukkit ----

func plugin(b []byte, loader string) (Meta, error) {
	var raw map[string]any
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return Meta{}, err
	}
	name := str(raw["name"])
	m := Meta{Loader: loader, ID: name, Name: name, Version: str(raw["version"]),
		Description: strings.TrimSpace(str(raw["description"])), Homepage: str(raw["website"])}
	m.Authors = appendNonEmpty(m.Authors, str(raw["author"]))
	for _, a := range list(raw["authors"]) {
		m.Authors = appendNonEmpty(m.Authors, a)
	}
	m.Depends = list(raw["depend"])
	if deps, ok := raw["dependencies"].(map[string]any); ok {
		if server, ok := deps["server"].(map[string]any); ok {
			for id, d := range server {
				d, _ := d.(map[string]any)
				if req, set := d["required"].(bool); !set || req {
					m.Depends = append(m.Depends, id)
				}
			}
		}
	}
	sort.Strings(m.Depends)
	return m, nil
}

// ---- helpers ----

// str renders a scalar; anything else is "".
func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(v)
	}
	return ""
}

func list(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, s := range l {
			out = appendNonEmpty(out, str(s))
		}
	}
	return out
}

func appendNonEmpty(l []string, s string) []string {
	if s == "" {
		return l
	}
	return append(l, s)
}
