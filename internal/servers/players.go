package servers

import (
	"regexp"
	"strconv"
	"strings"
)

// Players is who is connected to a server.
type Players struct {
	Online int      `json:"online"`
	Max    int      `json:"max"`
	Names  []string `json:"names,omitempty"`
}

var (
	sectionCode = regexp.MustCompile(`§.`)
	listLine    = regexp.MustCompile(`There are (\d+) of a max(?: of)? (\d+) players online:?\s*(.*)`)
)

// ParseList reads the output of the vanilla "list" command.
func ParseList(out string) (Players, bool) {
	m := listLine.FindStringSubmatch(sectionCode.ReplaceAllString(out, ""))
	if m == nil {
		return Players{}, false
	}
	p := Players{}
	p.Online, _ = strconv.Atoi(m[1])
	p.Max, _ = strconv.Atoi(m[2])
	for _, n := range strings.Split(strings.TrimSpace(m[3]), ",") {
		if n = strings.TrimSpace(n); n != "" {
			p.Names = append(p.Names, n)
		}
	}
	return p, true
}
