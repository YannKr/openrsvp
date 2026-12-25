package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"github.com/yannkr/openrsvp/internal/config"
)

// sqliteDB implements the DB interface for SQLite.
type sqliteDB struct {
	db *sql.DB
}

func newSQLite(cfg *config.Config) (DB, error) {
	db, err := sql.Open("sqlite3", cfg.DBDSN+"?_journal_mode=WAL&_foreign_keys=ON&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("sqlite open: %w", err)
	}

	// SQLite performs best with a single writer connection.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite ping: %w%s", err, writeHint(cfg.DBDSN))
	}

	// Verify pragmas took effect.
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite pragma check: %w", err)
	}
	if journalMode != "wal" {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: expected WAL journal mode, got %s", journalMode)
	}

	return &sqliteDB{db: db}, nil
}

// writeHint tells how to fix a data folder that this user may not write to. A
// folder that Docker or an app store creates often belongs to root.
func writeHint(dsn string) string {
	path := strings.TrimPrefix(dsn, "file:")
	dir := filepath.Dir(path)
	probe, err := os.CreateTemp(dir, ".write-test-*")
	if err == nil {
		_ = probe.Close()
		_ = os.Remove(probe.Name())
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err == nil {
			_ = f.Close()
		}
		if err == nil || os.IsNotExist(err) {
			return "" // something else is wrong
		}
	}
	return fmt.Sprintf(". OpenRSVP runs as user %d and cannot write to %s. Give the folder on your server that is mounted there to this user: chown -R %d:%d <folder>",
		os.Getuid(), dir, os.Getuid(), os.Getgid())
}

func (s *sqliteDB) Dialect() string     { return "sqlite" }
func (s *sqliteDB) Close() error        { return s.db.Close() }
func (s *sqliteDB) Underlying() *sql.DB { return s.db }

func (s *sqliteDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.db.ExecContext(ctx, query, args...)
}

func (s *sqliteDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, query, args...)
}

func (s *sqliteDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return s.db.QueryRowContext(ctx, query, args...)
}

func (s *sqliteDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (Tx, error) {
	return s.db.BeginTx(ctx, opts)
}
