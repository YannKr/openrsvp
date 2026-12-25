package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/testutil"
)

// fakeProvider is a notification.Provider that records every Send call instead
// of contacting a real email/SMS backend. It is safe for concurrent use.
type fakeProvider struct {
	channel notification.Channel
	mu      sync.Mutex
	sent    []*notification.Message
}

func newFakeProvider(ch notification.Channel) *fakeProvider {
	return &fakeProvider{channel: ch}
}

func (p *fakeProvider) Name() string                          { return "fake-" + string(p.channel) }
func (p *fakeProvider) Channel() notification.Channel         { return p.channel }
func (p *fakeProvider) HealthCheck(ctx context.Context) error { return nil }

func (p *fakeProvider) Send(ctx context.Context, msg *notification.Message) (*notification.SendResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, msg)
	return &notification.SendResult{MessageID: "fake-" + uuid.Must(uuid.NewV7()).String()}, nil
}

func (p *fakeProvider) SendBatch(ctx context.Context, msgs []*notification.Message) ([]*notification.SendResult, []error) {
	results := make([]*notification.SendResult, len(msgs))
	errs := make([]error, len(msgs))
	for i, m := range msgs {
		results[i], errs[i] = p.Send(ctx, m)
	}
	return results, errs
}

func (p *fakeProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.sent)
}

func (p *fakeProvider) recipients() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.sent))
	for i, m := range p.sent {
		out[i] = m.To
	}
	return out
}

// reminderTestEnv bundles everything a reminder job test needs.
type reminderTestEnv struct {
	db      database.DB
	store   *ReminderStore
	job     *ReminderJob
	notif   *notification.Service
	eventID string
	email   *fakeProvider
	sms     *fakeProvider
}

// run executes the job once and then delivers what it queued.
func (e *reminderTestEnv) run(t *testing.T) {
	t.Helper()
	require.NoError(t, e.job.Run(context.Background()))
	require.NoError(t, e.notif.DeliverDue(context.Background()))
}

func (e *reminderTestEnv) setEvent(t *testing.T, column, value string) {
	t.Helper()
	_, err := e.db.ExecContext(context.Background(), "UPDATE events SET "+column+" = ? WHERE id = ?", value, e.eventID)
	require.NoError(t, err)
}

