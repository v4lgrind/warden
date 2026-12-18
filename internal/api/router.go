// Package api exposes Warden's HTTP surface: the JSON API under /api and the
// embedded single-page app.
package api

import (
	"encoding/json"
	"io/fs"
	"net/http"

	"warden/internal/audit"
	"warden/internal/auth"
	"warden/internal/config"
	"warden/internal/mcversions"
	"warden/internal/servers"
)

// Deps holds what the router needs from the rest of the program.
type Deps struct {
	Version string
	// Static is the compiled SPA (index.html at its root). Nil disables it.
	Static fs.FS
	// Auth enables accounts and sessions. Without it every protected route answers 401.
	Auth         *auth.Store
	Audit        *audit.Recorder
	LoginLimiter *auth.Limiter
	// SetupCode must be given to create the admin account (empty: refused).
	SetupCode string
	// Servers is nil when Docker was unreachable at startup: server routes answer 503.
	Servers *servers.Service
	Catalog *mcversions.Catalog
	// Settings is the live warden.yaml. Its server.public_url origin is
	// accepted even when a reverse proxy rewrites the Host header. Nil in
	// tests that need no settings.
	Settings *config.Live
	// OIDC signs in through the provider set in warden.yaml (nil: no SSO).
	OIDC *auth.OIDC
	// Notifier sends the Settings page's test messages (nil: none).
	Notifier Notifier
	// FlowKey seals the SSO round-trip cookie (32 bytes, drawn at start
	// when empty).
	FlowKey []byte
	// CurseForgeURL is CurseForge's API for key tests ("" → https://api.curseforge.com).
	CurseForgeURL string
}

