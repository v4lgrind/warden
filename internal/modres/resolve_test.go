package modres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"warden/internal/modres"
)

var day0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func ver(project, id, typ string, age int, deps ...string) modres.Candidate {
	return modres.Candidate{Source: "modrinth", ProjectID: project, Slug: project, Title: project, VersionID: id, Label: id,
		Type: typ, FileName: id + ".jar", Date: day0.AddDate(0, 0, -age), Deps: deps, Distributable: true}
}

// fakeSource answers from memory: versions by project id (newest first).
type fakeSource struct {
	name     string
	versions map[string][]modres.Candidate
	slugs    map[string]string // slug → project id
	calls    int
}

func (f *fakeSource) id(project string) string {
	if id, ok := f.slugs[project]; ok {
		return id
	}
	return project
}

func (f *fakeSource) Identify(_ context.Context, project string) (modres.Candidate, error) {
	f.calls++
	vs, ok := f.versions[f.id(project)]
	if !ok {
		return modres.Candidate{}, modres.ErrNoCompatible{Project: project}
	}
	c := vs[0]
	c.VersionID, c.Label, c.Type, c.FileName, c.Deps = "", "", "", "", nil
	return c, nil
}

func (f *fakeSource) Candidates(_ context.Context, project, _, _ string) ([]modres.Candidate, error) {
	f.calls++
	out := []modres.Candidate{}
	for _, c := range f.versions[f.id(project)] {
		if c.VersionID != "" {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeSource) Exact(_ context.Context, project, versionID string) (modres.Candidate, error) {
	f.calls++
	for _, c := range f.versions[f.id(project)] {
		if c.VersionID == versionID {
			return c, nil
		}
	}
	return modres.Candidate{}, modres.ErrNoCompatible{Project: project}
}

func source(name string, cands ...modres.Candidate) *fakeSource {
	f := &fakeSource{name: name, versions: map[string][]modres.Candidate{}, slugs: map[string]string{}}
	for _, c := range cands {
		c.Source = name
		f.versions[c.ProjectID] = append(f.versions[c.ProjectID], c)
		f.slugs[c.Slug] = c.ProjectID
	}
	return f
}

func resolve(t *testing.T, srcs map[string]modres.Source, want []modres.Want, have ...modres.Candidate) modres.Plan {
	t.Helper()
	p, err := modres.Resolve(context.Background(), srcs, want, have, "fabric", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(cs []modres.Candidate) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.VersionID)
	}
	return out
}

func TestPickPrefersRelease(t *testing.T) {
	c, ok := modres.Pick([]modres.Candidate{ver("a", "b2", "beta", 0), ver("a", "r1", "release", 5), ver("a", "r0", "release", 9)}, false)
	if !ok || c.VersionID != "r1" {
		t.Fatalf("pick = %+v %v", c, ok)
	}
	// Order does not matter: the newest date wins.
	c, _ = modres.Pick([]modres.Candidate{ver("a", "r0", "release", 9), ver("a", "r1", "release", 5)}, false)
	if c.VersionID != "r1" {
		t.Fatalf("pick = %s", c.VersionID)
	}
}

func TestPickBetaOnlyWhenNoRelease(t *testing.T) {
	c, ok := modres.Pick([]modres.Candidate{ver("a", "al", "alpha", 0), ver("a", "b1", "beta", 3), ver("a", "b0", "beta", 6)}, false)
	if !ok || c.VersionID != "b1" {
		t.Fatalf("pick = %+v %v", c, ok)
	}
	// A beta already in use accepts a newer beta.
	c, _ = modres.Pick([]modres.Candidate{ver("a", "b2", "beta", 0), ver("a", "r1", "release", 5)}, true)
	if c.VersionID != "b2" {
		t.Fatalf("allowBeta pick = %s", c.VersionID)
	}
}

func TestPickNeverAlpha(t *testing.T) {
	if c, ok := modres.Pick([]modres.Candidate{ver("a", "al", "alpha", 0)}, true); ok {
		t.Fatalf("alpha picked: %+v", c)
	}
	if _, ok := modres.Pick(nil, false); ok {
		t.Fatal("nothing to pick")
	}
}

func TestResolveTransitiveDeps(t *testing.T) {
	m := source("modrinth", ver("A", "a1", "release", 0, "B"), ver("B", "b1", "release", 0, "C"), ver("C", "c1", "release", 0))
	p := resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{{Source: "modrinth", Project: "A"}})
	if !slices.Equal(ids(p.Entries), []string{"a1"}) || !slices.Equal(ids(p.Deps), []string{"b1", "c1"}) {
		t.Fatalf("plan = %v %v", ids(p.Entries), ids(p.Deps))
	}
	if !slices.Equal(p.RequiredBy["modrinth:B"], []string{"modrinth:A"}) || !slices.Equal(p.RequiredBy["modrinth:C"], []string{"modrinth:B"}) {
		t.Fatalf("requiredBy = %v", p.RequiredBy)
	}
}

