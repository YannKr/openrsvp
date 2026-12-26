package rsvp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
)

// Store handles database operations for attendees/RSVPs.
type Store struct {
	db database.DB
}

// NewStore creates a new RSVP Store.
func NewStore(db database.DB) *Store {
	return &Store{db: db}
}

// Create inserts a new attendee record into the database.
func (s *Store) Create(ctx context.Context, a *Attendee) error {
	return s.CreateWith(ctx, a, nil)
}

// CreateWith inserts a new attendee and runs also in the same transaction.
// also may be nil.
func (s *Store) CreateWith(ctx context.Context, a *Attendee, also database.TxFunc) error {
	a.settleParty()
	now := time.Now().UTC().Format(time.RFC3339)

	err := database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO attendees (id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.ID, a.EventID, a.Name, a.Email, a.Phone, a.RSVPStatus,
			a.RSVPToken, a.ContactMethod, a.DietaryNotes, a.PlusOnes, a.Children, a.ImportSource, now, now,
		)
		if err != nil {
			return err
		}
		return savePeople(ctx, tx, a, now)
	}, also)
	if err != nil {
		return fmt.Errorf("create attendee: %w", err)
	}

	created, _ := time.Parse(time.RFC3339, now)
	a.CreatedAt = created
	a.UpdatedAt = created

	return nil
}

// FindByID retrieves an attendee by ID.
func (s *Store) FindByID(ctx context.Context, id string) (*Attendee, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees WHERE id = ?`, id,
	)
	return s.withPeople(ctx, row)
}

// FindByRSVPToken retrieves an attendee by their unique RSVP token.
func (s *Store) FindByRSVPToken(ctx context.Context, token string) (*Attendee, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees WHERE rsvp_token = ?`, token,
	)
	return s.withPeople(ctx, row)
}

// FindByEventID retrieves all attendees for a given event.
func (s *Store) FindByEventID(ctx context.Context, eventID string) ([]*Attendee, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees WHERE event_id = ? ORDER BY created_at DESC`, eventID,
	)
	if err != nil {
		return nil, fmt.Errorf("find attendees by event: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var attendees []*Attendee
	for rows.Next() {
		a, err := scanAttendeeRow(rows)
		if err != nil {
			return nil, err
		}
		attendees = append(attendees, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate attendees: %w", err)
	}
	// With SQLite the next query needs the connection.
	_ = rows.Close()

	if err := s.loadPeople(ctx, attendees, "attendee_id IN (SELECT id FROM attendees WHERE event_id = ?)", eventID); err != nil {
		return nil, err
	}
	return attendees, nil
}

// FindByEventAndEmail retrieves an attendee by event ID and email address. The
// letter case of the address does not matter. Older versions could store one
// address in two spellings, for an invitation and for the reply to it. The same
// spelling wins then, so each link still leads to its own reply, and otherwise
// the oldest guest.
//
// No index covers lower(email), so this reads the guests of one event. For 5,000
// guests that takes a few milliseconds (BenchmarkFindByEventAndEmail).
func (s *Store) FindByEventAndEmail(ctx context.Context, eventID, email string) (*Attendee, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees WHERE event_id = ? AND email != '' AND lower(email) = lower(?)
		 ORDER BY CASE WHEN email = ? THEN 0 ELSE 1 END, created_at, id LIMIT 1`, eventID, email, email,
	)
	return s.withPeople(ctx, row)
}

// EmailTaken reports whether a guest other than exceptID has the email address,
// in any letter case.
func (s *Store) EmailTaken(ctx context.Context, eventID, email, exceptID string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM attendees
		 WHERE event_id = ? AND email != '' AND lower(email) = lower(?) AND id != ?`, eventID, email, exceptID,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check attendee email: %w", err)
	}
	return count > 0, nil
}

// FindByEventAndPhone retrieves an attendee by event ID and phone number.
func (s *Store) FindByEventAndPhone(ctx context.Context, eventID, phone string) (*Attendee, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees WHERE event_id = ? AND phone = ?`, eventID, phone,
	)
	return s.withPeople(ctx, row)
}

// Update persists changes to an existing attendee record.
func (s *Store) Update(ctx context.Context, a *Attendee) error {
	return s.UpdateWith(ctx, a, nil)
}

// UpdateWith persists changes to an attendee and runs also in the same
// transaction. also may be nil.
func (s *Store) UpdateWith(ctx context.Context, a *Attendee, also database.TxFunc) error {
	return s.updateOnly(ctx, a, nil, also)
}

