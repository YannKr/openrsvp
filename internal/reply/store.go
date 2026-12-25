package reply

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
)

// States of a reply.
const (
	StatusNew       = "new"       // stored, not read yet
	StatusOpen      = "open"      // waits for the host
	StatusSettled   = "settled"   // entered without the host
	StatusAccepted  = "accepted"  // entered by the host
	StatusDismissed = "dismissed" // done, and nothing was entered
)

// Reply is one mail of a guest.
type Reply struct {
	ID         string
	EventID    string
	AttendeeID string
	MessageKey string
	Status     string
	Sender     string // only when it is not the guest's own address
	MessageID  string
	Body       string
	Quoted     string
	Reading    *Reading // nil before the reply was read
	Entered    string   // what was entered, as text
	Reasons    []Reason // why the host has to look
	Problem    string   // why the RSVP form refused it
	ReceivedAt time.Time
	MailedAt   *time.Time
	DecidedAt  *time.Time
	ErasedAt   *time.Time
}

// stored is the JSON in the column "reasons".
type stored struct {
	Reasons []Reason `json:"reasons,omitempty"`
	Problem string   `json:"problem,omitempty"`
}

// secret is the reply address of a guest.
type secret struct {
	AttendeeID string
	Token      string
	ToldModel  string
	Asked      Ask
	AskedAt    *time.Time
}

// Store handles the database operations for replies.
type Store struct {
	db database.DB
}

// NewStore creates a new Store.
func NewStore(db database.DB) *Store { return &Store{db: db} }

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// secretOf returns the reply address of a guest, or nil.
func (s *Store) secretOf(ctx context.Context, attendeeID string) (*secret, error) {
	return s.secretWhere(ctx, "attendee_id = ?", attendeeID)
}

func (s *Store) secretByToken(ctx context.Context, token string) (*secret, error) {
	return s.secretWhere(ctx, "token = ?", token)
}

func (s *Store) secretWhere(ctx context.Context, where string, arg any) (*secret, error) {
	var a secret
	var askedAt sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT attendee_id, token, told_model, asked, asked_at FROM reply_addresses WHERE `+where, arg).
		Scan(&a.AttendeeID, &a.Token, &a.ToldModel, &a.Asked, &askedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find reply address: %w", err)
	}
	a.AskedAt = parseTime(askedAt)
	return &a, nil
}

// tell returns the token of a guest, new if there is none, and records which
// model the guest is told about.
func (s *Store) tell(ctx context.Context, attendeeID, model string) (string, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO reply_addresses (attendee_id, token, told_model, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (attendee_id) DO UPDATE SET told_model = excluded.told_model`,
		attendeeID, newToken(), model, stamp(time.Now()))
	if err != nil {
		return "", fmt.Errorf("save reply address: %w", err)
	}
	a, err := s.secretOf(ctx, attendeeID)
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", errors.New("reply address is gone")
	}
	return a.Token, nil
}

