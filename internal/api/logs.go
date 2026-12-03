package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"warden/internal/mclog"
	"warden/internal/servers"
)

type logFileJSON struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type logEntryJSON struct {
	N      int    `json:"n"`
	Time   string `json:"time"`
	Thread string `json:"thread"`
	Level  string `json:"level"`
	Text   string `json:"text"`
}

func (d Deps) handleListLogs(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	files, err := d.Servers.ListLogs(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]logFileJSON, 0, len(files))
	for _, f := range files {
		out = append(out, logFileJSON{Name: f.Name, Size: f.Size, Modified: f.Modified.Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (d Deps) handleReadLog(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	q := servers.LogQuery{Search: r.URL.Query().Get("q")}
	if lv := r.URL.Query().Get("level"); lv != "" {
		q.Levels = strings.Split(lv, ",")
	}
	for key, dst := range map[string]*int{"before": &q.Before, "limit": &q.Limit} {
		if v := r.URL.Query().Get(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				writeFieldError(w, http.StatusBadRequest, "query_invalid", key)
				return
			}
			*dst = n
		}
	}
	page, err := d.Servers.ReadLog(r.Context(), r.PathValue("id"), r.PathValue("name"), q)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	entries := make([]logEntryJSON, 0, len(page.Entries))
	for _, e := range page.Entries {
		entries = append(entries, toLogEntry(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "hasMore": page.HasMore, "errorLines": page.ErrorLines})
}

func toLogEntry(e mclog.Entry) logEntryJSON {
	return logEntryJSON{N: e.N, Time: e.Time, Thread: e.Thread, Level: e.Level, Text: e.Text}
}

func (d Deps) handleLogsSeen(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	if err := d.Servers.LogsSeen(r.Context(), r.PathValue("id")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
