package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
)

// Kind says why a message is sent. It decides whether the message is still
// wanted when its turn comes.
type Kind string

const (
	KindInvitation   Kind = "invitation"
	KindReminder     Kind = "reminder"
	KindMessage      Kind = "message"
	KindConfirmation Kind = "confirmation"
	KindPromotion    Kind = "promotion"
	KindCancellation Kind = "cancellation"
	KindOrganizer    Kind = "organizer" // to the host or a co-host
	KindLookup       Kind = "lookup"    // the RSVP link that a guest asked for
	KindRetention    Kind = "retention" // tells the host that an event will be deleted
)

// necessary reports whether the message goes out even to somebody who
// unsubscribed: they asked for it, or would lose data without it. It has no
// unsubscribe link, which would not stop it.
func (k Kind) necessary() bool { return k == KindLookup || k == KindRetention }

// wantedWhile reports whether a message of this kind still makes sense while
// its event has the given status. A cancelled event invites nobody, and an
// event that was reopened must not be called cancelled.
func (k Kind) wantedWhile(status string) bool {
	switch k {
	case KindInvitation, KindReminder, KindPromotion:
		return status == "published"
	case KindCancellation:
		return status == "cancelled" || status == "archived"
	default:
		return true
	}
}

// priority puts a message that answers somebody's action ahead of bulk mail.
func (k Kind) priority() int {
	switch k {
	case KindInvitation, KindReminder, KindMessage:
		return 1
	default:
		return 0
	}
}

// giveUpAfter is how long a message is retried while the provider is
// unreachable or keeps answering with a temporary error. It outlasts a daily
// sending limit.
const giveUpAfter = 72 * time.Hour

// enqueueBatch is the number of rows written per INSERT statement.
const enqueueBatch = 100

// Outgoing is a message to put in the outbox.
type Outgoing struct {
	// Key makes the message unique. Queueing the same key again does nothing,
	// which is what keeps a repeated or resumed action from sending twice.
	Key        string
	Kind       Kind
	EventID    string
	AttendeeID string // empty when the message is not about a guest
	Channel    Channel
	Message    *Message
	// Deadline is the time after which the message is no longer wanted. Zero
	// means that it is tried for giveUpAfter, and at least once.
	Deadline time.Time
}

// payload is the stored form of a Message. Prepared is set once the footer and
// tracking pixel are part of the body, so a retry does not add them again.
type payload struct {
	Body           string       `json:"body"`
	Plain          string       `json:"plain,omitempty"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	UnsubscribeURL string       `json:"unsubscribeUrl,omitempty"`
	ReplyTo        string       `json:"replyTo,omitempty"`
	InReplyTo      string       `json:"inReplyTo,omitempty"`
	Automatic      bool         `json:"automatic,omitempty"`
	ForGuest       bool         `json:"forGuest,omitempty"`
	Prepared       bool         `json:"prepared,omitempty"`
	Deadline       *time.Time   `json:"deadline,omitempty"`
}

// EnqueueTx stores messages in the outbox as part of the caller's transaction,
// so they exist exactly when the change that caused them does. A message with
// no registered provider for its channel is an error.
func (s *Service) EnqueueTx(ctx context.Context, tx database.Tx, msgs ...*Outgoing) error {
	now := time.Now().UTC()
	for start := 0; start < len(msgs); start += enqueueBatch {
		batch := msgs[start:min(start+enqueueBatch, len(msgs))]
		if err := s.enqueueBatch(ctx, tx, batch, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enqueueBatch(ctx context.Context, tx database.Tx, batch []*Outgoing, now time.Time) error {
	const row = "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
	args := make([]any, 0, len(batch)*13)
	ids := make([]any, len(batch))
	providers := map[Channel]string{}

	for i, o := range batch {
		if _, ok := providers[o.Channel]; !ok {
			provider, err := s.registry.Get(o.Channel)
			if err != nil {
				return fmt.Errorf("get provider: %w", err)
			}
			providers[o.Channel] = provider.Name()
		}
		content := payload{
			Body:        o.Message.Body,
			Plain:       o.Message.Plain,
			Attachments: o.Message.Attachments,
			ReplyTo:     o.Message.ReplyTo,
			InReplyTo:   o.Message.InReplyTo,
			Automatic:   o.Message.Automatic,
			ForGuest:    o.AttendeeID != "",
		}
		giveUp := now.Add(giveUpAfter)
		if !o.Deadline.IsZero() {
			content.Deadline = &o.Deadline
			if o.Deadline.Before(giveUp) {
				giveUp = o.Deadline
			}
		}
		body, err := json.Marshal(content)
		if err != nil {
			return fmt.Errorf("encode message: %w", err)
		}
		ids[i] = uuid.Must(uuid.NewV7()).String()
		args = append(args,
			ids[i], o.Key, o.EventID, nullable(o.AttendeeID), string(o.Channel), string(o.Kind), o.Kind.priority(),
			o.Message.To, o.Message.Subject, string(body),
			now.UnixMilli(), giveUp.UnixMilli(), now.Format(time.RFC3339),
		)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO notification_outbox
		   (id, dedupe_key, event_id, attendee_id, channel, kind, priority, recipient, subject, payload, next_attempt_at, give_up_at, created_at)
		 VALUES `+repeat(row, len(batch))+` ON CONFLICT (dedupe_key) DO NOTHING`, args...); err != nil {
		return fmt.Errorf("queue messages: %w", err)
	}

	// The host sees the messages as waiting from this moment. Reading back from
	// the outbox leaves out the ones that were already queued under their key.
	for ch, name := range providers {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO notification_log (id, event_id, attendee_id, channel, provider, status, error, recipient, subject, created_at)
			 SELECT id, event_id, attendee_id, channel, CAST(? AS TEXT), 'pending', '', recipient, subject, created_at
			 FROM notification_outbox WHERE channel = ? AND id IN (`+repeat("?", len(ids))+`)`,
			append([]any{name, string(ch)}, ids...)...); err != nil {
			return fmt.Errorf("log queued messages: %w", err)
		}
	}
	return nil
}

// Enqueue stores messages in the outbox in a transaction of its own.
func (s *Service) Enqueue(ctx context.Context, msgs ...*Outgoing) error {
	return database.InTx(ctx, s.db, s.Queued(msgs...))
}

// Queued returns the work of storing msgs, to be committed together with the
// caller's own change. It returns nil when there is nothing to send.
func (s *Service) Queued(msgs ...*Outgoing) database.TxFunc {
	if len(msgs) == 0 {
		return nil
	}
	return func(ctx context.Context, tx database.Tx) error {
		return s.EnqueueTx(ctx, tx, msgs...)
	}
}

func repeat(s string, n int) string {
	return strings.TrimSuffix(strings.Repeat(s+", ", n), ", ")
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
