package notification

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/testutil"
)

// scriptedProvider calls send for every message and counts accepted ones.
type scriptedProvider struct {
	mu       sync.Mutex
	accepted map[string][]string // recipient -> message ids
	send     func(ctx context.Context, msg *Message) error
}

func (p *scriptedProvider) Name() string     { return "scripted" }
func (p *scriptedProvider) Channel() Channel { return ChannelEmail }
func (p *scriptedProvider) Send(ctx context.Context, msg *Message) (*SendResult, error) {
	if p.send != nil {
		if err := p.send(ctx, msg); err != nil {
			return nil, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.accepted == nil {
		p.accepted = map[string][]string{}
	}
	p.accepted[msg.To] = append(p.accepted[msg.To], msg.ID)
	return &SendResult{MessageID: msg.ID + "@test"}, nil
}
func (p *scriptedProvider) SendBatch(context.Context, []*Message) ([]*SendResult, []error) {
	return nil, nil
}
func (p *scriptedProvider) HealthCheck(context.Context) error { return nil }
func (p *scriptedProvider) total() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, ids := range p.accepted {
		n += len(ids)
	}
	return n
}

type outboxEnv struct {
	db                  database.DB
	svc                 *Service
	prov                *scriptedProvider
	eventID, attendeeID string
}

func setupOutbox(t *testing.T) *outboxEnv {
	t.Helper()
	e := &outboxEnv{db: testutil.NewTestDB(t), prov: &scriptedProvider{}, eventID: uuid.NewString(), attendeeID: uuid.NewString()}
	createParentRecordsForNotification(t, context.Background(), e.db, e.eventID, e.attendeeID)
	e.exec(t, "UPDATE events SET status = 'published' WHERE id = ?", e.eventID)
	e.svc = e.newService()
	return e
}

// newService stands for a new process on the same database.
func (e *outboxEnv) newService() *Service {
	return NewService(newTestRegistry(e.prov), e.db, zerolog.Nop())
}

func (e *outboxEnv) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := e.db.ExecContext(context.Background(), query, args...)
	require.NoError(t, err)
}

func (e *outboxEnv) message(kind Kind, key, to string) *Outgoing {
	return &Outgoing{Key: key, Kind: kind, EventID: e.eventID, Channel: ChannelEmail, Message: &Message{To: to, Subject: "Hi", Body: "Hello"}}
}

// makeDue brings every waiting message forward to now.
func (e *outboxEnv) makeDue(t *testing.T) {
	t.Helper()
	e.exec(t, "UPDATE notification_outbox SET next_attempt_at = 0 WHERE status = 'pending'")
}

func (e *outboxEnv) logStatus(t *testing.T) (status, errText string) {
	t.Helper()
	require.NoError(t, e.db.QueryRowContext(context.Background(),
		"SELECT status, error FROM notification_log WHERE event_id = ?", e.eventID).Scan(&status, &errText))
	return status, errText
}

func TestOutbox_SameKeyIsSentOnce(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	m := e.message(KindInvitation, "invitation:1", "a@example.com")
	require.NoError(t, e.svc.Enqueue(ctx, m, e.message(KindInvitation, "invitation:2", "b@example.com")))
	require.NoError(t, e.svc.Enqueue(ctx, m))
	require.NoError(t, e.svc.DeliverDue(ctx))
	require.NoError(t, e.svc.Enqueue(ctx, m), "also after it was sent")
	require.NoError(t, e.svc.DeliverDue(ctx))
	assert.Equal(t, 2, e.prov.total())

	stats, err := NewTrackingService(e.db, zerolog.Nop()).GetEmailStats(ctx, e.eventID)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.TotalSent)
	assert.Equal(t, 0, stats.Pending)
}

func TestOutbox_NothingIsQueuedWhenTheCallerFails(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	err := database.InTx(ctx, e.db, e.svc.Queued(e.message(KindMessage, "k", "a@example.com")),
		func(context.Context, database.Tx) error { return assert.AnError })
	require.ErrorIs(t, err, assert.AnError)
	require.NoError(t, e.svc.DeliverDue(ctx))
	assert.Equal(t, 0, e.prov.total())
}

