package api

import (
	"net/http"

	"warden/internal/servers"
)

func listKind(w http.ResponseWriter, r *http.Request) (servers.ListKind, bool) {
	k, ok := servers.ParseListKind(r.PathValue("kind"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
	}
	return k, ok
}

func (d Deps) handleGetList(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	kind, ok := listKind(w, r)
	if !ok {
		return
	}
	entries, err := d.Servers.ListEntries(r.Context(), r.PathValue("id"), kind)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (d Deps) handleAddToList(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	kind, ok := listKind(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := d.Servers.AddToList(r.Context(), r.PathValue("id"), kind, in.Name, in.Reason); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleRemoveFromList(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	kind, ok := listKind(w, r)
	if !ok {
		return
	}
	if err := d.Servers.RemoveFromList(r.Context(), r.PathValue("id"), kind, r.PathValue("name")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
