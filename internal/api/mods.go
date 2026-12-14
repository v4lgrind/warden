package api

import (
	"errors"
	"net/http"
	"strconv"

	"warden/internal/modrinth"
	"warden/internal/mods"
)

func (d Deps) handleListMods(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	v, err := d.Servers.Mods(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (d Deps) handleSearchMods(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	hits, err := d.Servers.SearchMods(r.Context(), r.PathValue("id"), r.URL.Query().Get("q"), limit)
	switch {
	case errors.Is(err, modrinth.ErrUnavailable):
		writeError(w, http.StatusBadGateway, "modrinth_unavailable")
	case err != nil:
		writeServiceError(w, err)
	default:
		writeJSON(w, http.StatusOK, hits)
	}
}

// handleAddMod: POST /api/servers/{id}/mods {input, label?}
func (d Deps) handleAddMod(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Input string `json:"input"`
		Label string `json:"label"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ref, err := mods.ParseRef(in.Input, mods.Modrinth)
	if err != nil {
		writeFieldError(w, http.StatusUnprocessableEntity, "mod_ref_invalid", "input")
		return
	}
	m, err := d.Servers.AddMod(r.Context(), r.PathValue("id"), ref, in.Label)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func entryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue("eid"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return 0, false
	}
	return n, true
}

func readEnabled(w http.ResponseWriter, r *http.Request) (bool, bool) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &in) {
		return false, false
	}
	if in.Enabled == nil {
		writeFieldError(w, http.StatusUnprocessableEntity, "enabled_required", "enabled")
		return false, false
	}
	return *in.Enabled, true
}

func (d Deps) handlePatchModEntry(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	eid, ok := entryID(w, r)
	if !ok {
		return
	}
	enabled, ok := readEnabled(w, r)
	if !ok {
		return
	}
	d.noContent(w, d.Servers.SetModEnabled(r.Context(), r.PathValue("id"), eid, enabled))
}

func (d Deps) handleDeleteModEntry(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	eid, ok := entryID(w, r)
	if !ok {
		return
	}
	d.noContent(w, d.Servers.RemoveMod(r.Context(), r.PathValue("id"), eid))
}

// handleRemovePreview: GET …/mods/entries/{eid}/remove-preview → the dependencies that would go with it.
func (d Deps) handleRemovePreview(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	eid, ok := entryID(w, r)
	if !ok {
		return
	}
	names, err := d.Servers.PreviewRemove(r.Context(), r.PathValue("id"), eid)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"dependencies": names})
}

func (d Deps) handlePatchModFile(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	enabled, ok := readEnabled(w, r)
	if !ok {
		return
	}
	d.noContent(w, d.Servers.SetFileEnabled(r.Context(), r.PathValue("id"), r.PathValue("file"), enabled))
}

func (d Deps) handleDeleteModFile(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	d.noContent(w, d.Servers.DeleteFile(r.Context(), r.PathValue("id"), r.PathValue("file")))
}

func (d Deps) handleModIcon(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	b, err := d.Servers.ModIcon(r.Context(), r.PathValue("id"), r.PathValue("file"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

func (d Deps) noContent(w http.ResponseWriter, err error) {
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
