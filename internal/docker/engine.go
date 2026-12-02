// Package docker is Warden's narrow view of the Docker Engine: the handful of
// container operations needed to run Minecraft servers. Engine has a real
// implementation (NewMoby) and an in-memory fake (package docker/fake).
package docker

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrPortInUse is returned by Start when the host port is already taken.
var ErrPortInUse = errors.New("docker: host port already in use")

// ContainerSpec describes a container to create.
type ContainerSpec struct {
	Name, Image   string
	Cmd           []string // optional; empty keeps the image's command
	Env           map[string]string
	Labels        map[string]string
	HostPort      int // published on all host interfaces, TCP
	ContainerPort int
	DataDir       string // host path bind-mounted at /data
	MemoryLimitMB int
	Health        *HealthSpec // nil keeps the image's healthcheck
}

// HealthSpec overrides the image healthcheck.
type HealthSpec struct {
	Cmd         []string // e.g. {"CMD-SHELL", "mc-health"}
	Interval    time.Duration
	StartPeriod time.Duration
	Retries     int
}

// State is what Warden needs to know about a container.
type State struct {
	Exists, Running       bool
	Health                string // "", "starting", "healthy", "unhealthy"
	ExitCode              int
	OOMKilled             bool
	StartedAt, FinishedAt time.Time
}

// Engine is the container runtime Warden drives.
type Engine interface {
	// EnsureImage pulls the image unless it is already present.
	EnsureImage(ctx context.Context, image string) error
	Create(ctx context.Context, s ContainerSpec) error
	// Start returns ErrPortInUse when the host port is taken.
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string, timeout time.Duration) error
	// Remove force-removes the container; a missing container is not an error.
	Remove(ctx context.Context, name string) error
	// Inspect never fails for a missing container: it returns State{Exists: false}.
	Inspect(ctx context.Context, name string) (State, error)
	// Exec runs cmd in the container and returns its combined output.
	Exec(ctx context.Context, name string, cmd ...string) (string, error)
	// Logs returns the container output as plain text (stdout and stderr merged).
	Logs(ctx context.Context, name string, tail int, follow bool) (io.ReadCloser, error)
}
