// Package fake is an in-memory docker.Engine for tests. Tests drive container
// transitions explicitly (SetHealth, Exit, Emit) instead of waiting on Docker.
package fake

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"warden/internal/docker"
)

// Container is a fake container.
type Container struct {
	Spec  docker.ContainerSpec
	State docker.State
}

// Engine implements docker.Engine in memory.
type Engine struct {
	mu         sync.Mutex
	containers map[string]*Container
	images     map[string]bool
	logs       map[string][]string
	logTimes   map[string][]time.Time
	followers  map[string][]chan string
	subs       []chan docker.Event
	stats      map[string]docker.Stats
	foreign    map[int]bool

	// PullErr, when set, is returned by EnsureImage.
	PullErr error
	// PullGate, when set, makes EnsureImage block until it is closed or ctx ends.
	PullGate chan struct{}
	// StartErr maps a container name to the error Start returns.
	StartErr map[string]error
	// ExecFunc answers Exec. Default: "" and no error.
	ExecFunc func(name string, cmd []string) (string, error)
	// Calls records operations as "op name" (e.g. "stop warden-survie").
	Calls []string
}

// New returns an empty fake engine.
func New() *Engine {
	return &Engine{
		containers: map[string]*Container{}, images: map[string]bool{},
		logs: map[string][]string{}, followers: map[string][]chan string{},
		StartErr: map[string]error{}, stats: map[string]docker.Stats{},
	}
}

func (e *Engine) record(op, name string) { e.Calls = append(e.Calls, op+" "+name) }

// Container returns a copy of the named container, if it exists.
func (e *Engine) Container(name string) (Container, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.containers[name]
	if !ok {
		return Container{}, false
	}
	return *c, true
}

// SetHealth sets the health of a running container.
func (e *Engine) SetHealth(name, health string) {
	e.mu.Lock()
	c, ok := e.containers[name]
	if ok {
		c.State.Health = health
	}
	e.mu.Unlock()
	if ok && (health == "healthy" || health == "unhealthy") {
		e.EmitEvent(docker.Event{Name: name, Action: health, At: time.Now()})
	}
}

// Soften makes a container look like one created by an older Warden, without
// today's restrictions.
func (e *Engine) Soften(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.containers[name]; ok {
		c.State.Hardened = false
	}
}

// Exit makes a running container exit with code.
func (e *Engine) Exit(name string, code int) {
	e.mu.Lock()
	c, ok := e.containers[name]
	if ok {
		c.State.Running, c.State.ExitCode, c.State.Health = false, code, ""
		c.State.FinishedAt = time.Now()
	}
	e.mu.Unlock()
	if ok {
		e.EmitEvent(docker.Event{Name: name, Action: "die", ExitCode: code, At: time.Now()})
	}
}

// OOM makes a running container get killed for lack of memory (exit 137).
func (e *Engine) OOM(name string) {
	e.mu.Lock()
	c, ok := e.containers[name]
	if ok {
		c.State.Running, c.State.ExitCode, c.State.Health, c.State.OOMKilled = false, 137, "", true
		c.State.FinishedAt = time.Now()
	}
	e.mu.Unlock()
	if ok {
		e.EmitEvent(docker.Event{Name: name, Action: "oom", At: time.Now()})
		e.EmitEvent(docker.Event{Name: name, Action: "die", ExitCode: 137, At: time.Now()})
	}
}

// EmitEvent delivers a Docker event to every subscriber.
func (e *Engine) EmitEvent(ev docker.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.emitLocked(ev)
}

func (e *Engine) emitLocked(ev docker.Event) {
	for _, ch := range e.subs {
		select {
		case ch <- ev:
		default: // a subscriber that stopped reading loses events, like a slow Docker client
		}
	}
}

// DropEvents closes every event stream, like a lost Docker connection.
func (e *Engine) DropEvents() {
	e.mu.Lock()
	subs := e.subs
	e.subs = nil
	e.mu.Unlock()
	for _, ch := range subs {
		close(ch)
	}
}

// SetStats sets what Stats and MemoryUsage return for a container.
func (e *Engine) SetStats(name string, s docker.Stats) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stats[name] = s
}

// SetForeignPorts sets ports published by containers outside this fake ("foreign").
func (e *Engine) SetForeignPorts(ports map[int]bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.foreign = ports
}

func (e *Engine) Events(ctx context.Context) (<-chan docker.Event, error) {
	ch := make(chan docker.Event, 64)
	e.mu.Lock()
	e.subs = append(e.subs, ch)
	e.mu.Unlock()
	go func() {
		<-ctx.Done()
		e.mu.Lock()
		defer e.mu.Unlock()
		for i, c := range e.subs {
			if c == ch {
				e.subs = append(e.subs[:i], e.subs[i+1:]...)
				close(ch)
				return
			}
		}
	}()
	return ch, nil
}

func (e *Engine) Stats(_ context.Context, name string) (docker.Stats, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("stats", name)
	s, ok := e.stats[name]
	if !ok {
		return docker.Stats{}, fmt.Errorf("fake: no stats for %s", name)
	}
	return s, nil
}

func (e *Engine) MemoryUsage(_ context.Context, name string) (int, int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.stats[name]
	if !ok {
		return 0, 0, fmt.Errorf("fake: no stats for %s", name)
	}
	return s.MemUsedMB, s.MemLimitMB, nil
}

