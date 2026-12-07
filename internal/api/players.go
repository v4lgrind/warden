package api

import (
	"net/http"

	"warden/internal/servers"
)

func (d Deps) handleOnlinePlayers(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	players, err := d.Servers.OnlinePlayers(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, players)
}

func (d Deps) handlePlayerAction(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Mode   string `json:"mode"`
		Target string `json:"target"`
		Text   string `json:"text"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	a := servers.PlayerAction{Kind: r.PathValue("action"), Player: r.PathValue("name"), Mode: in.Mode, Target: in.Target, Text: in.Text}
	if err := d.Servers.DoPlayerAction(r.Context(), r.PathValue("id"), a); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
