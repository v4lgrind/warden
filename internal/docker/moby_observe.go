package docker

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

const managedLabel = "warden.managed"

func (m *moby) Events(ctx context.Context) (<-chan Event, error) {
	res := m.c.Events(ctx, client.EventsListOptions{Filters: make(client.Filters).
		Add("type", string(events.ContainerEventType)).
		Add("label", managedLabel+"=true")})
	out := make(chan Event, 16)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case err := <-res.Err:
				_ = err // connection lost or stream ended: closing out tells the caller to resubscribe
				return
			case msg, ok := <-res.Messages:
				if !ok {
					return
				}
				ev, keep := toEvent(msg)
				if !keep {
					continue
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// toEvent keeps the actions Warden acts on and normalizes health statuses.
func toEvent(msg events.Message) (Event, bool) {
	ev := Event{Name: msg.Actor.Attributes["name"], At: time.Unix(0, msg.TimeNano)}
	action := string(msg.Action)
	switch {
	case action == "start", action == "oom":
		ev.Action = action
	case action == "die":
		ev.Action = action
		ev.ExitCode, _ = strconv.Atoi(msg.Actor.Attributes["exitCode"])
	case strings.HasPrefix(action, "health_status"):
		status := strings.TrimSpace(strings.TrimPrefix(action, "health_status:"))
		if status != "healthy" && status != "unhealthy" {
			return Event{}, false
		}
		ev.Action = status
	default:
		return Event{}, false
	}
	return ev, true
}

func (m *moby) stats(ctx context.Context, name string, previous bool) (container.StatsResponse, error) {
	res, err := m.c.ContainerStats(ctx, name, client.ContainerStatsOptions{IncludePreviousSample: previous})
	if err != nil {
		return container.StatsResponse{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var s container.StatsResponse
	err = json.NewDecoder(res.Body).Decode(&s)
	return s, err
}

func memoryMB(s container.MemoryStats) (used, limit int) {
	u := s.Usage
	if inactive := s.Stats["inactive_file"]; inactive < u {
		u -= inactive
	}
	return int(u >> 20), int(s.Limit >> 20)
}

func (m *moby) Stats(ctx context.Context, name string) (Stats, error) {
	s, err := m.stats(ctx, name, true)
	if err != nil {
		return Stats{}, err
	}
	out := Stats{OnlineCPUs: int(s.CPUStats.OnlineCPUs)}
	cpu := float64(s.CPUStats.CPUUsage.TotalUsage) - float64(s.PreCPUStats.CPUUsage.TotalUsage)
	system := float64(s.CPUStats.SystemUsage) - float64(s.PreCPUStats.SystemUsage)
	if cpu > 0 && system > 0 {
		out.CPUCores = cpu / system * float64(out.OnlineCPUs)
	}
	out.MemUsedMB, out.MemLimitMB = memoryMB(s.MemoryStats)
	return out, nil
}

func (m *moby) MemoryUsage(ctx context.Context, name string) (int, int, error) {
	s, err := m.stats(ctx, name, false)
	if err != nil {
		return 0, 0, err
	}
	used, limit := memoryMB(s.MemoryStats)
	return used, limit, nil
}

func (m *moby) ForeignPorts(ctx context.Context) (map[int]bool, error) {
	res, err := m.c.ContainerList(ctx, client.ContainerListOptions{})
	if err != nil {
		return nil, err
	}
	ports := map[int]bool{}
	for _, c := range res.Items {
		if c.Labels[managedLabel] == "true" {
			continue
		}
		for _, p := range c.Ports {
			if p.PublicPort != 0 && p.Type == "tcp" {
				ports[int(p.PublicPort)] = true
			}
		}
	}
	return ports, nil
}
