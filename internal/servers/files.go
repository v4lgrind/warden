package servers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"warden/internal/mcconfig"
)

// Limits of the fallback config file editor.
const (
	maxEditableSize = 1 << 20
	maxListedFiles  = 500
)

var (
	editableExt = map[string]bool{".yml": true, ".yaml": true, ".json": true, ".json5": true, ".toml": true,
		".properties": true, ".cfg": true, ".conf": true, ".txt": true}
	// Top-level folders that are worlds, logs or downloaded code, never configuration.
	excludedDirs = map[string]bool{"logs": true, "libraries": true, "versions": true, "cache": true, ".fabric": true, "crash-reports": true}
	// Files holding the RCON password; server.properties also holds Warden's
	// managed ports, and has its own form that keeps every key.
	excludedFiles = map[string]bool{".rcon-cli.env": true, ".rcon-cli.yaml": true, "server.properties": true}
	yamlLine      = regexp.MustCompile(`line (\d+)`)
)

// FileInfo is one editable file.
type FileInfo struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// SyntaxError: the content does not parse; Line is 1-based (0 if unknown).
type SyntaxError struct{ Line int }

func (e *SyntaxError) Error() string { return fmt.Sprintf("syntax error at line %d", e.Line) }

func isWorldDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "level.dat"))
	return err == nil
}

// safePath checks rel against the editor's rules and returns it cleaned. The
// file itself is then opened through dataRoot, which also stops symlinks.
func (s *Service) safePath(id, rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) || strings.Contains(rel, `\`) {
		return "", FieldError{"path", "path_invalid"}
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != rel {
		return "", FieldError{"path", "path_invalid"}
	}
	parts := strings.Split(clean, "/")
	base := parts[len(parts)-1]
	if excludedDirs[parts[0]] || excludedFiles[base] || !editableExt[strings.ToLower(filepath.Ext(base))] {
		return "", FieldError{"path", "path_forbidden"}
	}
	root := s.dataPath(id)
	// No symbolic link anywhere on the way, and no world folder.
	cur := root
	for i, p := range parts {
		cur = filepath.Join(cur, p)
		st, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return "", FieldError{"path", "not_found"}
		}
		if err != nil {
			return "", err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", FieldError{"path", "path_forbidden"}
		}
		if i < len(parts)-1 && isWorldDir(cur) {
			return "", FieldError{"path", "path_forbidden"}
		}
	}
	return clean, nil
}

// ConfigFiles lists the editable configuration files of a server.
func (s *Service) ConfigFiles(ctx context.Context, id string) ([]FileInfo, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	root := s.dataPath(id)
	out := []FileInfo{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if (!strings.Contains(rel, "/") && excludedDirs[rel]) || isWorldDir(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if excludedFiles[d.Name()] || !editableExt[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxEditableSize {
			return nil
		}
		out = append(out, FileInfo{Path: rel, Size: info.Size(), Modified: info.ModTime()})
		if len(out) >= maxListedFiles {
			return fs.SkipAll
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// ReadFile returns an editable file's content.
func (s *Service) ReadFile(ctx context.Context, id, rel string) ([]byte, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	p, err := s.safePath(id, rel)
	if err != nil {
		return nil, err
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	st, err := root.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, FieldError{"path", "path_forbidden"}
	}
	if st.Size() > maxEditableSize {
		return nil, FieldError{"path", "file_too_large"}
	}
	return mcconfig.ReadFile(root, p)
}

// WriteFile replaces an existing editable file after checking its syntax.
func (s *Service) WriteFile(ctx context.Context, id, rel string, content []byte) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	p, err := s.safePath(id, rel)
	if err != nil {
		return err
	}
	if len(content) > maxEditableSize {
		return FieldError{"content", "file_too_large"}
	}
	if err := checkSyntax(strings.ToLower(filepath.Ext(p)), content); err != nil {
		return err
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if st, err := root.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return FieldError{"path", "path_forbidden"}
	}
	if err := mcconfig.WriteFileAtomic(root, p, content); err != nil {
		return err
	}
	if err := s.markConfigChanged(ctx, id, []string{"file." + rel}); err != nil {
		return err
	}
	s.record(ctx, "server.file_write", id, map[string]any{"path": rel})
	return nil
}

func checkSyntax(ext string, content []byte) error {
	switch ext {
	case ".yml", ".yaml":
		var n yaml.Node
		if err := yaml.Unmarshal(content, &n); err != nil {
			line := 0
			if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
				line, _ = strconv.Atoi(m[1])
			}
			return &SyntaxError{Line: line}
		}
	case ".json":
		var v any
		if err := json.Unmarshal(content, &v); err != nil {
			var se *json.SyntaxError
			line := 0
			if errors.As(err, &se) {
				line = bytes.Count(content[:min(int(se.Offset), len(content))], []byte("\n")) + 1
			}
			return &SyntaxError{Line: line}
		}
	case ".toml":
		var v map[string]any
		if err := toml.Unmarshal(content, &v); err != nil {
			var de *toml.DecodeError
			line := 0
			if errors.As(err, &de) {
				line, _ = de.Position()
			}
			return &SyntaxError{Line: line}
		}
	}
	return nil
}
