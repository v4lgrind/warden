package mcconfig

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Field describes one server.properties key for the form.
type Field struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"` // bool, int, string, enum
	Default  string   `json:"default"`
	Category string   `json:"category"`
	Advanced bool     `json:"advanced"`
	Min      *int64   `json:"min,omitempty"`
	Max      *int64   `json:"max,omitempty"`
	Values   []string `json:"values,omitempty"`
	// Worldgen keys only affect worlds created after the change.
	Worldgen bool `json:"worldgen,omitempty"`
	// Managed keys are set by Warden and the image (ports, RCON): read-only.
	Managed bool `json:"managed,omitempty"`
	// Secret values are never sent to the browser.
	Secret     bool   `json:"secret,omitempty"`
	MinVersion string `json:"minVersion,omitempty"`
}

//go:embed serverprops.json
var serverPropsJSON []byte

var allFields = func() []Field {
	var fs []Field
	if err := json.Unmarshal(serverPropsJSON, &fs); err != nil {
		panic("mcconfig: bad serverprops.json: " + err.Error())
	}
	return fs
}()

// Schema returns the server.properties fields that exist in mcVersion.
func Schema(mcVersion string) []Field {
	out := make([]Field, 0, len(allFields))
	for _, f := range allFields {
		if f.MinVersion == "" || CompareVersions(mcVersion, f.MinVersion) >= 0 {
			out = append(out, f)
		}
	}
	return out
}

// ValueError is a rejected value, with a stable code for the UI.
type ValueError struct{ Code string }

func (e *ValueError) Error() string { return e.Code }

// Validate checks a value against its field.
func Validate(f Field, value string) error {
	if f.Managed {
		return &ValueError{"config.managed"}
	}
	switch f.Type {
	case "bool":
		if value != "true" && value != "false" {
			return &ValueError{"config.not_allowed"}
		}
	case "enum":
		if !slices.Contains(f.Values, value) {
			return &ValueError{"config.not_allowed"}
		}
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return &ValueError{"config.not_a_number"}
		}
		if (f.Min != nil && n < *f.Min) || (f.Max != nil && n > *f.Max) {
			return &ValueError{"config.out_of_range"}
		}
	}
	return nil
}

// CompareVersions orders Minecraft versions, old (1.21.11) and year-based
// (26.3) alike. Year-based versions sort after every 1.x version.
func CompareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := range max(len(pa), len(pb)) {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v, _, _ = strings.Cut(v, "-") // drop -pre, -rc suffixes
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}
