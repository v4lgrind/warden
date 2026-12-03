package servers_test

import (
	"strings"
	"testing"
	"time"

	"warden/internal/docker"
	"warden/internal/servers"
)

func TestParseTickQuery(t *testing.T) {
	real := "Average time per tick: 12.3ms (Target: 50.0ms)Percentiles: P50: 11.0ms P95: 20.1ms P99: 31.0ms\n"
	avg, p95, target, ok := servers.ParseTickQuery(real)
	if !ok || avg != 12.3 || p95 != 20.1 || target != 50 {
		t.Fatalf("%v %v %v %v", avg, p95, target, ok)
	}
	colored := "§6Average time per tick: §a0.1ms §7(Target: 50.0ms)\n§6Percentiles: P50: 0.1ms P95: 0.2ms P99: 0.3ms"
	if avg, p95, _, ok := servers.ParseTickQuery(colored); !ok || avg != 0.1 || p95 != 0.2 {
		t.Fatalf("colored: %v %v %v", avg, p95, ok)
	}
	if _, _, _, ok := servers.ParseTickQuery("Unknown or incomplete command, see below for error"); ok {
		t.Fatal("unknown command parsed")
	}
}

func TestParseTPS(t *testing.T) {
	for out, want := range map[string]float64{
		"TPS from last 1m, 5m, 15m: 20.0, 20.0, 20.0":          20,
		"§6TPS from last 1m, 5m, 15m: §a*20.0, §a19.8, §a19.9": 20,
		"TPS from last 1m, 5m, 15m: 14.2, 18.0, 19.9":          14.2,
	} {
		if got, ok := servers.ParseTPS(out); !ok || got != want {
			t.Errorf("%q → %v %v", out, got, ok)
		}
	}
	if _, ok := servers.ParseTPS("Unknown command"); ok {
		t.Fatal("parsed garbage")
	}
}

func TestVitalsDerivedTPSCapped(t *testing.T) {
	for _, c := range []struct{ avg, target, want float64 }{{12, 50, 20}, {100, 50, 10}, {50, 50, 20}} {
		if got := servers.TPSFromTick(c.avg, c.target); got != c.want {
			t.Errorf("TPSFromTick(%v, %v) = %v, want %v", c.avg, c.target, got, c.want)
		}
	}
}

func vitalsServer(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	in := valid()
	in.Type = "paper"
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.SetStats("warden-survie", docker.Stats{CPUCores: 1.2, OnlineCPUs: 4, MemUsedMB: 1500, MemLimitMB: 2560})
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		switch strings.Join(cmd, " ") {
		case "rcon-cli -- tick query":
			return "Average time per tick: 12.0ms (Target: 50.0ms)Percentiles: P50: 11.0ms P95: 20.0ms P99: 31.0ms", nil
		case "rcon-cli -- tps":
			return "TPS from last 1m, 5m, 15m: 19.5, 20.0, 20.0", nil
		case "rcon-cli -- list":
			return "There are 1 of a max of 20 players online: Alex", nil
		}
		return "", nil
	}
	e.svc.VitalsEvery = 20 * time.Millisecond
	return e
}

func next(t *testing.T, ch <-chan servers.Vitals) servers.Vitals {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("no vitals")
		return servers.Vitals{}
	}
}

func TestVitalsMeasure(t *testing.T) {
	e := vitalsServer(t)
	ch, stop := e.svc.SubscribeVitals("survie")
	defer stop()
	v := next(t, ch)
	if v.TickAvgMs == nil || *v.TickAvgMs != 12 || *v.TickP95Ms != 20 || *v.TickTargetMs != 50 {
		t.Fatalf("tick = %+v", v)
	}
	if v.TPS == nil || *v.TPS != 19.5 || v.CPUCores == nil || *v.CPUCores != 1.2 || v.OnlineCPUs != 4 {
		t.Fatalf("tps/cpu = %+v", v)
	}
	if v.MemUsedMB == nil || *v.MemUsedMB != 1500 || *v.MemLimitMB != 2560 || v.Players == nil || v.Players.Names[0] != "Alex" {
		t.Fatalf("mem/players = %+v", v)
	}
}

func TestVitalsUnavailableAreNil(t *testing.T) {
	e := vitalsServer(t)
	e.eng.ExecFunc = func(string, []string) (string, error) { return "Unknown or incomplete command", nil }
	ch, stop := e.svc.SubscribeVitals("survie")
	defer stop()
	if v := next(t, ch); v.TickAvgMs != nil || v.TPS != nil || v.Players != nil || v.CPUCores == nil {
		t.Fatalf("%+v", v)
	}
}

func TestVitalsSharedCollector(t *testing.T) {
	e := vitalsServer(t)
	a, stopA := e.svc.SubscribeVitals("survie")
	b, stopB := e.svc.SubscribeVitals("survie")
	next(t, a)
	next(t, b)
	time.Sleep(110 * time.Millisecond) // ~5 ticks
	n := e.eng.CallCount("exec warden-survie rcon-cli -- tick query")
	if n < 2 || n > 8 {
		t.Fatalf("tick queries with two watchers over ~5 ticks = %d, want one per tick", n)
	}
	stopA()
	stopB()
	time.Sleep(30 * time.Millisecond)
	after := e.eng.CallCount("exec warden-survie rcon-cli -- tick query")
	time.Sleep(80 * time.Millisecond)
	if e.eng.CallCount("exec warden-survie rcon-cli -- tick query") != after {
		t.Fatal("still collecting with nobody watching")
	}
}

func TestListIncludesMemory(t *testing.T) {
	e := vitalsServer(t)
	vs, err := e.svc.List(ctx())
	if err != nil || len(vs) != 1 || vs[0].Memory == nil || vs[0].Memory.UsedMB != 1500 || vs[0].Memory.LimitMB != 2560 {
		t.Fatalf("%+v %v", vs, err)
	}
}
