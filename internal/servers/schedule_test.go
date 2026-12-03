package servers_test

import (
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/servers"
)

func TestValidateSchedule(t *testing.T) {
	for _, c := range []struct {
		spec  string
		keep  int
		field string
		code  string
	}{
		{"", 7, "", ""},
		{"0 4 * * *", 7, "", ""},
		{"0 */6 * * *", 1, "", ""},
		{"30 3 * * 1", 100, "", ""},
		{"every night", 7, "spec", "schedule_invalid"},
		{"0 4 * *", 7, "spec", "schedule_invalid"},
		{"0 4 * * *", 0, "keep", "keep_invalid"},
		{"0 4 * * *", 101, "keep", "keep_invalid"},
	} {
		err := servers.ValidateSchedule(c.spec, c.keep)
		if c.code == "" {
			if err != nil {
				t.Errorf("%q %d: %v", c.spec, c.keep, err)
			}
			continue
		}
		if fe := fieldErr(t, err); fe.Field != c.field || fe.Code != c.code {
			t.Errorf("%q %d: %+v", c.spec, c.keep, fe)
		}
	}
}

func TestNextRuns(t *testing.T) {
	after := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	runs := servers.NextRuns("0 4 * * *", after.In(time.UTC), 3)
	if len(runs) != 3 || !runs[0].Equal(time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC)) || !runs[2].Equal(time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("runs = %v", runs)
	}
	if runs := servers.NextRuns("", after, 3); len(runs) != 0 {
		t.Fatalf("disabled: %v", runs)
	}
}

// scheduled sets a clock in UTC and a server created at 2026-12-03 10:00.
func scheduled(t *testing.T) (*env, *atomic.Int64) {
	t.Helper()
	e := newEnv(t)
	clock := &atomic.Int64{}
	set := func(tm time.Time) { clock.Store(tm.UnixNano()) }
	set(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC))
	e.svc.Now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	e.svc.Location = time.UTC
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	return e, clock
}

func at(clock *atomic.Int64, tm time.Time) { clock.Store(tm.UnixNano()) }

