package api

import "net/http"

func (d Deps) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	c, err := d.Servers.GetConfig(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (d Deps) handlePatchConfig(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Changes map[string]string `json:"changes"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := d.Servers.UpdateConfig(r.Context(), r.PathValue("id"), in.Changes)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}
