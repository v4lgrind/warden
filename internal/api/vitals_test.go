package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"warden/internal/docker"
)

func TestVitalsWebSocket(t *testing.T) {
	e := onlineServer(t)
	e.svc.VitalsEvery = 20 * time.Millisecond
	e.eng.SetStats("warden-survie", docker.Stats{CPUCores: 0.5, OnlineCPUs: 4, MemUsedMB: 800, MemLimitMB: 2560})
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		if strings.Join(cmd, " ") == "rcon-cli -- tick query" {
			return "Average time per tick: 8.0ms (Target: 50.0ms)Percentiles: P50: 7.0ms P95: 9.0ms P99: 10.0ms", nil
		}
		return "Unknown command", nil
	}
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Cookie", e.cookie.Name+"="+e.cookie.Value)
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/servers/survie/vitals", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["tickAvgMs"] != 8.0 || m["tps"] != 20.0 || m["cpuCores"] != 0.5 || m["onlineCpus"] != 4.0 || m["memUsedMb"] != 800.0 || m["players"] != nil {
		t.Fatalf("%s", b)
	}
	if _, ok := m["tickP95Ms"]; !ok {
		t.Fatalf("missing key: %s", b)
	}
	// Foreign origin refused, like the console.
	h.Set("Origin", "https://evil.example")
	if _, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/servers/survie/vitals", &websocket.DialOptions{HTTPHeader: h}); err == nil || resp.StatusCode != 403 {
		t.Fatalf("foreign origin: %v", err)
	}
}

func TestListJSONHasMemory(t *testing.T) {
	e := onlineServer(t)
	e.eng.SetStats("warden-survie", docker.Stats{MemUsedMB: 800, MemLimitMB: 2560})
	_, _, arr := e.do(t, "GET", "/api/servers", "")
	s, _ := arr[0].(map[string]any)
	mem, _ := s["memory"].(map[string]any)
	if mem["usedMb"] != 800.0 || mem["limitMb"] != 2560.0 {
		t.Fatalf("%v", s["memory"])
	}
}