func (e *env) autoBackups(t *testing.T) int {
	t.Helper()
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM backups WHERE kind = 'auto'`).Scan(&n)
	return n
}

func (e *env) ranAt(t *testing.T, tm time.Time) {
	t.Helper()
	_, _ = e.svc.DB.Exec(`UPDATE servers SET last_running_at = ? WHERE id = 'survie'`, tm.UTC().Format(time.RFC3339Nano))
}

func TestSchedulerRunsAtSlot(t *testing.T) {
	e, clock := scheduled(t)
	at(clock, time.Date(2026, 12, 4, 3, 59, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 0 {
		t.Fatalf("before the slot: %d", n)
	}
	at(clock, time.Date(2026, 12, 4, 4, 0, 30, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("at the slot: %d", n)
	}
}

func TestSchedulerSkipsWhenNotRunSinceLastBackup(t *testing.T) {
	e, clock := scheduled(t)
	e.ranAt(t, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC))
	at(clock, time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	// Stopped since: the next nights add nothing.
	at(clock, time.Date(2026, 12, 5, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	at(clock, time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("auto backups = %d", n)
	}
	if n := e.events(t, "backup_failed"); n != 0 {
		t.Fatalf("a skip is not a failure: %d", n)
	}
	// It ran again: the next night is backed up.
	e.ranAt(t, time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC))
	at(clock, time.Date(2026, 12, 7, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 2 {
		t.Fatalf("after running again: %d", n)
	}
}

func TestSchedulerCatchesUpOnceAfterDowntime(t *testing.T) {
	e, clock := scheduled(t)
	e.ranAt(t, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	at(clock, time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)) // missed 4th, 5th and 6th at 4:00
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("catch-up backups = %d", n)
	}
}

func TestSchedulerNoCatchUpForLegacyNull(t *testing.T) {
	e, clock := scheduled(t)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET backup_last_slot = NULL`)
	at(clock, time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 0 {
		t.Fatalf("legacy server backed up at once: %d", n)
	}
	at(clock, time.Date(2026, 12, 7, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("next slot: %d", n)
	}
}

func TestUpdateScheduleDoesNotFireImmediately(t *testing.T) {
	e, clock := scheduled(t)
	at(clock, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	if err := e.svc.UpdateSchedule(ctx(), "survie", "0 */6 * * *", 3); err != nil {
		t.Fatal(err)
	}
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 0 {
		t.Fatalf("fired on save: %d", n)
	}
	v := e.state(t, "survie")
	if v.BackupSchedule != "0 */6 * * *" || v.BackupKeep != 3 {
		t.Fatalf("%+v", v.Server)
	}
	at(clock, time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("next slot: %d", n)
	}
	if err := e.svc.UpdateSchedule(ctx(), "survie", "nope", 3); fieldErr(t, err).Code != "schedule_invalid" {
		t.Fatal(err)
	}
}

func TestSchedulerDisabled(t *testing.T) {
	e, clock := scheduled(t)
	_ = e.svc.UpdateSchedule(ctx(), "survie", "", 7)
	at(clock, time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 0 {
		t.Fatalf("disabled: %d", n)
	}
}

func TestSchedulerDiskFullRecordsFailure(t *testing.T) {
	e, clock := scheduled(t)
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 1, 1 << 40, nil }
	at(clock, time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'backup_failed'`).Scan(&details)
	if details != `{"kind":"auto","reason":"disk_full"}` {
		t.Fatalf("details = %q", details)
	}
}

func TestCreateStoresDefaultSchedule(t *testing.T) {
	e := newEnv(t)
	v, err := e.svc.Create(ctx(), valid())
	if err != nil {
		t.Fatal(err)
	}
	if v.BackupSchedule != "0 4 * * *" || v.BackupKeep != 7 {
		t.Fatalf("%q %d", v.BackupSchedule, v.BackupKeep)
	}
	var slot string
	_ = e.svc.DB.QueryRow(`SELECT COALESCE(backup_last_slot, '') FROM servers WHERE id = 'survie'`).Scan(&slot)
	if slot == "" {
		t.Fatal("no starting slot")
	}
	in := valid()
	in.Name, in.Port, in.BackupSchedule, in.BackupKeep = "Créatif", 25566, ptr(""), 3
	v, err = e.svc.Create(ctx(), in)
	if err != nil || v.BackupSchedule != "" || v.BackupKeep != 3 {
		t.Fatalf("%+v %v", v.Server, err)
	}
	in.Name, in.Port, in.BackupSchedule = "Autre", 25567, ptr("nope")
	if fe := fieldErr(t, func() error { _, err := e.svc.Create(ctx(), in); return err }()); fe.Field != "backupSchedule" || fe.Code != "schedule_invalid" {
		t.Fatalf("%+v", fe)
	}
}

// After a reboot the scheduler's first tick meets servers that reconciliation
// is still starting: the catch-up waits for them instead of failing.
func TestSchedulerCatchUpWaitsForStartingServer(t *testing.T) {
	e, clock := scheduled(t)
	e.ranAt(t, time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC))
	e.eng.SetHealth("warden-survie", "starting")
	at(clock, time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)) // machine was off at 4:00
	e.svc.SchedulerTick(ctx())
	if n := e.events(t, "backup_failed"); n != 0 {
		t.Fatalf("a starting server is not a failure: %d", n)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	at(clock, time.Date(2026, 12, 4, 9, 2, 0, 0, time.UTC))
	e.svc.SchedulerTick(ctx())
	if n := e.autoBackups(t); n != 1 {
		t.Fatalf("catch-up once online: %d", n)
	}
}

// A server stuck in a transition does not hold its slot forever.
func TestSchedulerGivesUpOnServerBusyTooLong(t *testing.T) {
	e, clock := scheduled(t)
	e.ranAt(t, time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC))
	e.eng.SetHealth("warden-survie", "starting")
	for m := 0; m <= 31; m++ {
		at(clock, time.Date(2026, 12, 4, 4, m, 0, 0, time.UTC))
		e.svc.SchedulerTick(ctx())
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'backup_failed'`).Scan(&details)
	if details != `{"kind":"auto","reason":"server_busy"}` || e.events(t, "backup_failed") != 1 {
		t.Fatalf("details = %q, failures = %d", details, e.events(t, "backup_failed"))
	}
}
