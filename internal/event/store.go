package event

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
)

// Store handles database operations for events.
type Store struct {
	db           database.DB
	beforeUpdate func(ctx context.Context, tx database.Tx, e *Event) error
}

// NewStore creates a new event Store.
func NewStore(db database.DB) *Store {
	return &Store{db: db}
}

// SetBeforeUpdate registers work that belongs to every change of an event. It
// runs in the same transaction, while the old values are still in the database.
func (s *Store) SetBeforeUpdate(fn func(ctx context.Context, tx database.Tx, e *Event) error) {
	s.beforeUpdate = fn
}

// eventColumns is the standard column list for event queries.
const eventColumns = `id, organizer_id, title, description, event_date, end_date, location, timezone, retention_days, status, share_token, contact_requirement, show_headcount, show_guest_list, child_count_enabled, named_guests_enabled, email_replies, rsvp_deadline, max_capacity, waitlist_enabled, comments_enabled, series_id, series_index, series_override, created_at, updated_at`

// Create inserts a new event into the database.
func (s *Store) Create(ctx context.Context, e *Event) error {
	now := time.Now().UTC().Format(time.RFC3339)
	eventDate := e.EventDate.UTC().Format(time.RFC3339)

	var endDate *string
	if e.EndDate != nil {
		v := e.EndDate.UTC().Format(time.RFC3339)
		endDate = &v
	}

	var rsvpDeadline *string
	if e.RSVPDeadline != nil {
		v := e.RSVPDeadline.UTC().Format(time.RFC3339)
		rsvpDeadline = &v
	}

	insert := func(ctx context.Context, tx database.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO events (id, organizer_id, title, description, event_date, end_date, location, timezone, retention_days, status, share_token, contact_requirement, show_headcount, show_guest_list, child_count_enabled, named_guests_enabled, email_replies, rsvp_deadline, max_capacity, waitlist_enabled, comments_enabled, series_id, series_index, series_override, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, e.OrganizerID, e.Title, e.Description, eventDate, endDate,
			e.Location, e.Timezone, e.RetentionDays, e.Status, e.ShareToken, e.ContactRequirement,
			boolToInt(e.ShowHeadcount), boolToInt(e.ShowGuestList), boolToInt(e.ChildCountEnabled), boolToInt(e.NamedGuestsEnabled), boolToInt(e.EmailReplies), rsvpDeadline, e.MaxCapacity, boolToInt(e.WaitlistEnabled), boolToInt(e.CommentsEnabled),
			e.SeriesID, e.SeriesIndex, boolToInt(e.SeriesOverride), now, now,
		)
		return err
	}
	// The series remembers how far it got, also when the event is purged later.
	var countInSeries database.TxFunc
	if e.SeriesID != nil && e.SeriesIndex != nil {
		countInSeries = func(ctx context.Context, tx database.Tx) error {
			_, err := tx.ExecContext(ctx,
				"UPDATE event_series SET occurrences_created = ? WHERE id = ? AND occurrences_created < ?",
				*e.SeriesIndex, *e.SeriesID, *e.SeriesIndex)
			return err
		}
	}
	if err := database.InTx(ctx, s.db, insert, countInSeries); err != nil {
		return fmt.Errorf("create event: %w", err)
	}

	// Update the timestamps on the struct to reflect what was stored.
	created, _ := time.Parse(time.RFC3339, now)
	e.CreatedAt = created
	e.UpdatedAt = created

	return nil
}

// FindByID retrieves an event by its ID.
func (s *Store) FindByID(ctx context.Context, id string) (*Event, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+eventColumns+` FROM events WHERE id = ?`, id,
	)
	return scanEvent(row)
}

// FindByShareToken retrieves an event by its share token.
func (s *Store) FindByShareToken(ctx context.Context, shareToken string) (*Event, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+eventColumns+` FROM events WHERE share_token = ?`, shareToken,
	)
	return scanEvent(row)
}

