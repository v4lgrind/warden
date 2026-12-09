package servers_test

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/servers"
)

func restartTask() servers.Task {
	return servers.Task{Action: "restart", Schedule: "0 4 * * *", Warnings: []int{300, 60, 10},
		WarningText: "Redémarrage dans {delay} !", Lang: "fr", Enabled: true}
}

// tasked is a running server with instant waits and the RCON commands recorded.
func tasked(t *testing.T) (*env, *atomic.Int64, func() []string) {
	t.Helper()
	e, clock := scheduled(t)
	e.svc.Delay = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Time{}
		return ch
	}
	return e, clock, rcon(e, nil)
}

func (e *env) tick(t *testing.T) {
	t.Helper()
	e.svc.SchedulerTick(ctx())
	e.svc.Wait()
}

func TestSaveTaskValidates(t *testing.T) {
	e := createdServer(t)
	for _, c := range []struct {
		edit        func(*servers.Task)
		field, code string
	}{
		{func(k *servers.Task) { k.Schedule = "every night" }, "schedule", "schedule_invalid"},
		{func(k *servers.Task) { k.Action = "backup" }, "action", "action_invalid"},
		{func(k *servers.Task) { k.Action, k.Command = "command", "" }, "command", "command_invalid"},
		{func(k *servers.Task) { k.Action, k.Command = "command", strings.Repeat("a", 1001) }, "command", "command_invalid"},
		{func(k *servers.Task) { k.Warnings = []int{4} }, "warnings", "warnings_invalid"},
		{func(k *servers.Task) { k.Warnings = []int{3601} }, "warnings", "warnings_invalid"},
		{func(k *servers.Task) { k.Warnings = []int{60, 60} }, "warnings", "warnings_invalid"},
		{func(k *servers.Task) { k.Warnings = []int{5, 10, 20, 30, 40, 50} }, "warnings", "warnings_invalid"},
		{func(k *servers.Task) { k.WarningText = "Redémarrage bientôt" }, "warningText", "warning_text_invalid"},
		{func(k *servers.Task) { k.WarningText = strings.Repeat("a", 250) + "{delay}" }, "warningText", "warning_text_invalid"},
	} {
		k := restartTask()
		c.edit(&k)
		_, err := e.svc.SaveTask(ctx(), "survie", k)
		if fe := fieldErr(t, err); fe.Field != c.field || fe.Code != c.code {
			t.Errorf("got %+v, want %s/%s", fe, c.field, c.code)
		}
	}
	if ts, _ := e.svc.Tasks(ctx(), "survie"); len(ts) != 0 {
		t.Fatalf("invalid tasks stored: %+v", ts)
	}
	k := restartTask()
	k.WarningText = ""
	saved, err := e.svc.SaveTask(ctx(), "survie", k)
	if err != nil || saved.ID == 0 || saved.Next == nil {
		t.Fatalf("saved %+v, %v", saved, err)
	}
}

func TestTaskTextRejectsControlChars(t *testing.T) {
	e := createdServer(t)
	for _, k := range []servers.Task{
		{Action: "restart", Schedule: "0 4 * * *", WarningText: "a\n{delay}"},
		{Action: "restart", Schedule: "0 4 * * *", WarningText: "§c{delay}"},
		{Action: "command", Schedule: "0 4 * * *", Command: "say hi\nop bob"},
		{Action: "command", Schedule: "0 4 * * *", Command: "say \u0007"},
	} {
		if _, err := e.svc.SaveTask(ctx(), "survie", k); err == nil {
			t.Errorf("accepted %+v", k)
		}
	}
}

func TestScheduledRestartWarnsThenRestarts(t *testing.T) {
	e, clock, got := tasked(t)
	if _, err := e.svc.SaveTask(ctx(), "survie", restartTask()); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 4, 3, 55, 30, 0, time.UTC))
	stopsBefore := e.eng.CallCount("stop warden-survie")
	startsBefore := e.eng.CallCount("start warden-survie")
	// The server is healthy again once restarted.
	e.svc.Delay = func(time.Duration) <-chan time.Time {
		if e.eng.CallCount("start warden-survie") > startsBefore {
			e.eng.SetHealth("warden-survie", "healthy")
		}
		ch := make(chan time.Time, 1)
		ch <- time.Time{}
		return ch
	}
	e.tick(t)
	var says []string
	for _, c := range got() {
		if strings.HasPrefix(c, "say ") {
			says = append(says, c)
		}
	}
	want := []string{"say Redémarrage dans 5 minutes !", "say Redémarrage dans 1 minute !", "say Redémarrage dans 10 secondes !"}
	if !slices.Equal(says, want) {
		t.Fatalf("says = %q", says)
	}
	if e.eng.CallCount("stop warden-survie") != stopsBefore+1 {
		t.Fatal("not restarted")
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'task_done'`).Scan(&details)
	if !strings.Contains(details, `"action":"restart"`) {
		t.Fatalf("task_done details = %q", details)
	}
	var audits int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'server.restart'`).Scan(&audits)
	if audits != 0 {
		t.Fatalf("a scheduled restart is not an admin action: %d audit rows", audits)
	}
}