func TestResolveDedupesSharedDep(t *testing.T) {
	m := source("modrinth", ver("A", "a1", "release", 0, "C"), ver("B", "b1", "release", 0, "C"), ver("C", "c1", "release", 0))
	p := resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{{Source: "modrinth", Project: "A"}, {Source: "modrinth", Project: "B"}})
	if !slices.Equal(ids(p.Deps), []string{"c1"}) || !slices.Equal(p.RequiredBy["modrinth:C"], []string{"modrinth:A", "modrinth:B"}) {
		t.Fatalf("plan = %v %v", ids(p.Deps), p.RequiredBy)
	}
	// A dependency the server already has as an entry is not added again.
	p = resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{{Source: "modrinth", Project: "A"}}, ver("C", "c0", "release", 9))
	if len(p.Deps) != 0 || !slices.Equal(p.RequiredBy["modrinth:C"], []string{"modrinth:A"}) {
		t.Fatalf("with have = %v %v", ids(p.Deps), p.RequiredBy)
	}
}

func TestResolveNewestWinsOnConflict(t *testing.T) {
	m := source("modrinth", ver("A", "a2", "release", 0), ver("A", "a1", "release", 5))
	p := resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{
		{Source: "modrinth", Project: "A", VersionID: "a1"}, {Source: "modrinth", Project: "A", VersionID: "a2"}})
	if !slices.Equal(ids(p.Entries), []string{"a2"}) || !slices.Equal(ids(p.Picked), []string{"a1", "a2"}) {
		t.Fatalf("entries = %v, picked = %v", ids(p.Entries), ids(p.Picked))
	}
}

func TestResolveNoCompatible(t *testing.T) {
	m := source("modrinth", ver("A", "a1", "release", 0, "B"), ver("B", "b-al", "alpha", 0), ver("X", "x-al", "alpha", 0))
	srcs := map[string]modres.Source{"modrinth": m}
	for _, want := range []string{"X", "A"} {
		_, err := modres.Resolve(context.Background(), srcs, []modres.Want{{Source: "modrinth", Project: want}}, nil, "fabric", "26.3")
		var nc modres.ErrNoCompatible
		if !errors.As(err, &nc) || nc.Code() != "mods_no_compatible_version" {
			t.Fatalf("%s: err = %v", want, err)
		}
		if want == "A" && nc.Project != "B" {
			t.Fatalf("dependency without version: project = %q", nc.Project)
		}
	}
}

func TestResolveDependencyCycle(t *testing.T) {
	m := source("modrinth", ver("A", "a1", "release", 0, "B"), ver("B", "b1", "release", 0, "A"))
	p := resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{{Source: "modrinth", Project: "A"}})
	if !slices.Equal(ids(p.Entries), []string{"a1"}) || !slices.Equal(ids(p.Deps), []string{"b1"}) || m.calls > 10 {
		t.Fatalf("plan = %v %v (calls %d)", ids(p.Entries), ids(p.Deps), m.calls)
	}
}

