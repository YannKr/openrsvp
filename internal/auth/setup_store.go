package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
)

// restoredAccount is true if there is an account that was not opened while this
// instance waited for its owner. It comes from a backup, and whoever has the
// setup code has no right to it. Events belong to an account, so they need no
// check of their own. Timestamps cannot tell, because clocks get corrected.
const restoredAccount = `EXISTS (SELECT 1 FROM organizers o
	WHERE NOT EXISTS (SELECT 1 FROM instance_config n WHERE n.key = '` + newAccountPrefix + `' || o.id))`

// savedSettings is true if somebody has used the settings page, which takes an
// admin.
const savedSettings = `EXISTS (SELECT 1 FROM instance_config c WHERE c.key = 'configured')`

// setupStatus is the stored state of the setup.
type setupStatus struct {
	open  bool
	inUse bool   // somebody uses the instance without an owner
	why   string // why it is closed, if it was not because of an owner or admin
}

// initSetup stores whether this instance is new, and returns why not if this
// start has found out. The first statement writes, so that two servers can start
// at the same time.
func (s *Store) initSetup(ctx context.Context) (why string, err error) {
	err = database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO instance_config (key, value, updated_at)
			SELECT 'setup', CASE WHEN EXISTS (SELECT 1 FROM organizers)
				OR EXISTS (SELECT 1 FROM events)
				OR EXISTS (SELECT 1 FROM instance_config) THEN 'done' ELSE 'open' END, CAST(? AS TEXT)
			WHERE NOT EXISTS (SELECT 1 FROM instance_config WHERE key = 'setup')
			ON CONFLICT (key) DO NOTHING`, time.Now().UTC().Format(time.RFC3339))
		if err != nil {
			return fmt.Errorf("store setup state: %w", err)
		}
		first, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("store setup state: %w", err)
		}
		status, err := readSetupStatus(ctx, tx)
		if err != nil || status.open {
			return err
		}
		why = status.why
		if first > 0 {
			why = closedByData
		}
		// Data from a backup closes the setup for good.
		if _, err := tx.ExecContext(ctx, "UPDATE instance_config SET value = 'done' WHERE key = 'setup' AND value = 'open'"); err != nil {
			return fmt.Errorf("store setup state: %w", err)
		}
		return forgetNewAccounts(ctx, tx)
	})
	return why, err
}

func (s *Store) setupStatus(ctx context.Context) (setupStatus, error) {
	return readSetupStatus(ctx, s.db)
}

func readSetupStatus(ctx context.Context, db executor) (setupStatus, error) {
	var status setupStatus
	var restored, settings bool
	err := db.QueryRowContext(ctx, `
		SELECT `+restoredAccount+`, `+savedSettings+`, EXISTS (SELECT 1 FROM sessions) OR EXISTS (SELECT 1 FROM events)
		FROM instance_config WHERE key = 'setup' AND value = 'open'`).Scan(&restored, &settings, &status.inUse)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return status, nil
	case err != nil:
		return status, fmt.Errorf("read setup state: %w", err)
	case restored:
		status.why = closedByAccounts
	case settings:
		status.why = closedBySettings
	default:
		status.open = true
	}
	return status, nil
}

// forgetNewAccounts deletes the rows that mark new accounts.
func forgetNewAccounts(ctx context.Context, tx database.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM instance_config WHERE key LIKE '"+newAccountPrefix+"%'"); err != nil {
		return fmt.Errorf("delete marks of new accounts: %w", err)
	}
	return nil
}

// markNewAccount notes that an account was opened during the setup. It does
// nothing on other instances. It must run in the transaction that opens it.
func markNewAccount(ctx context.Context, tx database.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO instance_config (key, value, updated_at)
		SELECT CAST(? AS TEXT), '', CAST(? AS TEXT)
		WHERE EXISTS (SELECT 1 FROM instance_config WHERE key = 'setup' AND value = 'open')`,
		newAccountPrefix+id, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("mark new account: %w", err)
	}
	return nil
}

// ownerID returns the organizer who used the setup code, or "".
func (s *Store) ownerID(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM instance_config WHERE key = ?", keyOwnerID).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read owner: %w", err)
	}
	return id, nil
}

