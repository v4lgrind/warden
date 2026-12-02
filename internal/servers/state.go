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
)

// DeriveState maps a container state, the last recorded error and any
// in-flight Warden operation to the state shown in the UI.
func DeriveState(st docker.State, lastError, transition string) string {
	switch transition {
	case StateStopping, StateStarting:
		return transition
	}
	if st.Running {
		switch st.Health {
		case "healthy":
			return StateOnline
		case "unhealthy":
			return StateCrashed
		default:
			return StateStarting
		}
	}
	if lastError != "" || st.OOMKilled || (st.Exists && st.ExitCode != 0) {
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
