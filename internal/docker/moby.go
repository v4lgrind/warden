package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

type moby struct{ c *client.Client }

// NewMoby connects to the Docker daemon from the environment (DOCKER_HOST,
// default socket) with API version negotiation.
func NewMoby() (Engine, error) {
	c, err := client.New(client.FromEnv) // API version negotiation is on by default
	if err != nil {
		return nil, err
	}
	return &moby{c: c}, nil
}

func (m *moby) EnsureImage(ctx context.Context, image string) error {
	if _, err := m.c.ImageInspect(ctx, image); err == nil {
		return nil
	} else if !errdefs.IsNotFound(err) {
		return err
	}
	resp, err := m.c.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Close() }()
	return resp.Wait(ctx)
}

func (m *moby) Create(ctx context.Context, s ContainerSpec) error {
	port, err := network.ParsePort(fmt.Sprintf("%d/tcp", s.ContainerPort))
	if err != nil {
		return err
	}
	env := make([]string, 0, len(s.Env))
	for k, v := range s.Env {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	cfg := &container.Config{
		Image:        s.Image,
		Cmd:          s.Cmd,
		Env:          env,
		Labels:       s.Labels,
		ExposedPorts: network.PortSet{port: {}},
	}
	if s.Health != nil {
		cfg.Healthcheck = &container.HealthConfig{
			Test: s.Health.Cmd, Interval: s.Health.Interval,
			StartPeriod: s.Health.StartPeriod, Retries: s.Health.Retries,
		}
	}
	pids := pidsLimit
	host := &container.HostConfig{
		SecurityOpt:  securityOpt,
		CapDrop:      capDrop,
		CapAdd:       capAdd,
		PortBindings: network.PortMap{port: {{HostPort: strconv.Itoa(s.HostPort)}}},
		Binds:        binds(s),
	}
	host.Memory = int64(s.MemoryLimitMB) * 1024 * 1024
	host.PidsLimit = &pids
	_, err = m.c.ContainerCreate(ctx, client.ContainerCreateOptions{Name: s.Name, Config: cfg, HostConfig: host})
	return err
}

func (m *moby) Start(ctx context.Context, name string) error {
	_, err := m.c.ContainerStart(ctx, name, client.ContainerStartOptions{})
	if err != nil && isPortInUse(err) {
		return fmt.Errorf("%w: %v", ErrPortInUse, err)
	}
	return err
}

func isPortInUse(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "port is already allocated") || strings.Contains(msg, "address already in use")
}

func (m *moby) Stop(ctx context.Context, name string, timeout time.Duration) error {
	secs := int(timeout.Seconds())
	_, err := m.c.ContainerStop(ctx, name, client.ContainerStopOptions{Timeout: &secs})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func (m *moby) Remove(ctx context.Context, name string) error {
	_, err := m.c.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	if err != nil && errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func (m *moby) Inspect(ctx context.Context, name string) (State, error) {
	res, err := m.c.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	st := State{Exists: true}
	if h := res.Container.HostConfig; h != nil {
		st.Hardened = slices.Equal(h.SecurityOpt, securityOpt)
	}
	if s := res.Container.State; s != nil {
		st.Running = s.Running
		st.ExitCode = s.ExitCode
		st.OOMKilled = s.OOMKilled
		st.StartedAt, _ = time.Parse(time.RFC3339Nano, s.StartedAt)
		st.FinishedAt, _ = time.Parse(time.RFC3339Nano, s.FinishedAt)
		if s.Health != nil {
			st.Health = string(s.Health.Status)
		}
	}
	return st, nil
}

func (m *moby) Exec(ctx context.Context, name string, cmd ...string) (string, error) {
	created, err := m.c.ExecCreate(ctx, name, client.ExecCreateOptions{Cmd: cmd, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return "", err
	}
	att, err := m.c.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return "", err
	}
	defer att.Close()
	var out strings.Builder
	if _, err := stdcopy.StdCopy(&out, &out, att.Reader); err != nil {
		return "", err
	}
	info, err := m.c.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
	if err != nil {
		return "", err
	}
	if info.ExitCode != 0 {
		return out.String(), fmt.Errorf("docker: exec %v exited with %d", cmd, info.ExitCode)
	}
	return out.String(), nil
}

func (m *moby) Logs(ctx context.Context, name string, tail int, follow bool) (io.ReadCloser, error) {
	return m.logs(ctx, name, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Follow: follow, Tail: strconv.Itoa(tail)})
}

func (m *moby) LogsSince(ctx context.Context, name string, since time.Time, tail int) (io.ReadCloser, error) {
	return m.logs(ctx, name, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(tail),
		Since: fmt.Sprintf("%d.%09d", since.Unix(), since.Nanosecond()),
	})
}

func (m *moby) logs(ctx context.Context, name string, opts client.ContainerLogsOptions) (io.ReadCloser, error) {
	rc, err := m.c.ContainerLogs(ctx, name, opts)
	if err != nil {
		return nil, err
	}
	// Containers run without a TTY, so the stream is multiplexed: demultiplex it.
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, rc)
		_ = rc.Close()
		_ = pw.CloseWithError(err)
	}()
	return &pipeCloser{pr: pr, src: rc}, nil
}

type pipeCloser struct {
	pr  *io.PipeReader
	src io.Closer
}

func (p *pipeCloser) Read(b []byte) (int, error) { return p.pr.Read(b) }
func (p *pipeCloser) Close() error {
	return errors.Join(p.src.Close(), p.pr.Close())
}

func binds(s ContainerSpec) []string {
	b := []string{s.DataDir + ":/data"}
	if s.DownloadsDir != "" {
		b = append(b, s.DownloadsDir+":/downloads")
	}
	return b
}
