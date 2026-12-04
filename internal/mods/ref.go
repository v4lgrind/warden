// Package mods turns what an admin pastes (a Modrinth or CurseForge link, a
// slug, an id) into the entry the itzg image understands.
package mods

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Ref is a recognised mod reference.
type Ref struct {
	Source  string // "modrinth" | "curseforge"
	Value   string // the form passed to the image (MODRINTH_PROJECTS / CURSEFORGE_FILES entry)
	Slug    string // when known
	Fixed   bool   // a precise version: does not follow Minecraft version changes
	PageURL string // page to link to, when known
}

// ErrRefInvalid: the input is not a reference Warden recognises (code mod_ref_invalid).
var ErrRefInvalid = errors.New("mods: unrecognised mod reference")

const (
	Modrinth   = "modrinth"
	CurseForge = "curseforge"
)

var (
	bareRe    = regexp.MustCompile(`^[A-Za-z0-9_.-]{2,64}$`)
	slugRe    = regexp.MustCompile(`^[a-z0-9_.-]{2,64}$`)
	versionRe = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,64}$`)
	numRe     = regexp.MustCompile(`^[0-9]{1,12}$`)

	modrinthKinds   = map[string]bool{"mod": true, "plugin": true, "datapack": true, "resourcepack": true, "shader": true}
	curseforgeKinds = map[string]bool{"mc-mods": true, "bukkit-plugins": true}
)

// ParseRef recognises a pasted link or identifier. A bare slug or id belongs
// to defaultSource; "curseforge:<slug or id>" always to CurseForge.
func ParseRef(input, defaultSource string) (Ref, error) {
	in := strings.TrimSpace(input)
	if in == "" {
		return Ref{}, ErrRefInvalid
	}
	if rest, ok := strings.CutPrefix(strings.ToLower(in), "curseforge:"); ok {
		return bare(in[len(in)-len(rest):], CurseForge)
	}
	if bareRe.MatchString(in) {
		return bare(in, defaultSource)
	}
	return parseURL(in)
}

func bare(v, source string) (Ref, error) {
	if !bareRe.MatchString(v) {
		return Ref{}, ErrRefInvalid
	}
	r := Ref{Source: source, Value: v}
	if slugRe.MatchString(v) && !numRe.MatchString(v) {
		r.Slug = v
	}
	switch source {
	case Modrinth:
		r.PageURL = "https://modrinth.com/project/" + v
	case CurseForge:
	default:
		return Ref{}, ErrRefInvalid
	}
	return r, nil
}

func parseURL(in string) (Ref, error) {
	if !strings.Contains(in, "://") {
		in = "https://" + in
	}
	u, err := url.Parse(in)
	if err != nil || u.User != nil || u.Port() != "" {
		return Ref{}, ErrRefInvalid
	}
	if s := strings.ToLower(u.Scheme); s != "https" && s != "http" {
		return Ref{}, ErrRefInvalid
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "modrinth.com":
		return modrinthURL(parts)
	case "curseforge.com":
		return curseforgeURL(parts)
	}
	return Ref{}, ErrRefInvalid
}

// modrinthURL: /<kind>/<slug> or /<kind>/<slug>/version/<id or number>.
func modrinthURL(p []string) (Ref, error) {
	if len(p) != 2 && len(p) != 4 {
		return Ref{}, ErrRefInvalid
	}
	kind, slug := strings.ToLower(p[0]), strings.ToLower(p[1])
	if !modrinthKinds[kind] || !slugRe.MatchString(slug) {
		return Ref{}, ErrRefInvalid
	}
	r := Ref{Source: Modrinth, Value: slug, Slug: slug, PageURL: "https://modrinth.com/" + kind + "/" + slug}
	if len(p) == 4 {
		if strings.ToLower(p[2]) != "version" || !versionRe.MatchString(p[3]) {
			return Ref{}, ErrRefInvalid
		}
		r.Value, r.Fixed = slug+":"+p[3], true
	}
	return r, nil
}

// curseforgeURL: /minecraft/<kind>/<slug> or /minecraft/<kind>/<slug>/files/<id>.
func curseforgeURL(p []string) (Ref, error) {
	if (len(p) != 3 && len(p) != 5) || strings.ToLower(p[0]) != "minecraft" {
		return Ref{}, ErrRefInvalid
	}
	kind, slug := strings.ToLower(p[1]), strings.ToLower(p[2])
	if !curseforgeKinds[kind] || !slugRe.MatchString(slug) {
		return Ref{}, ErrRefInvalid
	}
	page := "https://www.curseforge.com/minecraft/" + kind + "/" + slug
	r := Ref{Source: CurseForge, Value: page, Slug: slug, PageURL: page}
	if len(p) == 5 {
		if strings.ToLower(p[3]) != "files" || !numRe.MatchString(p[4]) {
			return Ref{}, ErrRefInvalid
		}
		r.Value, r.Fixed = slug+":"+p[4], true
	}
	return r, nil
}
