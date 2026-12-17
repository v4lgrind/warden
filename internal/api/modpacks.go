package api

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"warden/internal/servers"
)

// maxUploadBody bounds a pack or downloads upload (512 MiB file plus form overhead).
const maxUploadBody = 512<<20 + 1<<20

// handleSearchPacks: GET /api/modpacks/search?source=&q= (a name, or a pasted link)
func (d Deps) handleSearchPacks(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	q := r.URL.Query()
	found, err := d.Servers.SearchPacks(r.Context(), q.Get("source"), q.Get("q"), 0)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, found)
}

// handlePackVersions: GET /api/modpacks/versions?source=&ref=&version=
func (d Deps) handlePackVersions(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	q := r.URL.Query()
	list, err := d.Servers.PackVersions(r.Context(), q.Get("source"), q.Get("ref"), q.Get("version"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// filePart returns the "file" part of a multipart upload.
func filePart(w http.ResponseWriter, r *http.Request) (*multipart.Part, bool) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTimeout))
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
