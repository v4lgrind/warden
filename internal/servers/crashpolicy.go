package servers

import (
	"warden/internal/imagelog"

	"fmt"
	"time"

	"warden/internal/docker"
)

// Crash policy limits (design §3.1).
const (
	freezeAfter    = 5 * time.Minute  // unhealthy this long after being online: frozen
	slowStartAfter = 20 * time.Minute // never healthy this long: reported once
	stableAfter    = 10 * time.Minute // healthy this long since start: attempts reset
	// hungAfterCrash: a crash report this old while the container still runs,
	// never online: Minecraft crashed but a thread keeps the JVM alive.
	hungAfterCrash  = 30 * time.Second
	verdictRelaunch = "relaunch"
	verdictGiveUp   = "give_up"
	verdictInGame   = "stopped_ingame"
	verdictSlow     = "slow_start"
	verdictReset    = "reset_attempts"
	verdictFreeze   = "freeze_kill"
	// verdictImageFailed: the image could not get what it was asked for
	// (a mod, a dependency): relaunching would fail the same way.
	verdictImageFailed = "image_failed"
)

// relaunchDelays is the wait before automatic restart 1, 2 and 3.
var relaunchDelays = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}

// observation is what the supervisor knows about a server at one moment.
type observation struct {
	Now         time.Time
	St          docker.State
	EverHealthy bool // healthy at least once since St.StartedAt
	Expected    bool // the stop was asked for (admin or Warden)
	Attempts    int  // automatic restarts so far
	// StartFailed: Minecraft logged that it could not start. It then exits with 0,
	// like a /stop typed in game.
	StartFailed bool
	// Image is a download or mod-loading failure recognised in the log (nil: none).
	Image *imagelog.Failure
	// CrashReportAt is when the newest crash report of this run was written (zero: none).
	CrashReportAt time.Time
}

// verdict is what the supervisor should do.
type verdict struct {
	Kind  string // "" (nothing), relaunch, give_up, stopped_ingame, slow_start, reset_attempts, freeze_kill
	Cause string // oom, exited:<code>, unhealthy
	Delay time.Duration
	Image *imagelog.Failure
}

// watch remembers, for one server, what a single observation cannot tell.
type watch struct {
	startedAt         time.Time
	unhealthySince    time.Time
	slowStartReported bool
}

func (w *watch) decide(o observation) verdict {
	if !o.St.StartedAt.Equal(w.startedAt) {
		*w = watch{startedAt: o.St.StartedAt} // a new run of the container
	}
	if !o.St.Running {
		if !o.St.Exists || o.Expected {
			return verdict{}
		}
		switch {
		case o.St.OOMKilled:
			return w.crashed(o, "oom", verdictRelaunch)
		case o.St.ExitCode != 0 && o.Image != nil:
			return verdict{Kind: verdictImageFailed, Cause: "image:" + o.Image.Code, Image: o.Image}
		case o.St.ExitCode != 0 || o.StartFailed:
			return w.crashed(o, fmt.Sprintf("exited:%d", o.St.ExitCode), verdictRelaunch)
		default:
			return verdict{Kind: verdictInGame}
		}
	}
	if !o.EverHealthy && !o.CrashReportAt.IsZero() && o.Now.Sub(o.CrashReportAt) >= hungAfterCrash {
		return w.crashed(o, "crash_report", verdictFreeze)
	}
	switch o.St.Health {
	case "healthy":
		w.unhealthySince = time.Time{}
		if o.Attempts > 0 && o.Now.Sub(o.St.StartedAt) >= stableAfter {
			return verdict{Kind: verdictReset}
		}
		return verdict{}
	case "unhealthy":
		if o.EverHealthy {
			if w.unhealthySince.IsZero() {
				w.unhealthySince = o.Now
			}
			if o.Now.Sub(w.unhealthySince) >= freezeAfter {
				return w.crashed(o, "unhealthy", verdictFreeze)
			}
			return verdict{}
		}
	}
	if !o.EverHealthy && !w.slowStartReported && o.Now.Sub(o.St.StartedAt) >= slowStartAfter {
		w.slowStartReported = true
		return verdict{Kind: verdictSlow}
	}
	return verdict{}
}

// crashed turns a crash into a restart (kind) while attempts remain, else gives up.
func (w *watch) crashed(o observation, cause, kind string) verdict {
	if o.Attempts >= MaxCrashAttempts {
		return verdict{Kind: verdictGiveUp, Cause: cause}
	}
	w.unhealthySince = time.Time{}
	return verdict{Kind: kind, Cause: cause, Delay: relaunchDelays[o.Attempts]}
}
