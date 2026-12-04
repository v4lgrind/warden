package api

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"

	"warden/internal/servers"
)

// maxUploadBody bounds a pack or downloads upload (512 MiB file plus form overhead).
const maxUploadBody = 512<<20 + 1<<20

// handlePackPreview: GET /api/modpacks/preview?source=modrinth&ref=&version=
func (d Deps) handlePackPreview(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	q := r.URL.Query()
	if q.Get("source") != "modrinth" {
		writeFieldError(w, http.StatusUnprocessableEntity, "preview_unavailable", "source")
		return
	}
	pv, err := d.Servers.PreviewPack(r.Context(), q.Get("ref"), q.Get("version"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pv)
}

// filePart returns the "file" part of a multipart upload.
func filePart(w http.ResponseWriter, r *http.Request) (*multipart.Part, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return nil, false
	}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) || err != nil {
			writeFieldError(w, http.StatusUnprocessableEntity, "file_required", "file")
			return nil, false
		}
		if p.FormName() == "file" {
			return p, true
		}
	}
}

// handleStagePack: POST /api/servers/packfile (multipart "file": .mrpack or .zip).
func (d Deps) handleStagePack(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	p, ok := filePart(w, r)
	if !ok {
		return
	}
	token, err := d.Servers.StagePackFile(r.Context(), p.FileName(), p)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"token": token})
}

// handlePackDownload: POST /api/servers/{id}/downloads (multipart "file": a file the pack cannot download).
func (d Deps) handlePackDownload(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	p, ok := filePart(w, r)
	if !ok {
		return
	}
	if err := d.Servers.UploadPackFile(r.Context(), r.PathValue("id"), p.FileName(), p); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func packJSON(p *servers.PackInfo) *packInfoJSON {
	if p == nil {
		return nil
	}
	return &packInfoJSON{Source: p.Source, Ref: p.Ref, Name: p.Name, VersionLabel: p.VersionLabel, Loader: p.Loader, PageURL: p.PageURL}
}

type packInfoJSON struct {
	Source       string `json:"source"`
	Ref          string `json:"ref"`
	Name         string `json:"name"`
	VersionLabel string `json:"versionLabel"`
	Loader       string `json:"loader"`
	PageURL      string `json:"pageUrl"`
}
