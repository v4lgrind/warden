// Package modres picks exact mod versions and resolves their required
// dependencies, from Modrinth and CurseForge, without downloading anything.
package modres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Candidate is one version of a project, as both sources describe it.
type Candidate struct {
	Source        string    `json:"source"` // modrinth | curseforge
	ProjectID     string    `json:"projectId"`
	Slug          string    `json:"slug"`
	Title         string    `json:"title"`
	PageURL       string    `json:"pageUrl"`
	VersionID     string    `json:"versionId"`
	Label         string    `json:"label"`
	Type          string    `json:"type"` // release | beta | alpha
	FileName      string    `json:"fileName"`
	Date          time.Time `json:"date"`
	Deps          []string  `json:"deps"` // required projects, ids in the same source
	Distributable bool      `json:"distributable"`
}

// Key identifies a project across sources: "<source>:<project id>".
func (c Candidate) Key() string { return c.Source + ":" + c.ProjectID }

// Source reads versions from one site.
type Source interface {
	// Identify reads a project's identity (no version fields).
	Identify(ctx context.Context, project string) (Candidate, error)
	// Candidates lists the versions for a loader and Minecraft version.
	Candidates(ctx context.Context, project, loader, mc string) ([]Candidate, error)
	// Exact reads one version.
	Exact(ctx context.Context, project, versionID string) (Candidate, error)
}

// ErrSourceUnavailable: the source is not set up (CurseForge without a key).
var ErrSourceUnavailable = errors.New("modres: source unavailable")

// ErrNoCompatible: no release or beta of Project fits the loader and Minecraft version.
type ErrNoCompatible struct{ Project string }

func (e ErrNoCompatible) Error() string {
	return "modres: no compatible version of " + e.Project
}

// Code is the API error code.
func (ErrNoCompatible) Code() string { return "mods_no_compatible_version" }

// ErrDistribution: the author forbids third-party downloads of Project (CurseForge).
type ErrDistribution struct{ Project string }

func (e ErrDistribution) Error() string { return "modres: distribution forbidden for " + e.Project }

// Code is the API error code.
func (ErrDistribution) Code() string { return "mods_distribution_forbidden" }

// Pick chooses the newest release, else the newest beta; never an alpha.
// With allowBeta (the current version is a beta) the newest of both wins.
func Pick(cands []Candidate, allowBeta bool) (Candidate, bool) {
	var best Candidate
	found := false
	better := func(c Candidate) bool {
		if !found {
			return true
		}
		if !allowBeta && c.Type != best.Type {
			return c.Type == "release"
		}
		return c.Date.After(best.Date)
	}
	for _, c := range cands {
		if c.Type != "release" && c.Type != "beta" {
			continue
		}
		if better(c) {
			best, found = c, true
		}
	}
	return best, found
}

// Want is a mod the user asks for; VersionID "" lets Pick choose.
type Want struct {
	Source, Project, VersionID string
}

// Plan is the exact set to install. RequiredBy maps a project key to the
// keys of the projects that require it (entries and dependencies alike).
type Plan struct {
	// Picked holds the version chosen for each Want, in order.
	Picked     []Candidate
	Entries    []Candidate
	Deps       []Candidate
	RequiredBy map[string][]string
}

// Resolve pins the wanted mods and their required dependencies, transitively.
// A dependency always gets its newest compatible version. One already in have
// (kept as it is) or in the plan, from any source with the same slug, is not
// added again.
func Resolve(ctx context.Context, srcs map[string]Source, want []Want, have []Candidate, loader, mc string) (Plan, error) {
	return ResolveWith(ctx, srcs, want, have, nil, loader, mc)
}

// ResolveWith is Resolve, knowing the dependencies already installed. One of
// them from another source, with the same slug, is reused as it is: the same
// mod from Modrinth and CurseForge would be two jars, and a crash. From the
// same source it is resolved again (newest compatible).
func ResolveWith(ctx context.Context, srcs map[string]Source, want []Want, have, installed []Candidate, loader, mc string) (Plan, error) {
	p := Plan{RequiredBy: map[string][]string{}}
	installedSlug := map[string]Candidate{} // lower slug → installed dependency
	for _, c := range installed {
		if c.Slug != "" {
			installedSlug[strings.ToLower(c.Slug)] = c
		}
	}
	byKey := map[string]Candidate{}
	bySlug := map[string]string{} // lower slug → key
	known := func(c Candidate) {
		byKey[c.Key()] = c
		if c.Slug != "" {
			bySlug[strings.ToLower(c.Slug)] = c.Key()
		}
	}
	for _, c := range have {
		known(c)
	}
	entryAt := map[string]int{}
	for _, w := range want {
		src, ok := srcs[w.Source]
		if !ok {
			return Plan{}, ErrSourceUnavailable
		}
		var c Candidate
		if w.VersionID != "" {
			ex, err := src.Exact(ctx, w.Project, w.VersionID)
			if err != nil {
				return Plan{}, err
			}
			c = ex
		} else {
			cands, err := src.Candidates(ctx, w.Project, loader, mc)
			if err != nil {
				return Plan{}, err
			}
			pick, ok := Pick(cands, false)
			if !ok {
				return Plan{}, ErrNoCompatible{Project: w.Project}
			}
			c = pick
		}
		if !c.Distributable {
			return Plan{}, ErrDistribution{Project: c.ProjectID}
		}
		p.Picked = append(p.Picked, c)
		if i, dup := entryAt[c.Key()]; dup {
			if c.Date.After(p.Entries[i].Date) {
				p.Entries[i] = c
				known(c)
			}
			continue
		}
		entryAt[c.Key()] = len(p.Entries)
		p.Entries = append(p.Entries, c)
		known(c)
	}

	queue := append([]Candidate{}, p.Entries...)
	done := map[string]bool{}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if done[c.Key()] {
			continue
		}
		done[c.Key()] = true
		src := srcs[c.Source]
		for _, dep := range c.Deps {
			key := c.Source + ":" + dep
			if _, ok := byKey[key]; !ok {
				if src == nil {
					return Plan{}, ErrSourceUnavailable
				}
				id, err := src.Identify(ctx, dep)
				if err != nil {
					return Plan{}, err
				}
				other, isOther := installedSlug[strings.ToLower(id.Slug)]
				isOther = isOther && id.Slug != "" && other.Source != c.Source
				if k, ok := bySlug[strings.ToLower(id.Slug)]; ok && id.Slug != "" {
					key = k
				} else if isOther {
					key = other.Key()
					known(other)
				} else {
					cands, err := src.Candidates(ctx, dep, loader, mc)
					if err != nil {
						return Plan{}, err
					}
					pick, ok := Pick(cands, false)
					if !ok {
						return Plan{}, ErrNoCompatible{Project: dep}
					}
					if !pick.Distributable {
						return Plan{}, ErrDistribution{Project: pick.ProjectID}
					}
					key = pick.Key()
					p.Deps = append(p.Deps, pick)
					known(pick)
					queue = append(queue, pick)
				}
			}
			if !slices.Contains(p.RequiredBy[key], c.Key()) {
				p.RequiredBy[key] = append(p.RequiredBy[key], c.Key())
			}
		}
	}
	return p, nil
}
