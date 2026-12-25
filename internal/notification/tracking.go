package notification

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/database"
)

// DeliveryEvent represents an inbound delivery status update from an email provider.
type DeliveryEvent struct {
	MessageID     string // the id the provider assigned
	LogID         string // our own id, for a provider that repeats it; may be empty
	EventType     string // "delivered", "opened", "clicked", "bounced", "complained"
	Timestamp     time.Time
	BounceType    string // Only for "bounced" events: "hard", "soft", "undetermined"
	BounceMessage string
}

// EmailStats holds aggregate email delivery statistics for an event.
type EmailStats struct {
	TotalSent  int `json:"totalSent"`
	Delivered  int `json:"delivered"`
	Opened     int `json:"opened"`
	Clicked    int `json:"clicked"`
	Bounced    int `json:"bounced"`
	Complained int `json:"complained"`
	Failed     int `json:"failed"`
	Pending    int `json:"pending"`
	// Problems lists the emails that failed, and the ones still waiting after
	// a failed attempt. It holds at most maxProblems entries.
	Problems []EmailProblem `json:"problems"`
}

// EmailProblem says who did not get an email and why.
type EmailProblem struct {
	Recipient string `json:"recipient"`
	Subject   string `json:"subject"`
	Error     string `json:"error"`
	Retrying  bool   `json:"retrying"`
}

const maxProblems = 100

var validDeliveryStatuses = map[string]bool{
	"unknown": true, "delivered": true, "opened": true,
	"clicked": true, "bounced": true, "complained": true,
}

// deliveryStatusOrder defines the progression of delivery statuses.
// A status can only advance forward, never backward.
var deliveryStatusOrder = map[string]int{
	"unknown": 0, "delivered": 1, "opened": 2, "clicked": 3, "bounced": 4, "complained": 5,
}

// TrackingService handles email delivery tracking operations.
type TrackingService struct {
	db     database.DB
	logger zerolog.Logger
}

// NewTrackingService creates a new TrackingService.
func NewTrackingService(db database.DB, logger zerolog.Logger) *TrackingService {
	return &TrackingService{db: db, logger: logger}
}

// ProcessDeliveryEvent updates the notification log based on a provider delivery event.
func (s *TrackingService) ProcessDeliveryEvent(ctx context.Context, event DeliveryEvent) error {
	if !validDeliveryStatuses[event.EventType] {
		return fmt.Errorf("invalid delivery event type: %s", event.EventType)
	}

	// Look up by our own id or by message_id.
	var currentStatus string
	var logID string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, delivery_status FROM notification_log WHERE id = ? OR message_id = ?`,
		event.LogID, event.MessageID).Scan(&logID, &currentStatus)
	if err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("no notification log entry for message_id: %s", event.MessageID)
		}
		return fmt.Errorf("query notification log: %w", err)
	}

	// Only advance the delivery status, never go backwards (except bounced/complained which override).
	if event.EventType != "bounced" && event.EventType != "complained" {
		if deliveryStatusOrder[event.EventType] <= deliveryStatusOrder[currentStatus] {
			return nil // Already at this status or beyond.
		}
	}

	ts := event.Timestamp.UTC().Format(time.RFC3339)

	switch event.EventType {
	case "delivered":
		_, err = s.db.ExecContext(ctx,
			`UPDATE notification_log SET delivery_status = ?, delivered_at = ? WHERE id = ?`,
			"delivered", ts, logID)
	case "opened":
		_, err = s.db.ExecContext(ctx,
			`UPDATE notification_log SET delivery_status = ?, opened_at = ? WHERE id = ?`,
			"opened", ts, logID)
	case "clicked":
		_, err = s.db.ExecContext(ctx,
			`UPDATE notification_log SET delivery_status = ?, clicked_at = ? WHERE id = ?`,
			"clicked", ts, logID)
	case "bounced":
		_, err = s.db.ExecContext(ctx,
			`UPDATE notification_log SET delivery_status = ?, bounced_at = ?, bounce_type = ? WHERE id = ?`,
			"bounced", ts, event.BounceType, logID)
	case "complained":
		_, err = s.db.ExecContext(ctx,
			`UPDATE notification_log SET delivery_status = ?, complaint_at = ? WHERE id = ?`,
			"complained", ts, logID)
	}

	if err != nil {
		return fmt.Errorf("update delivery status: %w", err)
	}
	return nil
}

// RecordOpen records an email open event from a tracking pixel.
func (s *TrackingService) RecordOpen(ctx context.Context, logID string) {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx,
		`UPDATE notification_log SET delivery_status = ?, opened_at = ?
		 WHERE id = ? AND delivery_status IN ('unknown', 'delivered')`,
		"opened", now, logID)
	if err != nil {
		s.logger.Error().Err(err).Str("log_id", logID).Msg("failed to record open event")
	}
}

// GetEmailStats returns aggregate email delivery statistics for an event.
func (s *TrackingService) GetEmailStats(ctx context.Context, eventID string) (*EmailStats, error) {
	stats := &EmailStats{}
	rows, err := s.db.QueryContext(ctx,
		`SELECT status, delivery_status, COUNT(*) FROM notification_log
		 WHERE event_id = ? AND channel = 'email'
		 GROUP BY status, delivery_status`, eventID)
	if err != nil {
		return nil, fmt.Errorf("query email stats: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var status, deliveryStatus string
		var count int
		if err := rows.Scan(&status, &deliveryStatus, &count); err != nil {
			return nil, fmt.Errorf("scan email stats: %w", err)
		}

		switch status {
		case "sent":
			stats.TotalSent += count
		case "failed":
			stats.Failed += count
		case "pending":
			stats.Pending += count
		}

		switch deliveryStatus {
		case "delivered":
			stats.Delivered += count
		case "opened":
			stats.Opened += count
		case "clicked":
			stats.Clicked += count
		case "bounced":
			stats.Bounced += count
		case "complained":
			stats.Complained += count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate email stats: %w", err)
	}
	_ = rows.Close()

	stats.Problems, err = s.problems(ctx, eventID)
	return stats, err
}

func (s *TrackingService) problems(ctx context.Context, eventID string) ([]EmailProblem, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT recipient, subject, error, status FROM notification_log
		 WHERE event_id = ? AND channel = 'email' AND status IN ('failed', 'pending') AND error <> ''
		 ORDER BY status, id DESC LIMIT ?`, eventID, maxProblems)
	if err != nil {
		return nil, fmt.Errorf("query email problems: %w", err)
	}
	defer func() { _ = rows.Close() }()

	problems := []EmailProblem{}
	for rows.Next() {
		var p EmailProblem
		var status string
		if err := rows.Scan(&p.Recipient, &p.Subject, &p.Error, &status); err != nil {
			return nil, fmt.Errorf("scan email problem: %w", err)
		}
		p.Retrying = status == "pending"
		problems = append(problems, p)
	}
	return problems, rows.Err()
}
