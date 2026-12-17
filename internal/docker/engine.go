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
	DownloadsDir  string // host path bind-mounted at /downloads ("" for none)
	MemoryLimitMB int
	Health        *HealthSpec // nil keeps the image's healthcheck
}

// What every Minecraft container is created with. The image starts as root to
// hand /data over to the server's user, then drops to it: it keeps only the
// capabilities that takes, and can gain none.
var (
	securityOpt = []string{"no-new-privileges:true"}
	capDrop     = []string{"ALL"}
	capAdd      = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "KILL", "SETGID", "SETUID"}
)

// pidsLimit stops a fork bomb; a large modded server uses a few hundred threads.
const pidsLimit int64 = 4096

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
	Hardened              bool // created with the restrictions above
	StartedAt, FinishedAt time.Time
}

// Event is a change in a Warden container, as reported by Docker.
type Event struct {
	Name     string // container name (warden-<id>)
	Action   string // "start" | "die" | "oom" | "healthy" | "unhealthy"
	ExitCode int    // for "die"
	At       time.Time
}

// Stats is one resource measurement of a running container.
type Stats struct {
	CPUCores   float64 // cores in use: CPU time delta over system delta, times the online CPUs
	OnlineCPUs int
	// MemUsedMB excludes the reclaimable page cache (inactive_file, cgroups v2).
	MemUsedMB, MemLimitMB int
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
	// LogsSince returns the last tail lines written at or after since (one run's output).
	LogsSince(ctx context.Context, name string, since time.Time, tail int) (io.ReadCloser, error)
	// Events streams events of containers labelled warden.managed=true. The
	// channel closes when ctx ends or the connection drops: callers resubscribe.
	Events(ctx context.Context) (<-chan Event, error)
	// Stats takes one measurement, with a previous sample for the CPU delta (~1 s).
	Stats(ctx context.Context, name string) (Stats, error)
	// MemoryUsage reads memory only, without waiting for a second sample.
	MemoryUsage(ctx context.Context, name string) (usedMB, limitMB int, err error)
	// PublishedPorts returns the host TCP ports every container publishes,
	// running or stopped (a stopped one takes its port back when started),
	// with the container's name.
	PublishedPorts(ctx context.Context) (map[int]string, error)
}
