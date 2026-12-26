package server

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/suppression"
)

// guest puts one guest on the list and returns the key of their RSVP link.
func (e *deliveryEnv) guest(t *testing.T) string {
	t.Helper()
	e.importGuests(t, 1, 1, false)
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees WHERE event_id = ?", e.ev.ID).Scan(&token))
	return token
}

// refuse unsubscribes an address from everything.
func (e *deliveryEnv) refuse(t *testing.T, email string) {
	t.Helper()
	require.NoError(t, suppression.NewService(suppression.NewStore(e.db)).Suppress(context.Background(), email, "", "unsubscribe"))
}

func (c *smtpCapture) count(text string) (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.msgs {
		if strings.Contains(m, text) {
			n++
		}
	}
	return n
}

// The link of a guest opens and changes their RSVP, so it must not be in the
// log, whatever the server answers.
func TestLogHasNoGuestLinks(t *testing.T) {
	e := setupDelivery(t, time.Now().AddDate(0, 0, 60))
	token := e.guest(t)

	var log bytes.Buffer
	cfg := *e.srv.cfg
	srv := New(&cfg, e.db, zerolog.New(&log))
	t.Cleanup(func() {
		srv.securityMw.AuthRateLimiter.Stop()
		srv.securityMw.RSVPRateLimiter.Stop()
		srv.securityMw.GeneralRateLimiter.Stop()
	})
	// More often than the rate limit allows, so that some are refused before
	// they reach their route.
	for range 40 {
		doJSON(srv.http.Handler, http.MethodGet, "/api/v1/rsvp/public/token/"+token, nil)
	}
	doJSON(srv.http.Handler, http.MethodGet, "/api/v1/rsvp/public/"+e.ev.ShareToken, nil)
	doJSON(srv.http.Handler, http.MethodPut, "/api/v1/rsvp/public/token/"+token, []byte(`{"rsvpStatus":"maybe"}`))
	doJSON(srv.http.Handler, http.MethodDelete, "/api/v1/rsvp/public/token/"+token, nil) // no such method
	doJSON(srv.http.Handler, http.MethodGet, "/r/"+token, nil)
	doJSON(srv.http.Handler, http.MethodGet, "/i/"+e.ev.ShareToken, nil)
	doJSON(srv.http.Handler, http.MethodGet, "/api/v1/events/"+e.ev.ID, nil)

	assert.Contains(t, log.String(), `"status":429`)
	assert.NotContains(t, log.String(), token)
	assert.NotContains(t, log.String(), e.ev.ShareToken)
	assert.Contains(t, log.String(), "/api/v1/events/"+e.ev.ID, "ids stay, they help to find a problem")
}

// Two sign-in requests for a new address arrive together, for example after a
// double click. Both work, and there is one account.
func TestNewAddressAsksForTwoLinksAtOnce(t *testing.T) {
	mail := newSMTPCapture(t)
	srv, db := newTestServerWith(t, func(cfg *config.Config) {
		cfg.NotificationEmailProvider, cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPFrom = "smtp", "127.0.0.1", mail.port(), "test@openrsvp.local"
		cfg.AllowSignups = true
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rr := doJSON(srv.http.Handler, http.MethodPost, "/api/v1/auth/magic-link", []byte(`{"email":"new@example.com"}`))
			assert.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		})
	}
	wg.Wait()
	var n int
	require.NoError(t, db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM organizers").Scan(&n))
	assert.Equal(t, 1, n)
}

// A guest who asks for their link gets it, also when the mail server is busy at
// that moment and when they unsubscribed from the messages of the host.
func TestLookupEmailIsNotLost(t *testing.T) {
	e := setupDelivery(t, time.Now().AddDate(0, 0, 60))
	token := e.guest(t)
	e.refuse(t, "g1@example.com")
	e.mail.setBusy(true)
	rr := doJSON(e.srv.http.Handler, http.MethodPost, "/api/v1/rsvp/public/"+e.ev.ShareToken+"/lookup", []byte(`{"email":"g1@example.com"}`))
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	time.Sleep(700 * time.Millisecond)
	e.mail.setBusy(false)
	assert.Eventually(t, func() bool { return e.mail.count("/r/"+token) == 1 }, 8*time.Second, 50*time.Millisecond)
}

// The warning that an event will be deleted goes out once, also when the server
// starts again, and when the mail server is busy it follows later.
func TestRetentionWarningGoesOutOnce(t *testing.T) {
	e := setupDelivery(t, time.Now().AddDate(0, 0, 60))
	_, err := e.db.ExecContext(context.Background(), "UPDATE events SET event_date = ? WHERE id = ?", time.Now().AddDate(0, 0, -25).UTC().Format(time.RFC3339), e.ev.ID)
	require.NoError(t, err)
	e.refuse(t, "host@example.com")
	const subject = "Retention"

	e.mail.setBusy(true)
	for i := range 3 {
		cfg := *e.srv.cfg
		srv := New(&cfg, e.db, zerolog.Nop())
		require.NoError(t, srv.scheduler.RunNow(context.Background(), "cleanup"))
		srv.securityMw.AuthRateLimiter.Stop()
		srv.securityMw.RSVPRateLimiter.Stop()
		srv.securityMw.GeneralRateLimiter.Stop()
		if i == 0 {
			e.mail.setBusy(false)
		}
	}
	assert.Eventually(t, func() bool { return e.mail.count(subject) >= 1 }, 8*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second)
	assert.Equal(t, 1, e.mail.count(subject))
}
