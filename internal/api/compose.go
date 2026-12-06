package api

import (
	"net/http"
)

// handleCompose: GET /api/servers/{id}/compose → {content} with secrets hidden;
// ?download=1 → the complete file.
func (d Deps) handleCompose(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	id := r.PathValue("id")
	download := r.URL.Query().Get("download") == "1"
	b, err := d.Servers.Compose(r.Context(), id, !download)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if !download {
		writeJSON(w, http.StatusOK, map[string]string{"content": string(b)})
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`-compose.yaml"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}
