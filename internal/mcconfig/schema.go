package mcconfig

import (
	_ "embed"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Field describes one server.properties key for the form.
type Field struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"` // bool, int, number, string, enum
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
	// Replaces is the key a Paper setting had before: while the old one is on
	// disk, it is the one Paper reads.
	Replaces string `json:"replaces,omitempty"`
}

//go:embed serverprops.json
var serverPropsJSON []byte

//go:embed papersettings.json
var paperSettingsJSON []byte

func mustFields(name string, b []byte) []Field {
	var fs []Field
	if err := json.Unmarshal(b, &fs); err != nil {
		panic("mcconfig: bad " + name + ": " + err.Error())
	}
	return fs
}

var (
	allFields   = mustFields("serverprops.json", serverPropsJSON)
	paperFields = mustFields("papersettings.json", paperSettingsJSON)
)

// PaperSchema returns the main Paper, Spigot and Bukkit settings. Each key is
// "<file>:<dotted.yaml.path>", e.g. "bukkit.yml:spawn-limits.monsters". Paper
// 26.4 merged bukkit.yml and spigot.yml into its own files: a setting that moved
// is listed under both keys, the new one naming the key it Replaces.
func PaperSchema() []Field { return slices.Clone(paperFields) }

// SplitPaperKey splits a Paper setting key into its file and YAML path.
func SplitPaperKey(key string) (string, []string) {
	file, path, _ := strings.Cut(key, ":")
	return file, strings.Split(path, ".")
}

// oldWorldTypes are the names Minecraft gave the world types before 1.19. It
// takes any other name for a normal world.
var oldWorldTypes = map[string]string{
	"minecraft:normal": "default", "minecraft:flat": "flat",
	"minecraft:large_biomes": "largeBiomes", "minecraft:amplified": "amplified",
}

// WorldType returns the name mcVersion gives to a level-type of the schema.
func WorldType(mcVersion, value string) string {
	if old, ok := oldWorldTypes[value]; ok && CompareVersions(mcVersion, "1.19") < 0 {
		return old
	}
	return value
}

// Schema returns the server.properties fields that exist in mcVersion.
func Schema(mcVersion string) []Field {
	out := make([]Field, 0, len(allFields))
	for _, f := range allFields {
		if f.Key == "level-type" && CompareVersions(mcVersion, "1.19") < 0 {
			f.Default, f.Values = "default", []string{"default", "flat", "largeBiomes", "amplified"}
		}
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
	case "number":
		x, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return &ValueError{"config.not_a_number"}
		}
		if (f.Min != nil && x < float64(*f.Min)) || (f.Max != nil && x > float64(*f.Max)) {
			return &ValueError{"config.out_of_range"}
		}
	case "int":
		n, err := strconv.ParseInt(value, 10, 64)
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
