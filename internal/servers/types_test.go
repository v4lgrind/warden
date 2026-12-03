package servers_test

import (
	"testing"

	"warden/internal/servers"
)

func TestCreatePaperSetsType(t *testing.T) {
	e := newEnv(t)
	in := valid()
	in.Type = "paper"
	v, err := e.svc.Create(ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if v.Type != "paper" || c.Spec.Env["TYPE"] != "PAPER" || c.Spec.Env["VERSION"] != "26.3" {
		t.Fatalf("type=%s env TYPE=%s VERSION=%s", v.Type, c.Spec.Env["TYPE"], c.Spec.Env["VERSION"])
	}
}

func TestCreateDefaultsToVanilla(t *testing.T) {
	e := newEnv(t)
	v, err := e.svc.Create(ctx(), valid()) // Type left empty
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if v.Type != "vanilla" || c.Spec.Env["TYPE"] != "VANILLA" {
		t.Fatalf("type=%s TYPE=%s", v.Type, c.Spec.Env["TYPE"])
	}
}

func TestCreateRejectsVersionUnsupportedByType(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ typ, version, field, code string }{
		{"neoforge", "26.3", "version", "version_unknown"}, // only a NeoForge beta exists
		{"fabric", "26.4-pre-3", "version", "version_unknown"},
		{"spigot", "26.3", "type", "type_invalid"},
	} {
		in := valid()
		in.Type, in.Version = c.typ, c.version
		_, err := e.svc.Create(ctx(), in)
		if fe := fieldErr(t, err); fe.Field != c.field || fe.Code != c.code {
			t.Errorf("%s %s: %+v", c.typ, c.version, fe)
		}
	}
	if _, err := e.svc.Get(ctx(), "survie"); err == nil {
		t.Fatal("a rejected create left a row")
	}
	_ = servers.StateOnline
}
