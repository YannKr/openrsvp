package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/database"
)

// RetentionNotifyFunc is a callback invoked when an event is approaching its
// retention deadline. It receives the event ID, organizer email, event title and
// the time of deletion. It is called again for the same event after a restart,
// and must then send nothing. After an error the next run calls it again.
type RetentionNotifyFunc func(ctx context.Context, eventID, organizerEmail, eventTitle string, expiresAt time.Time) error

// OnDeleteEventFunc is called for each event that is about to be deleted,
// allowing callers to clean up associated resources (e.g. uploaded files).
type OnDeleteEventFunc func(ctx context.Context, eventID string)

// CleanupJob polls for events whose retention period has expired and deletes
// them. It also logs warnings for events approaching their retention deadline,
// and removes expired logins.
type CleanupJob struct {
	db              database.DB
	logger          zerolog.Logger
	retentionNotify RetentionNotifyFunc
	onDeleteEvent   OnDeleteEventFunc
	expireLogins    func(ctx context.Context) error
	eraseReplies    func(ctx context.Context) error
	warnedEvents    map[string]struct{} // tracks event IDs that have already received a retention warning
}

// NewCleanupJob creates a new CleanupJob.
func NewCleanupJob(db database.DB, logger zerolog.Logger) *CleanupJob {
	return &CleanupJob{
		db:           db,
		logger:       logger,
		warnedEvents: make(map[string]struct{}),
	}
}

// SetRetentionNotify sets the callback used to notify organizers about
// upcoming data deletion. The callback is invoked for each event that is
// within 7 days of its retention deadline.
func (j *CleanupJob) SetRetentionNotify(fn RetentionNotifyFunc) {
	j.retentionNotify = fn
}

// SetOnDeleteEvent sets a callback invoked for each event before it is
// deleted by the retention cleanup. Use this to clean up associated files
// (e.g. uploaded background images).
func (j *CleanupJob) SetOnDeleteEvent(fn OnDeleteEventFunc) {
	j.onDeleteEvent = fn
}

// SetExpireLogins sets the function that removes expired sessions and magic
// links.
func (j *CleanupJob) SetExpireLogins(fn func(ctx context.Context) error) {
	j.expireLogins = fn
}

// SetEraseReplies sets the function that erases the text of the answers by email
// that were dealt with some days ago.
func (j *CleanupJob) SetEraseReplies(fn func(ctx context.Context) error) {
	j.eraseReplies = fn
}

// Name returns the job identifier.
func (j *CleanupJob) Name() string {
	return "cleanup"
}

// Interval returns how often this job runs.
func (j *CleanupJob) Interval() time.Duration {
	return 1 * time.Hour
}

// Run executes one iteration of the cleanup job: warns about events nearing
// expiry and deletes events whose retention period has passed.
func (j *CleanupJob) Run(ctx context.Context) error {
	if err := j.warnExpiring(ctx); err != nil {
		j.logger.Error().Err(err).Msg("failed to check for expiring events")
	}

	if j.expireLogins != nil {
		if err := j.expireLogins(ctx); err != nil {
			j.logger.Error().Err(err).Msg("failed to remove expired logins")
		}
	}

	if j.eraseReplies != nil {
		if err := j.eraseReplies(ctx); err != nil {
			j.logger.Error().Err(err).Msg("failed to erase old replies")
		}
	}

	if err := j.deleteExpired(ctx); err != nil {
		return fmt.Errorf("delete expired events: %w", err)
	}

	return nil
}

