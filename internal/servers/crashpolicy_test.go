package servers

import (
	"testing"
	"time"

	"warden/internal/docker"
)

var t0 = time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)

func runningSt(health string) docker.State {
	return docker.State{Exists: true, Running: true, Health: health, StartedAt: t0}
}

func exited(code int, oom bool) docker.State {
	return docker.State{Exists: true, ExitCode: code, OOMKilled: oom, StartedAt: t0, FinishedAt: t0.Add(time.Hour)}
}

func TestPolicyRelaunchOnCrash(t *testing.T) {
	cases := []struct {
		st    docker.State
		cause string
	}{
		{exited(1, false), "exited:1"},
		{exited(137, true), "oom"},
	}
	for _, c := range cases {
		var w watch
		v := w.decide(observation{Now: t0.Add(time.Hour), St: c.st, Attempts: 0})
		if v.Kind != "relaunch" || v.Cause != c.cause {
			t.Fatalf("%+v → %+v", c.st, v)
		}
	}
}

func TestPolicyGivesUpAfterThree(t *testing.T) {
	var w watch
	v := w.decide(observation{Now: t0.Add(time.Hour), St: exited(1, false), Attempts: 3})
	if v.Kind != "give_up" || v.Cause != "exited:1" {
		t.Fatalf("%+v", v)
	}
}

func TestPolicyCleanExitIsStoppedInGame(t *testing.T) {
	var w watch
	if v := w.decide(observation{Now: t0.Add(time.Hour), St: exited(0, false)}); v.Kind != "stopped_ingame" {
		t.Fatalf("%+v", v)
	}
}

func TestPolicyExpectedStopIgnored(t *testing.T) {
	var w watch
	for _, st := range []docker.State{exited(0, false), exited(137, false), exited(143, false)} {
		if v := w.decide(observation{Now: t0.Add(time.Hour), St: st, Expected: true}); v.Kind != "" {
			t.Fatalf("%+v → %+v", st, v)
		}
	}
}

func TestPolicyFreezeAfterFiveMinutes(t *testing.T) {
	var w watch
	obs := func(after time.Duration, attempts int) verdict {
		return w.decide(observation{Now: t0.Add(time.Hour + after), St: runningSt("unhealthy"), EverHealthy: true, Attempts: attempts})
	}
	if v := obs(0, 0); v.Kind != "" {
		t.Fatalf("first sight: %+v", v)
	}
	if v := obs(5*time.Minute-time.Second, 0); v.Kind != "" {
		t.Fatalf("4m59: %+v", v)
	}
	if v := obs(5*time.Minute, 0); v.Kind != "freeze_kill" || v.Cause != "unhealthy" {
		t.Fatalf("5m: %+v", v)
	}
	var w2 watch
	w2.decide(observation{Now: t0.Add(time.Hour), St: runningSt("unhealthy"), EverHealthy: true, Attempts: 3})
	if v := w2.decide(observation{Now: t0.Add(time.Hour + 5*time.Minute), St: runningSt("unhealthy"), EverHealthy: true, Attempts: 3}); v.Kind != "give_up" {
		t.Fatalf("exhausted: %+v", v)
	}
}

func TestPolicyHealthyResetsFreezeTimer(t *testing.T) {
	var w watch
	w.decide(observation{Now: t0.Add(time.Hour), St: runningSt("unhealthy"), EverHealthy: true})
	w.decide(observation{Now: t0.Add(time.Hour + 3*time.Minute), St: runningSt("healthy"), EverHealthy: true})
	w.decide(observation{Now: t0.Add(time.Hour + 4*time.Minute), St: runningSt("unhealthy"), EverHealthy: true})
	if v := w.decide(observation{Now: t0.Add(time.Hour + 8*time.Minute), St: runningSt("unhealthy"), EverHealthy: true}); v.Kind != "" {
		t.Fatalf("timer not reset: %+v", v)
	}
}

func TestPolicyNeverKillsNeverHealthy(t *testing.T) {
	var w watch
	var kinds []string
	for m := 0; m <= 120; m++ {
		v := w.decide(observation{Now: t0.Add(time.Duration(m) * time.Minute), St: runningSt("unhealthy")})
		if v.Kind != "" {
			kinds = append(kinds, v.Kind)
			if v.Kind == "slow_start" && m != 20 {
				t.Fatalf("slow_start at %d min", m)
			}
		}
	}
	if len(kinds) != 1 || kinds[0] != "slow_start" {
		t.Fatalf("verdicts = %v", kinds)
	}
	// A new run of the container may be reported again.
	st := runningSt("starting")
	st.StartedAt = t0.Add(3 * time.Hour)
	if v := w.decide(observation{Now: st.StartedAt.Add(20 * time.Minute), St: st}); v.Kind != "slow_start" {
		t.Fatalf("new run: %+v", v)
	}
}

func TestPolicyResetAfterTenStableMinutes(t *testing.T) {
	var w watch
	if v := w.decide(observation{Now: t0.Add(9 * time.Minute), St: runningSt("healthy"), EverHealthy: true, Attempts: 2}); v.Kind != "" {
		t.Fatalf("9 min: %+v", v)
	}
	if v := w.decide(observation{Now: t0.Add(10 * time.Minute), St: runningSt("healthy"), EverHealthy: true, Attempts: 2}); v.Kind != "reset_attempts" {
		t.Fatalf("10 min: %+v", v)
	}
	if v := w.decide(observation{Now: t0.Add(10 * time.Minute), St: runningSt("healthy"), EverHealthy: true}); v.Kind != "" {
		t.Fatalf("nothing to reset: %+v", v)
	}
}

func TestPolicyBackoff(t *testing.T) {
	want := []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}
	for attempts, d := range want {
		var w watch
		v := w.decide(observation{Now: t0.Add(time.Hour), St: exited(1, false), Attempts: attempts})
		if v.Delay != d {
			t.Fatalf("attempt %d: delay %v", attempts+1, v.Delay)
		}
	}
}
