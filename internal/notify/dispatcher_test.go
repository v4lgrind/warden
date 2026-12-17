package notify_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"warden/internal/config"
	"warden/internal/notify"
	"warden/internal/store"
)

// sink is a fake Discord: it records titles and can fail on demand.
type sink struct {
	mu     sync.Mutex
	srv    *httptest.Server
	titles []string
	fail   int // answer this status while > 0 requests remain to fail
	status int
}

func newSink(t *testing.T) *sink {
	s := &sink{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.fail > 0 {
			s.fail--
			w.WriteHeader(s.status)
			return
		}
		var p struct {
			Embeds []struct {
				Title string `json:"title"`
			} `json:"embeds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		s.titles = append(s.titles, p.Embeds[0].Title)
		w.WriteHeader(204)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *sink) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.titles...)
}

type world struct {
	db   *sql.DB
	live *config.Live
	now  time.Time
	mu   sync.Mutex
}

func newWorld(t *testing.T, dests string) *world {
	t.Helper()
	dir := t.TempDir()
	yaml := "notifications:\n  language: fr\n  destinations:\n" + dests
	if err := os.WriteFile(filepath.Join(dir, "warden.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := config.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`INSERT INTO servers(id, name, type, mc_version, port, memory_mb, rcon_password, created_at) VALUES ('survie','Survie','vanilla','26.3',25565,2048,'x','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	return &world{db: db, live: config.NewLive(l, nil), now: time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)}
}

func dest(id, url, events string) string {
	return fmt.Sprintf("    - id: %s\n      name: %s\n      type: discord\n      url: %s\n      events: [%s]\n", id, id, url, events)
}

func (w *world) event(t *testing.T, kind string) {
	t.Helper()
	if _, err := w.db.Exec(`INSERT INTO events(at, server_id, kind, details) VALUES (?, 'survie', ?, '{"cause":"oom"}')`,
		w.clock().Format(time.RFC3339Nano), kind); err != nil {
		t.Fatal(err)
	}
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

// dispatcher has a fake clock: every wait moves it forward at once.
func (w *world) dispatcher() *notify.Dispatcher {
	return &notify.Dispatcher{DB: w.db, Settings: w.live, HTTP: &http.Client{Timeout: 2 * time.Second},
		Now: w.clock, PollEvery: 10 * time.Millisecond,
		Delay: func(d time.Duration) <-chan time.Time {
			w.mu.Lock()
			w.now = w.now.Add(d)
			now := w.now
			w.mu.Unlock()
			ch := make(chan time.Time, 1)
			ch <- now
			if d <= 10*time.Millisecond {
				return time.After(d) // polling stays real so the test can act between polls
			}
			return ch
		}}
}

func run(t *testing.T, d *notify.Dispatcher) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return func() { cancel(); <-done }
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// settle waits until every destination has caught up with the journal. A new
// one starts at the latest event: an event written before that is never sent.
func settle(t *testing.T, w *world) {
	t.Helper()
	want := len(w.live.Get().EffectiveDestinations())
	waitFor(t, "destinations caught up", func() bool {
		var n int
		err := w.db.QueryRow(`SELECT COUNT(*) FROM notify_cursors WHERE last_event_id = (SELECT COALESCE(MAX(id), 0) FROM events)`).Scan(&n)
		return err == nil && n == want
	})
}

func TestDispatcherSendsCheckedCategoriesOnly(t *testing.T) {
	s := newSink(t)
	w := newWorld(t, dest("amis", s.srv.URL, "crash"))
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "backup_done")
	w.event(t, "crash")
	w.event(t, "restore_done")
	waitFor(t, "crash sent", func() bool { return len(s.got()) == 1 })
	settle(t, w)
	if got := s.got(); len(got) != 1 || got[0] != "Survie a planté" {
		t.Fatalf("sent %q", got)
	}
}

func TestNewDestinationStartsNow(t *testing.T) {
	s := newSink(t)
	w := newWorld(t, dest("amis", s.srv.URL, "crash"))
	w.event(t, "crash") // before the destination was ever seen
	run(t, w.dispatcher())
	settle(t, w)
	if got := s.got(); len(got) != 0 {
		t.Fatalf("history sent: %q", got)
	}
	w.event(t, "crash")
	waitFor(t, "new crash", func() bool { return len(s.got()) == 1 })
}

func TestDispatcherResumesAfterRestart(t *testing.T) {
	s := newSink(t)
	w := newWorld(t, dest("amis", s.srv.URL, "crash"))
	stop := run(t, w.dispatcher())
	settle(t, w)
	stop()
	w.event(t, "crash") // stored while Warden was down
	run(t, w.dispatcher())
	waitFor(t, "sent after restart", func() bool { return len(s.got()) == 1 })
	settle(t, w)
	if len(s.got()) != 1 {
		t.Fatalf("sent %d times", len(s.got()))
	}
}

func TestDispatcherRetriesThenSends(t *testing.T) {
	s := newSink(t)
	s.fail, s.status = 3, 503
	w := newWorld(t, dest("amis", s.srv.URL, "crash, gave_up"))
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "crash")
	w.event(t, "gave_up")
	waitFor(t, "both sent", func() bool { return len(s.got()) == 2 })
	if got := s.got(); got[0] != "Survie a planté" || got[1] != "Survie a planté trop de fois" {
		t.Fatalf("order: %q", got)
	}
}

func failedEvents(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT details FROM events WHERE kind = 'notify_failed'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var d string
		_ = rows.Scan(&d)
		out = append(out, d)
	}
	return out
}

func TestDispatcherGivesUpAfterAnHour(t *testing.T) {
	s := newSink(t)
	s.fail, s.status = 1000, 503
	w := newWorld(t, dest("amis", s.srv.URL, "crash, gave_up"))
	start := w.clock()
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "crash")
	waitFor(t, "give up", func() bool { return len(failedEvents(t, w.db)) == 1 })
	if el := w.clock().Sub(start); el < time.Hour || el > 2*time.Hour {
		t.Fatalf("gave up after %v", el)
	}
	d := failedEvents(t, w.db)[0]
	if !strings.Contains(d, `"destination":"amis"`) || !strings.Contains(d, `"reason":"http"`) || !strings.Contains(d, `"status":503`) {
		t.Fatalf("details = %s", d)
	}
	s.mu.Lock()
	s.fail = 0
	s.mu.Unlock()
	w.event(t, "gave_up") // the cursor moved on: the next event goes
	waitFor(t, "next sent", func() bool { return len(s.got()) == 1 })
}

