package notification

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/database"
)

// LogEntry represents a row in the notification_log table.
type LogEntry struct {
	ID             string
	EventID        string
	AttendeeID     string
	Channel        string
	Provider       string
	Status         string // "pending", "sent", "failed"
	DeliveryStatus string // "unknown", "delivered", "opened", "clicked", "bounced", "complained"
	Error          string
	Recipient      string
	Subject        string
	MessageID      string
	SentAt         *time.Time
	DeliveredAt    *time.Time
	OpenedAt       *time.Time
	ClickedAt      *time.Time
	BouncedAt      *time.Time
	BounceType     string
	ComplaintAt    *time.Time
	CreatedAt      time.Time
}

// SuppressionChecker is the optional dependency the Service uses to skip
// suppressed recipients and to build unsubscribe links. It is satisfied by
// *suppression.Service. A nil checker disables the suppression gate and the
// unsubscribe footer (graceful degradation).
type SuppressionChecker interface {
	// IsSuppressed reports whether the address is suppressed globally or for
	// the given event (eventID "" means global only).
	IsSuppressed(ctx context.Context, email, eventID string) bool
	// GenerateUnsubscribeToken mints an unsubscribe token for the address,
	// scoped to the event (eventID "" means global).
	GenerateUnsubscribeToken(ctx context.Context, email, eventID string) (string, error)
}

// Options configures optional Service behavior. The zero value disables open
// tracking and the unsubscribe footer, preserving legacy behavior.
type Options struct {
	// BaseURL is the public base URL used to build tracking-pixel and
	// unsubscribe links (e.g. "https://rsvp.example.com").
	BaseURL string
	// OpenTrackingEnabled controls whether an open-tracking pixel is embedded
	// into outbound HTML email bodies (EMAIL_OPEN_TRACKING_ENABLED).
	OpenTrackingEnabled bool
	// Suppression is the optional suppression dependency. When nil, the
	// suppression gate and unsubscribe footer are disabled.
	Suppression SuppressionChecker
	// Workers is the number of messages sent at the same time. Zero means
	// DefaultWorkers.
	Workers int
}

// Service stores outgoing messages in an outbox and sends them through the
// registered providers in the background (see outbox.go and worker.go).
type Service struct {
	registry *Registry
	db       database.DB
	logger   zerolog.Logger
	opts     Options
	worker   worker
	replies  ReplyAddressFunc
}

// ReplyAddress is where a guest can answer an email in their own words.
type ReplyAddress struct {
	Address string // empty when the guest cannot answer
	Note    string // tells the guest so, as plain text
}

// ReplyAddressFunc returns the reply address of a guest for one kind of email. It
// is asked just before an email goes out, so that a setting that changed
// meanwhile counts.
type ReplyAddressFunc func(ctx context.Context, kind Kind, eventID, attendeeID string) (ReplyAddress, error)

// SetReplyAddress registers the function that lets guests answer by email.
// Without one, emails are as ever.
func (s *Service) SetReplyAddress(fn ReplyAddressFunc) {
	s.replies = fn
}

// applyReplyAddress adds the guest's own reply address to an email, and a line
// that says so. Emails to the host can be about a guest too: they never get the
// address, or the host's answer would count as the answer of the guest.
func (s *Service) applyReplyAddress(ctx context.Context, msg *Message, c *claimed) error {
	if s.replies == nil || c.attendeeID == nil || Kind(c.kind) == KindOrganizer || Kind(c.kind) == KindCancellation {
		return nil
	}
	reply, err := s.replies(ctx, Kind(c.kind), c.eventID, *c.attendeeID)
	if err != nil {
		return fmt.Errorf("reply address: %w", err)
	}
	if reply.Address == "" {
		return nil
	}
	msg.ReplyTo, msg.Automatic = reply.Address, true
	if msg.Body != "" {
		msg.Body = beforeBodyEnd(msg.Body, `<div style="margin-top:24px;font-size:14px;color:#57534E;text-align:center">`+
			strings.ReplaceAll(html.EscapeString(reply.Note), "\n", "<br>")+`</div>`)
	}
	if msg.Plain != "" {
		msg.Plain += "\n\n" + reply.Note + "\n"
	}
	return nil
}

