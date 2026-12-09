package servers_test

import (
	"strings"
	"testing"
	"time"
)

func TestAddLogPatternValidates(t *testing.T) {
	e := createdServer(t)
	for i := range 20 {
		if _, err := e.svc.AddLogPattern(ctx(), "survie", "", "p"+strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
	}
	e2 := createdServer(t)
	for _, c := range []struct {
		svc         func() error
		field, code string
	}{
		{func() error { _, err := e2.svc.AddLogPattern(ctx(), "survie", "", "a(b"); return err }, "pattern", "pattern_invalid"},
		{func() error { _, err := e2.svc.AddLogPattern(ctx(), "survie", "", "  "); return err }, "pattern", "pattern_invalid"},
		{func() error {
			_, err := e2.svc.AddLogPattern(ctx(), "survie", "", strings.Repeat("a", 201))
			return err
		}, "pattern", "pattern_too_long"},
		{func() error {
			_, err := e2.svc.AddLogPattern(ctx(), "survie", strings.Repeat("n", 61), "a")
			return err
		}, "name", "name_too_long"},
		{func() error { _, err := e.svc.AddLogPattern(ctx(), "survie", "", "one more"); return err }, "pattern", "pattern_limit"},
	} {
		fe := fieldErr(t, c.svc())
		if fe.Field != c.field || fe.Code != c.code {
			t.Errorf("got %+v, want %s/%s", fe, c.field, c.code)
		}
	}
	ps, err := e2.svc.LogPatterns(ctx(), "survie")
	if err != nil || len(ps) != 0 {
		t.Fatalf("invalid patterns stored: %v %v", ps, err)
	}
}

func TestLogPatternCRUD(t *testing.T) {
	e := createdServer(t)
	p, err := e.svc.AddLogPattern(ctx(), "survie", "Griefer", `<griefer>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.UpdateLogPattern(ctx(), "survie", p.ID, "Grief", `(?i)grief`); err != nil {
		t.Fatal(err)
	}
	ps, _ := e.svc.LogPatterns(ctx(), "survie")
	if len(ps) != 1 || ps[0].Name != "Grief" || ps[0].Pattern != `(?i)grief` {
		t.Fatalf("patterns = %+v", ps)
	}
	if err := e.svc.RemoveLogPattern(ctx(), "survie", p.ID); err != nil {
		t.Fatal(err)
	}
	if ps, _ := e.svc.LogPatterns(ctx(), "survie"); len(ps) != 0 {
		t.Fatalf("patterns = %+v", ps)
	}
}

func watchedServer(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	waitFor(t, "healthy seen", func() bool {
		var at string
		_ = e.svc.DB.QueryRow(`SELECT COALESCE(healthy_at, '') FROM servers WHERE id = 'survie'`).Scan(&at)
		return at != ""
	})
	time.Sleep(30 * time.Millisecond) // let the watcher attach
	return e
}

func TestLogWatchRaisesPatternEvent(t *testing.T) {
	e := watchedServer(t)
	if _, err := e.svc.AddLogPattern(ctx(), "survie", "Arrivée", `joined the game`); err != nil {
		t.Fatal(err)
	}
	e.eng.Emit("warden-survie", "\x1b[0m[14:02:02] [Server thread/INFO]: Alex joined the game")
	waitFor(t, "pattern event", func() bool { return e.events(t, "log_pattern") == 1 })
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'log_pattern'`).Scan(&details)
	if !strings.Contains(details, `"name":"Arrivée"`) || !strings.Contains(details, "Alex joined the game") || strings.Contains(details, "\x1b") {
		t.Fatalf("details = %s", details)
	}
}

func TestPatternChangeReloadsWatcher(t *testing.T) {
	e := watchedServer(t)
	e.eng.Emit("warden-survie", "[14:02:02] [Server thread/INFO]: Alex joined the game")
	time.Sleep(50 * time.Millisecond)
	if _, err := e.svc.AddLogPattern(ctx(), "survie", "", `left the game`); err != nil {
		t.Fatal(err)
	}
	e.eng.Emit("warden-survie", "[14:03:02] [Server thread/INFO]: Alex left the game")
	waitFor(t, "pattern added while running", func() bool { return e.events(t, "log_pattern") == 1 })
}

func TestDeleteForgetsPatterns(t *testing.T) {
	e := stoppedServer(t)
	if _, err := e.svc.AddLogPattern(ctx(), "survie", "", "x"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM log_patterns`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d patterns left", n)
	}
}
