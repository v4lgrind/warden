package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"warden/internal/servers"
)

func TestParseEntityData(t *testing.T) {
	for _, c := range []struct {
		out, want string
		ok        bool
	}{
		{"Steve has the following entity data: 1", "1", true},
		{`Steve has the following entity data: "minecraft:the_nether"`, `"minecraft:the_nether"`, true},
		{"Steve has the following entity data: [-12.3d, 64.0d, 5.5d]\n", "[-12.3d, 64.0d, 5.5d]", true},
		{"§eSteve has the following entity data: §620.0f", "20.0f", true},
		{"No entity was found", "", false},
		{"", "", false},
	} {
		got, ok := servers.ParseEntityData(c.out)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseEntityData(%q) = %q, %v; want %q, %v", c.out, got, ok, c.want, c.ok)
		}
	}
}

// onlineServer is a running, healthy server whose RCON answers come from answer.
func onlineServer(t *testing.T, answer func(cmd string) string) *env {
	t.Helper()
	e := createdServer(t)
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		return answer(cmd[len(cmd)-1]), nil
	}
	return e
}

func entity(name string, values map[string]string) func(string) (string, bool) {
	return func(cmd string) (string, bool) {
		for path, v := range values {
			if cmd == "data get entity "+name+" "+path {
				return name + " has the following entity data: " + v, true
			}
		}
		return "", false
	}
}

func (e *env) writeData(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.dataDir, "servers", "survie", "data", name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOnlinePlayersReadsEachPlayer(t *testing.T) {
	steve := entity("Steve", map[string]string{"playerGameType": "1", "Dimension": `"minecraft:the_nether"`,
		"Pos": "[-12.6d, 64.0d, 5.4d]", "Health": "17.5f"})
	alex := entity("Alex", map[string]string{"playerGameType": "0", "Dimension": `"minecraft:overworld"`,
		"Pos": "[0.0d, 70.2d, 0.0d]", "Health": "20.0f"})
	e := onlineServer(t, func(cmd string) string {
		if cmd == "list" {
			return "There are 2 of a max of 20 players online: Steve, Alex"
		}
		if v, ok := steve(cmd); ok {
			return v
		}
		if v, ok := alex(cmd); ok {
			return v
		}
		return "No entity was found"
	})
	e.writeData(t, "ops.json", `[{"uuid":"x","name":"steve","level":4}]`)
	e.writeData(t, "whitelist.json", `[{"uuid":"y","name":"Alex"}]`)

	got, err := e.svc.OnlinePlayers(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("players = %+v", got)
	}
	s, a := got[0], got[1]
	if s.Name != "Steve" || *s.GameMode != "creative" || *s.Dimension != "minecraft:the_nether" ||
		*s.Pos != [3]int{-13, 64, 5} || *s.Health != 17.5 || !s.Op || s.Whitelisted {
		t.Errorf("Steve = %+v", s)
	}
	if a.Name != "Alex" || *a.GameMode != "survival" || *a.Pos != [3]int{0, 70, 0} || a.Op || !a.Whitelisted {
		t.Errorf("Alex = %+v", a)
	}
}

func TestOnlinePlayersUnreadableFieldsAreNil(t *testing.T) {
	e := onlineServer(t, func(cmd string) string {
		if cmd == "list" {
			return "There are 1 of a max of 20 players online: Steve"
		}
		if cmd == "data get entity Steve Health" {
			return "Steve has the following entity data: lots"
		}
		return "Unknown command"
	})
	got, err := e.svc.OnlinePlayers(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	p := got[0]
	if p.GameMode != nil || p.Dimension != nil || p.Pos != nil || p.Health != nil {
		t.Fatalf("unreadable fields should be nil: %+v", p)
	}
}

func TestOnlinePlayersCachedTwoSeconds(t *testing.T) {
	var mu sync.Mutex
	execs := 0
	e := onlineServer(t, func(cmd string) string {
		if strings.HasPrefix(cmd, "data get") {
			mu.Lock()
			execs++
			mu.Unlock()
		}
		if cmd == "list" {
			return "There are 1 of a max of 20 players online: Steve"
		}
		return "No entity was found"
	})
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	e.svc.Now = func() time.Time { return now }
	read := func() int {
		if _, err := e.svc.OnlinePlayers(ctx(), "survie"); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		return execs
	}
	first := read()
	if first != 4 {
		t.Fatalf("first read ran %d data commands, want 4", first)
	}
	now = now.Add(1500 * time.Millisecond)
	if n := read(); n != first {
		t.Fatalf("read within 2 s ran %d more commands", n-first)
	}
	now = now.Add(time.Second)
	if n := read(); n != 2*first {
		t.Fatalf("read after 2 s ran %d commands, want %d", n-first, first)
	}
}

func TestOnlinePlayersNeedsOnline(t *testing.T) {
	e := stoppedServer(t)
	if _, err := e.svc.OnlinePlayers(ctx(), "survie"); !errors.Is(err, servers.ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
}

func TestOnlinePlayersNoOneConnected(t *testing.T) {
	e := onlineServer(t, func(cmd string) string {
		if strings.HasPrefix(cmd, "list") {
			return "There are 0 of a max of 20 players online:"
		}
		return ""
	})
	got, err := e.svc.OnlinePlayers(ctx(), "survie")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want empty non-nil list", got, err)
	}
}

// Several tabs (or a slow reading overtaken by the next poll) share one
// reading: the commands run once, not once per request.
func TestOnlinePlayersConcurrentReadsShareOne(t *testing.T) {
	var mu sync.Mutex
	dataGets := 0
	var once sync.Once
	started := make(chan struct{})
	release := make(chan struct{})
	e := onlineServer(t, func(cmd string) string {
		if cmd == "list" {
			once.Do(func() { close(started); <-release })
			return "There are 1 of a max of 20 players online: Steve"
		}
		if strings.HasPrefix(cmd, "data get") {
			mu.Lock()
			dataGets++
			mu.Unlock()
		}
		return "No entity was found"
	})
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ps, err := e.svc.OnlinePlayers(ctx(), "survie"); err != nil || len(ps) != 1 {
				t.Errorf("players = %v, %v", ps, err)
			}
		}()
	}
	<-started
	time.Sleep(50 * time.Millisecond) // let the other two requests arrive
	close(release)
	wg.Wait()
	if dataGets != 4 {
		t.Fatalf("3 concurrent requests ran %d data commands, want 4 (one reading)", dataGets)
	}
}
