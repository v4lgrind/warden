// Package servers runs Minecraft servers: validation, persistence, container
// lifecycle through docker.Engine, console commands and archives.
package servers

import (
	"fmt"

	"warden/internal/docker"
)

// States reported to the web UI.
const (
	StateOnline   = "online"
	StateStarting = "starting"
	StateStopping = "stopping"
	StateStopped  = "stopped"
	StateCrashed  = "crashed"
	// StateUnresponsive: running, was online, health checks now fail. Warden
	// restarts it after a while (crash policy); it is not "crashed" yet.
	StateUnresponsive = "unresponsive"
)

// StateHints is what Warden knows beyond the container state.
type StateHints struct {
	LastError  string // stable error code recorded by Warden ("" if none)
	Transition string // in-flight Warden operation (starting, stopping)
	// EverHealthy: the server has been online since the container started.
	EverHealthy bool
	// ExitHandled: the supervisor already handled the container's last exit
	// (asked for, or a reboot): a non-zero exit code alone is then not a crash.
	ExitHandled bool
}

// DeriveState maps a container state and what Warden knows about it to the
// state shown in the UI.
func DeriveState(st docker.State, h StateHints) string {
	switch h.Transition {
	case StateStopping, StateStarting:
		return h.Transition
	}
	if st.Running {
		switch {
		case st.Health == "healthy":
			return StateOnline
		case st.Health == "unhealthy" && h.EverHealthy:
			return StateUnresponsive
		default:
			// Includes "unhealthy" before ever being online: a slow first start.
			return StateStarting
		}
	}
	if h.LastError != "" {
		return StateCrashed
	}
	if !h.ExitHandled && (st.OOMKilled || (st.Exists && st.ExitCode != 0)) {
		return StateCrashed
	}
	return StateStopped
}

// CrashReason returns a stable code for why a server is crashed ("" if it isn't).
func CrashReason(st docker.State, lastError string) string {
	switch {
	case lastError != "":
		return lastError
	case st.Running && st.Health == "unhealthy":
		return "unhealthy"
	case st.Running:
		return ""
	case st.OOMKilled:
		return "oom"
	case st.Exists && st.ExitCode != 0:
		return fmt.Sprintf("exited:%d", st.ExitCode)
	}
	return ""
}