// setupReminderJob builds a test DB with an organizer + event, a notification
// Service wired to fake email/SMS providers, and a ReminderJob. No real
// notifications are ever sent.
func setupReminderJob(t *testing.T) *reminderTestEnv {
	t.Helper()
	db := testutil.NewTestDB(t)
	cfg := testutil.TestConfig()

	authStore := auth.NewStore(db)
	org, err := authStore.CreateOrganizer(context.Background(), "org@example.com")
	require.NoError(t, err)

	eventStore := event.NewStore(db)
	eventSvc := event.NewService(eventStore, cfg.DefaultRetentionDays)
	ev, err := eventSvc.Create(context.Background(), org.ID, event.CreateEventRequest{
		Title:     "Test Event",
		EventDate: time.Now().UTC().AddDate(0, 0, 3).Format(time.RFC3339),
		Location:  "Town Hall",
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(context.Background(), ev.ID, org.ID)
	require.NoError(t, err)

	emailProvider := newFakeProvider(notification.ChannelEmail)
	smsProvider := newFakeProvider(notification.ChannelSMS)
	registry := notification.NewRegistry()
	registry.Register(emailProvider)
	registry.Register(smsProvider)
	notifSvc := notification.NewService(registry, db, zerolog.Nop())

	store := NewReminderStore(db)
	job := NewReminderJob(store, db, notifSvc, "http://localhost:8080", zerolog.Nop())

	return &reminderTestEnv{
		db:      db,
		store:   store,
		job:     job,
		notif:   notifSvc,
		eventID: ev.ID,
		email:   emailProvider,
		sms:     smsProvider,
	}
}

// addAttendee inserts an attendee directly via SQL.
func addAttendee(t *testing.T, db database.DB, eventID, name, email, phone, status string) string {
	t.Helper()
	id := uuid.Must(uuid.NewV7()).String()
	token := uuid.Must(uuid.NewV7()).String()
	now := time.Now().UTC().Format(time.RFC3339)
	contactMethod := "email"
	var emailArg, phoneArg any
	if email != "" {
		emailArg = email
	}
	if phone != "" {
		phoneArg = phone
		if email == "" {
			contactMethod = "sms"
		}
	}
	_, err := db.ExecContext(context.Background(),
		`INSERT INTO attendees (id, event_id, name, email, phone, rsvp_status, rsvp_token, contact_method, dietary_notes, plus_ones, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', 0, ?, ?)`,
		id, eventID, name, emailArg, phoneArg, status, token, contactMethod, now, now)
	require.NoError(t, err)
	return id
}

// addReminder inserts a reminder with an explicit remind_at and status.
func addReminder(t *testing.T, store *ReminderStore, eventID, targetGroup string, remindAt time.Time, status string) *Reminder {
	t.Helper()
	r := &Reminder{
		ID:          uuid.Must(uuid.NewV7()).String(),
		EventID:     eventID,
		RemindAt:    remindAt,
		TargetGroup: targetGroup,
		Message:     "Don't forget!",
		Status:      status,
	}
	require.NoError(t, store.Create(context.Background(), r))
	// Create() always writes the row, but with the status we asked for only if
	// it is the default path; ensure the requested status is persisted.
	if status != "scheduled" {
		require.NoError(t, store.SetStatus(context.Background(), r.ID, status))
	}
	return r
}

// --- 1. Complete: a reminder is queued once ---

func TestCompleteRunsOnceForAScheduledReminder(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Minute)

	r := addReminder(t, env.store, env.eventID, "all", past, "scheduled")
	var ran atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := env.store.Complete(ctx, r.ID, "sent", func(context.Context, database.Tx) error {
				ran.Add(1)
				return nil
			})
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	assert.EqualValues(t, 1, ran.Load(), "two runs of one reminder must not both queue it")

	for _, status := range []string{"sent", "cancelled", "failed", "processing"} {
		r := addReminder(t, env.store, env.eventID, "all", past, status)
		done, err := env.store.Complete(ctx, r.ID, "sent", nil)
		require.NoError(t, err)
		assert.False(t, done, "a %q reminder must not be completed", status)
	}
}

// If the messages cannot be stored, the reminder must stay scheduled.
func TestCompleteKeepsReminderWhenQueueingFails(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()

	r := addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")
	_, err := env.store.Complete(ctx, r.ID, "sent", func(context.Context, database.Tx) error { return assert.AnError })
	require.ErrorIs(t, err, assert.AnError)

	got, err := env.store.FindByID(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, "scheduled", got.Status)
}

// --- 2. FindDue: only past-due, scheduled reminders ---

func TestFindDueOnlyReturnsPastDueScheduled(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	future := time.Now().UTC().Add(time.Hour)

	dueScheduled := addReminder(t, env.store, env.eventID, "all", past, "scheduled")
	addReminder(t, env.store, env.eventID, "all", future, "scheduled") // not yet due
	addReminder(t, env.store, env.eventID, "all", past, "sent")        // already sent
	addReminder(t, env.store, env.eventID, "all", past, "cancelled")   // cancelled
	addReminder(t, env.store, env.eventID, "all", past, "processing")  // already claimed

	due, err := env.store.FindDue(ctx)
	require.NoError(t, err)
	require.Len(t, due, 1, "only the past-due scheduled reminder should be returned")
	assert.Equal(t, dueScheduled.ID, due[0].ID)
}

// --- 3. processReminder end-to-end with a fake notifier ---

func TestProcessReminderSendsOnePerAttendeeAndMarksSent(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()

	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addAttendee(t, env.db, env.eventID, "Bob", "bob@example.com", "", "maybe")
	addAttendee(t, env.db, env.eventID, "Carol", "carol@example.com", "", "declined")

	r := addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	assert.Equal(t, 3, env.email.count(), "one email per attendee in the 'all' group")
	assert.ElementsMatch(t,
		[]string{"alice@example.com", "bob@example.com", "carol@example.com"},
		env.email.recipients())

	got, err := env.store.FindByID(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, "sent", got.Status, "reminder marked sent after successful processing")
}

// The public /i/ link makes a known guest submit a new RSVP, which the
// duplicate check refuses. The reminder must link to the guest's own RSVP.
func TestProcessReminderLinksToGuestRSVP(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()

	id := addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "pending")
	var token string
	require.NoError(t, env.db.QueryRowContext(ctx, "SELECT rsvp_token FROM attendees WHERE id = ?", id).Scan(&token))
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	require.Equal(t, 1, env.email.count())
	env.email.mu.Lock()
	plain := env.email.sent[0].Plain
	env.email.mu.Unlock()
	assert.Contains(t, plain, "http://localhost:8080/r/"+token)
	assert.NotContains(t, plain, "/i/")
}