// updateOnly is UpdateWith for an attendee that is still the same as was. Else it
// changes nothing and returns ErrChanged. was may be nil.
func (s *Store) updateOnly(ctx context.Context, a, was *Attendee, also database.TxFunc) error {
	a.settleParty()
	now := time.Now().UTC().Format(time.RFC3339)

	err := database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		if err := database.LockEvent(ctx, s.db, tx, a.EventID); err != nil {
			return err
		}
		query := `UPDATE attendees SET name = ?, email = ?, phone = ?, rsvp_status = ?, contact_method = ?, dietary_notes = ?, plus_ones = ?, children = ?, updated_at = ?
		 WHERE id = ?`
		args := []any{a.Name, a.Email, a.Phone, a.RSVPStatus, a.ContactMethod, a.DietaryNotes, a.PlusOnes, a.Children, now, a.ID}
		if was != nil {
			// The time has only seconds, so what people change most is compared too.
			query += ` AND updated_at = ? AND rsvp_status = ? AND plus_ones = ? AND children = ? AND dietary_notes = ?`
			args = append(args, was.UpdatedAt.UTC().Format(time.RFC3339), was.RSVPStatus, was.PlusOnes, was.Children, was.DietaryNotes)
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if was != nil {
			if updated, err := result.RowsAffected(); err != nil || updated == 0 {
				return errors.Join(err, ErrChanged)
			}
		}
		// Somebody can have removed the guest meanwhile.
		if updated, err := result.RowsAffected(); err != nil || updated == 0 {
			return err
		}
		// Only who is coming holds places on the sign-up lists.
		if a.RSVPStatus != "attending" {
			if _, err := tx.ExecContext(ctx, "DELETE FROM signups WHERE attendee_id = ?", a.ID); err != nil {
				return err
			}
		}
		return savePeople(ctx, tx, a, now)
	}, also)
	if err != nil {
		return fmt.Errorf("update attendee: %w", err)
	}

	a.UpdatedAt, _ = time.Parse(time.RFC3339, now)
	return nil
}

// Delete removes an attendee record by ID.
func (s *Store) Delete(ctx context.Context, id string) error {
	err := database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		var eventID string
		err := tx.QueryRowContext(ctx, "SELECT event_id FROM attendees WHERE id = ?", id).Scan(&eventID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // removed already
		} else if err != nil {
			return err
		}
		if err := database.LockEvent(ctx, s.db, tx, eventID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM attendees WHERE id = ?", id)
		return err
	})
	if err != nil {
		return fmt.Errorf("delete attendee: %w", err)
	}
	return nil
}

// GetStats returns aggregate RSVP counts for a given event.
func (s *Store) GetStats(ctx context.Context, eventID string) (*RSVPStats, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rsvp_status, COUNT(*), COALESCE(SUM(plus_ones), 0), COALESCE(SUM(children), 0) FROM attendees WHERE event_id = ? GROUP BY rsvp_status`, eventID,
	)
	if err != nil {
		return nil, fmt.Errorf("get rsvp stats: %w", err)
	}
	defer func() { _ = rows.Close() }()

	stats := &RSVPStats{}
	for rows.Next() {
		var status string
		var count, plusOnes, children int
		if err := rows.Scan(&status, &count, &plusOnes, &children); err != nil {
			return nil, fmt.Errorf("scan rsvp stat: %w", err)
		}
		switch status {
		case "attending":
			stats.Attending = count
			stats.AttendingHeadcount = count + plusOnes
			stats.AttendingAdults = count + plusOnes - children
			stats.AttendingChildren = children
		case "maybe":
			stats.Maybe = count
			stats.MaybeHeadcount = count + plusOnes
			stats.MaybeAdults = count + plusOnes - children
			stats.MaybeChildren = children
		case "declined":
			stats.Declined = count
		case "waitlisted":
			stats.Waitlisted = count
		case "pending":
			stats.Pending = count
		}
		stats.Total += count
		if status != "declined" && status != "waitlisted" {
			stats.TotalHeadcount += count + plusOnes
			stats.TotalAdults += count + plusOnes - children
			stats.TotalChildren += children
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rsvp stats: %w", err)
	}

	return stats, nil
}

// GetPublicAttendance returns the headcount (attendees + plus_ones) and the
// sorted list of names for attending guests. Only guests with rsvp_status =
// 'attending' are included.
func (s *Store) GetPublicAttendance(ctx context.Context, eventID string) (int, []string, error) {
	// Headcount: count of attending attendees + sum of their plus_ones.
	var headcount int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(1 + plus_ones), 0) FROM attendees WHERE event_id = ? AND rsvp_status = 'attending'`, eventID,
	).Scan(&headcount)
	if err != nil {
		return 0, nil, fmt.Errorf("get public attendance headcount: %w", err)
	}

	// Names: sorted list of attending guest names.
	// Cap the number of names returned to prevent excessively large responses.
	const maxPublicNames = 500
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM attendees WHERE event_id = ? AND rsvp_status = 'attending' ORDER BY name ASC LIMIT ?`, eventID, maxPublicNames,
	)
	if err != nil {
		return 0, nil, fmt.Errorf("get public attendance names: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return 0, nil, fmt.Errorf("scan attendance name: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, fmt.Errorf("iterate attendance names: %w", err)
	}

	return headcount, names, nil
}

// FindFirstWaitlisted retrieves the earliest waitlisted attendee for an event.
func (s *Store) FindFirstWaitlisted(ctx context.Context, eventID string) (*Attendee, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, name, email, phone, rsvp_status, rsvp_token,
				contact_method, dietary_notes, plus_ones, children, import_source, created_at, updated_at
		 FROM attendees
		 WHERE event_id = ? AND rsvp_status = 'waitlisted'
		 ORDER BY created_at ASC, id ASC
		 LIMIT 1`,
		eventID,
	)
	return s.withPeople(ctx, row)
}

