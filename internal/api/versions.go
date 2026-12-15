package api

import (
	"net/http"
	"time"

	"warden/internal/servers"
)

type versionChangeJSON struct {
	Kind string `json:"kind"` // version | mods (a mod update: no version to name)
	From string `json:"from"`
	To   string `json:"to"`
	At   string `json:"at"`
}

func versionChangeOf(c *servers.VersionChange) *versionChangeJSON {
	if c == nil {
		return nil
	}
	return &versionChangeJSON{Kind: c.Kind, From: c.From, To: c.To, At: c.At.UTC().Format(time.RFC3339)}
}

func readTarget(w http.ResponseWriter, r *http.Request) (servers.VersionTarget, bool) {
	var in struct {
		MCVersion   string `json:"mcVersion"`
		PackVersion string `json:"packVersion"`
	}
	if !decodeJSON(w, r, &in) {
		return servers.VersionTarget{}, false
	}
	return servers.VersionTarget{MCVersion: in.MCVersion, PackVersion: in.PackVersion}, true
}

// handleVersionPreview: POST /api/servers/{id}/version/preview {mcVersion, packVersion}
func (d Deps) handleVersionPreview(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	t, ok := readTarget(w, r)
	if !ok {
		return
	}
	p, err := d.Servers.PreviewVersion(r.Context(), r.PathValue("id"), t)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleChangeVersion: POST /api/servers/{id}/version {mcVersion, packVersion} → 202
func (d Deps) handleChangeVersion(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	t, ok := readTarget(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := d.Servers.ChangeVersion(r.Context(), id, t); err != nil {
		writeServiceError(w, err)
		return
	}
	d.writeServerAccepted(w, r, id)
}

// handleRollback: POST /api/servers/{id}/version/rollback → 202
func (d Deps) handleRollback(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	id := r.PathValue("id")
	if err := d.Servers.Rollback(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	d.writeServerAccepted(w, r, id)
}

func (d Deps) writeServerAccepted(w http.ResponseWriter, r *http.Request, id string) {
	v, err := d.Servers.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJSON(v))
}
