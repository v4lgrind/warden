package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

const (
	journalDefaultLimit = 50
	journalMaxLimit     = 200
)

type actionJSON struct {
	ID      int64           `json:"id"`
	At      string          `json:"at"`
	Action  string          `json:"action"`
	Target  *string         `json:"target"`
	Actor   *string         `json:"actor"`
	Details json.RawMessage `json:"details"`
}

type eventJSON struct {
	ID      int64           `json:"id"`
	At      string          `json:"at"`
	Kind    string          `json:"kind"`
	Server  *string         `json:"server"`
	Details json.RawMessage `json:"details"`
}

// rawDetails passes the stored JSON through; a missing or broken value is null.
func rawDetails(s sql.NullString) json.RawMessage {
	if !s.Valid || !json.Valid([]byte(s.String)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(s.String)
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// handleJournal lists the admin's actions (audit_events) or what happened to
// the servers (events), newest first, a page at a time.
func (d Deps) handleJournal(w http.ResponseWriter, r *http.Request) {
	if d.Audit == nil || d.Audit.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "internal")
		return
	}
	q := r.URL.Query()
	source := q.Get("source")
	if source != "actions" && source != "events" {
		writeFieldError(w, http.StatusUnprocessableEntity, "source_invalid", "source")
		return
	}
	limit := journalDefaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeFieldError(w, http.StatusBadRequest, "query_invalid", "limit")
			return
		}
		limit = min(n, journalMaxLimit)
	}
	before := int64(-1)
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			writeFieldError(w, http.StatusBadRequest, "query_invalid", "before")
			return
		}
		before = n
	}
	server := q.Get("server")

	table, col := "audit_events", "target"
	cols := "id, at, action, target, actor, details"
	if source == "events" {
		table, col = "events", "server_id"
		cols = "id, at, kind, server_id, details"
	}
	query := "SELECT " + cols + " FROM " + table + " WHERE (? < 0 OR id < ?) AND (? = '' OR " + col + " = ?) ORDER BY id DESC LIMIT ?"
	rows, err := d.Audit.DB.QueryContext(r.Context(), query, before, before, server, server, limit+1)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	defer func() { _ = rows.Close() }()
	items := []any{}
	var lastID int64
	more := false
	for rows.Next() {
		if len(items) == limit {
			more = true // one more row exists: there is a next page
			break
		}
		var id int64
		var at, name string
		var who, actor, details sql.NullString
		var scanErr error
		if source == "actions" {
			scanErr = rows.Scan(&id, &at, &name, &who, &actor, &details)
			items = append(items, actionJSON{id, at, name, nullable(who), nullable(actor), rawDetails(details)})
		} else {
			scanErr = rows.Scan(&id, &at, &name, &who, &details)
			items = append(items, eventJSON{id, at, name, nullable(who), rawDetails(details)})
		}
		if scanErr != nil {
			writeError(w, http.StatusInternalServerError, "internal")
			return
		}
		lastID = id
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	var next any
	if more {
		next = lastID
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next": next})
}
