package api

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"warden/internal/servers"
)

type diskJSON struct {
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

type backupJSON struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`
	Note       string    `json:"note"`
	SizeBytes  int64     `json:"sizeBytes"`
	CreatedAt  time.Time `json:"createdAt"`
	ServerName string    `json:"serverName,omitempty"`
}

func toBackupJSON(b servers.BackupInfo) backupJSON {
	return backupJSON{ID: b.ID, Kind: b.Kind, Note: b.Note, SizeBytes: b.SizeBytes, CreatedAt: b.CreatedAt}
}

// backupID reads {bid}; a malformed id is an unknown backup.
func backupID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "backup_not_found")
		return 0, false
	}
	return id, true
}

func (d Deps) handleListBackups(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	id := r.PathValue("id")
	list, err := d.Servers.ListBackups(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	st, err := d.Servers.BackupStatus(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]backupJSON, 0, len(list))
	for _, b := range list {
		items = append(items, toBackupJSON(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"schedule": map[string]any{"spec": st.Spec, "keep": st.Keep, "nextRuns": st.NextRuns},
		"disk":     diskJSON{st.FreeBytes, st.TotalBytes},
		"running":  st.Running,
	})
}

func (d Deps) handleStartBackup(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := d.Servers.StartBackup(r.Context(), r.PathValue("id"), in.Note); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (d Deps) handlePutSchedule(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Spec string `json:"spec"`
		Keep int    `json:"keep"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := d.Servers.UpdateSchedule(r.Context(), r.PathValue("id"), in.Spec, in.Keep); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	bid, ok := backupID(w, r)
	if !ok {
		return
	}
	if err := d.Servers.DeleteBackup(r.Context(), r.PathValue("id"), bid); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleRestore(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	bid, ok := backupID(w, r)
	if !ok {
		return
	}
	if err := d.Servers.Restore(r.Context(), r.PathValue("id"), bid); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (d Deps) handleBackupOverview(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	ov, err := d.Servers.BackupOverview(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	type serverJSON struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		Count     int        `json:"count"`
		SizeBytes int64      `json:"sizeBytes"`
		LastOK    *time.Time `json:"lastOk"`
		NextRun   *time.Time `json:"nextRun"`
	}
	srv := make([]serverJSON, 0, len(ov.Servers))
	for _, s := range ov.Servers {
		srv = append(srv, serverJSON{s.ID, s.Name, s.Count, s.SizeBytes, s.LastOK, s.NextRun})
	}
	type deletedJSON struct {
		ID         int64     `json:"id"`
		ServerName string    `json:"serverName"`
		SizeBytes  int64     `json:"sizeBytes"`
		CreatedAt  time.Time `json:"createdAt"`
	}
	del := make([]deletedJSON, 0, len(ov.Deleted))
	for _, b := range ov.Deleted {
		del = append(del, deletedJSON{b.ID, b.ServerName, b.SizeBytes, b.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"disk":    diskJSON{ov.FreeBytes, ov.TotalBytes},
		"servers": srv,
		"deleted": del,
	})
}

func (d Deps) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	bid, ok := backupID(w, r)
	if !ok {
		return
	}
	b, path, err := d.Servers.BackupFile(r.Context(), bid)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	f, err := os.Open(path) //nolint:gosec // path comes from the backups table, under DataDir/backups
	if err != nil {
		writeError(w, http.StatusNotFound, "backup_not_found")
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "backup_not_found")
		return
	}
	name := servers.Slugify(b.ServerName)
	if name == "" {
		name = "server"
	}
	filename := fmt.Sprintf("%s-%s-%s.tar.zst", name, b.Kind, b.CreatedAt.Local().Format("20060102-1504"))
	w.Header().Set("Content-Type", "application/zstd")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (d Deps) handleDeleteArchive(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	bid, ok := backupID(w, r)
	if !ok {
		return
	}
	if err := d.Servers.DeleteArchive(r.Context(), bid); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
