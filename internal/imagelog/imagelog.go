// Package imagelog recognises, in the end of a container log, the failures
// that come from what the image was asked to download, so Warden can say
// what is wrong instead of relaunching a server that cannot start.
//
// Warden decides that the image failed from the exit before Minecraft started,
// not from this text: a message that changes only loses the detail. Every
// pattern here comes from a real log (testdata/, see its README).
package imagelog

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"warden/internal/console"
)

// Failure codes.
const (
	ProjectNotFound     = "project_not_found"
	NoCompatibleVersion = "no_compatible_version"
	MissingDependency   = "missing_dependency"
	// ManualDownloadNeeded: CurseForge files whose authors forbid other
	// programs to download them; Files lists them.
	ManualDownloadNeeded = "manual_download_needed"
	// DownloadFailed: files the download site refused until the retries ran
	// out (a CurseForge file whose author forbids other programs gets a 403);
	// Files lists them, without a page.
	DownloadFailed = "download_failed"
	// SetupFailed: the container stopped before Minecraft started, with no
	// message recognised (Warden's supervisor decides it, not this package).
	SetupFailed = "setup_failed"
)

// Failure is a recognised download or mod-loading failure.
type Failure struct {
	Code    string `json:"code"`
	Subject string `json:"subject"`         // the mod concerned, when readable
	Needs   string `json:"needs,omitempty"` // missing_dependency: what it needs
	Files   []File `json:"files,omitempty"` // manual_download_needed
}

// File is a file to download by hand from its CurseForge page.
type File struct {
	Mod  string `json:"mod"`
	File string `json:"file"`
	URL  string `json:"url"`
}

var (
	// mc-image-helper, one warning per file (modpack and CURSEFORGE_FILES wording).
	manualWarning = regexp.MustCompile(`The authors of the mod '(.+?)' have disallowed (?:project distribution|automated downloads)\. ` +
		`Manually download the file '(.+?)' from (https?://\S+)`)
	columns = regexp.MustCompile(`\s{2,}`)
	// The final error's cause, in mc-image-helper's stack trace, then its retry warnings.
	failedRequest = regexp.MustCompile(`^Caused by: FailedRequestException\(uri=(\S+?), statusCode=\d+`)
	retryWarning  = regexp.MustCompile(`Retry #\d+ download of (.+?) @ (.+?):`)
)

// failedDownloads reads the files whose download failed for good.
func failedDownloads(lines []string) []File {
	var files []File
	for _, l := range lines {
		m := failedRequest.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		name := path.Base(m[1])
		if u, err := url.PathUnescape(name); err == nil {
			name = u
		}
		if slices.ContainsFunc(files, func(f File) bool { return f.File == name }) {
			continue
		}
		// Only a file the image retried is a download of the pack's: an
		// API's or a loader's failed request names no file.
		for _, r := range lines {
			if w := retryWarning.FindStringSubmatch(r); w != nil && w[1] == name {
				files = append(files, File{Mod: w[2], File: name})
				break
			}
		}
	}
	return files
}

// manualDownloads reads the files a CurseForge install could not download:
// the summary table when present (exact file name and download page),
// otherwise the per-file warnings.
func manualDownloads(lines []string) []File {
	var warned, table []File
	inTable := false
	for _, l := range lines {
		if m := manualWarning.FindStringSubmatch(l); m != nil {
			warned = append(warned, File{Mod: m[1], File: m[2], URL: strings.TrimSuffix(m[3], ".")})
			continue
		}
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "Mod ") && strings.HasSuffix(t, "Download page"):
			inTable, table = true, nil
		case inTable && strings.HasPrefix(t, "="):
		case inTable:
			cells := columns.Split(t, -1)
			if len(cells) != 4 || !strings.HasPrefix(cells[3], "http") {
				inTable = false
				continue
			}
			table = append(table, File{Mod: cells[0], File: cells[2], URL: cells[3]})
		}
	}
	if len(table) == 0 {
		return warned
	}
	// The table cuts long mod names ("Fix Experience Bug (..."): the warning has them whole.
	for i, f := range table {
		if prefix, cut := strings.CutSuffix(f.Mod, "..."); cut {
			for _, w := range warned {
				if strings.HasPrefix(w.Mod, prefix) {
					table[i].Mod = w.Mod
					break
				}
			}
		}
	}
	return table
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
	clean := make([]string, len(lines))
	for i, l := range lines {
		clean[i] = console.Clean(l)
	}
	if files := manualDownloads(clean); len(files) > 0 {
		return Failure{Code: ManualDownloadNeeded, Subject: files[0].Mod, Files: files}, true
	}
	if files := failedDownloads(clean); len(files) > 0 {
		return Failure{Code: DownloadFailed, Subject: files[0].Mod, Files: files}, true
	}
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
