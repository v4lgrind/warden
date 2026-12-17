package api

import (
	"warden/internal/imagelog"

	"errors"
	"net/http"
	"time"

	"warden/internal/curseforge"
	"warden/internal/mcconfig"
	"warden/internal/mcversions"
	"warden/internal/modres"
	"warden/internal/modrinth"
	"warden/internal/servers"
)

// serverJSON matches the web app's ServerSummary. Metrics (memory, CPU, TPS)
// arrive with monitoring in J3 and are null until then.
type serverJSON struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Type       string           `json:"type"`
	MCVersion  string           `json:"mcVersion"`
	Port       int              `json:"port"`
	MemoryMB   int              `json:"memoryMb"`
	State      string           `json:"state"`
	StateSince string           `json:"stateSince"`
	Players    *servers.Players `json:"players"`
	Memory     any              `json:"memory"`
	CPUPercent any              `json:"cpuPercent"`
	TPS        any              `json:"tps"`
	Crash      *crashJSON       `json:"crash"`
	// NeedsRestart: the configuration changed after the running server started.
	NeedsRestart bool `json:"needsRestart"`
	// PendingChanges: what will change at the next start ("props.difficulty", "file.config/x.json").
	PendingChanges []string `json:"pendingChanges,omitempty"`
	// Autostart: started with Warden (and the machine).
	Autostart bool `json:"autostart"`
	// LogAlert: errors flagged in the logs since the admin last opened them.
	LogAlert bool `json:"logAlert"`
	// LastCrash: a crash the admin has not marked seen (null: none).
	LastCrash *lastCrashJSON `json:"lastCrash"`
	// ImageFailure: the image could not get a mod; the server is not relaunched (null: none).
	ImageFailure *imagelog.Failure `json:"imageFailure"`
	// Pack: the modpack of a "modpack" server (null otherwise).
	Pack *packInfoJSON `json:"pack"`
	// VersionChange: the last version change, while "Revenir à" can undo it (null otherwise).
	VersionChange *versionChangeJSON `json:"versionChange"`
	// Mods: loader, active mod count at the last start and modpack (null for vanilla).
	Mods *servers.ModsSummary `json:"mods"`
}

type lastCrashJSON struct {
	EventID int64  `json:"eventId"`
	At      string `json:"at"`
	Cause   string `json:"cause"`
}

type crashJSON struct {
	Reason      string `json:"reason"`
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts"`
}

func toJSON(v servers.View) serverJSON {
	j := serverJSON{
		ID: v.ID, Name: v.Name, Type: v.Type, MCVersion: v.MCVersion, Port: v.Port, MemoryMB: v.MemoryMB,
		State: v.State, StateSince: v.Since.UTC().Format(time.RFC3339), Players: v.Players,
		NeedsRestart:   v.NeedsRestart,
		PendingChanges: v.PendingChanges,
		Autostart:      v.Autostart,
		LogAlert:       v.LogAlert,
		ImageFailure:   v.ImageFailure,
		Pack:           packJSON(v.Pack),
		VersionChange:  versionChangeOf(v.VersionChange),
		Mods:           v.Mods,
	}
	if v.Crash != "" {
		j.Crash = &crashJSON{Reason: v.Crash, Attempt: v.CrashAttempts, MaxAttempts: servers.MaxCrashAttempts}
	}
	if v.Memory != nil {
		j.Memory = map[string]int{"usedMb": v.Memory.UsedMB, "limitMb": v.Memory.LimitMB}
	}
	if c := v.LastCrash; c != nil {
		j.LastCrash = &lastCrashJSON{EventID: c.EventID, At: c.At.UTC().Format(time.RFC3339), Cause: c.Cause}
	}
	return j
}

// serversAvailable answers 503 when Docker was unreachable at startup.
func (d Deps) serversAvailable(w http.ResponseWriter) bool {
	if d.Servers == nil {
		writeError(w, http.StatusServiceUnavailable, "docker_unavailable")
		return false
	}
	return true
}

