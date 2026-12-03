package api

import "net/http"

func (d Deps) handleGetPaper(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	pc, err := d.Servers.PaperSettings(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pc)
}

func (d Deps) handlePatchPaper(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Changes map[string]string `json:"changes"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	pc, err := d.Servers.UpdatePaperSettings(r.Context(), r.PathValue("id"), in.Changes)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pc)
}
