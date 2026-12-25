package sealed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
)

// CleanupJob deletes sealed events whose retention period is over. It is a
// scheduler.Job. It sends no notice, because sealed events send no mail: the
// host's page shows the date.
type CleanupJob struct {
	store  *Store
	logger zerolog.Logger
}

// NewCleanupJob creates a new CleanupJob.
func NewCleanupJob(store *Store, logger zerolog.Logger) *CleanupJob {
	return &CleanupJob{store: store, logger: logger}
}

// Name returns the job identifier.
func (j *CleanupJob) Name() string { return "sealed-cleanup" }

// Interval returns how often this job runs.
func (j *CleanupJob) Interval() time.Duration { return time.Hour }

// Run deletes the expired events, and their answers with them (CASCADE). An
// event that cannot be deleted does not keep the others.
func (j *CleanupJob) Run(ctx context.Context) error {
	expired, err := j.store.expired(ctx, time.Now())
	errs := []error{err}
	for _, id := range expired {
		if _, err := j.store.db.ExecContext(ctx, `DELETE FROM sealed_events WHERE id = ?`, id); err != nil {
			errs = append(errs, fmt.Errorf("delete expired sealed event %s: %w", id, err))
			continue
		}
		j.logger.Info().Str("event_id", id).Msg("deleted expired sealed event")
	}
	return errors.Join(errs...)
}

func (s *Store) expired(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+eventColumns+` FROM sealed_events`)
	if err != nil {
		return nil, fmt.Errorf("find expired sealed events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	var errs []error
	for rows.Next() {
		e, err := scanEvent(rows.Scan)
		if err != nil {
			errs = append(errs, err)
		} else if now.After(e.DeletedAt()) {
			ids = append(ids, e.ID)
		}
	}
	return ids, errors.Join(append(errs, rows.Err())...)
}
