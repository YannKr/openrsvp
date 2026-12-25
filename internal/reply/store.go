package reply

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
)

// States of a reply.
const (
	StatusNew       = "new"       // stored, not read yet
	StatusOpen      = "open"      // waits for the host
	StatusAccepted  = "accepted"  // entered by the host
	StatusDismissed = "dismissed" // done, and nothing was entered
)

// Reply is one mail of a guest.
type Reply struct {
	ID         string
	EventID    string
	AttendeeID string
	MessageKey string
	IsAnswer   bool // it answers an invitation or a reminder
	Status     string
	Sender     string // only when it is not the guest's own address
	Subject    string // only when the guest changed it
	MessageID  string
	Body       string
	Quoted     string
	Reading    *Reading  // nil before the reply was read
	Entered    string    // what was entered, as text
	Reasons    []Reason  // why the host has to look closely
	SentAt     time.Time // when the mail arrived in the mailbox
	DecidedAt  *time.Time
	ErasedAt   *time.Time
}

// secret has the reply addresses of a guest.
type secret struct {
	AttendeeID   string
	AnswerToken  string // in invitations and reminders
	MessageToken string // in every other email
	ToldModel    string
}

// Store handles the database operations for replies.
type Store struct {
	db database.DB
}

// NewStore creates a new Store.
func NewStore(db database.DB) *Store { return &Store{db: db} }

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// secretOf returns the reply addresses of a guest, or nil.
func (s *Store) secretOf(ctx context.Context, attendeeID string) (*secret, error) {
	return s.secretWhere(ctx, "attendee_id = ?", attendeeID)
}

func (s *Store) secretByToken(ctx context.Context, token string) (*secret, error) {
	return s.secretWhere(ctx, "answer_token = ? OR message_token = ?", token, token)
}

func (s *Store) secretWhere(ctx context.Context, where string, args ...any) (*secret, error) {
	var a secret
	err := s.db.QueryRowContext(ctx, `SELECT attendee_id, answer_token, message_token, told_model FROM reply_addresses WHERE `+where, args...).
		Scan(&a.AttendeeID, &a.AnswerToken, &a.MessageToken, &a.ToldModel)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find reply address: %w", err)
	}
	return &a, nil
}

// addresses returns the reply addresses of a guest, new ones if there are none.
func (s *Store) addresses(ctx context.Context, attendeeID string) (*secret, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO reply_addresses (attendee_id, answer_token, message_token, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (attendee_id) DO NOTHING`,
		attendeeID, newToken(), newToken(), stamp(time.Now()))
	if err != nil {
		return nil, fmt.Errorf("save reply address: %w", err)
	}
	a, err := s.secretOf(ctx, attendeeID)
	if err == nil && a == nil {
		err = errors.New("reply address is gone")
	}
	return a, err
}

// told records which model a guest was told about.
func (s *Store) told(ctx context.Context, attendeeID, model string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE reply_addresses SET told_model = ? WHERE attendee_id = ?`, model, attendeeID); err != nil {
		return fmt.Errorf("save told model: %w", err)
	}
	return nil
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

// guestOfMail returns who got one of our emails and what kind it was, by its
// Message-ID. Emails to the host can be about a guest, so they do not count.
func (s *Store) guestOfMail(ctx context.Context, messageID string) (attendeeID, kind string, err error) {
	// Some providers report only the part before the @.
	local, _, _ := strings.Cut(messageID, "@")
	err = s.db.QueryRowContext(ctx,
		`SELECT l.attendee_id, o.kind FROM notification_log l JOIN notification_outbox o ON o.id = l.id
		 WHERE l.message_id IN (?, ?) AND l.channel = 'email' AND l.attendee_id IS NOT NULL AND o.kind <> 'organizer'`, messageID, local).Scan(&attendeeID, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("find the guest of a mail: %w", err)
	}
	return attendeeID, kind, nil
}

// subjects returns the subjects of our emails to a guest.
func (s *Store) subjects(ctx context.Context, attendeeID string) ([]string, error) {
	return s.texts(ctx, `SELECT DISTINCT l.subject FROM notification_log l JOIN notification_outbox o ON o.id = l.id
		WHERE l.attendee_id = ? AND l.channel = 'email' AND o.kind <> 'organizer'`, attendeeID)
}

// hostTexts returns what the host wrote to the guests of an event.
func (s *Store) hostTexts(ctx context.Context, eventID string) ([]string, error) {
	messages, err := s.texts(ctx, `SELECT subject || ' ' || body FROM messages WHERE event_id = ? AND sender_type = 'organizer'`, eventID)
	if err != nil {
		return nil, err
	}
	reminders, err := s.texts(ctx, `SELECT message FROM reminders WHERE event_id = ?`, eventID)
	return append(messages, reminders...), err
}

func (s *Store) texts(ctx context.Context, query string, arg any) (out []string, err error) {
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("read texts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, fmt.Errorf("scan text: %w", err)
		}
		out = append(out, text)
	}
	return out, rows.Err()
}

