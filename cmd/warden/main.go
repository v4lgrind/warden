// Command warden runs the Warden server: it loads warden.yaml, opens the
// SQLite database and serves the API and the embedded web app.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // backup schedules use TZ even in a minimal container

	"warden/internal/api"
	"warden/internal/audit"
	"warden/internal/auth"
	"warden/internal/config"
	"warden/internal/docker"
	"warden/internal/mcversions"
	"warden/internal/modrinth"
	"warden/internal/mojang"
	"warden/internal/notify"
	"warden/internal/servers"
	"warden/internal/store"
	"warden/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	err := dropRoot(os.Environ())
	if err == nil {
		err = run(ctx, os.Environ(), os.Stderr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warden:", err)
		os.Exit(1)
	}
}

// run starts Warden and blocks until ctx is cancelled. It writes
// "listening on <addr>" to stderr once the HTTP listener is up.
func run(ctx context.Context, environ []string, stderr io.Writer) error {
	dataDir := lookup(environ, "WARDEN_DATA_DIR")
	if dataDir == "" {
		return errors.New("data_dir_required: set WARDEN_DATA_DIR to the directory holding warden.yaml and warden.db")
	}
	if err := checkWritable(dataDir); err != nil {
		return fmt.Errorf("data_dir_not_writable: %s: %w", dataDir, err)
	}

	cfg, err := config.Load(dataDir, environ)
	if err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(dataDir, "warden.db"))
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer func() { _ = db.Close() }()

	live := config.NewLive(cfg, environ)
	go live.Watch(ctx, func(err error) { _, _ = fmt.Fprintf(stderr, "warden.yaml watch: %v\n", err) })
	go purgeJournal(ctx, stderr, db, live)

	rec := &audit.Recorder{DB: db}
	dispatcher := &notify.Dispatcher{DB: db, Settings: live,
		Log: func(m string) { _, _ = fmt.Fprintln(stderr, "notify:", m) }}
	go dispatcher.Run(ctx)
	catalog := &mcversions.Catalog{}
	svc := newServers(ctx, stderr, db, catalog, live, dataDir, rec, strings.TrimRight(lookup(environ, "WARDEN_MODRINTH_URL"), "/"))
	if svc != nil {
		defer svc.Wait()
		// A key from the environment may have changed since the containers were
		// created: they take it when they next start.
		if _, fromEnv := live.Locked()["curseforge.api_key"]; fromEnv {
			if err := svc.RebuildAll(ctx); err != nil {
				_, _ = fmt.Fprintf(stderr, "rebuild: %v\n", err)
			}
		}
		// Bring back the servers a reboot of the machine or of Docker stopped.
		if err := svc.Reconcile(ctx); err != nil {
			_, _ = fmt.Fprintf(stderr, "reconcile: %v\n", err)
		}
		// Archives of servers deleted before J3 have no row yet.
		if err := svc.ImportOrphanArchives(ctx); err != nil {
			_, _ = fmt.Fprintf(stderr, "backups: %v\n", err)
		}
		go svc.Supervise(ctx)
		go svc.RunScheduler(ctx)
		go svc.RunMods(ctx)
	}

	accounts := &auth.Store{DB: db}
	var setupCode string
	if need, err := accounts.NeedsSetup(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	} else if need {
		setupCode = auth.NewSetupCode()
		_, _ = fmt.Fprintf(stderr, "no admin account yet, create it in the web interface with this setup code: %s\n", setupCode)
	}

	ln, err := net.Listen("tcp", cfg.Config.Server.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: api.NewRouter(api.Deps{
			Version:      version,
			Static:       web.DistFS(),
			Auth:         accounts,
			SetupCode:    setupCode,
			Audit:        rec,
			LoginLimiter: auth.NewLimiter(5, time.Minute),
			Servers:      svc,
			Catalog:      catalog,
			Settings:     live,
			OIDC:         &auth.OIDC{},
			Notifier:     dispatcher,
			FlowKey:      auth.NewKey(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	_, _ = fmt.Fprintf(stderr, "listening on %s\n", ln.Addr())

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// newServers connects to Docker. When the daemon is unreachable Warden still
// starts (setup, login, settings work) and server routes answer 503.
func newServers(ctx context.Context, stderr io.Writer, db *sql.DB, catalog *mcversions.Catalog,
	cfg *config.Live, dataDir string, rec *audit.Recorder, modrinthURL string) *servers.Service {
	eng, err := docker.NewMoby()
	if err == nil {
		probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, err = eng.Inspect(probeCtx, "warden-docker-probe")
		cancel()
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "docker unavailable, server management disabled: %v\n", err)
		return nil
	}
	hostDir, err := docker.HostPath(ctx, dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "data folder not found on the host, server management disabled: %v\n", err)
		return nil
	}
	return &servers.Service{DB: db, Engine: eng, Catalog: catalog, Config: cfg, DataDir: dataDir, HostDataDir: hostDir, Audit: rec, Mojang: &mojang.Client{},
		// WARDEN_MODRINTH_URL: tests only, a fake Modrinth for Warden and its servers.
		Modrinth: &modrinth.Client{BaseURL: cmp.Or(modrinthURL, modrinth.PublicURL), UserAgent: "warden/" + version}}
}

// purgeJournal drops journal entries past retention now, then once a day.
func purgeJournal(ctx context.Context, stderr io.Writer, db *sql.DB, live *config.Live) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if err := store.Purge(ctx, db, time.Now().AddDate(0, 0, -live.Get().Journal.RetentionDays)); err != nil && ctx.Err() == nil {
			_, _ = fmt.Fprintf(stderr, "journal purge: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func lookup(environ []string, key string) string {
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".warden-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}
