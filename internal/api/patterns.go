package api

import (
	"net/http"
	"strconv"
)

type patternBody struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || n <= 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return 0, false
	}
	return n, true
}

func (d Deps) handleListPatterns(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	ps, err := d.Servers.LogPatterns(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

func (d Deps) handleAddPattern(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in patternBody
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := d.Servers.AddLogPattern(r.Context(), r.PathValue("id"), in.Name, in.Pattern)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (d Deps) handleUpdatePattern(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	pid, ok := pathID(w, r, "pid")
	if !ok {
		return
	}
	var in patternBody
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := d.Servers.UpdateLogPattern(r.Context(), r.PathValue("id"), pid, in.Name, in.Pattern); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleDeletePattern(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	pid, ok := pathID(w, r, "pid")
	if !ok {
		return
	}
	if err := d.Servers.RemoveLogPattern(r.Context(), r.PathValue("id"), pid); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
