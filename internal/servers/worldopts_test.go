package servers

import "testing"

// Before 1.19 Minecraft takes "minecraft:flat" for an unknown type and makes a
// normal world: the creation form's choice must be written in its old name.
func TestWorldTypeNamesBefore119(t *testing.T) {
	for _, c := range []struct{ version, choice, want string }{
		{"1.18.2", "minecraft:flat", "flat"},
		{"1.16.5", "minecraft:large_biomes", "largeBiomes"},
		{"1.19", "minecraft:flat", "minecraft:flat"},
		{"26.4", "minecraft:single_biome_surface", "minecraft:single_biome_surface"},
	} {
		p, err := worldProperties(c.version, map[string]string{"level-type": c.choice})
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := p.Get("level-type"); v != c.want {
			t.Errorf("%s %s written as %q, want %q", c.version, c.choice, v, c.want)
		}
	}
	if _, err := worldProperties("1.18.2", map[string]string{"level-type": "minecraft:single_biome_surface"}); err == nil {
		t.Error("1.18.2 has no single biome type: it should be refused")
	}
}
