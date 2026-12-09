//go:build integration

package servers_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/servers"
)

// TestPlayerCommandsOnRealServer: on a real Paper with nobody connected,
// the player list is empty, an entity read answers "not found" (shown as n/a)
// and an action on an absent player is refused before any command.
func TestPlayerCommandsOnRealServer(t *testing.T) {
	svc, id := paperOnline(t)
	ctx := audit.WithActor(context.Background(), "integration")

	players, err := svc.OnlinePlayers(ctx, id)
	if err != nil || len(players) != 0 {
		t.Fatalf("online players = %+v, %v", players, err)
	}
	out, err := exec.Command("docker", "exec", servers.ContainerName(id), "rcon-cli", "--", "data get entity Nobody").CombinedOutput()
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
}

// TestScheduledRestartOnRealServer: a task due next minute warns the players
// in the game (seen in latest.log), restarts the server, which comes back.
func TestScheduledRestartOnRealServer(t *testing.T) {
	svc, id := paperOnline(t)
	ctx := audit.WithActor(context.Background(), "integration")
	if _, err := svc.SaveTask(ctx, id, servers.Task{Action: "restart", Schedule: "* * * * *", Warnings: []int{30, 10},
		WarningText: "Warden redémarre dans {delay}", Lang: "fr", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	svc.SchedulerTick(ctx)

	deadline := time.Now().Add(3 * time.Minute)
	for {
		out, _ := exec.Command("docker", "exec", servers.ContainerName(id), "cat", "/data/logs/latest.log").CombinedOutput()
		if strings.Contains(string(out), "Warden redémarre dans 10 secondes") {
			if !strings.Contains(string(out), "Warden redémarre dans 30 secondes") {
				t.Fatalf("the 30 s warning is missing:\n%s", out)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no warning in latest.log:\n%s", out)
		}
		time.Sleep(500 * time.Millisecond)
	}
	waitEvent(t, svc, id, "task_done", 2*time.Minute)
	waitState(t, svc, id, servers.StateOnline, 6*time.Minute)
	if n := countEvents(t, svc, id, "task_failed") + countEvents(t, svc, id, "task_skipped"); n != 0 {
		t.Fatalf("%d failed or skipped runs", n)
	}
}