// warnExpiring finds events where event_date + retention_days - 7 days < now
// and logs a warning. It only warns for events that haven't been warned yet
// (tracked in memory). If a retention notification callback is set, it also
// sends an email to the organizer. The event status is NOT changed, so
// published events remain fully functional for RSVPs.
func (j *CleanupJob) warnExpiring(ctx context.Context) error {
	now := time.Now().UTC()

	// Find events nearing their retention deadline (within 7 days).
	rows, err := j.db.QueryContext(ctx,
		`SELECT e.id, e.title, e.event_date, e.retention_days, o.email
		 FROM events e
		 JOIN organizers o ON o.id = e.organizer_id
		 WHERE e.status != 'archived'`,
	)
	if err != nil {
		return fmt.Errorf("query expiring events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	warningThreshold := 7 * 24 * time.Hour

	type warningEvent struct {
		id             string
		title          string
		organizerEmail string
		expiresAt      time.Time
	}
	var toWarn []warningEvent

	for rows.Next() {
		var id, title, eventDateStr, organizerEmail string
		var retentionDays int

		if err := rows.Scan(&id, &title, &eventDateStr, &retentionDays, &organizerEmail); err != nil {
			j.logger.Error().Err(err).Msg("scan expiring event")
			continue
		}

		eventDate, err := time.Parse(time.RFC3339, eventDateStr)
		if err != nil {
			j.logger.Error().Err(err).Str("event_id", id).Msg("parse event_date")
			continue
		}

		expiresAt := eventDate.AddDate(0, 0, retentionDays)
		timeUntilExpiry := expiresAt.Sub(now)

		// Warn if within 7 days of expiry but not yet expired.
		if timeUntilExpiry > 0 && timeUntilExpiry <= warningThreshold {
			toWarn = append(toWarn, warningEvent{
				id:             id,
				title:          title,
				organizerEmail: organizerEmail,
				expiresAt:      expiresAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate expiring events: %w", err)
	}
	_ = rows.Close()

	// Process warnings after closing the cursor (important for single-conn DBs).
	for _, ev := range toWarn {
		// Skip events we've already warned about.
		if _, warned := j.warnedEvents[ev.id]; warned {
			continue
		}

		j.logger.Warn().
			Str("event_id", ev.id).
			Str("title", ev.title).
			Time("expires_at", ev.expiresAt).
			Msg("event approaching retention deadline")

		// Send notification if callback is configured.
		if j.retentionNotify != nil && ev.organizerEmail != "" {
			if err := j.retentionNotify(ctx, ev.id, ev.organizerEmail, ev.title, ev.expiresAt); err != nil {
				j.logger.Error().Err(err).Str("event_id", ev.id).Msg("retention warning: failed to queue email")
				continue
			}
		}

		// Track in memory so we don't re-notify on subsequent runs.
		j.warnedEvents[ev.id] = struct{}{}
	}

	return nil
}

// deletedAt returns when the data of an event has to go: the retention period
// after its date.
//
// An event the host deleted (status 'archived') does not wait for a date that is
// still to come: its period starts with the deletion. An occurrence of a series
// does wait, a few months at most, because the generator looks at the
// occurrences to come and would create it again.
func deletedAt(eventDate, updatedAt time.Time, retentionDays int, status string, inSeries bool) time.Time {
	from := eventDate
	// The deletion was the last change: a deleted event is no longer offered.
	if status == "archived" && !inSeries && updatedAt.Before(from) {
		from = updatedAt
	}
	return from.AddDate(0, 0, retentionDays)
}

// deleteExpired finds and deletes events whose retention period is over,
// including the ones the host deleted. Related records go with them (CASCADE).
func (j *CleanupJob) deleteExpired(ctx context.Context) error {
	now := time.Now().UTC()

	rows, err := j.db.QueryContext(ctx,
		`SELECT id, title, event_date, updated_at, retention_days, status, series_id IS NOT NULL
		 FROM events ORDER BY event_date`,
	)
	if err != nil {
		return fmt.Errorf("query expired events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type expiredEvent struct{ id, title string }
	var expired []expiredEvent

	for rows.Next() {
		var ev expiredEvent
		var eventDateStr, updatedAtStr, status string
		var retentionDays int
		var inSeries bool

		if err := rows.Scan(&ev.id, &ev.title, &eventDateStr, &updatedAtStr, &retentionDays, &status, &inSeries); err != nil {
			j.logger.Error().Err(err).Msg("scan expired event")
			continue
		}

		eventDate, err := time.Parse(time.RFC3339, eventDateStr)
		if err != nil {
			j.logger.Error().Err(err).Str("event_id", ev.id).Msg("parse event_date")
			continue
		}
		updatedAt, err := time.Parse(time.RFC3339, updatedAtStr)
		if err != nil {
			updatedAt = eventDate
		}

		if now.After(deletedAt(eventDate, updatedAt, retentionDays, status, inSeries)) {
			expired = append(expired, ev)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate expired events: %w", err)
	}
	_ = rows.Close()

	// One by one: an event that cannot be deleted must not keep the others, and
	// the files of the next one depend on which events are left.
	deleted := 0
	for _, ev := range expired {
		// Files go first. If the deletion then fails, the next run repeats it;
		// the other way round, a crash would leave the files for ever.
		if j.onDeleteEvent != nil {
			j.onDeleteEvent(ctx, ev.id)
		}
		if _, err := j.db.ExecContext(ctx, "DELETE FROM events WHERE id = ?", ev.id); err != nil {
			j.logger.Error().
				Err(err).
				Str("event_id", ev.id).
				Str("title", ev.title).
				Msg("failed to delete expired event")
			continue
		}
		deleted++

		j.logger.Info().
			Str("event_id", ev.id).
			Str("title", ev.title).
			Msg("deleted expired event")
	}

	if deleted > 0 {
		j.logger.Info().Int("count", deleted).Msg("expired events cleanup complete")
	}

	return nil
}
