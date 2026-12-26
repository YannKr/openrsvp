package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
)

const (
	// DefaultWorkers is the number of messages sent at the same time. Mail
	// providers limit parallel connections, so more is not always faster.
	DefaultWorkers = 5

	// claimFor is how long a claimed row is hidden from workers. The owner
	// extends it every claimRenew while it is sending, so a row comes free soon
	// after a crash and never during a slow send.
	claimFor   = 30 * time.Second
	claimRenew = 10 * time.Second

	// sendTimeout bounds one attempt.
	sendTimeout = 75 * time.Second

	// pollEvery is how often the outbox is checked for due messages.
	pollEvery = 500 * time.Millisecond

	// recordFor is how long a stopping server keeps trying to save the outcome
	// of a send.
	recordFor = 10 * time.Second
)

// retryDelays are the pauses after each temporary failure. The last one
// repeats until the message is given up.
var retryDelays = []time.Duration{
	2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second,
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute,
}

// worker holds the running state of the outbox sender.
type worker struct {
	id     string // identifies this process in claimed_by
	stop   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	mu      sync.Mutex
	sending map[string]bool // ids of the rows being sent right now
}

// begin marks a row as being sent. It reports false when it already is.
func (w *worker) begin(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sending[id] {
		return false
	}
	if w.sending == nil {
		w.sending = map[string]bool{}
	}
	w.sending[id] = true
	return true
}

func (w *worker) end(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.sending, id)
}

func (w *worker) ids() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Collect(maps.Keys(w.sending))
}

// claimed is an outbox row this process may send.
type claimed struct {
	id, eventID, kind, recipient, subject string
	attendeeID                            *string
	channel                               Channel
	payload                               payload
	attempts                              int
	giveUpAt                              time.Time
	invalid                               error // the stored content cannot be read
}

// Start sends queued messages in the background until Stop is called.
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.worker.stop = make(chan struct{})
	s.worker.done = make(chan struct{})
	s.worker.cancel = cancel
	go s.run(ctx)
}

// Stop takes no further messages and gives the ones being sent the grace
// period to finish. Everything else stays in the outbox for the next start.
func (s *Service) Stop(grace time.Duration) {
	if s.worker.stop == nil {
		return
	}
	close(s.worker.stop)
	timer := time.AfterFunc(grace, s.worker.cancel)
	<-s.worker.done
	timer.Stop()
	s.worker.cancel()
}

func (s *Service) run(ctx context.Context) {
	defer close(s.worker.done)

	n := s.opts.Workers
	if n <= 0 {
		n = DefaultWorkers
	}
	slots := make(chan struct{}, n)
	var sending sync.WaitGroup

	renew := time.NewTicker(claimRenew)
	renewDone := make(chan struct{})
	defer func() { sending.Wait(); renew.Stop(); close(renewDone) }()
	go func() {
		for {
			select {
			case <-renew.C:
				s.renewClaims(ctx)
			case <-renewDone:
				return
			}
		}
	}()

	for {
		// Wait for one free slot, then take every other one that is free.
		free := 1
		select {
		case slots <- struct{}{}:
		case <-s.worker.stop:
			return
		}
		for more := true; more && free < n; {
			select {
			case slots <- struct{}{}:
				free++
			default:
				more = false
			}
		}

		rows, err := s.claim(ctx, free)
		if err != nil {
			s.logger.Error().Err(err).Msg("outbox: failed to read due messages")
		}
		for range free - len(rows) {
			<-slots
		}
		for _, row := range rows {
			sending.Add(1)
			go func() {
				defer func() { <-slots; sending.Done() }()
				s.deliver(ctx, row)
			}()
		}

		if len(rows) < free {
			select {
			case <-time.After(pollEvery):
			case <-s.worker.stop:
				return
			}
		}
	}
}

// DeliverDue sends every message that is due now, one after another, and
// returns when none is left. The background worker does not need it.
func (s *Service) DeliverDue(ctx context.Context) error {
	for {
		rows, err := s.claim(ctx, 1)
		if err != nil || len(rows) == 0 {
			return err
		}
		s.deliver(ctx, rows[0])
	}
}

