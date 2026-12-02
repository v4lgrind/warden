// Package api exposes Warden's HTTP surface: the JSON API under /api and the
// embedded single-page app.
package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
)

// Deps holds what the router needs from the rest of the program.
type Deps struct {
	Version string
	// Static is the compiled SPA (index.html at its root). Nil disables it.
	Static fs.FS
}

// NewRouter builds the top-level HTTP handler.
func NewRouter(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": d.Version})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	if d.Static != nil {
		mux.Handle("/", spaHandler(d.Static))
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes {"error":{"code":code}}. Codes are stable identifiers;
// the front end translates them.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code}})
}
