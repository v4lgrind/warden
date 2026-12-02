// Command warden runs the Warden server: it loads warden.yaml, opens the
// SQLite database and serves the API and the embedded web app.
package main

import (
	"context"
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

	"warden/internal/api"
	"warden/internal/audit"
	"warden/internal/auth"
	"warden/internal/config"
	"warden/internal/store"
	"warden/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Environ(), os.Stderr); err != nil {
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

	ln, err := net.Listen("tcp", cfg.Config.Server.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: api.NewRouter(api.Deps{
			Version:      version,
			Static:       web.DistFS(),
			Auth:         &auth.Store{DB: db},
			Audit:        &audit.Recorder{DB: db},
			LoginLimiter: auth.NewLimiter(5, time.Minute),
		}),
		ReadHeaderTimeout: 10 * time.Second,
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