func TestScheduledCommandRuns(t *testing.T) {
	e, clock, got := tasked(t)
	k := servers.Task{Action: "command", Command: "/save-all flush", Schedule: "0 4 * * *", Enabled: true}
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 4, 3, 59, 30, 0, time.UTC))
	e.tick(t)
	if !slices.Contains(got(), "save-all flush") {
		t.Fatalf("commands = %q", got())
	}
	if n := e.events(t, "task_done"); n != 1 {
		t.Fatalf("task_done = %d", n)
	}
}

func TestTaskSkippedWhenStopped(t *testing.T) {
	e, clock, got := tasked(t)
	if _, err := e.svc.SaveTask(ctx(), "survie", restartTask()); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	starts := e.eng.CallCount("start warden-survie")
	at(clock, time.Date(2026, 12, 4, 3, 59, 30, 0, time.UTC))
	e.tick(t)
	if n := e.events(t, "task_skipped"); n != 1 {
		t.Fatalf("task_skipped = %d", n)
	}
	if e.eng.CallCount("start warden-survie") != starts || e.events(t, "task_done") != 0 {
		t.Fatal("a stopped server was started by a task")
	}
	for _, c := range got() {
		if strings.HasPrefix(c, "say ") {
			t.Fatalf("warned a stopped server: %q", c)
		}
	}
}

func TestTaskNoCatchUp(t *testing.T) {
	e, clock, _ := tasked(t)
	k := servers.Task{Action: "command", Command: "save-all", Schedule: "0 4 * * *", Enabled: true}
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)) // Warden was off on the 4th, 5th and 6th at 4:00
	e.tick(t)
	if n := e.events(t, "task_done"); n != 0 {
		t.Fatalf("caught up: %d", n)
	}
	at(clock, time.Date(2026, 12, 7, 3, 59, 30, 0, time.UTC))
	e.tick(t)
	if n := e.events(t, "task_done"); n != 1 {
		t.Fatalf("next slot: %d", n)
	}
}

func TestTaskRunsOncePerSlot(t *testing.T) {
	e, clock, _ := tasked(t)
	k := servers.Task{Action: "command", Command: "save-all", Schedule: "0 4 * * *", Enabled: true}
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 4, 3, 59, 30, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	e.svc.SchedulerTick(ctx())
	e.svc.Wait()
	at(clock, time.Date(2026, 12, 4, 4, 0, 20, 0, time.UTC))
	e.tick(t)
	if n := e.events(t, "task_done"); n != 1 {
		t.Fatalf("task_done = %d", n)
	}
}

func TestDisabledTaskDoesNotRun(t *testing.T) {
	e, clock, _ := tasked(t)
	k := servers.Task{Action: "command", Command: "save-all", Schedule: "0 4 * * *", Enabled: false}
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 4, 3, 59, 30, 0, time.UTC))
	e.tick(t)
	if n := e.events(t, "task_done"); n != 0 {
		t.Fatalf("task_done = %d", n)
	}
}

func TestTaskCRUD(t *testing.T) {
	e := createdServer(t)
	k, err := e.svc.SaveTask(ctx(), "survie", restartTask())
	if err != nil {
		t.Fatal(err)
	}
	k.Schedule = "30 5 * * 1"
	k.Warnings = nil
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err != nil {
		t.Fatal(err)
	}
	ts, _ := e.svc.Tasks(ctx(), "survie")
	if len(ts) != 1 || ts[0].Schedule != "30 5 * * 1" || len(ts[0].Warnings) != 0 {
		t.Fatalf("tasks = %+v", ts)
	}
	if err := e.svc.RemoveTask(ctx(), "survie", k.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveTask(ctx(), "survie", k.ID); err == nil {
		t.Fatal("removed twice")
	}
	k.ID = 999
	if _, err := e.svc.SaveTask(ctx(), "survie", k); err == nil {
		t.Fatal("updated a missing task")
	}
}

func TestDeleteForgetsTasks(t *testing.T) {
	e := stoppedServer(t)
	if _, err := e.svc.SaveTask(ctx(), "survie", restartTask()); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM scheduled_tasks`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d tasks left", n)
	}
}

// A scheduled restart whose server never comes back is a failure, not a success.
func TestScheduledRestartFailsWhenServerDoesNotReturn(t *testing.T) {
	e, clock, _ := tasked(t)
	if _, err := e.svc.SaveTask(ctx(), "survie", restartTask()); err != nil {
		t.Fatal(err)
	}
	at(clock, time.Date(2026, 12, 4, 3, 59, 50, 0, time.UTC))
	e.tick(t) // the fake container stays "starting" after the restart
	if n := e.events(t, "task_done"); n != 0 {
		t.Fatalf("task_done = %d for a server that did not come back", n)
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'task_failed'`).Scan(&details)
	if !strings.Contains(details, `"error":"not_back"`) {
		t.Fatalf("task_failed details = %q", details)
	}
}