// firstAddress returns when the first reply address was given out. Mail that is
// older cannot be an answer.
func (s *Store) firstAddress(ctx context.Context) (*time.Time, error) {
	var first sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(created_at) FROM reply_addresses`).Scan(&first); err != nil {
		return nil, fmt.Errorf("find the first reply address: %w", err)
	}
	return parseTime(first), nil
}

// guestOfMail returns the guest who got one of our emails, by its Message-ID.
// Emails to the host can be about a guest, so they do not count.
func (s *Store) guestOfMail(ctx context.Context, messageID string) (string, error) {
	var attendeeID string
	err := s.db.QueryRowContext(ctx,
		`SELECT l.attendee_id FROM notification_log l JOIN notification_outbox o ON o.id = l.id
		 WHERE l.message_id = ? AND l.channel = 'email' AND l.attendee_id IS NOT NULL AND o.kind <> 'organizer'`, messageID).Scan(&attendeeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find the guest of a mail: %w", err)
	}
	return attendeeID, nil
}

// add stores a new reply. It reports false when the same mail was there before.
func (s *Store) add(ctx context.Context, r *Reply) (bool, error) {
	r.ID = uuid.Must(uuid.NewV7()).String()
	r.Status = StatusNew
	why, err := json.Marshal(stored{Reasons: r.Reasons})
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO guest_replies (id, event_id, attendee_id, message_key, status, sender, message_id, body, quoted, reasons, received_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (attendee_id, message_key) DO NOTHING`,
		r.ID, r.EventID, r.AttendeeID, r.MessageKey, r.Status, r.Sender, r.MessageID, r.Body, r.Quoted, string(why), stamp(r.ReceivedAt))
	if err != nil {
		return false, fmt.Errorf("save reply: %w", err)
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

const replyColumns = `id, event_id, attendee_id, message_key, status, sender, message_id, body, quoted, reading, entered, reasons, received_at, mailed_at, decided_at, erased_at`

func (s *Store) list(ctx context.Context, where string, args ...any) ([]*Reply, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+replyColumns+` FROM guest_replies WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("find replies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Reply
	for rows.Next() {
		var r Reply
		var reading, reasons, received string
		var mailed, decided, erased sql.NullString
		if err := rows.Scan(&r.ID, &r.EventID, &r.AttendeeID, &r.MessageKey, &r.Status, &r.Sender, &r.MessageID, &r.Body, &r.Quoted,
			&reading, &r.Entered, &reasons, &received, &mailed, &decided, &erased); err != nil {
			return nil, fmt.Errorf("scan reply: %w", err)
		}
		if reading != "" {
			r.Reading = &Reading{}
			if err := json.Unmarshal([]byte(reading), r.Reading); err != nil {
				return nil, fmt.Errorf("parse reading of reply %s: %w", r.ID, err)
			}
		}
		var why stored
		if err := json.Unmarshal([]byte(reasons), &why); err == nil {
			r.Reasons, r.Problem = why.Reasons, why.Problem
		}
		if r.ReceivedAt, err = time.Parse(time.RFC3339, received); err != nil {
			return nil, fmt.Errorf("parse received_at: %w", err)
		}
		r.MailedAt, r.DecidedAt, r.ErasedAt = parseTime(mailed), parseTime(decided), parseTime(erased)
		out = append(out, &r)
	}
	return out, rows.Err()
}

func (s *Store) byEvent(ctx context.Context, eventID string) ([]*Reply, error) {
	return s.list(ctx, `event_id = ? AND status <> 'new' ORDER BY received_at, id`, eventID)
}

// unread returns the replies that were stored and not read yet.
func (s *Store) unread(ctx context.Context) ([]*Reply, error) {
	return s.list(ctx, `status = 'new' ORDER BY received_at, id LIMIT 200`)
}

// openOf returns the replies of a guest that wait for the host, oldest first.
func (s *Store) openOf(ctx context.Context, attendeeID string) ([]*Reply, error) {
	return s.list(ctx, `attendee_id = ? AND status = 'open' ORDER BY received_at, id`, attendeeID)
}

// today counts the replies of a guest in the last day, and the ones that the
// guest got an automatic mail about.
func (s *Store) today(ctx context.Context, attendeeID string) (received, mailed int, err error) {
	since := stamp(time.Now().Add(-24 * time.Hour))
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(CASE WHEN received_at > ? THEN 1 ELSE 0 END), 0), COALESCE(SUM(CASE WHEN mailed_at > ? THEN 1 ELSE 0 END), 0)
		 FROM guest_replies WHERE attendee_id = ?`, since, since, attendeeID).Scan(&received, &mailed)
	if err != nil {
		return 0, 0, fmt.Errorf("count replies: %w", err)
	}
	return received, mailed, nil
}

// errDecided means that somebody else was faster.
var errDecided = errors.New("the reply was dealt with already")

