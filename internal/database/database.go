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
