//go:build integration

package servers_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"warden/internal/servers"
)

// TestPaperWorld: ticks and players, backup and restore, then everything that
// brings a server back by itself: Docker restart, scheduled restart, crash.
func TestPaperWorld(t *testing.T) {
	t.Parallel()
	ctx := asAdmin()
	latest, _, err := catalog.ListFor(ctx, "paper", false)
	if err != nil {
		t.Fatal(err)
	}
	off := ""
	svc, id := online(t, servers.CreateInput{Type: "paper", Version: latest, MemoryMB: 1536, BackupSchedule: &off})
	container := servers.ContainerName(id)

	step(t, "tick time and TPS", func(t *testing.T) {
		ch, stop := svc.SubscribeVitals(id)
		defer stop()
		deadline := time.After(time.Minute)
		for {
			select {
			case v := <-ch:
				if v.TickAvgMs != nil && v.TPS != nil && *v.TPS > 0 {
					return
				}
			case <-deadline:
				t.Fatal("no tick time and TPS from Paper within a minute")
			}
		}
	})

	// With nobody connected: an empty list, an entity read that answers "not
	// found" (shown as n/a), and an action refused before any command.
	step(t, "player commands", func(t *testing.T) {
		players, err := svc.OnlinePlayers(ctx, id)
		if err != nil || len(players) != 0 {
			t.Fatalf("online players = %+v, %v", players, err)
		}
		out, err := exec.Command("docker", "exec", container, "rcon-cli", "--", "data get entity Nobody").CombinedOutput()
		if err != nil {
			t.Fatalf("data get: %v %s", err, out)
		}
		if v, ok := servers.ParseEntityData(string(out)); ok {
			t.Fatalf("an absent player has data: %q (raw %q)", v, out)
		}
		err = svc.DoPlayerAction(ctx, id, servers.PlayerAction{Kind: "gamemode", Player: "Nobody", Mode: "creative"})
		var fe servers.FieldError
		if !errors.As(err, &fe) || fe.Code != "player_offline" {
			t.Fatalf("gamemode on an absent player: %v", err)
		}
	})

	step(t, "hot backup and restore", func(t *testing.T) {
		const goldBlock = "execute if block 0 100 0 minecraft:gold_block"
		// Keep the chunk loaded so the block can be set and tested at any time.
		command(t, svc, id, "forceload add 0 0")
		command(t, svc, id, "setblock 0 100 0 minecraft:gold_block")
		backupID, err := svc.Backup(ctx, id, servers.BackupManual, "avant")
		if err != nil {
			t.Fatal(err)
		}
		command(t, svc, id, "setblock 0 100 0 minecraft:air")
		if out := command(t, svc, id, goldBlock); strings.Contains(out, "passed") {
			t.Fatalf("block still there before restore: %q", out)
		}
		if err := svc.Restore(ctx, id, backupID); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, svc, id, "restore_done", 4*time.Minute)
		if n := countEvents(t, svc, id, "restore_failed"); n != 0 {
			t.Fatalf("restore_failed events: %d", n)
		}
		waitState(t, svc, id, servers.StateOnline, 4*time.Minute)
		if out := command(t, svc, id, goldBlock); !strings.Contains(out, "passed") {
			t.Fatalf("block not back after restore: %q", out)
		}
		if countBackups(t, svc, id, servers.BackupSafety) == 0 {
			t.Fatal("no safety backup")
		}
	})

	// Warden is down and Docker stops its containers (machine or daemon restart).
	if out, err := exec.Command("docker", "stop", container).CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %s %v", out, err)
	}
	if err := svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	supervise(t, svc)
	step(t, "back after a Docker restart", func(t *testing.T) {
		waitState(t, svc, id, servers.StateOnline, 4*time.Minute)
		if n := countEvents(t, svc, id, "crash"); n != 0 {
			t.Fatalf("crash events after a clean Docker restart: %d", n)
		}
		if n := countEvents(t, svc, id, "autostart"); n != 1 {
			t.Fatalf("autostart events: %d, want 1", n)
		}
	})

	// A task due next minute warns the players in the game, then restarts the server.
	step(t, "scheduled restart", func(t *testing.T) {
		if _, err := svc.SaveTask(ctx, id, servers.Task{Action: "restart", Schedule: "* * * * *", Warnings: []int{30, 10},
			WarningText: "Warden redémarre dans {delay}", Lang: "fr", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		svc.SchedulerTick(ctx)
		var log string
		waitView(t, svc, id, 3*time.Minute, "the 10 s warning in latest.log", func(servers.View) bool {
			out, _ := exec.Command("docker", "exec", container, "cat", "/data/logs/latest.log").CombinedOutput()
			log = string(out)
			return strings.Contains(log, "Warden redémarre dans 10 secondes")
		})
		if !strings.Contains(log, "Warden redémarre dans 30 secondes") {
			t.Fatalf("the 30 s warning is missing:\n%s", log)
		}
		waitEvent(t, svc, id, "task_done", 2*time.Minute)
		waitState(t, svc, id, servers.StateOnline, 6*time.Minute)
		if n := countEvents(t, svc, id, "task_failed") + countEvents(t, svc, id, "task_skipped"); n != 0 {
			t.Fatalf("%d failed or skipped runs", n)
		}
	})

	step(t, "relaunched after a crash", func(t *testing.T) {
		if out, err := exec.Command("docker", "kill", "-s", "KILL", container).CombinedOutput(); err != nil {
			t.Fatalf("docker kill: %s %v", out, err)
		}
		waitEvent(t, svc, id, "crash", time.Minute)
		waitState(t, svc, id, servers.StateOnline, 4*time.Minute)
		var attempts int
		if err := svc.DB.QueryRow(`SELECT crash_attempts FROM servers WHERE id = ?`, id).Scan(&attempts); err != nil {
			t.Fatal(err)
		}
		if attempts != 1 {
			t.Fatalf("crash_attempts = %d, want 1", attempts)
		}
	})
}