// NewRouter builds the top-level HTTP handler.
func NewRouter(d Deps) http.Handler {
	if len(d.FlowKey) != 32 {
		d.FlowKey = auth.NewKey()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": d.Version})
	})
	if d.Auth != nil {
		mux.HandleFunc("GET /api/setup", d.handleSetupStatus)
		mux.HandleFunc("POST /api/setup", d.handleSetup)
		mux.HandleFunc("POST /api/auth/login", d.handleLogin)
		mux.HandleFunc("POST /api/auth/logout", d.handleLogout)
		mux.Handle("PUT /api/auth/password", requireUser(http.HandlerFunc(d.handleChangePassword)))
		mux.Handle("POST /api/auth/logout-others", requireUser(http.HandlerFunc(d.handleLogoutOthers)))
		mux.Handle("GET /api/auth/me", requireUser(http.HandlerFunc(d.handleMe)))
		mux.HandleFunc("GET /api/auth/methods", d.handleAuthMethods)
		mux.HandleFunc("GET /api/auth/oidc/start", d.handleOIDCStart)
		mux.HandleFunc("GET /api/auth/oidc/callback", d.handleOIDCCallback)
		mux.Handle("POST /api/auth/oidc/link", requireUser(http.HandlerFunc(d.handleOIDCLink)))
		mux.Handle("DELETE /api/auth/oidc/link", requireUser(http.HandlerFunc(d.handleOIDCUnlink)))
	}
	protected := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, requireUser(h)) }
	protected("GET /api/versions", d.handleVersions)
	protected("GET /api/servers", d.handleListServers)
	protected("GET /api/servers/defaults", d.handleDefaults)
	protected("POST /api/servers", d.handleCreateServer)
	protected("POST /api/servers/packfile", d.handleStagePack)
	protected("GET /api/modpacks/search", d.handleSearchPacks)
	protected("GET /api/modpacks/versions", d.handlePackVersions)
	protected("POST /api/servers/{id}/version/preview", d.handleVersionPreview)
	protected("POST /api/servers/{id}/version", d.handleChangeVersion)
	protected("POST /api/servers/{id}/version/rollback", d.handleRollback)
	protected("GET /api/servers/{id}/compose", d.handleCompose)
	protected("GET /api/servers/{id}/mods", d.handleListMods)
	protected("GET /api/servers/{id}/mods/search", d.handleSearchMods)
	protected("POST /api/servers/{id}/mods", d.handleAddMod)
	protected("PATCH /api/servers/{id}/mods/entries/{eid}", d.handlePatchModEntry)
	protected("DELETE /api/servers/{id}/mods/entries/{eid}", d.handleDeleteModEntry)
	protected("PATCH /api/servers/{id}/mods/pack/{project}", d.handlePatchPackMod)
	protected("GET /api/servers/{id}/mods/entries/{eid}/remove-preview", d.handleRemovePreview)
	protected("POST /api/servers/{id}/mods/check", d.handleCheckMods)
	protected("POST /api/servers/{id}/mods/updates/preview", d.handlePreviewModUpdates)
	protected("POST /api/servers/{id}/mods/updates", d.handleUpdateMods)
	protected("POST /api/servers/{id}/mods/files", d.handleImportMod)
	protected("PUT /api/servers/{id}/mods/files/{file}/link", d.handleLinkModFile)
	protected("DELETE /api/servers/{id}/mods/files/{file}/link", d.handleUnlinkModFile)
	protected("POST /api/servers/{id}/mods/files/{file}/adopt", d.handleAdoptModFile)
	protected("PATCH /api/servers/{id}/mods/files/{file}", d.handlePatchModFile)
	protected("DELETE /api/servers/{id}/mods/files/{file}", d.handleDeleteModFile)
	protected("GET /api/servers/{id}/mods/files/{file}/icon", d.handleModIcon)
	protected("GET /api/servers/{id}", d.handleGetServer)
	protected("GET /api/servers/{id}/console", d.handleConsole)
	protected("GET /api/servers/{id}/vitals", d.handleVitals)
	protected("GET /api/servers/{id}/logs", d.handleListLogs)
	protected("GET /api/servers/{id}/logs/{name}", d.handleReadLog)
	protected("POST /api/servers/{id}/logs/seen", d.handleLogsSeen)
	protected("GET /api/servers/{id}/log-patterns", d.handleListPatterns)
	protected("POST /api/servers/{id}/log-patterns", d.handleAddPattern)
	protected("PUT /api/servers/{id}/log-patterns/{pid}", d.handleUpdatePattern)
	protected("DELETE /api/servers/{id}/log-patterns/{pid}", d.handleDeletePattern)
	protected("GET /api/servers/{id}/tasks", d.handleListTasks)
	protected("POST /api/servers/{id}/tasks", d.handleSaveTask)
	protected("PUT /api/servers/{id}/tasks/{tid}", d.handleSaveTask)
	protected("DELETE /api/servers/{id}/tasks/{tid}", d.handleDeleteTask)
	protected("GET /api/servers/{id}/config", d.handleGetConfig)
	protected("PATCH /api/servers/{id}/config", d.handlePatchConfig)
	protected("GET /api/servers/{id}/paper", d.handleGetPaper)
	protected("PATCH /api/servers/{id}/paper", d.handlePatchPaper)
	protected("GET /api/servers/{id}/players/online", d.handleOnlinePlayers)
	protected("POST /api/servers/{id}/players/{name}/{action}", d.handlePlayerAction)
	protected("GET /api/servers/{id}/lists/{kind}", d.handleGetList)
	protected("POST /api/servers/{id}/lists/{kind}", d.handleAddToList)
	protected("DELETE /api/servers/{id}/lists/{kind}/{name}", d.handleRemoveFromList)
	protected("GET /api/servers/{id}/files", d.handleListFiles)
	protected("GET /api/servers/{id}/files/{path...}", d.handleReadFile)
	protected("PUT /api/servers/{id}/files/{path...}", d.handleWriteFile)
	protected("PATCH /api/servers/{id}/settings", d.handlePatchSettings)
	protected("POST /api/servers/{id}/crash/seen", d.handleCrashSeen)
	protected("GET /api/servers/{id}/backups", d.handleListBackups)
	protected("POST /api/servers/{id}/backups", d.handleStartBackup)
	protected("PUT /api/servers/{id}/backups/schedule", d.handlePutSchedule)
	protected("DELETE /api/servers/{id}/backups/{bid}", d.handleDeleteBackup)
	protected("POST /api/servers/{id}/backups/{bid}/restore", d.handleRestore)
	if d.Settings != nil {
		protected("GET /api/settings", d.handleGetWardenSettings)
		protected("PATCH /api/settings", d.handlePatchWardenSettings)
		protected("POST /api/settings/notifications/test", d.handleTestNotification)
		protected("POST /api/settings/curseforge/test", d.handleTestCurseForgeKey)
	}
	protected("GET /api/journal", d.handleJournal)
	protected("GET /api/backups", d.handleBackupOverview)
	protected("GET /api/backups/{bid}/download", d.handleDownloadBackup)
	protected("DELETE /api/backups/{bid}", d.handleDeleteArchive)
	protected("DELETE /api/servers/{id}", d.handleDeleteServer)
	protected("POST /api/servers/{id}/start", d.handleAction(func(s *servers.Service) func(*http.Request, string) error {
		return func(r *http.Request, id string) error { return s.Start(r.Context(), id) }
	}))
	protected("POST /api/servers/{id}/stop", d.handleAction(func(s *servers.Service) func(*http.Request, string) error {
		return func(r *http.Request, id string) error { return s.Stop(r.Context(), id) }
	}))
	protected("POST /api/servers/{id}/restart", d.handleAction(func(s *servers.Service) func(*http.Request, string) error {
		return func(r *http.Request, id string) error { return s.Restart(r.Context(), id) }
	}))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	if d.Static != nil {
		mux.Handle("/", spaHandler(d.Static))
	}
	return d.withSecurityHeaders(withDeadlines(d.withCSRF(d.withSession(mux))))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes {"error":{"code":code}}. Codes are stable identifiers;
// the front end translates them.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code}})
}

// writeFieldError writes {"error":{"code":code,"field":field}} for form errors.
func writeFieldError(w http.ResponseWriter, status int, code, field string) {
	writeJSON(w, status, map[string]map[string]string{"error": {"code": code, "field": field}})
}
