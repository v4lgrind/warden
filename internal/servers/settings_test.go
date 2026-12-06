package servers_test

import (
	"slices"
	"testing"
	"warden/internal/docker"

	"warden/internal/servers"
)

func ptr[T any](v T) *T { return &v }

func TestStartStopSetDesiredState(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	if v := e.state(t, "survie"); v.DesiredState != "running" || !v.Autostart {
		t.Fatalf("after create: %q autostart=%v", v.DesiredState, v.Autostart)
	}
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.DesiredState != "stopped" {
		t.Fatalf("after stop: %q", v.DesiredState)
	}
	_, _ = e.svc.DB.Exec(`UPDATE servers SET crash_attempts = 2 WHERE id = 'survie'`)
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	if v.DesiredState != "running" || v.CrashAttempts != 0 {
		t.Fatalf("after start: %q attempts=%d", v.DesiredState, v.CrashAttempts)
	}
}

func TestCreateAvoidsForeignPorts(t *testing.T) {
	e := newEnv(t)
	e.eng.SetForeignPorts(map[int]bool{25565: true})
	_, port, err := e.svc.Defaults(ctx())
	if err != nil || port != 25566 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	if fe := fieldErr(t, func() error { _, err := e.svc.Create(ctx(), valid()); return err }()); fe.Field != "port" || fe.Code != "port_taken" {
		t.Fatalf("%+v", fe)
	}
}

// A container labelled warden.managed but unknown to this database (another
// Warden, a leftover) holds its port, stopped or running.
func TestCreateAvoidsPortsOfOtherWardens(t *testing.T) {
	e := newEnv(t)
	for name, port := range map[string]int{"warden-ghost": 25565, "warden-ghost-stopped": 25566} {
		spec := docker.ContainerSpec{Name: name, Image: "x", HostPort: port, ContainerPort: 25565,
			Labels: map[string]string{"warden.managed": "true"}}
		if err := e.eng.Create(ctx(), spec); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.eng.Start(ctx(), "warden-ghost"); err != nil {
		t.Fatal(err)
	}
	_, port, err := e.svc.Defaults(ctx())
	if err != nil || port != 25567 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	if fe := fieldErr(t, func() error { _, err := e.svc.Create(ctx(), valid()); return err }()); fe.Field != "port" || fe.Code != "port_taken" {
		t.Fatalf("%+v", fe)
	}
	// The next server takes the next free port.
	in := valid()
	in.Port = 0
	v, err := e.svc.Create(ctx(), in)
	if err != nil || v.Port != 25567 {
		t.Fatalf("v=%+v err=%v", v, err)
	}
}

func TestUpdateSettingsMemoryRecreatesOnNextStart(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	v, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{MemoryMB: ptr(4096)})
	if err != nil || v.MemoryMB != 4096 {
		t.Fatalf("v=%+v err=%v", v, err)
	}
	e.eng.Calls = nil
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	ri, ci := slices.Index(e.eng.Calls, "remove warden-survie"), slices.Index(e.eng.Calls, "create warden-survie")
	if ri < 0 || ci < ri {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MEMORY"] != "4096M" {
		t.Fatalf("env = %v", c.Spec.Env)
	}
	// Only once: the next start reuses the container.
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	e.eng.Calls = nil
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	if slices.Contains(e.eng.Calls, "remove warden-survie") {
		t.Fatalf("recreated twice: %v", e.eng.Calls)
	}
}

func TestUpdateSettingsMemoryWhileRunningIsPending(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	v, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{MemoryMB: ptr(3072)})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.PendingChanges, []string{"warden.memory"}) {
		t.Fatalf("pending = %v", v.PendingChanges)
	}
}

func TestUpdateSettingsRename(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	v, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{Name: ptr("  Survie des potes "), Autostart: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "survie" || v.Name != "Survie des potes" || v.Autostart {
		t.Fatalf("%+v", v.Server)
	}
	if _, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{Name: ptr(" ")}); fieldErr(t, err).Code != "name_required" {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateSettings(ctx(), "survie", servers.SettingsInput{MemoryMB: ptr(10)}); fieldErr(t, err).Code != "memory_invalid" {
		t.Fatal(err)
	}
}

func TestUpdateSettingsNameTaken(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	in := valid()
	in.Name, in.Port = "Créatif", 25566
	_, _ = e.svc.Create(ctx(), in)
	e.svc.Wait()
	_, err := e.svc.UpdateSettings(ctx(), "creatif", servers.SettingsInput{Name: ptr("Survie")})
	if fe := fieldErr(t, err); fe.Field != "name" || fe.Code != "name_taken" {
		t.Fatalf("%+v", fe)
	}
}

func autostartInput(on *bool) servers.SettingsInput { return servers.SettingsInput{Autostart: on} }