func TestClientErrorGivesUpAtOnce(t *testing.T) {
	s := newSink(t)
	s.fail, s.status = 1000, 404
	w := newWorld(t, dest("amis", s.srv.URL, "crash"))
	start := w.clock()
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "crash")
	waitFor(t, "give up", func() bool { return len(failedEvents(t, w.db)) == 1 })
	if el := w.clock().Sub(start); el > time.Minute {
		t.Fatalf("waited %v before giving up on a 404", el)
	}
}

func TestOneDeadDestinationDoesNotBlockOthers(t *testing.T) {
	dead, ok := newSink(t), newSink(t)
	dead.fail, dead.status = 1000, 503
	w := newWorld(t, dest("dead", dead.srv.URL, "crash")+dest("ok", ok.srv.URL, "crash"))
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "crash")
	waitFor(t, "healthy destination", func() bool { return len(ok.got()) == 1 })
}

func TestSendErrorHidesURL(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	url := closed.URL + "/api/webhooks/1/TOKEN-SECRET"
	closed.Close()
	w := newWorld(t, dest("amis", url, "crash"))
	run(t, w.dispatcher())
	settle(t, w)
	w.event(t, "crash")
	waitFor(t, "give up", func() bool { return len(failedEvents(t, w.db)) == 1 })
	var all string
	_ = w.db.QueryRow(`SELECT group_concat(details, ' ') FROM events`).Scan(&all)
	if strings.Contains(all, "TOKEN-SECRET") || strings.Contains(all, "127.0.0.1") {
		t.Fatalf("URL leaked into the journal: %s", all)
	}
}

func TestDispatcherTest(t *testing.T) {
	s := newSink(t)
	w := newWorld(t, dest("amis", s.srv.URL, "crash"))
	d := w.dispatcher()
	if err := d.Test(context.Background(), w.live.Get().EffectiveDestinations()[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.got(); len(got) != 1 || got[0] != "Test de Warden" {
		t.Fatalf("sent %q", got)
	}
}
