// Package imagelog recognises, in the end of a container log, the failures
// that come from what the image was asked to download, so Warden can say
// what is wrong instead of relaunching a server that cannot start.
//
// Every pattern here comes from a log recorded on a real container
// (testdata/, see its README); none is guessed.
package imagelog

import (
	"regexp"
	"strings"

	"warden/internal/console"
)

// Failure codes.
const (
	ProjectNotFound     = "project_not_found"
	NoCompatibleVersion = "no_compatible_version"
	MissingDependency   = "missing_dependency"
)

// Failure is a recognised download or mod-loading failure.
type Failure struct {
	Code    string `json:"code"`
	Subject string `json:"subject"`         // the mod concerned, when readable
	Needs   string `json:"needs,omitempty"` // missing_dependency: what it needs
}

var patterns = []struct {
	code string
	re   *regexp.Regexp
	fill func(m []string) Failure
}{
	{NoCompatibleVersion, regexp.MustCompile(`No files are available for the project '([^']+)'`),
		func(m []string) Failure { return Failure{Subject: m[1]} }},
	{ProjectNotFound, regexp.MustCompile(`Project\(s\) could not be located: \[([^\]]*)\]`),
		func(m []string) Failure { return Failure{Subject: m[1]} }},
	{MissingDependency, regexp.MustCompile(`Mod '([^']+)' \([^)]*\) \S+ requires .* of ([^,]+), which is missing!`),
		func(m []string) Failure { return Failure{Subject: m[1], Needs: strings.TrimSpace(m[2])} }},
}

// Classify looks for a known failure in the log lines (ANSI codes allowed).
func Classify(lines []string) (Failure, bool) {
	for _, l := range lines {
		l = console.Clean(l)
		for _, p := range patterns {
			if m := p.re.FindStringSubmatch(l); m != nil {
				f := p.fill(m)
				f.Code = p.code
				return f, true
			}
		}
	}
	return Failure{}, false
}
