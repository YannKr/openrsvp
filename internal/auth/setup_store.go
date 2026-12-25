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

// foreignData is true if the instance holds something that did not come about
// while it waited for its owner: settings that only an admin can save, or
// accounts and events from before, for example out of a backup. Accounts and
// events from after that do not count, because strangers can make them.
const foreignData = `(
	EXISTS (SELECT 1 FROM instance_config c WHERE c.key = 'configured')
	OR EXISTS (SELECT 1 FROM organizers o WHERE o.created_at < instance_config.updated_at)
	OR EXISTS (SELECT 1 FROM events e WHERE e.created_at < instance_config.updated_at))`

// initSetup stores whether this instance is new. Each statement writes first
// and decides in the database, so that two servers can start at the same time.
func (s *Store) initSetup(ctx context.Context) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO instance_config (key, value, updated_at)
			SELECT 'setup', CASE WHEN EXISTS (SELECT 1 FROM organizers)
				OR EXISTS (SELECT 1 FROM events)
				OR EXISTS (SELECT 1 FROM instance_config) THEN 'done' ELSE 'open' END, CAST(? AS TEXT)
			WHERE NOT EXISTS (SELECT 1 FROM instance_config WHERE key = 'setup')
			ON CONFLICT (key) DO NOTHING`, now); err != nil {
			return fmt.Errorf("store setup state: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE instance_config SET value = 'done' WHERE key = 'setup' AND value = 'open' AND "+foreignData); err != nil {
			return fmt.Errorf("store setup state: %w", err)
		}
		return nil
	})
}

// setupStatus reports whether the instance waits for its owner, and whether
// somebody uses it already.
func (s *Store) setupStatus(ctx context.Context) (open, inUse bool, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT NOT `+foreignData+`, EXISTS (SELECT 1 FROM sessions) OR EXISTS (SELECT 1 FROM events)
		FROM instance_config WHERE key = 'setup' AND value = 'open'`).Scan(&open, &inUse)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("read setup state: %w", err)
	}
	return open, inUse, nil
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
		"UPDATE instance_config SET value = 'done', updated_at = ? WHERE key = 'setup' AND value = 'open' AND NOT "+foreignData,
		time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return false, fmt.Errorf("close setup: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("close setup: %w", err)
	}
	return rows > 0, nil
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
