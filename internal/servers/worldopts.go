package servers

import (
	"slices"
	"sort"

	"warden/internal/mcconfig"
)

// WorldOptions are the server.properties keys the creation form sets: they
// shape the world generated at the first start and are fixed afterwards.
var WorldOptions = []string{"hardcore", "level-seed", "level-type", "generate-structures"}

// worldProperties validates the creation's world options against the
// version's schema. nil when there are none.
func worldProperties(version string, world map[string]string) (*mcconfig.Properties, error) {
	if len(world) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(world))
	for k := range world {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := mcconfig.Schema(version)
	p, err := mcconfig.ParseProperties(nil)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		i := slices.IndexFunc(fields, func(f mcconfig.Field) bool { return f.Key == k })
		if !slices.Contains(WorldOptions, k) || i < 0 {
			return nil, FieldError{"world." + k, "config.not_allowed"}
		}
		v := world[k]
		if k == "level-type" {
			v = mcconfig.WorldType(version, v)
		}
		if err := mcconfig.Validate(fields[i], v); err != nil {
			return nil, FieldError{"world." + k, err.Error()}
		}
		p.Set(k, v)
	}
	return p, nil
}

// writeWorldOptions seeds server.properties before the first start; the image
// and Minecraft keep these values and fill in the rest.
func (s *Service) writeWorldOptions(id string, p *mcconfig.Properties) error {
	root, err := s.dataRoot(id)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return mcconfig.WriteFileAtomic(root, "server.properties", p.Bytes())
}
