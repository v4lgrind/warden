package servers

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// defaultVitalsEvery is how often a watched server is measured.
const defaultVitalsEvery = 2 * time.Second

// Vitals is one live measurement of a server. Nil fields are unavailable
// (server stopped, command unknown to this version or type).
type Vitals struct {
	At                                 time.Time
	TickAvgMs, TickP95Ms, TickTargetMs *float64
	TPS                                *float64
	CPUCores                           *float64
	OnlineCPUs                         int
	MemUsedMB, MemLimitMB              *int
	Players                            *Players
}

var (
	tickAvg = regexp.MustCompile(`Average time per tick:\s*([\d.]+)\s*ms\s*\(Target:\s*([\d.]+)\s*ms\)`)
	tickP95 = regexp.MustCompile(`P95:\s*([\d.]+)\s*ms`)
	tpsLine = regexp.MustCompile(`TPS from last 1m, 5m, 15m:\s*\*?([\d.]+)`)
)

// ParseTickQuery reads the answer of "tick query" (Minecraft 1.20.3+, all types).
func ParseTickQuery(out string) (avgMs, p95Ms, targetMs float64, ok bool) {
	out = sectionCode.ReplaceAllString(out, "")
	m := tickAvg.FindStringSubmatch(out)
	if m == nil {
		return 0, 0, 0, false
	}
	avgMs, err1 := strconv.ParseFloat(m[1], 64)
	targetMs, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || targetMs <= 0 {
		return 0, 0, 0, false
	}
	if p := tickP95.FindStringSubmatch(out); p != nil {
		p95Ms, _ = strconv.ParseFloat(p[1], 64)
	}
	return avgMs, p95Ms, targetMs, true
}

// ParseTPS reads the 1-minute value of Paper's "tps" command.
func ParseTPS(out string) (float64, bool) {
	m := tpsLine.FindStringSubmatch(sectionCode.ReplaceAllString(out, ""))
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	return v, err == nil
}

// TPSFromTick estimates ticks per second from the average tick time: a server
// never runs faster than its target rate.
func TPSFromTick(avgMs, targetMs float64) float64 {
	return math.Round(10*1000/math.Max(avgMs, targetMs)) / 10
}

type vitalsHub struct {
	subs   map[chan Vitals]struct{}
	cancel context.CancelFunc
}

// SubscribeVitals streams measurements of a server about every 2 s. All
// subscribers of a server share one collector, which runs only while someone
// is subscribed. Call the returned function to unsubscribe.
func (s *Service) SubscribeVitals(id string) (<-chan Vitals, func()) {
	ch := make(chan Vitals, 1)
	s.mu.Lock()
	if s.vitals == nil {
		s.vitals = map[string]*vitalsHub{}
	}
	hub, ok := s.vitals[id]
	if !ok {
		ctx, cancel := context.WithCancel(context.Background())
		hub = &vitalsHub{subs: map[chan Vitals]struct{}{}, cancel: cancel}
		s.vitals[id] = hub
		go s.collectVitals(ctx, id, hub)
	}
	hub.subs[ch] = struct{}{}
	s.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(hub.subs, ch)
			if len(hub.subs) == 0 {
				hub.cancel()
				if s.vitals[id] == hub {
					delete(s.vitals, id)
				}
			}
		})
	}
}

func (s *Service) collectVitals(ctx context.Context, id string, hub *vitalsHub) {
	every := s.VitalsEvery
	if every == 0 {
		every = defaultVitalsEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		v := s.measure(ctx, id)
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		for ch := range hub.subs {
			select { // keep only the latest measurement for a slow reader
			case <-ch:
			default:
			}
			ch <- v
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) measure(ctx context.Context, id string) Vitals {
	v := Vitals{At: s.now().UTC()}
	sv, err := s.load(ctx, id)
	if err != nil {
		return v
	}
	st, err := s.Engine.Inspect(ctx, containerName(id))
	if err != nil || !st.Running {
		return v
	}
	name := containerName(id)
	if stats, err := s.Engine.Stats(ctx, name); err == nil {
		cores := math.Round(stats.CPUCores*100) / 100
		v.CPUCores, v.OnlineCPUs = &cores, stats.OnlineCPUs
		v.MemUsedMB, v.MemLimitMB = &stats.MemUsedMB, &stats.MemLimitMB
	}
	if st.Health != "healthy" {
		return v // the console does not answer yet
	}
	rcon := func(cmd string) string {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, err := s.Engine.Exec(cctx, name, "rcon-cli", "--", cmd)
		if err != nil {
			return ""
		}
		return out
	}
	if avg, p95, target, ok := ParseTickQuery(rcon("tick query")); ok {
		v.TickAvgMs, v.TickP95Ms, v.TickTargetMs = &avg, &p95, &target
		tps := TPSFromTick(avg, target)
		v.TPS = &tps
	}
	if sv.Type == "paper" {
		if tps, ok := ParseTPS(rcon("tps")); ok {
			v.TPS = &tps
		}
	}
	if p, ok := ParseList(rcon("list")); ok {
		v.Players = &p
	}
	return v
}
