package servers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withWorld makes the world folder exist, as after the first start.
func (e *env) withWorld(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "level.dat"), []byte("nbt"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConfigReportsWhetherTheWorldExists(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	c, _ := e.svc.GetConfig(ctx(), "survie")
	if c.WorldExists {
		t.Fatal("worldExists before the world was generated")
	}
	e.withWorld(t, "world")
	c, _ = e.svc.GetConfig(ctx(), "survie")
	if !c.WorldExists {
		t.Fatal("worldExists = false with world/level.dat present")
	}
}

func TestWorldgenKeysFixedOnceTheWorldExists(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	e.withWorld(t, "world")
	for _, k := range []string{"hardcore", "level-seed", "level-type", "generate-structures", "generator-settings", "initial-enabled-packs", "initial-disabled-packs"} {
		v := map[string]string{"hardcore": "true", "level-type": "minecraft:flat", "generate-structures": "false"}[k]
		_, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{k: v})
		if fe := fieldErr(t, err); fe.Field != "props."+k || fe.Code != "config.world_fixed" {
			t.Fatalf("%s: %+v", k, fe)
		}
	}
	if b := mustRead(t, e.propsPath()); !strings.Contains(string(b), "hardcore=false") {
		t.Fatal("server.properties changed by a refused update")
	}
}

func TestLevelNameStaysEditableAndOpensTheNextWorld(t *testing.T) {
	e := createdServer(t)
	e.withRealProperties(t)
	e.withWorld(t, "world")
	// A new folder name: the world does not exist yet, so its options apply.
	c, err := e.svc.UpdateConfig(ctx(), "survie", map[string]string{"level-name": "monde2", "hardcore": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if c.WorldExists || c.Values["hardcore"] != "true" {
		t.Fatalf("worldExists=%v hardcore=%q", c.WorldExists, c.Values["hardcore"])
	}
}

func TestCreateWritesWorldOptionsBeforeTheFirstStart(t *testing.T) {
	e := newEnv(t)
	in := valid()
	in.World = map[string]string{"hardcore": "true", "level-seed": "12345", "level-type": "minecraft:amplified", "generate-structures": "false"}
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	b := string(mustRead(t, e.propsPath()))
	for _, want := range []string{"hardcore=true", "level-seed=12345", "level-type=minecraft\\:amplified", "generate-structures=false"} {
		if !strings.Contains(b, want) {
			t.Fatalf("server.properties lacks %q:\n%s", want, b)
		}
	}
}

func TestCreateRefusesBadWorldOptions(t *testing.T) {
	cases := map[string]map[string]string{
		"world.level-type": {"level-type": "minecraft:moon"},
		"world.hardcore":   {"hardcore": "oui"},
		"world.difficulty": {"difficulty": "hard"}, // not a world option
	}
	for field, world := range cases {
		e := newEnv(t)
		in := valid()
		in.World = world
		_, err := e.svc.Create(ctx(), in)
		if fe := fieldErr(t, err); fe.Field != field {
			t.Fatalf("%v: %+v", world, fe)
		}
		if _, err := os.Stat(e.propsPath()); !os.IsNotExist(err) {
			t.Fatalf("%v: server.properties written for a refused creation", world)
		}
	}
}
