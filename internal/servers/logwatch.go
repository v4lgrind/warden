package servers

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"strings"
	"time"

	"warden/internal/console"
	"warden/internal/mclog"
)

const (
	lagWindow       = 5 * time.Minute
	lagCount        = 3
	lagQuiet        = 30 * time.Minute
	excerptLines    = 20
	defaultLogFlush = 2 * time.Second
)

// detection is something worth telling the admin, found in the logs.
type detection struct {
	Kind      string // EventLogError, EventLogStartupError or EventLag
	Signature string
	Excerpt   string
	Badge     bool // flag the server (dashboard card, Logs tab)
}

// detector finds errors and lag in the log of one run of a server.
type detector struct {
	session    time.Time
	seen       map[string]bool
	lags       []time.Time
	quietUntil time.Time
}

// reset starts a new session (the container started again).
func (d *detector) reset(session time.Time) { *d = detector{session: session} }

func (d *detector) feed(e mclog.Entry, now time.Time, online func() bool) []detection {
	if mclog.IsCantKeepUp(e) {
		cut := now.Add(-lagWindow)
		kept := d.lags[:0]
		for _, t := range d.lags {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		d.lags = append(kept, now)
		if len(d.lags) >= lagCount && !now.Before(d.quietUntil) {
			d.lags, d.quietUntil = nil, now.Add(lagQuiet)
			return []detection{{Kind: EventLag, Signature: "cant_keep_up", Excerpt: e.Text, Badge: true}}
		}
		return nil
	}
	if !mclog.IsError(e) {
		return nil
	}
	sig := mclog.Signature(e)
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	if d.seen[sig] {
		return nil
	}
	d.seen[sig] = true
	lines := strings.Split(e.Text, "\n")
	excerpt := strings.Join(lines[:min(len(lines), excerptLines)], "\n")
	if online() {
		return []detection{{Kind: EventLogError, Signature: sig, Excerpt: excerpt, Badge: true}}
	}
	// Many modded servers log errors at every start: listed, not flagged.
	return []detection{{Kind: EventLogStartupError, Signature: sig, Excerpt: excerpt}}
}

type logWatcher struct {
	startedAt time.Time
	cancel    context.CancelFunc
}

// ensureLogWatch follows the output of a running server (one watcher per run).
func (s *Service) ensureLogWatch(ctx context.Context, id string, startedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.logWatchers[id]; ok {
		if w.startedAt.Equal(startedAt) {
			return
		}
		w.cancel()
	}
	if s.logWatchers == nil {
		s.logWatchers = map[string]*logWatcher{}
	}
	wctx, cancel := context.WithCancel(ctx)
	s.logWatchers[id] = &logWatcher{startedAt: startedAt, cancel: cancel}
	go s.watchLogs(wctx, id, startedAt)
}

func (s *Service) stopLogWatch(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.logWatchers[id]; ok {
		w.cancel()
		delete(s.logWatchers, id)
	}
}

func (s *Service) watchLogs(ctx context.Context, id string, startedAt time.Time) {
	rc, err := s.Engine.Logs(ctx, containerName(id), 0, true)
	if err != nil {
		return // the next sweep tries again once the watcher is gone
	}
	defer func() { _ = rc.Close() }()
	lines := make(chan string, 256)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case lines <- console.Clean(sc.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	flushAfter := s.LogFlushAfter
	if flushAfter == 0 {
		flushAfter = defaultLogFlush
	}
	var d detector
	d.reset(startedAt)
	var asm mclog.Assembler
	online := func() bool { return s.everHealthy(ctx, id, startedAt) }
	handle := func(e mclog.Entry) {
		for _, det := range d.feed(e, s.now(), online) {
			s.reportDetection(ctx, id, det)
		}
	}
	var patterns patternMatcher
	gen := -1
	matchLine := func(l string) {
		if g := s.patternGeneration(id); g != gen {
			ps, err := s.LogPatterns(ctx, id)
			if err != nil {
				return
			}
			patterns.load(ps)
			gen = g
		}
		for _, h := range patterns.feed(l, s.now()) {
			s.reportPattern(ctx, id, h)
		}
	}
	idle := time.NewTimer(flushAfter)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case l, ok := <-lines:
			if !ok {
				if e, ok := asm.Flush(); ok {
					handle(e)
				}
				s.forgetLogWatch(id, startedAt)
				return
			}
			matchLine(l)
			if e, ok := asm.Feed(l); ok {
				handle(e)
			}
			idle.Reset(flushAfter)
		case <-idle.C:
			// A quiet log: the last entry is complete (a trace is written at once).
			if e, ok := asm.Flush(); ok {
				handle(e)
			}
		}
	}
}

// forgetLogWatch lets the next sweep start a new watcher after the stream ended.
func (s *Service) forgetLogWatch(id string, startedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.logWatchers[id]; ok && w.startedAt.Equal(startedAt) {
		w.cancel()
		delete(s.logWatchers, id)
	}
}

func (s *Service) reportDetection(ctx context.Context, id string, det detection) {
	s.event(ctx, id, det.Kind, map[string]any{"signature": det.Signature, "excerpt": det.Excerpt})
	if det.Badge {
		s.flagLogs(ctx, id)
	}
}

func (s *Service) flagLogs(ctx context.Context, id string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET logs_alert_at = COALESCE(logs_alert_at, ?) WHERE id = ?`,
		s.now().UTC().Format(time.RFC3339Nano), id)
}

// checkCrashReports reports a crash report written during the server's last
// run and not reported yet.
func (s *Service) checkCrashReports(ctx context.Context, id string, startedAt time.Time) {
	root, err := s.dataRoot(id)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), "crash-reports")
	if err != nil {
		return
	}
	after := startedAt
	var last sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT details FROM events WHERE server_id = ? AND kind = ? ORDER BY id DESC LIMIT 1`,
		id, EventCrashReport).Scan(&last)
	var prev struct {
		File     string    `json:"file"`
		Modified time.Time `json:"modified"`
	}
	if last.Valid && json.Unmarshal([]byte(last.String), &prev) == nil && prev.Modified.After(after) {
		after = prev.Modified
	}
	var newest string
	var newestAt time.Time
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().After(after) || !info.ModTime().After(newestAt) {
			continue
		}
		newest, newestAt = e.Name(), info.ModTime()
	}
	// Seen while Minecraft was still writing it: its time moved, it is the same report.
	if newest == "" || "crash-reports/"+newest == prev.File {
		return
	}
	s.event(ctx, id, EventCrashReport, map[string]any{"file": "crash-reports/" + newest, "modified": newestAt.UTC()})
	s.flagLogs(ctx, id)
}

// LogsSeen clears the server's error badge (the admin opened its logs).
func (s *Service) LogsSeen(ctx context.Context, id string) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET logs_alert_at = NULL WHERE id = ?`, id)
	return err
}