// Many more messages than workers, all through the background worker. The old
// code dropped everything above 100 at once.
func TestOutbox_WorkerSendsEverything(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	const n = 450
	msgs := make([]*Outgoing, n)
	for i := range msgs {
		msgs[i] = e.message(KindInvitation, fmt.Sprint(i), fmt.Sprintf("g%d@example.com", i))
	}
	require.NoError(t, e.svc.Enqueue(ctx, msgs...))

	// Two processes at once, as during a rolling update.
	other := e.newService()
	e.svc.Start()
	other.Start()
	require.Eventually(t, func() bool { return e.prov.total() >= n }, 30*time.Second, 20*time.Millisecond)
	e.svc.Stop(time.Second)
	other.Stop(time.Second)

	assert.Len(t, e.prov.accepted, n)
	assert.Equal(t, n, e.prov.total(), "nobody gets it twice")
}

// The process dies while sending. Another one takes over once the claim runs
// out, and the message keeps its id, so the receiver can spot a repeat.
func TestOutbox_AnotherProcessTakesOverAfterACrash(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindInvitation, "k", "a@example.com")))
	dead, err := e.svc.claim(ctx, 1)
	require.NoError(t, err)
	require.Len(t, dead, 1)

	next := e.newService()
	require.NoError(t, next.DeliverDue(ctx))
	assert.Equal(t, 0, e.prov.total(), "the claim is still valid")

	e.makeDue(t)
	require.NoError(t, next.DeliverDue(ctx))
	assert.Equal(t, []string{dead[0].id}, e.prov.accepted["a@example.com"])
}

func TestOutbox_StopFinishesWhatIsBeingSent(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	started := make(chan struct{}, 100)
	e.prov.send = func(context.Context, *Message) error {
		started <- struct{}{}
		time.Sleep(200 * time.Millisecond)
		return nil
	}
	for i := range 20 {
		require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, fmt.Sprint(i), fmt.Sprintf("g%d@example.com", i))))
	}
	e.svc.Start()
	<-started
	e.svc.Stop(5 * time.Second)
	atStop := e.prov.total()
	assert.Positive(t, atStop)
	assert.Less(t, atStop, 20)

	require.NoError(t, e.newService().DeliverDue(ctx))
	assert.Len(t, e.prov.accepted, 20)
	assert.Equal(t, 20, e.prov.total())
}

func TestOutbox_StopInterruptsASlowServer(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	started := make(chan struct{})
	e.prov.send = func(ctx context.Context, _ *Message) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, "k", "a@example.com")))
	e.svc.Start()
	<-started
	e.svc.Stop(50 * time.Millisecond)

	e.prov.send = nil
	require.NoError(t, e.newService().DeliverDue(ctx))
	assert.Equal(t, 1, e.prov.total(), "due again at once, without a penalty")
}

func TestOutbox_TemporaryErrorIsRetriedAndVisible(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, "k", "a@example.com")))

	e.prov.send = func(context.Context, *Message) error { return errors.New("mailbox busy") }
	for range len(retryDelays) + 2 {
		require.NoError(t, e.svc.DeliverDue(ctx))
		e.makeDue(t)
	}
	status, errText := e.logStatus(t)
	assert.Equal(t, "pending", status)
	assert.Contains(t, errText, "mailbox busy")

	e.prov.send = nil
	require.NoError(t, e.svc.DeliverDue(ctx))
	status, errText = e.logStatus(t)
	assert.Equal(t, "sent", status)
	assert.Empty(t, errText)
	assert.Equal(t, 1, e.prov.total())
}

func TestOutbox_GivesUpAtTheDeadline(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	m := e.message(KindReminder, "k", "a@example.com")
	m.Deadline = time.Now().Add(time.Second)
	require.NoError(t, e.svc.Enqueue(ctx, m))
	e.prov.send = func(context.Context, *Message) error { return errors.New("unreachable") }
	require.NoError(t, e.svc.DeliverDue(ctx))
	status, errText := e.logStatus(t)
	assert.Equal(t, "failed", status)
	assert.Contains(t, errText, "gave up after 1 attempts: unreachable")
}

func TestOutbox_PermanentErrorFailsAtOnceAndBlocksNobody(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	e.prov.send = func(_ context.Context, m *Message) error {
		if m.To == "gone@example.com" {
			return fmt.Errorf("smtp: %w", &PermanentError{Err: errors.New("550 no such user")})
		}
		return nil
	}
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, "1", "gone@example.com"), e.message(KindMessage, "2", "b@example.com")))
	require.NoError(t, e.svc.DeliverDue(ctx))
	e.makeDue(t)
	require.NoError(t, e.svc.DeliverDue(ctx))

	stats, err := NewTrackingService(e.db, zerolog.Nop()).GetEmailStats(ctx, e.eventID)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.TotalSent)
	assert.Equal(t, 1, stats.Failed)
	assert.Equal(t, 0, stats.Pending)
	assert.Equal(t, []EmailProblem{{Recipient: "gone@example.com", Subject: "Hi", Error: "smtp: 550 no such user"}}, stats.Problems)
}

