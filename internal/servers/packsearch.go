package servers

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"warden/internal/curseforge"
	"warden/internal/modrinth"
	"warden/internal/mods"
)

// PackSearch is what a name or a pasted link gives.
type PackSearch struct {
	Hits []SearchHit `json:"hits"`
	// Version is the one the link names ("" for none).
	Version string `json:"version"`
}

// PackVersion is a modpack version to choose from.
type PackVersion struct {
	ID        string `json:"id"` // Modrinth version id or CurseForge file id
	Label     string `json:"label"`
	MCVersion string `json:"mcVersion"`
	Loader    string `json:"loader"`
	Type      string `json:"type"` // release | beta | alpha
}

var (
	linkRe      = regexp.MustCompile(`^(?i:https?://|[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}/)`)
	mcReleaseRe = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+)?$`)
)

// SearchPacks finds modpacks by name on source, or the one a pasted link names
// (whatever source is).
func (s *Service) SearchPacks(ctx context.Context, source, query string, limit int) (PackSearch, error) {
	query = strings.TrimSpace(query)
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if linkRe.MatchString(query) {
		r, err := mods.ParsePackRef(query, "")
		if err != nil {
			return PackSearch{}, FieldError{"ref", "pack_ref_invalid"}
		}
		h, err := s.packHit(ctx, r.Source, r.Ref)
		if err != nil {
			return PackSearch{}, err
		}
		return PackSearch{Hits: []SearchHit{h}, Version: r.Version}, nil
	}
	out := PackSearch{Hits: []SearchHit{}}
	switch source {
	case mods.Modrinth:
		hits, err := s.modrinthClient().SearchPacks(ctx, query, limit)
		if err != nil {
			return PackSearch{}, err
		}
		for _, h := range hits {
			out.Hits = append(out.Hits, SearchHit{Source: mods.Modrinth, Hit: h, Distributable: true})
		}
	case mods.CurseForge:
		cf := s.CurseForgeClient()
		if cf == nil {
			return PackSearch{}, curseforge.ErrKeyMissing
		}
		found, err := cf.SearchPacks(ctx, query, limit)
		if err != nil {
			return PackSearch{}, err
		}
		for _, m := range found {
			out.Hits = append(out.Hits, curseForgeHit(m))
		}
	default:
		return PackSearch{}, FieldError{"source", "pack_source_invalid"}
	}
	return out, nil
}

func (s *Service) packHit(ctx context.Context, source, ref string) (SearchHit, error) {
	if source == mods.CurseForge {
		cf := s.CurseForgeClient()
		if cf == nil {
			return SearchHit{}, curseforge.ErrKeyMissing
		}
		m, err := cf.Pack(ctx, ref)
		if errors.Is(err, curseforge.ErrNotFound) {
			return SearchHit{}, FieldError{"ref", "pack_not_found"}
		}
		return curseForgeHit(m), err
	}
	h, err := s.modrinthClient().Pack(ctx, ref)
	if errors.Is(err, modrinth.ErrNotFound) {
		return SearchHit{}, FieldError{"ref", "pack_not_found"}
	}
	return SearchHit{Source: mods.Modrinth, Hit: h, Distributable: true}, err
}

func curseForgeHit(m curseforge.Mod) SearchHit {
	return SearchHit{Source: mods.CurseForge, Distributable: m.AllowDistribution, Hit: modrinth.Hit{
		Slug: m.Slug, ProjectID: strconv.FormatInt(m.ID, 10), Title: m.Name, Author: m.Author, Description: m.Summary,
		IconURL: m.LogoURL, Downloads: m.Downloads}}
}

// PackVersions lists the versions of a modpack, newest first. want is a
// version that must be there even when it is an old one.
func (s *Service) PackVersions(ctx context.Context, source, ref, want string) ([]PackVersion, error) {
	out := []PackVersion{}
	switch source {
	case mods.Modrinth:
		vs, err := s.modrinthClient().PackVersions(ctx, ref)
		if errors.Is(err, modrinth.ErrNotFound) {
			return nil, FieldError{"ref", "pack_not_found"}
		}
		if err != nil {
			return nil, err
		}
		for _, v := range vs {
			out = append(out, PackVersion{ID: v.VersionID, Label: v.VersionNumber, MCVersion: v.MCVersion, Loader: v.Loader, Type: v.Type})
		}
	case mods.CurseForge:
		cf := s.CurseForgeClient()
		if cf == nil {
			return nil, curseforge.ErrKeyMissing
		}
		m, err := cf.Pack(ctx, ref)
		if errors.Is(err, curseforge.ErrNotFound) {
			return nil, FieldError{"ref", "pack_not_found"}
		}
		if err != nil {
			return nil, err
		}
		// shortcut: the 50 newest files, page through them when someone needs an older one without its link.
		files, err := cf.Files(ctx, m.ID, "", "")
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if v := curseForgeVersion(f); f.Available && v.MCVersion != "" {
				out = append(out, v)
			}
		}
		if cfFileID(want) && !slices.ContainsFunc(out, func(v PackVersion) bool { return v.ID == want }) {
			v, err := curseForgeFile(ctx, cf, m.ID, want)
			if err == nil {
				out = append(out, v)
			} else if !errors.Is(err, curseforge.ErrNotFound) {
				return nil, err
			}
		}
	default:
		return nil, FieldError{"source", "pack_source_invalid"}
	}
	return out, nil
}

func curseForgeFile(ctx context.Context, cf *curseforge.Client, modID int64, id string) (PackVersion, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return PackVersion{}, curseforge.ErrNotFound
	}
	f, err := cf.File(ctx, modID, n)
	return curseForgeVersion(f), err
}

// curseForgeVersion reads a modpack file: its "game versions" mix Minecraft
// versions, loaders and "Server".
func curseForgeVersion(f curseforge.File) PackVersion {
	v := PackVersion{ID: strconv.FormatInt(f.ID, 10), Label: f.DisplayName,
		Type: map[int]string{1: "release", 2: "beta", 3: "alpha"}[f.ReleaseType]}
	for _, g := range f.GameVersions {
		switch l := strings.ToLower(g); {
		case v.MCVersion == "" && mcReleaseRe.MatchString(g):
			v.MCVersion = g
		case v.Loader == "" && slices.Contains([]string{"fabric", "neoforge", "forge", "quilt"}, l):
			v.Loader = l
		}
	}
	return v
}

// resolveCurseForgePack asks CurseForge about the pack to create: that it
// exists, its name, its version (the latest release when none is asked) and
// the Minecraft version that goes with it.
func (s *Service) resolveCurseForgePack(ctx context.Context, cf *curseforge.Client, p PackInfo, mc string, hasZip bool) (PackInfo, string, error) {
	m, err := cf.Pack(ctx, p.Ref)
	if errors.Is(err, curseforge.ErrNotFound) {
		return PackInfo{}, "", FieldError{"pack.ref", "pack_not_found"}
	}
	if err != nil {
		return PackInfo{}, "", err
	}
	if !m.AllowDistribution && !hasZip {
		return PackInfo{}, "", FieldError{"pack.upload", "pack_zip_required"}
	}
	var v PackVersion
	if p.Version != "" {
		v, err = curseForgeFile(ctx, cf, m.ID, p.Version)
		if errors.Is(err, curseforge.ErrNotFound) {
			return PackInfo{}, "", FieldError{"pack.version", "version_unknown"}
		}
	} else {
		var all []PackVersion
		all, err = s.PackVersions(ctx, mods.CurseForge, p.Ref, "")
		if i := slices.IndexFunc(all, func(v PackVersion) bool { return v.Type == "release" }); i >= 0 {
			v = all[i]
		} else if len(all) > 0 {
			v = all[0]
		} else if err == nil {
			err = FieldError{"pack.ref", "pack_not_found"}
		}
	}
	if err != nil {
		return PackInfo{}, "", err
	}
	if v.MCVersion != "" {
		mc = v.MCVersion
	}
	if mc == "" {
		return PackInfo{}, "", FieldError{"pack.mcVersion", "version_unknown"}
	}
	p.Name, p.Version, p.VersionLabel, p.Loader = m.Name, v.ID, v.Label, v.Loader
	return p, mc, nil
}
