package database

import (
	"embed"
	"errors"
	"fmt"
	"io"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed migrations/sqlite/*.sql migrations/postgres/*.sql
var migrationsFS embed.FS

// RunMigrations applies all pending database migrations. Without an error, every
// migration has run; AlteredParts tells what was changed by hand since.
func RunMigrations(db DB) error {
	source, err := iofs.New(migrationsFS, "migrations/"+db.Dialect())
	if err != nil {
		return fmt.Errorf("migration source: %w", err)
	}

	var driver database.Driver

	switch db.Dialect() {
	case "sqlite":
		driver, err = sqlite3.WithInstance(db.Underlying(), &sqlite3.Config{})
		if err != nil {
			return fmt.Errorf("sqlite migration driver: %w", err)
		}
	case "postgres":
		driver, err = postgres.WithInstance(db.Underlying(), &postgres.Config{})
		if err != nil {
			return fmt.Errorf("postgres migration driver: %w", err)
		}
	default:
		return fmt.Errorf("unsupported dialect for migrations: %s", db.Dialect())
	}

	if err := repairSchema(db, driver); err != nil {
		return err
	}

	m, err := migrate.NewWithInstance("iofs", source, db.Dialect(), &atomicDriver{Driver: driver, db: db})
	if err != nil {
		return fmt.Errorf("migrate instance: %w", err)
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}

	return nil
}

// atomicDriver commits each migration together with its version number. The
// drivers of golang-migrate use separate transactions, so a stop in between
// leaves a "dirty" version that does not say whether the migration ran. Here an
// interrupted or failed migration leaves no trace, and the next start runs it
// again.
//
// Because of this, a migration must not contain BEGIN, COMMIT, or a statement
// that cannot run inside a transaction.
type atomicDriver struct {
	database.Driver
	db      DB
	version int
}

// SetVersion is called with dirty set before each migration, and without it
// afterwards.
func (d *atomicDriver) SetVersion(version int, dirty bool) error {
	d.version = version
	if dirty {
		return nil
	}
	return d.Driver.SetVersion(version, false)
}

func (d *atomicDriver) Run(migration io.Reader) error {
	body, err := io.ReadAll(migration)
	if err != nil {
		return err
	}
	tx, err := d.db.Underlying().Begin()
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", d.version, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(string(body)); err != nil {
		return fmt.Errorf("migration %d: %w", d.version, err)
	}
	if err := recordVersion(tx, d.version); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %d: %w", d.version, err)
	}
	return nil
}
