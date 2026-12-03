// Package store owns Warden's SQLite database: connection settings and
// schema migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" driver (pure Go, no cgo)
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open opens (creating if needed, mode 0600) the database at path, enables
// WAL, foreign keys and a 5 s busy timeout, and applies pending migrations.
func Open(path string) (*sql.DB, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, dir)
	if err != nil {
		return err
	}
	_, err = p.Up(context.Background())
	return err
}

// Purge deletes journal entries (audit actions and server events) older than before.
func Purge(ctx context.Context, db *sql.DB, before time.Time) error {
	cut := before.UTC().Format(time.RFC3339Nano)
	for _, table := range []string{"audit_events", "events"} {
		if _, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE at < ?`, cut); err != nil {
			return err
		}
	}
	return nil
}