func (e *Engine) PublishedPorts(context.Context) (map[int]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[int]string{}
	for p := range e.foreign {
		out[p] = "foreign"
	}
	for name, c := range e.containers {
		if c.Spec.HostPort != 0 {
			out[c.Spec.HostPort] = name
		}
	}
	return out, nil
}

// Emit appends a log line and delivers it to followers.
func (e *Engine) Emit(name, line string) {
	e.mu.Lock()
	e.logs[name] = append(e.logs[name], line)
	if e.logTimes == nil {
		e.logTimes = map[string][]time.Time{}
	}
	e.logTimes[name] = append(e.logTimes[name], time.Now())
	fs := append([]chan string(nil), e.followers[name]...)
	e.mu.Unlock()
	for _, f := range fs {
		select {
		case f <- line:
		default: // follower gone or not reading: never block the test
		}
	}
}

func (e *Engine) EnsureImage(ctx context.Context, image string) error {
	e.mu.Lock()
	gate := e.PullGate
	e.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("pull", image)
	if e.PullErr != nil {
		return e.PullErr
	}
	e.images[image] = true
	return nil
}

func (e *Engine) Create(_ context.Context, s docker.ContainerSpec) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("create", s.Name)
	if _, ok := e.containers[s.Name]; ok {
		return fmt.Errorf("fake: container %s already exists", s.Name)
	}
	e.containers[s.Name] = &Container{Spec: s, State: docker.State{Exists: true, Hardened: true}}
	return nil
}

func (e *Engine) Start(_ context.Context, name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("start", name)
	c, ok := e.containers[name]
	if !ok {
		return fmt.Errorf("fake: no container %s", name)
	}
	if err := e.StartErr[name]; err != nil {
		return err
	}
	c.State.Running, c.State.Health, c.State.ExitCode, c.State.OOMKilled = true, "starting", 0, false
	c.State.StartedAt = time.Now()
	// The image starts Minecraft, which opens its log (content left alone;
	// stamped with the start time, as a coarse file clock could predate it).
	if c.Spec.DataDir != "" && os.MkdirAll(filepath.Join(c.Spec.DataDir, "logs"), 0o755) == nil {
		log := filepath.Join(c.Spec.DataDir, "logs", "latest.log")
		if f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_ = f.Close()
		}
		_ = os.Chtimes(log, c.State.StartedAt, c.State.StartedAt)
	}
	e.emitLocked(docker.Event{Name: name, Action: "start", At: c.State.StartedAt})
	return nil
}

func (e *Engine) Stop(_ context.Context, name string, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("stop", name)
	if c, ok := e.containers[name]; ok && c.State.Running {
		c.State.Running, c.State.Health, c.State.ExitCode = false, "", 0
		c.State.FinishedAt = time.Now()
		e.emitLocked(docker.Event{Name: name, Action: "die", At: c.State.FinishedAt})
	}
	return nil
}

func (e *Engine) Remove(_ context.Context, name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("remove", name)
	delete(e.containers, name)
	return nil
}

func (e *Engine) Inspect(_ context.Context, name string) (docker.State, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.containers[name]; ok {
		return c.State, nil
	}
	return docker.State{}, nil
}

func (e *Engine) Exec(_ context.Context, name string, cmd ...string) (string, error) {
	e.mu.Lock()
	e.record("exec", name+" "+strings.Join(cmd, " "))
	c, ok := e.containers[name]
	running := ok && c.State.Running
	f := e.ExecFunc
	e.mu.Unlock()
	if !running {
		return "", errors.New("fake: container not running")
	}
	if f == nil {
		return "", nil
	}
	return f(name, cmd)
}

func (e *Engine) LogsSince(_ context.Context, name string, since time.Time, tail int) (io.ReadCloser, error) {
	e.mu.Lock()
	var lines []string
	for i, l := range e.logs[name] {
		if i < len(e.logTimes[name]) && !e.logTimes[name][i].Before(since) {
			lines = append(lines, l)
		}
	}
	e.mu.Unlock()
	if tail >= 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
	}
	text := ""
	for _, l := range lines {
		text += l + "\n"
	}
	return io.NopCloser(strings.NewReader(text)), nil
}

func (e *Engine) Logs(ctx context.Context, name string, tail int, follow bool) (io.ReadCloser, error) {
	e.mu.Lock()
	lines := e.logs[name]
	if tail >= 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
	}
	backlog := append([]string(nil), lines...)
	var ch chan string
	if follow {
		ch = make(chan string, 64)
		e.followers[name] = append(e.followers[name], ch)
	}
	e.mu.Unlock()

	pr, pw := io.Pipe()
	go func() {
		for _, l := range backlog {
			if _, err := io.WriteString(pw, l+"\n"); err != nil {
				return
			}
		}
		if !follow {
			_ = pw.Close()
			return
		}
		for {
			select {
			case <-ctx.Done():
				e.mu.Lock()
				fs := e.followers[name]
				for i, f := range fs {
					if f == ch {
						e.followers[name] = append(fs[:i:i], fs[i+1:]...)
						break
					}
				}
				e.mu.Unlock()
				_ = pw.CloseWithError(ctx.Err())
				return
			case l := <-ch:
				if _, err := io.WriteString(pw, l+"\n"); err != nil {
					return
				}
			}
		}
	}()
	return pr, nil
}

var _ docker.Engine = (*Engine)(nil)

// CallCount counts recorded operations equal to call (safe while the engine is in use).
func (e *Engine) CallCount(call string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, c := range e.Calls {
		if c == call {
			n++
		}
	}
	return n
}
