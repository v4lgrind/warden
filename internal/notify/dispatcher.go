package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sync"
	"time"

	"warden/internal/config"
)

// retryDelays are the waits after each failed send; the last repeats until
// giveUpAfter has passed since the first failure.
var retryDelays = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}

const (
	giveUpAfter = time.Hour
	sendTimeout = 10 * time.Second
	batch       = 50
)

// Dispatcher delivers journal events to every destination. Each destination
// keeps a cursor in the database: an event is sent once, in order, even
// across a restart of Warden or an outage of the destination.
type Dispatcher struct {
	DB       *sql.DB
	Settings *config.Live
	HTTP     *http.Client // default: a client with a 10 s timeout
	Now      func() time.Time
	// Delay waits (default time.After). Tests make it instant.
	Delay     func(time.Duration) <-chan time.Time
	PollEvery time.Duration // default 2 s
	// Log hears about database errors (default stderr).
	Log func(string)
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Dispatcher) wait(ctx context.Context, dur time.Duration) bool {
	ch := time.After(dur)
	if d.Delay != nil {
		ch = d.Delay(dur)
	}
	select {
	case <-ctx.Done():
		return false
	case <-ch:
		return true
	}
}

func (d *Dispatcher) client() *http.Client {
	if d.HTTP != nil {
		return d.HTTP
	}
	return &http.Client{Timeout: sendTimeout}
}

func (d *Dispatcher) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if d.Log != nil {
		d.Log(msg)
		return
	}
	_, _ = fmt.Fprintln(os.Stderr, "notify:", msg)
}

func (d *Dispatcher) poll() time.Duration {
	if d.PollEvery > 0 {
		return d.PollEvery
	}
	return 2 * time.Second
}

type worker struct {
	dest   config.Destination
	cancel context.CancelFunc
	done   chan struct{}
}

// Run sends until ctx ends. It follows changes of the destination list.
func (d *Dispatcher) Run(ctx context.Context) {
	workers := map[string]*worker{}
	stop := func(w *worker) { w.cancel(); <-w.done }
	defer func() {
		for _, w := range workers {
			stop(w)
		}
	}()
	for {
		seen := map[string]bool{}
		for _, dest := range d.Settings.Get().EffectiveDestinations() {
			seen[dest.ID] = true
			if w, ok := workers[dest.ID]; ok {
				if reflect.DeepEqual(w.dest, dest) {
					continue
				}
				stop(w) // changed: same cursor, new settings
			}
			wctx, cancel := context.WithCancel(ctx)
			w := &worker{dest: dest, cancel: cancel, done: make(chan struct{})}
			workers[dest.ID] = w
			go func() { defer close(w.done); d.serve(wctx, dest) }()
		}
		for id, w := range workers {
			if !seen[id] {
				stop(w)
				delete(workers, id)
				_, _ = d.DB.ExecContext(ctx, `DELETE FROM notify_cursors WHERE destination_id = ?`, id)
			}
		}
		if !d.wait(ctx, d.poll()) {
			return
		}
	}
}

