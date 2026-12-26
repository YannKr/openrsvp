package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/testutil"
)

func TestCleanupJobWarnExpiringNotifiesOrganizer(t *testing.T) {
	db := testutil.NewTestDB(t)
	logger := zerolog.Nop()

	// Create an organizer.
	orgID := "org-cleanup-test-1"
	orgEmail := "organizer@test.com"
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO organizers (id, email, name, created_at, updated_at)
		 VALUES (?, ?, 'Test Org', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		orgID, orgEmail)
	require.NoError(t, err)

	// Create an event that expires within 7 days (event_date 25 days ago, retention 30 days → expires in 5 days).
	eventID := "evt-cleanup-test-1"
	eventDate := time.Now().UTC().AddDate(0, 0, -25).Format(time.RFC3339)
	_, err = db.ExecContext(context.Background(),
		`INSERT INTO events (id, organizer_id, title, event_date, retention_days, status, share_token, created_at, updated_at)
		 VALUES (?, ?, 'Expiring Party', ?, 30, 'published', 'abc12345', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		eventID, orgID, eventDate)
	require.NoError(t, err)

	// Track notification calls.
	var mu sync.Mutex
	var notifiedEmail, notifiedTitle string
	var notifiedExpiresAt time.Time

	job := NewCleanupJob(db, logger)
	job.SetRetentionNotify(func(ctx context.Context, _, email, title string, expiresAt time.Time) error {
		mu.Lock()
		defer mu.Unlock()
		notifiedEmail = email
		notifiedTitle = title
		notifiedExpiresAt = expiresAt
		return nil
	})

	err = job.Run(context.Background())
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, orgEmail, notifiedEmail, "organizer should be notified")
	assert.Equal(t, "Expiring Party", notifiedTitle)
	assert.False(t, notifiedExpiresAt.IsZero(), "expiry time should be set")

	// Verify event status remains published (warnExpiring no longer changes status).
	var status string
	err = db.QueryRowContext(context.Background(),
		`SELECT status FROM events WHERE id = ?`, eventID).Scan(&status)
	require.NoError(t, err)
	assert.Equal(t, "published", status)
}

func TestCleanupJobWarnExpiringSkipsAlreadyWarned(t *testing.T) {
	db := testutil.NewTestDB(t)
	logger := zerolog.Nop()

	orgID := "org-cleanup-test-2"
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO organizers (id, email, name, created_at, updated_at)
		 VALUES (?, 'org2@test.com', 'Test Org 2', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, orgID)
	require.NoError(t, err)

	// Create an event within the warning window.
	eventDate := time.Now().UTC().AddDate(0, 0, -25).Format(time.RFC3339)
	_, err = db.ExecContext(context.Background(),
		`INSERT INTO events (id, organizer_id, title, event_date, retention_days, status, share_token, created_at, updated_at)
		 VALUES ('evt-already-warned', ?, 'Already Warned', ?, 30, 'published', 'xyz12345', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		orgID, eventDate)
	require.NoError(t, err)

	notifyCount := 0
	job := NewCleanupJob(db, logger)
	job.SetRetentionNotify(func(ctx context.Context, _, email, title string, expiresAt time.Time) error {
		notifyCount++
		return nil
	})

	// First run should warn.
	err = job.Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, notifyCount, "first run should trigger notification")

	// Second run on same job instance should skip (in-memory dedup).
	err = job.Run(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, notifyCount, "second run should not trigger notification again")
}

func TestCleanupJobWarnExpiringSkipsNotYetExpiring(t *testing.T) {
	db := testutil.NewTestDB(t)
	logger := zerolog.Nop()

	orgID := "org-cleanup-test-3"
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO organizers (id, email, name, created_at, updated_at)
		 VALUES (?, 'org3@test.com', 'Test Org 3', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, orgID)
	require.NoError(t, err)

	// Create an event that expires in 20 days (well beyond 7-day warning threshold).
	eventDate := time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339)
	_, err = db.ExecContext(context.Background(),
		`INSERT INTO events (id, organizer_id, title, event_date, retention_days, status, share_token, created_at, updated_at)
		 VALUES ('evt-not-expiring', ?, 'Far Future', ?, 30, 'published', 'far12345', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		orgID, eventDate)
	require.NoError(t, err)

	notifyCalled := false
	job := NewCleanupJob(db, logger)
	job.SetRetentionNotify(func(ctx context.Context, _, email, title string, expiresAt time.Time) error {
		notifyCalled = true
		return nil
	})

	err = job.Run(context.Background())
	require.NoError(t, err)
	assert.False(t, notifyCalled, "event far from expiry should not trigger notification")
}

func TestCleanupJobDeleteExpired(t *testing.T) {
	db := testutil.NewTestDB(t)
	logger := zerolog.Nop()

	orgID := "org-cleanup-test-4"
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO organizers (id, email, name, created_at, updated_at)
		 VALUES (?, 'org4@test.com', 'Test Org 4', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, orgID)
	require.NoError(t, err)

	// Create an event that has already expired (event_date 40 days ago, retention 30 days).
	eventDate := time.Now().UTC().AddDate(0, 0, -40).Format(time.RFC3339)
	_, err = db.ExecContext(context.Background(),
		`INSERT INTO events (id, organizer_id, title, event_date, retention_days, status, share_token, created_at, updated_at)
		 VALUES ('evt-expired', ?, 'Expired Party', ?, 30, 'published', 'exp12345', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		orgID, eventDate)
	require.NoError(t, err)

	job := NewCleanupJob(db, logger)
	err = job.Run(context.Background())
	require.NoError(t, err)

	// Verify event is deleted.
	var count int
	err = db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM events WHERE id = 'evt-expired'`).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 0, count, "expired event should be deleted")
}

func TestCleanupJobNoNotifyWithoutCallback(t *testing.T) {
	db := testutil.NewTestDB(t)
	logger := zerolog.Nop()

	orgID := "org-cleanup-test-5"
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO organizers (id, email, name, created_at, updated_at)
		 VALUES (?, 'org5@test.com', 'Test Org 5', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, orgID)
	require.NoError(t, err)

	// Create an event within the warning window.
	eventDate := time.Now().UTC().AddDate(0, 0, -25).Format(time.RFC3339)
	_, err = db.ExecContext(context.Background(),
		`INSERT INTO events (id, organizer_id, title, event_date, retention_days, status, share_token, created_at, updated_at)
		 VALUES ('evt-no-callback', ?, 'No Callback', ?, 30, 'published', 'ncb12345', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		orgID, eventDate)
	require.NoError(t, err)

	job := NewCleanupJob(db, logger)
	// No SetRetentionNotify called — should not panic.
	err = job.Run(context.Background())
	require.NoError(t, err, "should not panic without notification callback")
}

func TestDeletedAt(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d) }
	for name, tc := range map[string]struct {
		event, updated int
		status         string
		inSeries       bool
		want           int
	}{
		"published":                         {event: 100, updated: 10, status: "published", want: 130},
		"cancelled":                         {event: 100, updated: 10, status: "cancelled", want: 130},
		"deleted after its date":            {event: 100, updated: 110, status: "archived", want: 130},
		"deleted before its date":           {event: 1000, updated: 10, status: "archived", want: 40},
		"occurrence deleted before its day": {event: 100, updated: 10, status: "archived", inSeries: true, want: 130},
	} {
		assert.Equal(t, day(tc.want), deletedAt(day(tc.event), day(tc.updated), 30, tc.status, tc.inSeries), name)
	}
}