func TestProcessReminderTargetGroupFiltersByRSVPStatus(t *testing.T) {
	env := setupReminderJob(t)

	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addAttendee(t, env.db, env.eventID, "Bob", "bob@example.com", "", "attending")
	addAttendee(t, env.db, env.eventID, "Carol", "carol@example.com", "", "declined")

	addReminder(t, env.store, env.eventID, "attending", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	assert.Equal(t, 2, env.email.count(), "only 'attending' attendees should be notified")
	assert.ElementsMatch(t,
		[]string{"alice@example.com", "bob@example.com"},
		env.email.recipients())
}

func TestProcessReminderNoAttendeesStillMarksSent(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()

	r := addReminder(t, env.store, env.eventID, "attending", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	assert.Equal(t, 0, env.email.count())
	got, err := env.store.FindByID(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, "sent", got.Status, "empty target group is a no-op but still marked sent")
}

func TestProcessReminderSMSFallbackWhenNoEmail(t *testing.T) {
	env := setupReminderJob(t)

	// Attendee with phone only -> SMS channel.
	addAttendee(t, env.db, env.eventID, "Dave", "", "+15551234567", "attending")

	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	assert.Equal(t, 0, env.email.count(), "no email when attendee has no email")
	assert.Equal(t, 1, env.sms.count(), "SMS fallback used for phone-only attendee")
	assert.Equal(t, []string{"+15551234567"}, env.sms.recipients())
}

func TestProcessReminderDeclinedAttendeeInAllGroupStillSent(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()

	// A 'declined' attendee is still part of the 'all' target group and is
	// notified (the code filters only by target_group, not by suppression
	// unless a suppression checker is wired into the notification Service).
	addAttendee(t, env.db, env.eventID, "Carol", "carol@example.com", "", "declined")
	r := addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)

	got, err := env.store.FindByID(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, "sent", got.Status)
	assert.Equal(t, 1, env.email.count())
}

func TestRunTwiceSendsOnce(t *testing.T) {
	env := setupReminderJob(t)
	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	env.run(t)
	env.run(t)
	assert.Equal(t, 1, env.email.count())
}

// A cancelled event used to remind everybody, even guests who had declined.
func TestCancelledEventSendsNoReminders(t *testing.T) {
	env := setupReminderJob(t)
	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")
	env.setEvent(t, "status", "cancelled")

	env.run(t)
	assert.Equal(t, 0, env.email.count())
}

func TestReminderQueuedBeforeCancellationIsNotSent(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()
	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")

	require.NoError(t, env.job.Run(ctx))
	env.setEvent(t, "status", "cancelled")
	require.NoError(t, env.notif.DeliverDue(ctx))
	assert.Equal(t, 0, env.email.count())
}

// The server was down when the reminder was due and came back after the event.
func TestReminderForPastEventIsNotSent(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()
	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	r := addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-3*time.Hour), "scheduled")
	env.setEvent(t, "event_date", time.Now().UTC().Add(-time.Hour).Format(time.RFC3339))

	env.run(t)
	assert.Equal(t, 0, env.email.count())
	got, err := env.store.FindByID(ctx, r.ID)
	require.NoError(t, err)
	assert.Equal(t, "cancelled", got.Status)
}

func TestReminderShowsTimeInEventTimezone(t *testing.T) {
	env := setupReminderJob(t)
	addAttendee(t, env.db, env.eventID, "Alice", "alice@example.com", "", "attending")
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(-time.Minute), "scheduled")
	env.setEvent(t, "event_date", "2035-02-10T22:00:00Z")
	env.setEvent(t, "timezone", "America/Los_Angeles")

	env.run(t)
	require.Equal(t, 1, env.email.count())
	assert.Contains(t, env.email.sent[0].Plain, "February 10, 2035 at 2:00 PM PST")
}

func TestMoveAndCloseMissedReminders(t *testing.T) {
	env := setupReminderJob(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	moved := addReminder(t, env.store, env.eventID, "all", now.Add(24*time.Hour), "scheduled")
	custom := addReminder(t, env.store, env.eventID, "all", now.Add(30*time.Hour), "scheduled")
	missed := addReminder(t, env.store, env.eventID, "all", now.Add(-time.Hour), "scheduled")

	require.NoError(t, env.store.Move(ctx, env.eventID, moved.RemindAt, now.Add(48*time.Hour)))
	remaining, err := env.store.CloseMissed(ctx, env.eventID)
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{now.Add(48 * time.Hour).Unix(): true, custom.RemindAt.Unix(): true}, remaining)

	got, err := env.store.FindByID(ctx, missed.ID)
	require.NoError(t, err)
	assert.Equal(t, "cancelled", got.Status)
}

func TestRunWithNoDueReminders(t *testing.T) {
	env := setupReminderJob(t)
	// Only a future reminder exists.
	addReminder(t, env.store, env.eventID, "all", time.Now().UTC().Add(time.Hour), "scheduled")

	env.run(t)
	assert.Equal(t, 0, env.email.count())
}

func TestReminderJobMetadata(t *testing.T) {
	env := setupReminderJob(t)
	assert.Equal(t, "reminder", env.job.Name())
	assert.Equal(t, 30*time.Second, env.job.Interval())
}