// decide returns work that moves replies from one state to another. It fails with
// errDecided when one of them is no longer in the first state.
func decide(from, to string, mailed bool, entered string, replies ...*Reply) database.TxFunc {
	return func(ctx context.Context, tx database.Tx) error {
		now := stamp(time.Now())
		for _, r := range replies {
			reading, reasons, err := r.encode()
			if err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx,
				`UPDATE guest_replies SET status = ?, reading = ?, reasons = ?, entered = ?, decided_at = ? WHERE id = ? AND status = ?`,
				to, reading, reasons, entered, sql.NullString{String: now, Valid: to != StatusOpen}, r.ID, from)
			if err != nil {
				return fmt.Errorf("update reply: %w", err)
			}
			if n, err := result.RowsAffected(); err != nil || n == 0 {
				return errors.Join(err, errDecided)
			}
			if mailed {
				if _, err := tx.ExecContext(ctx, `UPDATE guest_replies SET mailed_at = ? WHERE id = ?`, now, r.ID); err != nil {
					return fmt.Errorf("update reply: %w", err)
				}
			}
		}
		return nil
	}
}

func (r *Reply) encode() (reading, reasons string, err error) {
	if r.Reading != nil {
		raw, err := json.Marshal(r.Reading)
		if err != nil {
			return "", "", err
		}
		reading = string(raw)
	}
	raw, err := json.Marshal(stored{r.Reasons, r.Problem})
	return reading, string(raw), err
}

func (r *Reply) because(reasons ...Reason) {
	for _, reason := range reasons {
		if !slices.Contains(r.Reasons, reason) {
			r.Reasons = append(r.Reasons, reason)
		}
	}
}

// errAsked means that the guest got a question before.
var errAsked = errors.New("the guest was asked before")

// ask returns work that uses up the one question that a guest gets.
func ask(attendeeID string, question Ask) database.TxFunc {
	return func(ctx context.Context, tx database.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE reply_addresses SET asked = ?, asked_at = ? WHERE attendee_id = ? AND asked_at IS NULL`,
			string(question), stamp(time.Now()), attendeeID)
		if err != nil {
			return fmt.Errorf("save question: %w", err)
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, errAsked)
		}
		return nil
	}
}

// Erase empties the replies that were dealt with before the given time. A reply
// that still waits for the host stays, because it can hold an allergy that
// nobody has seen. It goes with the event at the latest.
func (s *Store) Erase(ctx context.Context, before time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`UPDATE guest_replies SET sender = '', message_id = '', body = '', quoted = '', reading = '', entered = '', reasons = '{}', erased_at = ?
		 WHERE erased_at IS NULL AND status IN ('settled','accepted','dismissed') AND decided_at < ?`, stamp(time.Now()), stamp(before))
	if err != nil {
		return 0, fmt.Errorf("erase replies: %w", err)
	}
	return result.RowsAffected()
}

// position is how far a mailbox was read.
type position struct {
	validity, last uint32
}

func (s *Store) position(ctx context.Context, mailbox string) (*position, error) {
	var validity, last int64
	err := s.db.QueryRowContext(ctx, `SELECT uid_validity, last_uid FROM reply_mailboxes WHERE id = ?`, mailbox).Scan(&validity, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read mailbox position: %w", err)
	}
	return &position{uint32(validity), uint32(last)}, nil
}

func (s *Store) savePosition(ctx context.Context, mailbox string, p position) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO reply_mailboxes (id, uid_validity, last_uid, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET uid_validity = excluded.uid_validity, last_uid = excluded.last_uid, updated_at = excluded.updated_at`,
		mailbox, int64(p.validity), int64(p.last), stamp(time.Now()))
	if err != nil {
		return fmt.Errorf("save mailbox position: %w", err)
	}
	return nil
}

func parseTime(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s.String)
	if err != nil {
		return nil
	}
	return &t
}
