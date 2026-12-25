package sealed

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
)

var (
	errNotFound  = errors.New("sealed event not found")
	errChanged   = errors.New("changed meanwhile")
	errClosed    = errors.New("no more answers")
	errFull      = errors.New("too many answers")
	errForbidden = errors.New("wrong edit token")
)

// Store keeps sealed events in the database.
type Store struct {
	db database.DB
}

// NewStore creates a new Store.
func NewStore(db database.DB) *Store {
	return &Store{db: db}
}

const eventColumns = `id, organizer_id, title, event_date, timezone, rsvp_deadline, retention_days, cancelled, keys, details, rev, vault, passphrase_lock, recovery_lock`

func scanEvent(scan func(...any) error) (*Event, error) {
	var e Event
	var date string
	var deadline sql.NullString
	var cancelled int
	err := scan(&e.ID, &e.OrganizerID, &e.Title, &date, &e.Timezone, &deadline, &e.RetentionDays, &cancelled,
		&e.Keys, &e.Details, &e.Rev, &e.Vault, &e.PassphraseLock, &e.RecoveryLock)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read sealed event: %w", err)
	}
	e.Cancelled = cancelled != 0
	if e.EventDate, err = time.Parse(time.RFC3339, date); err != nil {
		return nil, fmt.Errorf("read sealed event %s: %w", e.ID, err)
	}
	if deadline.Valid {
		t, err := time.Parse(time.RFC3339, deadline.String)
		if err != nil {
			return nil, fmt.Errorf("read sealed event %s: %w", e.ID, err)
		}
		e.RSVPDeadline = &t
	}
	return &e, nil
}

func timeText(t *time.Time) *string {
	if t == nil {
		return nil
	}
	text := t.UTC().Format(time.RFC3339)
	return &text
}

// create stores a new event and returns its ID. A repeated request, after an
// answer of the server that got lost, changes nothing.
func (s *Store) create(ctx context.Context, organizerID string, r *CreateRequest) (string, error) {
	id := r.eventID()
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sealed_events (`+eventColumns+`, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		id, organizerID, r.Title, timeText(&r.EventDate), r.Timezone, timeText(r.RSVPDeadline), r.RetentionDays,
		r.Keys, r.Details, r.Rev, r.Vault, r.PassphraseLock, r.RecoveryLock, now, now)
	if err != nil {
		return "", fmt.Errorf("create sealed event: %w", err)
	}
	if e, err := s.find(ctx, organizerID, id); err != nil {
		return "", err
	} else if e.Vault != r.Vault {
		return "", errChanged
	}
	return id, nil
}

// find returns an event of the given organizer.
func (s *Store) find(ctx context.Context, organizerID, id string) (*Event, error) {
	return scanEvent(s.db.QueryRowContext(ctx,
		`SELECT `+eventColumns+` FROM sealed_events WHERE id = ? AND organizer_id = ?`, id, organizerID).Scan)
}

// findForGuest returns an event without asking whose it is.
func (s *Store) findForGuest(ctx context.Context, id string) (*Event, error) {
	return scanEvent(s.db.QueryRowContext(ctx, `SELECT `+eventColumns+` FROM sealed_events WHERE id = ?`, id).Scan)
}

// Item is a sealed event in the host's list.
type Item struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	EventDate string `json:"eventDate"`
	Timezone  string `json:"timezone"`
	Cancelled bool   `json:"cancelled"`
	Replies   int    `json:"replies"`
}