// GetWaitlistPosition returns the 1-based position of an attendee in the waitlist.
// Uses (created_at, id) ordering for deterministic positioning when timestamps match.
func (s *Store) GetWaitlistPosition(ctx context.Context, eventID, attendeeID string) (int, error) {
	var position int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) + 1 FROM attendees
		 WHERE event_id = ? AND rsvp_status = 'waitlisted' AND (
			 created_at < (SELECT created_at FROM attendees WHERE id = ? AND event_id = ?)
			 OR (created_at = (SELECT created_at FROM attendees WHERE id = ? AND event_id = ?) AND id < ?)
		 )`,
		eventID, attendeeID, eventID, attendeeID, eventID, attendeeID,
	).Scan(&position)
	return position, err
}

// withPeople scans a single sql.Row into an Attendee and adds the people of the
// party.
func (s *Store) withPeople(ctx context.Context, row *sql.Row) (*Attendee, error) {
	a, err := scanAttendee(row)
	if a == nil || err != nil {
		return nil, err
	}
	if err := s.loadPeople(ctx, []*Attendee{a}, "attendee_id = ?", a.ID); err != nil {
		return nil, err
	}
	return a, nil
}

// scanAttendee scans a single sql.Row into an Attendee.
func scanAttendee(row *sql.Row) (*Attendee, error) {
	var a Attendee
	var email, phone, importSource sql.NullString
	var createdAt, updatedAt string

	err := row.Scan(
		&a.ID, &a.EventID, &a.Name, &email, &phone,
		&a.RSVPStatus, &a.RSVPToken, &a.ContactMethod,
		&a.DietaryNotes, &a.PlusOnes, &a.Children, &importSource, &createdAt, &updatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("scan attendee: %w", err)
	}

	return parseAttendeeTimes(&a, email, phone, importSource, createdAt, updatedAt)
}

// scanAttendeeRow scans a single row from sql.Rows into an Attendee.
func scanAttendeeRow(rows *sql.Rows) (*Attendee, error) {
	var a Attendee
	var email, phone, importSource sql.NullString
	var createdAt, updatedAt string

	err := rows.Scan(
		&a.ID, &a.EventID, &a.Name, &email, &phone,
		&a.RSVPStatus, &a.RSVPToken, &a.ContactMethod,
		&a.DietaryNotes, &a.PlusOnes, &a.Children, &importSource, &createdAt, &updatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("scan attendee row: %w", err)
	}

	return parseAttendeeTimes(&a, email, phone, importSource, createdAt, updatedAt)
}

// parseAttendeeTimes parses nullable strings and RFC3339 timestamps into an Attendee.
func parseAttendeeTimes(a *Attendee, email, phone, importSource sql.NullString, createdAt, updatedAt string) (*Attendee, error) {
	if email.Valid {
		a.Email = &email.String
	}
	if phone.Valid {
		a.Phone = &phone.String
	}
	if importSource.Valid {
		a.ImportSource = &importSource.String
	}

	var err error
	a.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}

	a.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}

	return a, nil
}