// FindByOrganizerID retrieves all events belonging to an organizer, excluding
// archived events.
func (s *Store) FindByOrganizerID(ctx context.Context, organizerID string) ([]*Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventColumns+` FROM events WHERE organizer_id = ? AND status != 'archived' ORDER BY event_date DESC`, organizerID,
	)
	if err != nil {
		return nil, fmt.Errorf("find events by organizer: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []*Event
	for rows.Next() {
		e, err := scanEventRow(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}

	return events, nil
}

// FindByIDs retrieves events matching the given IDs, excluding archived
// events. Results are ordered by event_date DESC.
func (s *Store) FindByIDs(ctx context.Context, ids []string) ([]*Event, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}

	query := `SELECT ` + eventColumns + ` FROM events WHERE id IN (` + strings.Join(placeholders, ",") + `) AND status != 'archived' ORDER BY event_date DESC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("find events by IDs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []*Event
	for rows.Next() {
		e, err := scanEventRow(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}

	return events, nil
}

// Update persists changes to an existing event.
func (s *Store) Update(ctx context.Context, e *Event) error {
	return s.UpdateWith(ctx, e, nil)
}

// UpdateWith persists changes to an event and runs also in the same
// transaction. also may be nil.
func (s *Store) UpdateWith(ctx context.Context, e *Event, also database.TxFunc) error {
	now := time.Now().UTC().Format(time.RFC3339)
	eventDate := e.EventDate.UTC().Format(time.RFC3339)

	var endDate *string
	if e.EndDate != nil {
		v := e.EndDate.UTC().Format(time.RFC3339)
		endDate = &v
	}

	var rsvpDeadline *string
	if e.RSVPDeadline != nil {
		v := e.RSVPDeadline.UTC().Format(time.RFC3339)
		rsvpDeadline = &v
	}

	err := database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		if s.beforeUpdate != nil {
			if err := s.beforeUpdate(ctx, tx, e); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx,
			`UPDATE events SET title = ?, description = ?, event_date = ?, end_date = ?, location = ?, timezone = ?, retention_days = ?, status = ?, contact_requirement = ?, show_headcount = ?, show_guest_list = ?, child_count_enabled = ?, named_guests_enabled = ?, email_replies = ?, rsvp_deadline = ?, max_capacity = ?, waitlist_enabled = ?, comments_enabled = ?, series_id = ?, series_index = ?, series_override = ?, updated_at = ?
		 WHERE id = ?`,
			e.Title, e.Description, eventDate, endDate, e.Location, e.Timezone,
			e.RetentionDays, e.Status, e.ContactRequirement, boolToInt(e.ShowHeadcount), boolToInt(e.ShowGuestList), boolToInt(e.ChildCountEnabled), boolToInt(e.NamedGuestsEnabled), boolToInt(e.EmailReplies),
			rsvpDeadline, e.MaxCapacity, boolToInt(e.WaitlistEnabled), boolToInt(e.CommentsEnabled),
			e.SeriesID, e.SeriesIndex, boolToInt(e.SeriesOverride), now, e.ID,
		)
		return err
	}, also)
	if err != nil {
		return fmt.Errorf("update event: %w", err)
	}

	e.UpdatedAt, _ = time.Parse(time.RFC3339, now)
	return nil
}

// Delete removes an event from the database by ID.
func (s *Store) Delete(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM events WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete event: %w", err)
	}
	return nil
}

// scanEvent scans a single sql.Row into an Event.
func scanEvent(row *sql.Row) (*Event, error) {
	var e Event
	var eventDate, createdAt, updatedAt string
	var endDate, rsvpDeadline sql.NullString
	var maxCapacity sql.NullInt64
	var seriesID sql.NullString
	var seriesIndex sql.NullInt64
	var showHeadcount, showGuestList, childCountEnabled, namedGuestsEnabled, emailReplies, waitlistEnabled, commentsEnabled, seriesOverride int

	err := row.Scan(
		&e.ID, &e.OrganizerID, &e.Title, &e.Description,
		&eventDate, &endDate, &e.Location, &e.Timezone,
		&e.RetentionDays, &e.Status, &e.ShareToken, &e.ContactRequirement,
		&showHeadcount, &showGuestList, &childCountEnabled, &namedGuestsEnabled, &emailReplies,
		&rsvpDeadline, &maxCapacity, &waitlistEnabled, &commentsEnabled,
		&seriesID, &seriesIndex, &seriesOverride,
		&createdAt, &updatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("scan event: %w", err)
	}

	e.ShowHeadcount = showHeadcount != 0
	e.ShowGuestList = showGuestList != 0
	e.ChildCountEnabled = childCountEnabled != 0
	e.NamedGuestsEnabled = namedGuestsEnabled != 0
	e.EmailReplies = emailReplies != 0
	e.WaitlistEnabled = waitlistEnabled != 0
	e.CommentsEnabled = commentsEnabled != 0
	e.SeriesOverride = seriesOverride != 0

	if seriesID.Valid {
		e.SeriesID = &seriesID.String
	}
	if seriesIndex.Valid {
		v := int(seriesIndex.Int64)
		e.SeriesIndex = &v
	}

	return parseEventTimes(&e, eventDate, endDate, rsvpDeadline, maxCapacity, createdAt, updatedAt)
}

// scanEventRow scans a single row from sql.Rows into an Event.
func scanEventRow(rows *sql.Rows) (*Event, error) {
	var e Event
	var eventDate, createdAt, updatedAt string
	var endDate, rsvpDeadline sql.NullString
	var maxCapacity sql.NullInt64
	var seriesID sql.NullString
	var seriesIndex sql.NullInt64
	var showHeadcount, showGuestList, childCountEnabled, namedGuestsEnabled, emailReplies, waitlistEnabled, commentsEnabled, seriesOverride int

	err := rows.Scan(
		&e.ID, &e.OrganizerID, &e.Title, &e.Description,
		&eventDate, &endDate, &e.Location, &e.Timezone,
		&e.RetentionDays, &e.Status, &e.ShareToken, &e.ContactRequirement,
		&showHeadcount, &showGuestList, &childCountEnabled, &namedGuestsEnabled, &emailReplies,
		&rsvpDeadline, &maxCapacity, &waitlistEnabled, &commentsEnabled,
		&seriesID, &seriesIndex, &seriesOverride,
		&createdAt, &updatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("scan event row: %w", err)
	}

	e.ShowHeadcount = showHeadcount != 0
	e.ShowGuestList = showGuestList != 0
	e.ChildCountEnabled = childCountEnabled != 0
	e.NamedGuestsEnabled = namedGuestsEnabled != 0
	e.EmailReplies = emailReplies != 0
	e.WaitlistEnabled = waitlistEnabled != 0
	e.CommentsEnabled = commentsEnabled != 0
	e.SeriesOverride = seriesOverride != 0

	if seriesID.Valid {
		e.SeriesID = &seriesID.String
	}
	if seriesIndex.Valid {
		v := int(seriesIndex.Int64)
		e.SeriesIndex = &v
	}

	return parseEventTimes(&e, eventDate, endDate, rsvpDeadline, maxCapacity, createdAt, updatedAt)
}

// parseEventTimes parses the RFC3339 timestamp strings into time.Time fields.
func parseEventTimes(e *Event, eventDate string, endDate, rsvpDeadline sql.NullString, maxCapacity sql.NullInt64, createdAt, updatedAt string) (*Event, error) {
	var err error

	e.EventDate, err = time.Parse(time.RFC3339, eventDate)
	if err != nil {
		return nil, fmt.Errorf("parse event_date: %w", err)
	}

	if endDate.Valid {
		t, err := time.Parse(time.RFC3339, endDate.String)
		if err != nil {
			return nil, fmt.Errorf("parse end_date: %w", err)
		}
		e.EndDate = &t
	}

	if rsvpDeadline.Valid {
		t, err := time.Parse(time.RFC3339, rsvpDeadline.String)
		if err != nil {
			return nil, fmt.Errorf("parse rsvp_deadline: %w", err)
		}
		e.RSVPDeadline = &t
	}

	if maxCapacity.Valid {
		v := int(maxCapacity.Int64)
		e.MaxCapacity = &v
	}

	e.CreatedAt, err = time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}

	e.UpdatedAt, err = time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}

	return e, nil
}

// FindFutureBySeriesID retrieves future non-cancelled/archived events for a series.
func (s *Store) FindFutureBySeriesID(ctx context.Context, seriesID string) ([]*Event, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventColumns+` FROM events WHERE series_id = ? AND event_date > ? AND status != 'cancelled' AND status != 'archived' ORDER BY event_date ASC`,
		seriesID, now,
	)
	if err != nil {
		return nil, fmt.Errorf("find future events by series: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []*Event
	for rows.Next() {
		e, err := scanEventRow(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate future series events: %w", err)
	}

	return events, nil
}

// FindBySeriesID retrieves all events for a series, ordered by event_date ASC.
func (s *Store) FindBySeriesID(ctx context.Context, seriesID string) ([]*Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+eventColumns+` FROM events WHERE series_id = ? ORDER BY event_date ASC`,
		seriesID,
	)
	if err != nil {
		return nil, fmt.Errorf("find events by series: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []*Event
	for rows.Next() {
		e, err := scanEventRow(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate series events: %w", err)
	}

	return events, nil
}