func TestOutbox_UnwantedMessagesAreDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		kind   Kind
		change func(t *testing.T, e *outboxEnv)
		want   int
	}{
		"invitation to a cancelled event": {KindInvitation, func(t *testing.T, e *outboxEnv) {
			e.exec(t, "UPDATE events SET status = 'cancelled' WHERE id = ?", e.eventID)
		}, 0},
		"notice of the cancellation": {KindCancellation, func(t *testing.T, e *outboxEnv) {
			e.exec(t, "UPDATE events SET status = 'cancelled' WHERE id = ?", e.eventID)
		}, 1},
		"cancellation of an event that is live again": {KindCancellation, func(*testing.T, *outboxEnv) {}, 0},
		"guest removed from the list": {KindInvitation, func(t *testing.T, e *outboxEnv) {
			e.exec(t, "DELETE FROM attendees WHERE id = ?", e.attendeeID)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupOutbox(t)
			ctx := context.Background()
			m := e.message(tc.kind, "k", "a@example.com")
			m.AttendeeID = e.attendeeID
			require.NoError(t, e.svc.Enqueue(ctx, m))
			tc.change(t, e)
			require.NoError(t, e.svc.DeliverDue(ctx))
			assert.Equal(t, tc.want, e.prov.total())

			stats, err := NewTrackingService(e.db, zerolog.Nop()).GetEmailStats(ctx, e.eventID)
			require.NoError(t, err)
			assert.Equal(t, 0, stats.Pending)
		})
	}
}

// The footer and pixel are added once, and the content is erased afterwards.
func TestOutbox_RetryKeepsOneFooterAndContentIsErased(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	var bodies []string
	fail := true
	e.prov.send = func(_ context.Context, m *Message) error {
		bodies = append(bodies, m.Body+m.UnsubscribeURL)
		if fail {
			return errors.New("busy")
		}
		return nil
	}
	e.svc = NewServiceWithOptions(newTestRegistry(e.prov), e.db, zerolog.Nop(), Options{
		BaseURL: "https://rsvp.example.com", OpenTrackingEnabled: true, Suppression: newFakeSuppression(),
	})
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, "k", "a@example.com")))
	require.NoError(t, e.svc.DeliverDue(ctx))
	fail = false
	e.makeDue(t)
	require.NoError(t, e.svc.DeliverDue(ctx))
	require.Len(t, bodies, 2)
	assert.Equal(t, bodies[0], bodies[1])

	var stored string
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT payload FROM notification_outbox").Scan(&stored))
	assert.Empty(t, stored)
}

func TestOutbox_AnswersGoBeforeBulkMail(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	var order []string
	e.prov.send = func(_ context.Context, m *Message) error { order = append(order, m.To); return nil }
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindInvitation, "1", "bulk@example.com")))
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindConfirmation, "2", "reply@example.com")))
	require.NoError(t, e.svc.DeliverDue(ctx))
	assert.Equal(t, []string{"reply@example.com", "bulk@example.com"}, order)
}

// The server was off until after the event.
func TestOutbox_NothingIsSentAfterItsDeadline(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	late := e.message(KindReminder, "1", "late@example.com")
	late.Deadline = time.Now().Add(-time.Minute)
	require.NoError(t, e.svc.Enqueue(ctx, late, e.message(KindConfirmation, "2", "b@example.com")))
	// A message without a deadline is still tried once after a long outage.
	e.exec(t, "UPDATE notification_outbox SET give_up_at = 0")
	require.NoError(t, e.svc.DeliverDue(ctx))
	assert.Len(t, e.prov.accepted, 1)
	assert.Contains(t, e.prov.accepted, "b@example.com")
}

// The claim is stored but its result never arrives. The same process must take
// the row again, and must not take one that it is sending.
func TestOutbox_LostClaimIsTakenAgain(t *testing.T) {
	e := setupOutbox(t)
	ctx := context.Background()
	require.NoError(t, e.svc.Enqueue(ctx, e.message(KindMessage, "k", "a@example.com")))
	rows, err := e.svc.claim(ctx, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	e.makeDue(t)
	again, err := e.svc.claim(ctx, 1)
	require.NoError(t, err)
	assert.Empty(t, again, "it is being sent")

	e.svc.worker.end(rows[0].id)
	e.svc.renewClaims(ctx)
	e.makeDue(t)
	require.NoError(t, e.svc.DeliverDue(ctx))
	assert.Equal(t, 1, e.prov.total())
}