// claim takes up to n due messages for this process. A row whose owner died, or
// whose claim never reached its owner, comes back here once the claim runs out.
func (s *Service) claim(ctx context.Context, n int) ([]*claimed, error) {
	lock := ""
	if s.db.Dialect() == "postgres" {
		lock = " FOR UPDATE SKIP LOCKED"
	}
	now := time.Now()
	rows, err := s.db.QueryContext(ctx,
		`WITH due AS MATERIALIZED (
		   SELECT id AS due_id FROM notification_outbox
		   WHERE status = 'pending' AND next_attempt_at <= ?
		   ORDER BY priority, next_attempt_at, id LIMIT ?`+lock+`
		 )
		 UPDATE notification_outbox SET claimed_by = ?, next_attempt_at = ?, attempts = attempts + 1
		 FROM due WHERE id = due_id
		 RETURNING id, event_id, attendee_id, channel, kind, recipient, subject, payload, attempts, give_up_at`,
		now.UnixMilli(), n, s.worker.id, now.Add(claimFor).UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("claim messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*claimed
	for rows.Next() {
		var c claimed
		var body string
		var giveUp int64
		if err := rows.Scan(&c.id, &c.eventID, &c.attendeeID, &c.channel, &c.kind, &c.recipient, &c.subject, &body, &c.attempts, &giveUp); err != nil {
			return out, fmt.Errorf("scan message: %w", err)
		}
		c.giveUpAt = time.UnixMilli(giveUp)
		c.invalid = json.Unmarshal([]byte(body), &c.payload)
		if s.worker.begin(c.id) {
			out = append(out, &c)
		}
	}
	return out, rows.Err()
}

// renewClaims keeps the rows this process is sending away from other workers.
func (s *Service) renewClaims(ctx context.Context) {
	// One row per statement: locking several could deadlock with a deletion.
	for _, id := range s.worker.ids() {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE notification_outbox SET next_attempt_at = ? WHERE id = ? AND claimed_by = ? AND status = 'pending'`,
			time.Now().Add(claimFor).UnixMilli(), id, s.worker.id); err != nil && ctx.Err() == nil {
			s.logger.Error().Err(err).Msg("outbox: failed to renew claim")
		}
	}
}

// deliver makes one attempt at a claimed message and records the outcome.
func (s *Service) deliver(ctx context.Context, c *claimed) {
	defer s.worker.end(c.id)
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error().Interface("panic", r).Str("message_id", c.id).Msg("outbox: recovered from panic")
			s.retry(ctx, c, fmt.Errorf("panic: %v", r))
		}
	}()

	if c.invalid != nil {
		s.finish(c, "failed", nil, fmt.Errorf("decode message: %w", c.invalid))
		return
	}
	wanted, err := s.stillWanted(ctx, c)
	if err != nil {
		s.retry(ctx, c, err)
		return
	}
	if !wanted {
		s.finish(c, "dropped", nil, nil)
		return
	}
	if d := c.payload.Deadline; d != nil && time.Now().After(*d) {
		s.finish(c, "failed", nil, errors.New("not sent in time: the event was over or had started"))
		return
	}

	provider, err := s.registry.Get(c.channel)
	if err != nil {
		s.retry(ctx, c, err)
		return
	}

	msg := &Message{
		ID: c.id, To: c.recipient, Subject: c.subject,
		Body: c.payload.Body, Plain: c.payload.Plain, Attachments: c.payload.Attachments,
		UnsubscribeURL: c.payload.UnsubscribeURL, ReplyTo: c.payload.ReplyTo, InReplyTo: c.payload.InReplyTo, Automatic: c.payload.Automatic,
	}
	if c.channel == ChannelEmail && !c.payload.Prepared {
		if err := s.applyReplyAddress(ctx, msg, c); err != nil {
			s.retry(ctx, c, err)
			return
		}
		if !Kind(c.kind).necessary() {
			s.applyUnsubscribeFooter(ctx, msg, c.eventID)
		}
		s.embedOpenPixel(msg, c.id)
		c.payload.Body, c.payload.Plain, c.payload.UnsubscribeURL = msg.Body, msg.Plain, msg.UnsubscribeURL
		c.payload.ReplyTo, c.payload.Automatic = msg.ReplyTo, msg.Automatic
		c.payload.Prepared = true
	}

	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	result, err := provider.Send(sendCtx, msg)
	switch {
	case err == nil:
		s.finish(c, "sent", result, nil)
	case IsPermanent(err):
		s.finish(c, "failed", nil, err)
	default:
		s.retry(ctx, c, err)
	}
}

// stillWanted reports whether a queued message should go out: its event is in
// the right state, its guest is still on the list and has not unsubscribed.
func (s *Service) stillWanted(ctx context.Context, c *claimed) (bool, error) {
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM events WHERE id = ?`, c.eventID).Scan(&status); err != nil {
		return false, fmt.Errorf("read event status: %w", err)
	}
	if !Kind(c.kind).wantedWhile(status) {
		return false, nil
	}
	if c.payload.ForGuest && c.attendeeID == nil {
		return false, nil
	}
	return Kind(c.kind).necessary() || !s.isSuppressedEmail(ctx, c.channel, c.recipient, c.eventID), nil
}

// retry puts a message back for a later attempt, or closes it as failed when
// its time is up.
func (s *Service) retry(ctx context.Context, c *claimed, cause error) {
	delay := retryDelays[min(c.attempts, len(retryDelays))-1]
	delay += time.Duration(rand.Int64N(int64(delay)/4 + 1))
	next := time.Now().Add(delay)
	if ctx.Err() != nil {
		next = time.Now() // the server is stopping; try again on the next start
	}
	if next.After(c.giveUpAt) {
		s.finish(c, "failed", nil, fmt.Errorf("gave up after %d attempts: %w", c.attempts, cause))
		return
	}

	s.logger.Warn().Err(cause).Str("message_id", c.id).Int("attempt", c.attempts).Time("next_attempt", next).Msg("message not sent, will retry")
	body, err := json.Marshal(c.payload)
	if err != nil {
		s.logger.Error().Err(err).Str("message_id", c.id).Msg("outbox: failed to encode message")
		return
	}
	s.record(c, func(ctx context.Context, tx database.Tx) error {
		// The host can see why a message is still waiting.
		if _, err := tx.ExecContext(ctx, `UPDATE notification_log SET error = ? WHERE id = ?`, cause.Error(), c.id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`UPDATE notification_outbox SET claimed_by = NULL, next_attempt_at = ?, payload = ? WHERE id = ? AND claimed_by = ?`,
			next.UnixMilli(), string(body), c.id, s.worker.id)
		return err
	})
}

// finish closes a message and clears its content. status is "sent", "failed"
// or "dropped". A dropped message leaves no trace in the host's log, because
// nobody is waiting for it.
func (s *Service) finish(c *claimed, status string, result *SendResult, cause error) {
	errText := ""
	if cause != nil {
		errText = cause.Error()
		s.logger.Error().Err(cause).Str("message_id", c.id).Str("event_id", c.eventID).Msg("message could not be sent")
	}
	messageID := ""
	if result != nil {
		messageID = result.MessageID
	}
	sentAt := time.Now().UTC().Format(time.RFC3339)

	s.record(c, func(ctx context.Context, tx database.Tx) error {
		var err error
		switch status {
		case "sent":
			_, err = tx.ExecContext(ctx,
				`UPDATE notification_log SET status = 'sent', error = '', message_id = ?, sent_at = ? WHERE id = ?`,
				nullable(messageID), sentAt, c.id)
		case "failed":
			_, err = tx.ExecContext(ctx, `UPDATE notification_log SET status = 'failed', error = ? WHERE id = ?`, errText, c.id)
		default:
			_, err = tx.ExecContext(ctx, `DELETE FROM notification_log WHERE id = ?`, c.id)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE notification_outbox SET status = ?, payload = '', claimed_by = NULL WHERE id = ? AND status = 'pending'`,
			status, c.id)
		return err
	})
}

// record saves an outcome. Losing the outcome of an accepted message would send
// it again, so record keeps trying while the database is unreachable. Only a
// stopping server gives up.
//
// fn must change notification_log before notification_outbox. Deleting a guest,
// an event or an account locks them in that order, and PostgreSQL reports a
// deadlock when two transactions disagree.
func (s *Service) record(c *claimed, fn database.TxFunc) {
	deadline := time.Now().Add(recordFor)
	for pause := 50 * time.Millisecond; ; pause = min(2*pause, 5*time.Second) {
		ctx, cancel := context.WithTimeout(context.Background(), recordFor)
		err := database.InTx(ctx, s.db, fn)
		cancel()
		if err == nil {
			return
		}
		if time.Now().Add(pause).After(deadline) && s.stopping() {
			s.logger.Error().Err(err).Str("message_id", c.id).Msg("outbox: failed to record the outcome of a message")
			return
		}
		time.Sleep(pause)
	}
}

// stopping reports whether the background worker is not, or no longer, running.
func (s *Service) stopping() bool {
	if s.worker.stop == nil {
		return true
	}
	select {
	case <-s.worker.stop:
		return true
	default:
		return false
	}
}
