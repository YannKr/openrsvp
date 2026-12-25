package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yannkr/openrsvp/internal/config"
)

// DB is the database interface used throughout the application. It wraps the
// standard library's *sql.DB with a Dialect method so callers can branch on
// the underlying engine when needed.
type DB interface {
	// Dialect returns "sqlite" or "postgres".
	Dialect() string

	// Close releases database resources.
	Close() error

	// Standard query methods.
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (Tx, error)

	// Underlying returns the raw *sql.DB for use by migration tooling or
	// any code that genuinely needs the concrete type.
	Underlying() *sql.DB
}

// Tx is the transaction interface used throughout the application. It mirrors
// the subset of *sql.Tx the codebase relies on. The postgres implementation
// wraps *sql.Tx so it can rewrite `?` placeholders before delegating; *sql.Tx
// satisfies this interface structurally for the SQLite path.
type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	Commit() error
	Rollback() error
}

// New creates a database connection based on the supplied configuration.
func New(cfg *config.Config) (DB, error) {
	switch cfg.DBDriver {
	case "sqlite":
		return newSQLite(cfg)
	case "postgres":
		return newPostgres(cfg)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.DBDriver)
	}
}

// TxFunc is work that must be committed together with the caller's own change.
type TxFunc func(ctx context.Context, tx Tx) error

// InTx runs each function in one transaction and commits if all succeed. Nil
// functions are skipped. With SQLite the transaction holds the only connection,
// so the functions must use tx and never the DB itself.
func InTx(ctx context.Context, db DB, fns ...TxFunc) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, fn := range fns {
		if fn == nil {
			continue
		}
		if err := fn(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// LockEvent makes the other transactions that lock the same event wait for this
// one to end. Everything that changes who is on a sign-up list, or deletes a
// guest or list, calls it before it touches any other row. With one lock that
// all take first, no two of them can wait for each other. The deletion of an
// event takes it too, because it starts with that row.
//
// New rows that refer to the event, such as a new guest, do not wait. With SQLite
// a transaction is alone anyway.
func LockEvent(ctx context.Context, db DB, tx Tx, eventID string) error {
	if db.Dialect() != "postgres" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "SELECT 1 FROM events WHERE id = ? FOR NO KEY UPDATE", eventID); err != nil {
		return fmt.Errorf("lock event: %w", err)
	}
	return nil
}