// cursor returns where dest is in the journal. A new destination starts at
// the latest event: no history is sent.
func (d *Dispatcher) cursor(ctx context.Context, id string) (int64, error) {
	_, err := d.DB.ExecContext(ctx, `INSERT OR IGNORE INTO notify_cursors(destination_id, last_event_id, updated_at)
		VALUES (?, (SELECT COALESCE(MAX(id), 0) FROM events), ?)`, id, d.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	var last int64
	err = d.DB.QueryRowContext(ctx, `SELECT last_event_id FROM notify_cursors WHERE destination_id = ?`, id).Scan(&last)
	return last, err
}

func (d *Dispatcher) advance(ctx context.Context, id string, to int64) error {
	_, err := d.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE notify_cursors SET last_event_id = ?, updated_at = ? WHERE destination_id = ?`,
		to, d.now().UTC().Format(time.RFC3339Nano), id)
	return err
}

func (d *Dispatcher) pending(ctx context.Context, after int64) ([]Event, error) {
	rows, err := d.DB.QueryContext(ctx, `SELECT e.id, e.at, e.server_id, COALESCE(s.name, ''), e.kind, COALESCE(e.details, '')
		FROM events e LEFT JOIN servers s ON s.id = e.server_id WHERE e.id > ? ORDER BY e.id LIMIT ?`, after, batch)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var ev Event
		var at, details string
		if err := rows.Scan(&ev.ID, &at, &ev.ServerID, &ev.ServerName, &ev.Kind, &details); err != nil {
			return nil, err
		}
		ev.At, _ = time.Parse(time.RFC3339Nano, at)
		if details != "" {
			_ = json.Unmarshal([]byte(details), &ev.Details)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (d *Dispatcher) serve(ctx context.Context, dest config.Destination) {
	last, err := d.cursor(ctx, dest.ID)
	if err != nil {
		if ctx.Err() == nil {
			d.logf("cursor of %s: %v", dest.ID, err)
		}
		return
	}
	ticked := map[string]bool{}
	for _, e := range dest.Events {
		ticked[e] = true
	}
	for {
		events, err := d.pending(ctx, last)
		if err != nil && ctx.Err() == nil {
			d.logf("read events: %v", err)
		}
		for _, ev := range events {
			if cat, ok := CategoryOf(ev.Kind, ev.Details); ok && ticked[cat] {
				if !d.deliver(ctx, dest, ev) {
					return // stopped while retrying: the cursor stays before ev
				}
			}
			if err := d.advance(ctx, dest.ID, ev.ID); err != nil {
				d.logf("cursor of %s: %v", dest.ID, err)
				return
			}
			last = ev.ID
		}
		if len(events) == batch {
			continue
		}
		if !d.wait(ctx, d.poll()) {
			return
		}
	}
}

// deliver sends ev, retrying for an hour. It returns false only when ctx
// ended first; giving up is recorded in the journal and returns true.
func (d *Dispatcher) deliver(ctx context.Context, dest config.Destination, ev Event) bool {
	cfg := d.Settings.Get()
	m := Render(ev, cfg.Notifications.Language, cfg.Server.PublicURL)
	var first time.Time
	for attempt := 0; ; attempt++ {
		sctx, cancel := context.WithTimeout(ctx, sendTimeout)
		err := Send(sctx, d.client(), dest, m)
		cancel()
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		var se *SendError
		if !errors.As(err, &se) {
			se = &SendError{Reason: "network"}
		}
		if attempt == 0 {
			first = d.now()
		}
		wait := retryDelays[min(attempt, len(retryDelays)-1)]
		wait = max(wait, se.RetryAfter)
		if se.Permanent() || d.now().Sub(first) >= giveUpAfter {
			d.giveUp(ctx, dest, ev, se)
			return true
		}
		if !d.wait(ctx, wait) {
			return false
		}
	}
}

var failedMu sync.Mutex

func (d *Dispatcher) giveUp(ctx context.Context, dest config.Destination, ev Event, se *SendError) {
	details := map[string]any{"destination": dest.Name, "destinationId": dest.ID, "eventId": ev.ID, "reason": se.Reason}
	if se.Status != 0 {
		details["status"] = se.Status
	}
	b, _ := json.Marshal(details)
	failedMu.Lock()
	defer failedMu.Unlock()
	if _, err := d.DB.ExecContext(context.WithoutCancel(ctx), `INSERT INTO events(at, server_id, kind, details) VALUES (?, ?, 'notify_failed', ?)`,
		d.now().UTC().Format(time.RFC3339Nano), ev.ServerID, string(b)); err != nil {
		d.logf("record failed notification: %v", err)
	}
}

// Test sends a test message to dest and says how it went.
func (d *Dispatcher) Test(ctx context.Context, dest config.Destination) error {
	cfg := d.Settings.Get()
	m := Render(Event{Kind: "test", At: d.now()}, cfg.Notifications.Language, "")
	sctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	return Send(sctx, d.client(), dest, m)
}