// beforeBodyEnd adds HTML at the end of a body, inside the document.
func beforeBodyEnd(body, add string) string {
	if idx := strings.LastIndex(strings.ToLower(body), "</body>"); idx != -1 {
		return body[:idx] + add + body[idx:]
	}
	return body + add
}

// NewService creates a new notification Service with default (disabled)
// options: no open-tracking pixel, no suppression gate, no unsubscribe footer.
func NewService(registry *Registry, db database.DB, logger zerolog.Logger) *Service {
	return NewServiceWithOptions(registry, db, logger, Options{})
}

// NewServiceWithOptions creates a new notification Service with the given
// options for open tracking, base URL, and the optional suppression checker.
func NewServiceWithOptions(registry *Registry, db database.DB, logger zerolog.Logger, opts Options) *Service {
	return &Service{
		registry: registry,
		db:       db,
		logger:   logger,
		opts:     opts,
		worker:   worker{id: uuid.Must(uuid.NewV7()).String()},
	}
}

// Has reports whether messages can be sent on the channel.
func (s *Service) Has(ch Channel) bool { return s.registry.Has(ch) }

// isSuppressedEmail reports whether an email recipient is suppressed. It
// returns false when the channel is not email or when no suppression checker
// is configured.
func (s *Service) isSuppressedEmail(ctx context.Context, ch Channel, email, eventID string) bool {
	if ch != ChannelEmail || s.opts.Suppression == nil || email == "" {
		return false
	}
	return s.opts.Suppression.IsSuppressed(ctx, email, eventID)
}

// embedOpenPixel injects a 1x1 open-tracking pixel into the HTML body of an
// email, keyed on the notification_log row id. It is a no-op when open
// tracking is disabled, no base URL is set, or the message has no HTML body.
// Plain-text parts never receive a pixel.
func (s *Service) embedOpenPixel(msg *Message, logID string) {
	if !s.opts.OpenTrackingEnabled || s.opts.BaseURL == "" || msg.Body == "" {
		return
	}
	pixel := fmt.Sprintf(
		`<img src="%s/api/v1/notifications/track/open/%s" width="1" height="1" alt="" style="display:none" />`,
		strings.TrimRight(s.opts.BaseURL, "/"), logID,
	)
	// Append before </body> when present so the pixel stays inside the document.
	if idx := strings.LastIndex(strings.ToLower(msg.Body), "</body>"); idx != -1 {
		msg.Body = msg.Body[:idx] + pixel + msg.Body[idx:]
	} else {
		msg.Body += pixel
	}
}

// applyUnsubscribeFooter appends an unsubscribe footer to the HTML and plain
// text parts of an email. It is a no-op when no suppression checker is
// configured or no base URL is set. The link is scoped to the event so the
// recipient can opt out of just this event's mail.
func (s *Service) applyUnsubscribeFooter(ctx context.Context, msg *Message, eventID string) {
	if s.opts.Suppression == nil || s.opts.BaseURL == "" || msg.To == "" {
		return
	}
	token, err := s.opts.Suppression.GenerateUnsubscribeToken(ctx, msg.To, eventID)
	if err != nil {
		s.logger.Error().Err(err).Str("recipient", msg.To).Msg("failed to generate unsubscribe token")
		return
	}
	base := strings.TrimRight(s.opts.BaseURL, "/")
	link := fmt.Sprintf("%s/unsubscribe?token=%s", base, token)
	msg.UnsubscribeURL = link

	if msg.Body != "" {
		footerHTML := fmt.Sprintf(
			`<div style="margin-top:24px;font-size:12px;color:#A8A29E;text-align:center">`+
				`<a href="%s" style="color:#A8A29E">Unsubscribe from these emails</a></div>`,
			link,
		)
		if idx := strings.LastIndex(strings.ToLower(msg.Body), "</body>"); idx != -1 {
			msg.Body = msg.Body[:idx] + footerHTML + msg.Body[idx:]
		} else {
			msg.Body += footerHTML
		}
	}

	// Only extend an existing plain-text part. When Plain is empty the
	// providers fall back to Body (which already carries the footer), so we
	// avoid clobbering the body content with a footer-only plain part.
	if msg.Plain != "" {
		msg.Plain += "\n\n---\nUnsubscribe from these emails: " + link + "\n"
	}
}