func (s *Store) list(ctx context.Context, organizerID string) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, event_date, timezone, cancelled, (SELECT COUNT(*) FROM sealed_replies WHERE event_id = sealed_events.id)
		 FROM sealed_events WHERE organizer_id = ? ORDER BY event_date DESC`, organizerID)
	if err != nil {
		return nil, fmt.Errorf("list sealed events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []Item{}
	for rows.Next() {
		var item Item
		var cancelled int
		if err := rows.Scan(&item.ID, &item.Title, &item.EventDate, &item.Timezone, &cancelled, &item.Replies); err != nil {
			return nil, fmt.Errorf("list sealed events: %w", err)
		}
		item.Cancelled = cancelled != 0
		items = append(items, item)
	}
	return items, rows.Err()
}

// change runs one statement on an event of the organizer and returns none if it
// changed nothing.
func (s *Store) change(ctx context.Context, none error, query string, args ...any) error {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("change sealed event: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("change sealed event: %w", err)
	}
	if n == 0 {
		return none
	}
	return nil
}

// update replaces the details with a later revision. Two open pages cannot
// overwrite each other.
func (s *Store) update(ctx context.Context, organizerID, id string, r *UpdateRequest) error {
	cancelled := 0
	if r.Cancelled {
		cancelled = 1
	}
	return s.change(ctx, errChanged,
		`UPDATE sealed_events SET title = ?, event_date = ?, timezone = ?, rsvp_deadline = ?, retention_days = ?, cancelled = ?, details = ?, rev = ?, updated_at = ?
		 WHERE id = ? AND organizer_id = ? AND rev = ?`,
		r.Title, timeText(&r.EventDate), r.Timezone, timeText(r.RSVPDeadline), r.RetentionDays, cancelled, r.Details, r.Rev,
		time.Now().UTC().Format(time.RFC3339), id, organizerID, r.Was)
}

// setLock replaces one lock, named by its column, if it is still the one that
// the host's page has read.
func (s *Store) setLock(ctx context.Context, organizerID, id, column string, r *LockRequest) error {
	return s.change(ctx, errChanged,
		`UPDATE sealed_events SET `+column+` = ?, updated_at = ? WHERE id = ? AND organizer_id = ? AND `+column+` = ?`,
		r.Lock, time.Now().UTC().Format(time.RFC3339), id, organizerID, r.Was)
}

func (s *Store) remove(ctx context.Context, organizerID, id string) error {
	return s.change(ctx, errNotFound, `DELETE FROM sealed_events WHERE id = ? AND organizer_id = ?`, id, organizerID)
}

func (s *Store) removeReplies(ctx context.Context, eventID string, slots []string) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		for _, slot := range slots {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sealed_replies WHERE event_id = ? AND slot = ?`, eventID, slot); err != nil {
				return fmt.Errorf("delete sealed reply: %w", err)
			}
		}
		return nil
	})
}

func (s *Store) replies(ctx context.Context, eventID string) ([]Reply, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slot, seq, reply FROM sealed_replies WHERE event_id = ? ORDER BY slot`, eventID)
	if err != nil {
		return nil, fmt.Errorf("read sealed replies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	replies := []Reply{}
	for rows.Next() {
		var r Reply
		if err := rows.Scan(&r.Slot, &r.Seq, &r.Reply); err != nil {
			return nil, fmt.Errorf("read sealed replies: %w", err)
		}
		replies = append(replies, r)
	}
	return replies, rows.Err()
}

func (s *Store) guestCopy(ctx context.Context, eventID, slot string) (seq int, box string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT seq, guest_copy FROM sealed_replies WHERE event_id = ? AND slot = ?`, eventID, slot).Scan(&seq, &box)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", errNotFound
	}
	if err != nil {
		return 0, "", fmt.Errorf("read sealed reply: %w", err)
	}
	return seq, box, nil
}

// saveReply stores the first answer of a guest or a later one. The number may
// skip some, because a browser never uses one twice. A repeated request, after an answer of the server that got lost, changes nothing.
func (s *Store) saveReply(ctx context.Context, eventID, slot string, r *ReplyRequest) error {
	sum := sha256.Sum256([]byte(r.EditToken))
	hash := hex.EncodeToString(sum[:])
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		var seq int
		var stored, storedHash string
		err := tx.QueryRowContext(ctx, `SELECT seq, reply, edit_hash FROM sealed_replies WHERE event_id = ? AND slot = ?`, eventID, slot).
			Scan(&seq, &stored, &storedHash)
		if errors.Is(err, sql.ErrNoRows) {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sealed_replies WHERE event_id = ?`, eventID).Scan(&n); err != nil {
				return fmt.Errorf("count sealed replies: %w", err)
			}
			if n >= maxReplies {
				return errFull
			}
			return changedOne(tx.ExecContext(ctx,
				`INSERT INTO sealed_replies (event_id, slot, seq, reply, guest_copy, edit_hash) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				eventID, slot, r.Seq, r.Reply, r.Copy, hash))
		}
		if err != nil {
			return fmt.Errorf("read sealed reply: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(hash), []byte(storedHash)) != 1 {
			return errForbidden
		}
		if seq == r.Seq && stored == r.Reply {
			return nil
		}
		if r.Seq <= seq {
			return errChanged
		}
		return changedOne(tx.ExecContext(ctx,
			`UPDATE sealed_replies SET seq = ?, reply = ?, guest_copy = ? WHERE event_id = ? AND slot = ? AND seq = ?`,
			r.Seq, r.Reply, r.Copy, eventID, slot, seq))
	})
}

func changedOne(result sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("store sealed reply: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("store sealed reply: %w", err)
	} else if n == 0 {
		return errChanged
	}
	return nil
}