// writeServiceError maps service errors to API errors.
func writeServiceError(w http.ResponseWriter, err error) {
	var fe servers.FieldError
	var nc modres.ErrNoCompatible
	var df modres.ErrDistribution
	switch {
	case errors.As(err, &fe):
		writeFieldError(w, http.StatusUnprocessableEntity, fe.Code, fe.Field)
	case errors.Is(err, servers.ErrCheckTooSoon):
		writeError(w, http.StatusTooManyRequests, "mods_check_too_soon")
	case errors.Is(err, servers.ErrNotRecognized):
		writeError(w, http.StatusUnprocessableEntity, "mods_not_recognized")
	case errors.Is(err, curseforge.ErrKeyRefused):
		writeError(w, http.StatusBadGateway, "curseforge_key_refused")
	case errors.Is(err, servers.ErrModsUnreachable), errors.Is(err, curseforge.ErrUnavailable):
		writeError(w, http.StatusBadGateway, "mods_api_unreachable")
	case errors.Is(err, modrinth.ErrUnavailable):
		writeError(w, http.StatusBadGateway, "modrinth_unavailable")
	case errors.Is(err, curseforge.ErrKeyMissing), errors.Is(err, modres.ErrSourceUnavailable):
		writeError(w, http.StatusConflict, "curseforge_key_missing")
	case errors.As(err, &nc):
		// The field names the project: the dependency, when that is what has no version.
		writeFieldError(w, http.StatusUnprocessableEntity, "mods_no_compatible_version", nc.Project)
	case errors.As(err, &df):
		writeFieldError(w, http.StatusUnprocessableEntity, "mods_distribution_forbidden", df.Project)
	case errors.Is(err, servers.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, servers.ErrMojangUnavailable):
		writeError(w, http.StatusBadGateway, "mojang_unavailable")
	case errors.Is(err, servers.ErrNotPaper):
		writeError(w, http.StatusConflict, "not_paper")
	case errors.Is(err, servers.ErrNotRunning):
		writeError(w, http.StatusConflict, "server_not_running")
	case errors.Is(err, servers.ErrBusy):
		writeError(w, http.StatusConflict, "server_busy")
	case errors.Is(err, servers.ErrLogNotFound):
		writeError(w, http.StatusNotFound, "log_not_found")
	case errors.Is(err, servers.ErrLogTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "log_too_large")
	case errors.Is(err, servers.ErrLogUnreadable):
		writeError(w, http.StatusUnprocessableEntity, "log_unreadable")
	case errors.Is(err, servers.ErrNoVersionChange):
		writeError(w, http.StatusConflict, "no_version_change")
	case errors.Is(err, servers.ErrNotModdable):
		writeError(w, http.StatusConflict, "not_moddable")
	case errors.Is(err, servers.ErrNotManual):
		writeError(w, http.StatusConflict, "mod_managed")
	case errors.Is(err, servers.ErrBackupRunning):
		writeError(w, http.StatusConflict, "backup_running")
	case errors.Is(err, servers.ErrDiskFull):
		writeError(w, http.StatusConflict, "disk_full")
	case errors.Is(err, servers.ErrBackupNotFound):
		writeError(w, http.StatusNotFound, "backup_not_found")
	case errors.Is(err, servers.ErrNotDeletedKind):
		writeError(w, http.StatusConflict, "backup_not_deleted_kind")
	case errors.Is(err, servers.ErrArchiveInvalid):
		writeError(w, http.StatusUnprocessableEntity, "archive_invalid")
	case errors.Is(err, mcconfig.ErrNotRegular):
		writeError(w, http.StatusConflict, "file_not_regular")
	case isCatalogError(err):
		writeError(w, http.StatusBadGateway, "catalog_unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

func isCatalogError(err error) bool {
	var ce interface{ CatalogError() bool }
	return errors.As(err, &ce)
}

func (d Deps) handleListServers(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	views, err := d.Servers.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]serverJSON, 0, len(views))
	for _, v := range views {
		out = append(out, toJSON(v))
	}
	writeJSON(w, http.StatusOK, out)
}

func (d Deps) handleGetServer(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	v, err := d.Servers.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJSON(v))
}

func (d Deps) handleDefaults(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	mem, port, err := d.Servers.Defaults(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memoryMb": mem, "port": port, "cfKey": d.Servers.CurseForgeClient() != nil,
		"backupSchedule": servers.DefaultBackupSchedule, "backupKeep": d.Servers.Config.Get().Defaults.BackupRetention})
}

func (d Deps) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Version  string `json:"version"`
		MemoryMB int    `json:"memoryMb"`
		Port     int    `json:"port"`
		EULA     bool   `json:"eula"`
		// BackupSchedule: absent keeps the default (every night at 4:00), "" disables.
		BackupSchedule *string `json:"backupSchedule"`
		BackupKeep     int     `json:"backupKeep"`
		// World: options of the world generated at the first start.
		World map[string]string `json:"world"`
		// Pack: the modpack of a "modpack" server.
		Pack *struct {
			Source    string `json:"source"`
			Ref       string `json:"ref"`
			Version   string `json:"version"`
			MCVersion string `json:"mcVersion"`
			Upload    string `json:"upload"`
		} `json:"pack"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ci := servers.CreateInput{
		Name: in.Name, Type: in.Type, Version: in.Version, MemoryMB: in.MemoryMB, Port: in.Port, EULA: in.EULA,
		BackupSchedule: in.BackupSchedule, BackupKeep: in.BackupKeep, World: in.World,
	}
	if p := in.Pack; p != nil {
		ci.Pack = &servers.PackInput{Source: p.Source, Ref: p.Ref, Version: p.Version, MCVersion: p.MCVersion, Upload: p.Upload}
	}
	v, err := d.Servers.Create(r.Context(), ci)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJSON(v))
}

// handleAction runs start, stop or restart and answers with the new state.
func (d Deps) handleAction(action func(*servers.Service) func(r *http.Request, id string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !d.serversAvailable(w) {
			return
		}
		id := r.PathValue("id")
		if err := action(d.Servers)(r, id); err != nil {
			writeServiceError(w, err)
			return
		}
		v, err := d.Servers.Get(r.Context(), id)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, toJSON(v))
	}
}

func (d Deps) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	if !d.serversAvailable(w) {
		return
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := d.Servers.Delete(r.Context(), r.PathValue("id"), in.Confirm); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleVersions(w http.ResponseWriter, r *http.Request) {
	if d.Catalog == nil {
		writeError(w, http.StatusBadGateway, "catalog_unavailable")
		return
	}
	serverType := r.URL.Query().Get("type")
	if serverType == "" {
		serverType = "vanilla"
	}
	latest, vs, err := d.Catalog.ListFor(r.Context(), serverType, r.URL.Query().Get("snapshots") == "1")
	if errors.Is(err, mcversions.ErrUnknownType) {
		writeError(w, http.StatusBadRequest, "type_invalid")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "catalog_unavailable")
		return
	}
	type versionJSON struct {
		ID          string    `json:"id"`
		Type        string    `json:"type"`
		ReleaseTime time.Time `json:"releaseTime"`
	}
	out := make([]versionJSON, 0, len(vs))
	for _, v := range vs {
		out = append(out, versionJSON{v.ID, v.Type, v.ReleaseTime})
	}
	writeJSON(w, http.StatusOK, map[string]any{"latest": latest, "versions": out})
}
