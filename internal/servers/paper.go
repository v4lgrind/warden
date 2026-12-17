package servers

import (
	"context"
	"errors"
	"os"
	"sort"

	"warden/internal/mcconfig"
)

// ErrNotPaper is returned for Paper settings on a server of another type.
var ErrNotPaper = errors.New("servers: not a Paper server")

// PaperConfig is the Paper, Spigot and Bukkit settings present on disk.
type PaperConfig struct {
	Values map[string]string `json:"values"`
	Fields []mcconfig.Field  `json:"fields"`
}

func (s *Service) paperServer(ctx context.Context, id string) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if sv.Type != "paper" {
		return ErrNotPaper
	}
	return nil
}

// PaperSettings returns the settings whose path exists in the server's files.
// A setting a Paper version renamed or has not generated yet is not offered.
func (s *Service) PaperSettings(ctx context.Context, id string) (PaperConfig, error) {
	if err := s.paperServer(ctx, id); err != nil {
		return PaperConfig{}, err
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return PaperConfig{}, err
	}
	defer func() { _ = root.Close() }()
	pc := PaperConfig{Values: map[string]string{}, Fields: []mcconfig.Field{}}
	docs := map[string][]byte{}
	for _, f := range mcconfig.PaperSchema() {
		file, path := mcconfig.SplitPaperKey(f.Key)
		doc, ok := docs[file]
		if !ok {
			doc, _ = mcconfig.ReadFile(root, file)
			docs[file] = doc
		}
		if _, old := pc.Values[f.Replaces]; old {
			continue
		}
		if v, ok := mcconfig.YAMLGet(doc, path); ok {
			pc.Fields = append(pc.Fields, f)
			pc.Values[f.Key] = v
		}
	}
	return pc, nil
}

// UpdatePaperSettings changes settings in place in their YAML files.
func (s *Service) UpdatePaperSettings(ctx context.Context, id string, changes map[string]string) (PaperConfig, error) {
	if err := s.paperServer(ctx, id); err != nil {
		return PaperConfig{}, err
	}
	known := map[string]mcconfig.Field{}
	for _, f := range mcconfig.PaperSchema() {
		known[f.Key] = f
	}
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	byFile := map[string][]string{}
	for _, k := range keys {
		f, ok := known[k]
		if !ok {
			return PaperConfig{}, FieldError{"paper." + k, "config.not_allowed"}
		}
		if err := mcconfig.Validate(f, changes[k]); err != nil {
			return PaperConfig{}, FieldError{"paper." + k, err.Error()}
		}
		file, _ := mcconfig.SplitPaperKey(k)
		byFile[file] = append(byFile[file], k)
	}
	if len(keys) == 0 {
		return s.PaperSettings(ctx, id)
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return PaperConfig{}, err
	}
	defer func() { _ = root.Close() }()
	// Apply everything in memory first, so a failure writes nothing.
	out := map[string][]byte{}
	for file, ks := range byFile {
		doc, err := mcconfig.ReadFile(root, file)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return PaperConfig{}, err
		}
		for _, k := range ks {
			_, path := mcconfig.SplitPaperKey(k)
			next, err := mcconfig.YAMLSet(doc, path, changes[k])
			if errors.Is(err, mcconfig.ErrMissingKey) || len(doc) == 0 {
				return PaperConfig{}, FieldError{"paper." + k, "config.missing_key"}
			}
			if err != nil {
				return PaperConfig{}, FieldError{"paper." + k, "config.not_allowed"}
			}
			doc = next
		}
		out[file] = doc
	}
	for file, doc := range out {
		if err := mcconfig.WriteFileAtomic(root, file, doc); err != nil {
			return PaperConfig{}, err
		}
	}
	if err := s.markConfigChanged(ctx, id, prefixed("paper.", keys)); err != nil {
		return PaperConfig{}, err
	}
	s.record(ctx, "server.paper_config", id, map[string]any{"keys": keys})
	return s.PaperSettings(ctx, id)
}