// GetLogByID returns a single notification log entry.
func (s *Service) GetLogByID(ctx context.Context, id string) (*LogEntry, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, event_id, attendee_id, channel, provider, status, delivery_status, error,
		        recipient, subject, message_id, sent_at, delivered_at, opened_at, clicked_at,
		        bounced_at, bounce_type, complaint_at, created_at
		 FROM notification_log WHERE id = ?`, id)
	return scanLogEntry(row)
}

// GetLogsByEvent returns all notification log entries for an event.
func (s *Service) GetLogsByEvent(ctx context.Context, eventID string) ([]*LogEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, event_id, attendee_id, channel, provider, status, delivery_status, error,
		        recipient, subject, message_id, sent_at, delivered_at, opened_at, clicked_at,
		        bounced_at, bounce_type, complaint_at, created_at
		 FROM notification_log WHERE event_id = ? ORDER BY created_at DESC`, eventID)
	if err != nil {
		return nil, fmt.Errorf("query notification logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var entries []*LogEntry
	for rows.Next() {
		entry, err := scanLogEntryRow(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func scanLogEntry(row *sql.Row) (*LogEntry, error) {
	var e LogEntry
	var sentAt, deliveredAt, openedAt, clickedAt, bouncedAt, complaintAt sql.NullString
	var messageID, bounceType, errText, attendeeID sql.NullString
	var createdAtStr string

	// created_at is RFC3339 TEXT: scan into a string then parse. lib/pq cannot
	// convert a TEXT column straight into time.Time (go-sqlite3 silently does).
	// attendee_id is nullable (ON DELETE SET NULL), so scan via NullString.
	err := row.Scan(&e.ID, &e.EventID, &attendeeID, &e.Channel, &e.Provider,
		&e.Status, &e.DeliveryStatus, &errText,
		&e.Recipient, &e.Subject, &messageID, &sentAt, &deliveredAt, &openedAt, &clickedAt,
		&bouncedAt, &bounceType, &complaintAt, &createdAtStr)
	if err != nil {
		return nil, err
	}
	e.AttendeeID = attendeeID.String
	e.Error = errText.String
	e.MessageID = messageID.String
	e.BounceType = bounceType.String
	e.SentAt = parseNullTime(sentAt)
	e.DeliveredAt = parseNullTime(deliveredAt)
	e.OpenedAt = parseNullTime(openedAt)
	e.ClickedAt = parseNullTime(clickedAt)
	e.BouncedAt = parseNullTime(bouncedAt)
	e.ComplaintAt = parseNullTime(complaintAt)
	if t, err := time.Parse(time.RFC3339, createdAtStr); err == nil {
		e.CreatedAt = t
	}
	return &e, nil
}

func scanLogEntryRow(rows *sql.Rows) (*LogEntry, error) {
	var e LogEntry
	var sentAt, deliveredAt, openedAt, clickedAt, bouncedAt, complaintAt sql.NullString
	var messageID, bounceType, errText, attendeeID sql.NullString
	var createdAtStr string

	err := rows.Scan(&e.ID, &e.EventID, &attendeeID, &e.Channel, &e.Provider,
		&e.Status, &e.DeliveryStatus, &errText,
		&e.Recipient, &e.Subject, &messageID, &sentAt, &deliveredAt, &openedAt, &clickedAt,
		&bouncedAt, &bounceType, &complaintAt, &createdAtStr)
	if err != nil {
		return nil, err
	}
	e.AttendeeID = attendeeID.String
	e.Error = errText.String
	e.MessageID = messageID.String
	e.BounceType = bounceType.String
	e.SentAt = parseNullTime(sentAt)
	e.DeliveredAt = parseNullTime(deliveredAt)
	e.OpenedAt = parseNullTime(openedAt)
	e.ClickedAt = parseNullTime(clickedAt)
	e.BouncedAt = parseNullTime(bouncedAt)
	e.ComplaintAt = parseNullTime(complaintAt)
	if t, err := time.Parse(time.RFC3339, createdAtStr); err == nil {
		e.CreatedAt = t
	}
	return &e, nil
}

func parseNullTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, ns.String)
	if err != nil {
		return nil
	}
	return &t
}