// closeSetup ends the setup and reports whether it was open.
func closeSetup(ctx context.Context, tx database.Tx) (bool, error) {
	result, err := tx.ExecContext(ctx,
		"UPDATE instance_config SET value = 'done', updated_at = ? WHERE key = 'setup' AND value = 'open' AND NOT "+restoredAccount+" AND NOT "+savedSettings,
		time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return false, fmt.Errorf("close setup: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("close setup: %w", err)
	}
	return rows > 0, forgetNewAccounts(ctx, tx)
}

type claim struct {
	email       string
	currentID   string // the organizer who is signed in, or ""
	admin       bool
	sessionHash string
	expiresAt   time.Time
}

// claimSetup closes the setup, finds or opens the account of the owner and signs
// it in, all or nothing.
func (s *Store) claimSetup(ctx context.Context, c claim) (*Organizer, error) {
	var organizer *Organizer
	err := database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		// First, so that only one of two processes goes on.
		if open, err := closeSetup(ctx, tx); err != nil {
			return err
		} else if !open {
			return ErrSetupClosed
		}

		var err error
		if organizer, err = scanOrganizer(tx.QueryRowContext(ctx,
			"SELECT id, email, name, timezone, is_admin, created_at, updated_at FROM organizers WHERE email = ?", c.email)); err != nil {
			return err
		}
		if organizer != nil && organizer.ID != c.currentID {
			if err := deleteUnusedOrganizer(ctx, tx, organizer.ID); err != nil {
				return err
			}
			organizer = nil
		}

		now := time.Now().UTC().Format(time.RFC3339)
		if organizer == nil {
			id := uuid.Must(uuid.NewV7()).String()
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO organizers (id, email, name, created_at, updated_at) VALUES (?, ?, '', ?, ?)",
				id, c.email, now, now); err != nil {
				return fmt.Errorf("create organizer: %w", err)
			}
			if organizer, err = s.FindOrganizerByIDTx(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE organizers SET is_admin = ? WHERE id = ?", c.admin, organizer.ID); err != nil {
			return fmt.Errorf("set admin status: %w", err)
		}
		organizer.IsAdmin = c.admin
		if _, err := s.CreateSessionTx(ctx, tx, c.sessionHash, organizer.ID, c.expiresAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO instance_config (key, value, updated_at) VALUES (?, ?, ?)", keyOwnerID, organizer.ID, now); err != nil {
			return fmt.Errorf("store owner: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return organizer, nil
}

// deleteUnusedOrganizer makes room for a new account with the same address. The
// email form creates an account before anybody proves that the address is
// theirs, so the owner may have one from an email that never arrived, and a
// stranger could have typed the address too. An account that somebody has signed
// in to stays, and the result is ErrAccountExists. Browsers store a timezone on
// the first sign-in, so that shows one after the session is gone.
func deleteUnusedOrganizer(ctx context.Context, tx database.Tx, id string) error {
	const unused = `SELECT id FROM organizers o WHERE o.id = ? AND o.name = '' AND o.timezone = ''
		AND NOT EXISTS (SELECT 1 FROM sessions WHERE organizer_id = o.id)
		AND NOT EXISTS (SELECT 1 FROM magic_links WHERE organizer_id = o.id AND used_at IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM events WHERE organizer_id = o.id)
		AND NOT EXISTS (SELECT 1 FROM sealed_events WHERE organizer_id = o.id)
		AND NOT EXISTS (SELECT 1 FROM event_series WHERE organizer_id = o.id)
		AND NOT EXISTS (SELECT 1 FROM event_cohosts WHERE organizer_id = o.id OR added_by = o.id)`
	// The links go first, because they refer to the account. If somebody else
	// opens one at the same moment, the deletion below waits for that and fails.
	if _, err := tx.ExecContext(ctx, "DELETE FROM magic_links WHERE used_at IS NULL AND organizer_id IN ("+unused+")", id); err != nil {
		return fmt.Errorf("delete unused links: %w", err)
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM organizers WHERE id IN ("+unused+")", id)
	if err != nil {
		return fmt.Errorf("delete unused account: %w", err)
	}
	if rows, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("delete unused account: %w", err)
	} else if rows == 0 {
		return ErrAccountExists
	}
	return nil
}
