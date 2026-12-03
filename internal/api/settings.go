package api

import (
	"net/http"

	"warden/internal/servers"
)

func (d Deps) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Name      *string `json:"name"`
		MemoryMB  *int    `json:"memoryMb"`
		Autostart *bool   `json:"autostart"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := d.Servers.UpdateSettings(r.Context(), r.PathValue("id"),
		servers.SettingsInput{Name: in.Name, MemoryMB: in.MemoryMB, Autostart: in.Autostart})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(v))
}
