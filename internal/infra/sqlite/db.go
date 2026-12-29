// Package sqlite implements the app ports on SQLite.
package sqlite

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"time"

	_ "modernc.org/sqlite" // pure Go driver: no cgo, so it cross-builds for the Pi

	"github.com/Missions21-Ecosystems/joseph/migrations"
)

// DB is an open database and its repositories.
type DB struct {
	db       *sql.DB
	Sessions *SessionRepo
}

// Open opens or creates the database and applies pending migrations.
func Open(path string) (*DB, error) {
	if path != ":memory:" {
		// Create it private: the driver would follow the umask.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
		}
		f.Close()
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1) // single writer
	for _, q := range []string{
		"PRAGMA foreign_keys = ON", "PRAGMA journal_mode = WAL",
		// Enough with WAL, and far fewer flushes on a Pi's SD card.
		"PRAGMA synchronous = NORMAL",
		"CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)",
	} {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, fmt.Errorf("sqlite: %s: %w", q, err)
		}
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db, Sessions: &SessionRepo{db: db}}, nil
}

func (d *DB) Close() error { return d.db.Close() }

func migrate(db *sql.DB) error {
	names, err := fs.Glob(migrations.FS, "*.sql") // sorted
	if err != nil {
		return err
	}
	for _, name := range names {
		var done int
		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE name = ?", name).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		script, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec(string(script))
		if err == nil {
			_, err = tx.Exec("INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)", name, ts(time.Now()))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("sqlite: migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// RFC3339Nano drops trailing zeros, which breaks sorting as text; this keeps
// a fixed width and still parses as RFC3339Nano.
func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }

func parse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}
