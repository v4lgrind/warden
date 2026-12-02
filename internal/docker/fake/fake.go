// Package fake is an in-memory docker.Engine for tests. Tests drive container
// transitions explicitly (SetHealth, Exit, Emit) instead of waiting on Docker.
package fake

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	followers  map[string][]chan string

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
		StartErr: map[string]error{},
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
	defer e.mu.Unlock()
	if c, ok := e.containers[name]; ok {
		c.State.Health = health
	}
}

// Exit makes a running container exit with code.
func (e *Engine) Exit(name string, code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.containers[name]; ok {
		c.State.Running, c.State.ExitCode, c.State.Health = false, code, ""
		c.State.FinishedAt = time.Now()
	}
}

// Emit appends a log line and delivers it to followers.
func (e *Engine) Emit(name, line string) {
	e.mu.Lock()
	e.logs[name] = append(e.logs[name], line)
	fs := append([]chan string(nil), e.followers[name]...)
	e.mu.Unlock()
	for _, f := range fs {
		f <- line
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
	e.containers[s.Name] = &Container{Spec: s, State: docker.State{Exists: true}}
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
	c.State.Running, c.State.Health, c.State.ExitCode = true, "starting", 0
	c.State.StartedAt = time.Now()
	return nil
}

func (e *Engine) Stop(_ context.Context, name string, _ time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.record("stop", name)
	if c, ok := e.containers[name]; ok && c.State.Running {
		c.State.Running, c.State.Health, c.State.ExitCode = false, "", 0
		c.State.FinishedAt = time.Now()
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
