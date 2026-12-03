package api

import (
	"errors"
	"io"
	"net/http"

	"warden/internal/servers"
)

const maxFileBody = 1 << 20

// writeFileError maps file editor errors to HTTP statuses.
func writeFileError(w http.ResponseWriter, err error) {
	var fe servers.FieldError
	var se *servers.SyntaxError
	switch {
	case errors.As(err, &se):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]map[string]any{
			"error": {"code": "syntax_error", "field": "content", "line": se.Line},
		})
	case errors.As(err, &fe):
		status := map[string]int{
			"path_invalid": http.StatusBadRequest, "path_forbidden": http.StatusForbidden,
			"not_found": http.StatusNotFound, "file_too_large": http.StatusRequestEntityTooLarge,
		}[fe.Code]
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		writeFieldError(w, status, fe.Code, fe.Field)
	default:
		writeServiceError(w, err)
	}
}

func (d Deps) handleListFiles(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	files, err := d.Servers.ConfigFiles(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (d Deps) handleReadFile(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	b, err := d.Servers.ReadFile(r.Context(), r.PathValue("id"), r.PathValue("path"))
	if err != nil {
		writeFileError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

func (d Deps) handleWriteFile(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFileBody))
	if err != nil {
		writeFieldError(w, http.StatusRequestEntityTooLarge, "file_too_large", "content")
		return
	}
	if err := d.Servers.WriteFile(r.Context(), r.PathValue("id"), r.PathValue("path"), b); err != nil {
		writeFileError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
