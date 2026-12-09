package api

import (
	"net/http"

	"warden/internal/servers"
)

func (d Deps) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	ts, err := d.Servers.Tasks(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

// handleSaveTask creates a task (POST) or replaces one (PUT …/{tid}).
func (d Deps) handleSaveTask(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in servers.Task
	if !decodeJSON(w, r, &in) {
		return
	}
	in.ID = 0
	status := http.StatusCreated
	if r.PathValue("tid") != "" {
		tid, ok := pathID(w, r, "tid")
		if !ok {
			return
		}
		in.ID, status = tid, http.StatusOK
	}
	t, err := d.Servers.SaveTask(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, status, t)
}

func (d Deps) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	tid, ok := pathID(w, r, "tid")
	if !ok {
		return
	}
	if err := d.Servers.RemoveTask(r.Context(), r.PathValue("id"), tid); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
