package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"warden/internal/servers"
)

type vitalsJSON struct {
	At           string           `json:"at"`
	TickAvgMs    *float64         `json:"tickAvgMs"`
	TickP95Ms    *float64         `json:"tickP95Ms"`
	TickTargetMs *float64         `json:"tickTargetMs"`
	TPS          *float64         `json:"tps"`
	CPUCores     *float64         `json:"cpuCores"`
	OnlineCPUs   int              `json:"onlineCpus"`
	MemUsedMB    *int             `json:"memUsedMb"`
	MemLimitMB   *int             `json:"memLimitMb"`
	Players      *servers.Players `json:"players"`
}

// handleVitals upgrades to a WebSocket that pushes a measurement about every
// 2 s while the page is open. Measuring stops when the last viewer leaves.
func (d Deps) handleVitals(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := d.Servers.Get(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: d.allowedHosts(r)})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// The client sends nothing; reading notices when it goes away.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	ch, stop := d.Servers.SubscribeVitals(id)
	defer stop()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if d.sessionEnded(ctx, r) {
				_ = conn.Close(closeUnauthenticated, "session ended")
				return
			}
			if conn.Ping(ctx) != nil {
				return
			}
		case v := <-ch:
			b, _ := json.Marshal(vitalsJSON{At: v.At.Format(time.RFC3339), TickAvgMs: v.TickAvgMs, TickP95Ms: v.TickP95Ms,
				TickTargetMs: v.TickTargetMs, TPS: v.TPS, CPUCores: v.CPUCores, OnlineCPUs: v.OnlineCPUs,
				MemUsedMB: v.MemUsedMB, MemLimitMB: v.MemLimitMB, Players: v.Players})
			if conn.Write(ctx, websocket.MessageText, b) != nil {
				return
			}
		}
	}
}