func TestResolveCrossSourceDedupBySlug(t *testing.T) {
	mr := source("modrinth", ver("P7dR8mSH", "fapi-mr", "release", 0))
	mr.versions["P7dR8mSH"][0].Slug = "fabric-api"
	mr.slugs["fabric-api"] = "P7dR8mSH"
	way := ver("245755", "10031505", "release", 0, "306612")
	way.Slug = "waystones"
	fapi := ver("306612", "fapi-cf", "release", 0)
	fapi.Slug = "fabric-api"
	cf := source("curseforge", way, fapi)
	srcs := map[string]modres.Source{"modrinth": mr, "curseforge": cf}
	p := resolve(t, srcs, []modres.Want{{Source: "modrinth", Project: "fabric-api"}, {Source: "curseforge", Project: "245755"}})
	if len(p.Deps) != 0 || !slices.Equal(p.RequiredBy["modrinth:P7dR8mSH"], []string{"curseforge:245755"}) {
		t.Fatalf("plan = %v %v", ids(p.Deps), p.RequiredBy)
	}
	// Same when the Modrinth copy is already on the server.
	have := mr.versions["P7dR8mSH"][0]
	p = resolve(t, srcs, []modres.Want{{Source: "curseforge", Project: "245755"}}, have)
	if len(p.Deps) != 0 || len(p.Entries) != 1 {
		t.Fatalf("with have = %v %v", ids(p.Entries), ids(p.Deps))
	}
}

func TestResolveDepAlwaysNewest(t *testing.T) {
	// The wanted mod is pinned to an old version; its dependency is still the newest compatible one.
	m := source("modrinth", ver("A", "a2", "release", 0, "B"), ver("A", "a1", "release", 30, "B"),
		ver("B", "b-beta", "beta", 0), ver("B", "b3", "release", 1), ver("B", "b1", "release", 40))
	p := resolve(t, map[string]modres.Source{"modrinth": m}, []modres.Want{{Source: "modrinth", Project: "A", VersionID: "a1"}})
	if !slices.Equal(ids(p.Entries), []string{"a1"}) || !slices.Equal(ids(p.Deps), []string{"b3"}) {
		t.Fatalf("plan = %v %v", ids(p.Entries), ids(p.Deps))
	}
}

func TestResolveDistributionForbidden(t *testing.T) {
	locked := ver("123", "f1", "release", 0)
	locked.Distributable = false
	cf := source("curseforge", locked, ver("200", "g1", "release", 0, "123"))
	srcs := map[string]modres.Source{"curseforge": cf}
	for _, want := range []string{"123", "200"} {
		_, err := modres.Resolve(context.Background(), srcs, []modres.Want{{Source: "curseforge", Project: want}}, nil, "fabric", "26.3")
		var df modres.ErrDistribution
		if !errors.As(err, &df) || df.Code() != "mods_distribution_forbidden" || df.Project != "123" {
			t.Fatalf("%s: err = %v", want, err)
		}
	}
}

func TestResolveUnknownSource(t *testing.T) {
	_, err := modres.Resolve(context.Background(), map[string]modres.Source{}, []modres.Want{{Source: "curseforge", Project: "1"}}, nil, "fabric", "26.3")
	if !errors.Is(err, modres.ErrSourceUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// A dependency already installed from another source (a dependency row, not
// kept in have) is reused: two Fabric API jars crash the server.
func TestResolveReusesInstalledDepFromOtherSource(t *testing.T) {
	mr := source("modrinth", ver("P7dR8mSH", "fapi-mr-new", "release", 0), ver("P7dR8mSH", "fapi-mr-old", "release", 9),
		ver("lith", "lith-1", "release", 0, "P7dR8mSH"))
	mr.versions["P7dR8mSH"][0].Slug = "fabric-api"
	mr.versions["P7dR8mSH"][1].Slug = "fabric-api"
	way := ver("245755", "10031505", "release", 0, "306612")
	way.Slug = "waystones"
	fapi := ver("306612", "fapi-cf", "release", 0)
	fapi.Slug = "fabric-api"
	cf := source("curseforge", way, fapi)
	srcs := map[string]modres.Source{"modrinth": mr, "curseforge": cf}
	installed := []modres.Candidate{mr.versions["P7dR8mSH"][1]}
	p, err := modres.ResolveWith(context.Background(), srcs, []modres.Want{{Source: "curseforge", Project: "245755"}}, nil, installed, "fabric", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Deps) != 0 || !slices.Equal(p.RequiredBy["modrinth:P7dR8mSH"], []string{"curseforge:245755"}) {
		t.Fatalf("plan = %v %v", ids(p.Deps), p.RequiredBy)
	}
	// From the same source, an installed dependency is still re-resolved (newest).
	p, err = modres.ResolveWith(context.Background(), srcs, []modres.Want{{Source: "modrinth", Project: "lith"}}, nil, installed, "fabric", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(p.Deps); !slices.Equal(got, []string{"fapi-mr-new"}) {
		t.Fatalf("deps = %v", got)
	}
}