// add stores a new reply. It reports false when the same mail was there before.
func (s *Store) add(ctx context.Context, r *Reply) (bool, error) {
	r.ID = uuid.Must(uuid.NewV7()).String()
	r.Status = StatusNew
	_, reasons, err := r.encode()
	if err != nil {
		return false, err
	}
	isAnswer := 0
	if r.IsAnswer {
		isAnswer = 1
	}
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO guest_replies (id, event_id, attendee_id, message_key, is_answer, status, sender, subject, message_id, body, quoted, reasons, sent_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (attendee_id, message_key) DO NOTHING`,
		r.ID, r.EventID, r.AttendeeID, r.MessageKey, isAnswer, r.Status, r.Sender, r.Subject, r.MessageID, r.Body, r.Quoted, reasons, stamp(r.SentAt), stamp(time.Now()))
	if err != nil {
		return false, fmt.Errorf("save reply: %w", err)
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

const replyColumns = `id, event_id, attendee_id, message_key, is_answer, status, sender, subject, message_id, body, quoted, reading, entered, reasons, sent_at, decided_at, erased_at`

func (s *Store) list(ctx context.Context, where string, args ...any) ([]*Reply, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+replyColumns+` FROM guest_replies WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("find replies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Reply
	for rows.Next() {
		var r Reply
		var reading, reasons, sent string
		var isAnswer int
		var decided, erased sql.NullString
		if err := rows.Scan(&r.ID, &r.EventID, &r.AttendeeID, &r.MessageKey, &isAnswer, &r.Status, &r.Sender, &r.Subject, &r.MessageID, &r.Body, &r.Quoted,
			&reading, &r.Entered, &reasons, &sent, &decided, &erased); err != nil {
			return nil, fmt.Errorf("scan reply: %w", err)
		}
		r.IsAnswer = isAnswer != 0
		if reading != "" {
			r.Reading = &Reading{}
			if err := json.Unmarshal([]byte(reading), r.Reading); err != nil {
				return nil, fmt.Errorf("parse reading of reply %s: %w", r.ID, err)
			}
		}
		if err := json.Unmarshal([]byte(reasons), &r.Reasons); err != nil {
			return nil, fmt.Errorf("parse reasons of reply %s: %w", r.ID, err)
		}
		if r.SentAt, err = time.Parse(time.RFC3339, sent); err != nil {
			return nil, fmt.Errorf("parse sent_at: %w", err)
		}
		r.DecidedAt, r.ErasedAt = parseTime(decided), parseTime(erased)
		out = append(out, &r)
	}
	return out, rows.Err()
}

func (s *Store) byEvent(ctx context.Context, eventID string) ([]*Reply, error) {
	return s.list(ctx, `event_id = ? AND status <> 'new' ORDER BY sent_at, id`, eventID)
}

// unread returns the replies that were stored and not read yet.
func (s *Store) unread(ctx context.Context) ([]*Reply, error) {
	return s.list(ctx, `status = 'new' ORDER BY created_at, id LIMIT 200`)
}

// openOf returns the replies of a guest that wait for the host, oldest first.
func (s *Store) openOf(ctx context.Context, attendeeID string) ([]*Reply, error) {
	return s.list(ctx, `attendee_id = ? AND status = 'open' ORDER BY sent_at, id`, attendeeID)
}

// today counts the replies that a guest sent in the last day.
func (s *Store) today(ctx context.Context, attendeeID string) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM guest_replies WHERE attendee_id = ? AND created_at > ?`,
		attendeeID, stamp(time.Now().Add(-24*time.Hour))).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count replies: %w", err)
	}
	return n, nil
}

// errDecided means that somebody else was faster.
var errDecided = errors.New("the reply was dealt with already")

// decide returns work that moves replies from one state to another. It fails with
// errDecided when one of them is no longer in the first state.
func decide(from, to, entered string, replies ...*Reply) database.TxFunc {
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
	if r.Reasons == nil {
		return reading, "[]", nil
	}
	raw, err := json.Marshal(r.Reasons)
	return reading, string(raw), err
}

func (r *Reply) because(reasons ...Reason) {
	for _, reason := range reasons {
		if !slices.Contains(r.Reasons, reason) {
			r.Reasons = append(r.Reasons, reason)
		}
	}
}

// noted returns work that uses up the one note that a guest gets, and then does
// send. It does nothing for a guest who got the note before.
func noted(attendeeID string, send database.TxFunc) database.TxFunc {
	return func(ctx context.Context, tx database.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE reply_addresses SET noted_at = ? WHERE attendee_id = ? AND noted_at IS NULL`, stamp(time.Now()), attendeeID)
		if err != nil {
			return fmt.Errorf("save note: %w", err)
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return send(ctx, tx)
	}
}

// score returns work that counts what a host did with a suggestion.
func score(reader, outcome string) database.TxFunc {
	return func(ctx context.Context, tx database.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO reply_scores (reader, outcome, count) VALUES (?, ?, 1)
			ON CONFLICT (reader, outcome) DO UPDATE SET count = reply_scores.count + 1`, reader, outcome)
		if err != nil {
			return fmt.Errorf("count suggestion: %w", err)
		}
		return nil
	}
}

// Erase empties the replies that were dealt with before the given time. A reply
// that still waits for the host stays, because it can hold an allergy that
// nobody has seen. It goes with the event at the latest.
func (s *Store) Erase(ctx context.Context, before time.Time) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`UPDATE guest_replies SET sender = '', subject = '', message_id = '', body = '', quoted = '', reading = '', entered = '', reasons = '[]', erased_at = ?
		 WHERE erased_at IS NULL AND status IN ('accepted','dismissed') AND decided_at < ?`, stamp(time.Now()), stamp(before))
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
