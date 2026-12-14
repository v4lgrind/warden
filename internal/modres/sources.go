package modres

import (
	"context"
	"errors"
	"strconv"

	"warden/internal/curseforge"
	"warden/internal/modrinth"
)

type modrinthSource struct{ c *modrinth.Client }

// NewModrinthSource reads versions from Modrinth.
func NewModrinthSource(c *modrinth.Client) Source { return modrinthSource{c} }

func (s modrinthSource) Identify(ctx context.Context, project string) (Candidate, error) {
	ps, err := s.c.Projects(ctx, []string{project})
	if err != nil {
		return Candidate{}, err
	}
	for _, p := range ps {
		if p.ID == project || p.Slug == project {
			return Candidate{Source: "modrinth", ProjectID: p.ID, Slug: p.Slug, Title: p.Title, PageURL: p.PageURL, Distributable: true}, nil
		}
	}
	return Candidate{}, modrinth.ErrNotFound
}

func (s modrinthSource) candidate(id Candidate, v modrinth.Version) Candidate {
	c := id
	c.VersionID, c.Label, c.Type, c.FileName, c.Date = v.ID, v.Number, v.Type, v.FileName, v.Date
	c.Deps = make([]string, 0, len(v.RequiredDeps))
	for _, d := range v.RequiredDeps {
		c.Deps = append(c.Deps, d.ProjectID)
	}
	return c
}

func (s modrinthSource) Candidates(ctx context.Context, project, loader, mc string) ([]Candidate, error) {
	vs, err := s.c.Versions(ctx, project, loader, mc)
	if err != nil || len(vs) == 0 {
		return []Candidate{}, err
	}
	id, err := s.Identify(ctx, vs[0].ProjectID)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(vs))
	for _, v := range vs {
		out = append(out, s.candidate(id, v))
	}
	return out, nil
}

func (s modrinthSource) Exact(ctx context.Context, project, versionID string) (Candidate, error) {
	v, err := s.c.Version(ctx, versionID)
	if errors.Is(err, modrinth.ErrNotFound) {
		// A link may name the version by its number.
		vs, lerr := s.c.Versions(ctx, project, "", "")
		if lerr != nil {
			return Candidate{}, lerr
		}
		for _, cand := range vs {
			if cand.Number == versionID {
				v, err = cand, nil
				break
			}
		}
	}
	if err != nil {
		return Candidate{}, err
	}
	id, err := s.Identify(ctx, v.ProjectID)
	if err != nil {
		return Candidate{}, err
	}
	return s.candidate(id, v), nil
}

type curseForgeSource struct{ c *curseforge.Client }

// NewCurseForgeSource reads files from CurseForge.
func NewCurseForgeSource(c *curseforge.Client) Source { return curseForgeSource{c} }

var releaseTypes = map[int]string{1: "release", 2: "beta", 3: "alpha"}

func (s curseForgeSource) Identify(ctx context.Context, project string) (Candidate, error) {
	return s.identify(ctx, project, false)
}

// identify reads a project; plugins says which class a shared slug means
// (a Paper server wants the Bukkit plugin, the others the mod).
func (s curseForgeSource) identify(ctx context.Context, project string, plugins bool) (Candidate, error) {
	m, err := s.c.ModFor(ctx, project, plugins)
	if err != nil {
		return Candidate{}, err
	}
	return Candidate{Source: "curseforge", ProjectID: strconv.FormatInt(m.ID, 10), Slug: m.Slug, Title: m.Name, PageURL: m.PageURL,
		Distributable: m.AllowDistribution}, nil
}

func (s curseForgeSource) candidate(id Candidate, f curseforge.File) Candidate {
	c := id
	c.VersionID, c.Label, c.Type, c.FileName, c.Date = strconv.FormatInt(f.ID, 10), f.DisplayName, releaseTypes[f.ReleaseType], f.FileName, f.Date
	c.Deps = make([]string, 0, len(f.RequiredDeps))
	for _, d := range f.RequiredDeps {
		c.Deps = append(c.Deps, strconv.FormatInt(d, 10))
	}
	return c
}

func (s curseForgeSource) Candidates(ctx context.Context, project, loader, mc string) ([]Candidate, error) {
	id, err := s.identify(ctx, project, loader == "paper")
	if err != nil {
		return nil, err
	}
	modID, _ := strconv.ParseInt(id.ProjectID, 10, 64)
	files, err := s.c.Files(ctx, modID, loader, mc)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(files))
	for _, f := range files {
		if f.Available {
			out = append(out, s.candidate(id, f))
		}
	}
	return out, nil
}

// Exact reads one file. A slug shared by a mod and a plugin means the
// project the file belongs to.
func (s curseForgeSource) Exact(ctx context.Context, project, versionID string) (Candidate, error) {
	fileID, err := strconv.ParseInt(versionID, 10, 64)
	if err != nil {
		return Candidate{}, curseforge.ErrNotFound
	}
	var last error
	for _, plugins := range []bool{false, true} {
		id, err := s.identify(ctx, project, plugins)
		if err != nil {
			return Candidate{}, err
		}
		modID, _ := strconv.ParseInt(id.ProjectID, 10, 64)
		f, err := s.c.File(ctx, modID, fileID)
		if err == nil {
			return s.candidate(id, f), nil
		}
		if !errors.Is(err, curseforge.ErrNotFound) {
			return Candidate{}, err
		}
		last = err
	}
	return Candidate{}, last
}
