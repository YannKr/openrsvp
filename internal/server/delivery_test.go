package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/event"
)

// deliveryEnv is a server with a published event and a mail catcher.
type deliveryEnv struct {
	srv     *Server
	db      database.DB
	mail    *smtpCapture
	session string
	orgID   string
	events  *event.Service
	ev      *event.Event
}

func setupDelivery(t *testing.T, date time.Time) *deliveryEnv {
	t.Helper()
	e := &deliveryEnv{mail: newSMTPCapture(t)}
	e.srv, e.db = newTestServerWith(t, func(cfg *config.Config) {
		cfg.NotificationEmailProvider = "smtp"
		cfg.SMTPHost = "127.0.0.1"
		cfg.SMTPPort = e.mail.port()
		cfg.SMTPFrom = "test@openrsvp.local"
	})
	ctx := context.Background()
	e.session = createSession(t, e.db, "host@example.com")
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT id FROM organizers WHERE email = 'host@example.com'").Scan(&e.orgID))
	e.events = event.NewService(event.NewStore(e.db), 30)
	var err error
	e.ev, err = e.events.Create(ctx, e.orgID, event.CreateEventRequest{
		Title: "Dinosaur Dig", EventDate: date.UTC().Format(time.RFC3339), Timezone: "America/Los_Angeles",
	})
	require.NoError(t, err)
	e.call(t, http.MethodPost, "/api/v1/events/"+e.ev.ID+"/publish", nil)
	return e
}

func (e *deliveryEnv) call(t *testing.T, method, path string, body any) string {
	t.Helper()
	rr := authedJSON(t, e.srv.http.Handler, e.session, method, path, body)
	require.Less(t, rr.Code, 300, rr.Body.String())
	return rr.Body.String()
}

func (e *deliveryEnv) importGuests(t *testing.T, from, n int, send bool) string {
	t.Helper()
	rows := make([]map[string]any, n)
	for i := range rows {
		rows[i] = map[string]any{"name": fmt.Sprintf("Guest %d", from+i), "email": fmt.Sprintf("g%d@example.com", from+i)}
	}
	return e.call(t, http.MethodPost, "/api/v1/rsvp/event/"+e.ev.ID+"/import", map[string]any{"rows": rows, "sendInvitations": send})
}

func (e *deliveryEnv) reminders(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.QueryContext(context.Background(),
		"SELECT remind_at FROM reminders WHERE event_id = ? AND status = 'scheduled' ORDER BY remind_at", e.ev.ID)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var at string
		require.NoError(t, rows.Scan(&at))
		out = append(out, at)
	}
	require.NoError(t, rows.Err())
	return out
}

func TestImportInvitesEveryGuestOnce(t *testing.T) {
	e := setupDelivery(t, time.Date(2035, 2, 10, 22, 0, 0, 0, time.UTC))
	body := e.importGuests(t, 0, 300, true)
	assert.Contains(t, body, `"invited":300`)

	msgs := e.mail.waitFor(t, 300)
	time.Sleep(200 * time.Millisecond)
	msgs = e.mail.waitFor(t, len(msgs))
	require.Len(t, msgs, 300)
	seen := map[string]bool{}
	for _, m := range msgs {
		assert.Contains(t, m, "February 10, 2035 at 2:00 PM PST")
		to := m[strings.Index(m, "To: "):]
		seen[to[:strings.Index(to, "\r\n")]] = true
	}
	assert.Len(t, seen, 300)
}

func TestCancelNotifiesOnceAndReopenKeepsOneSetOfReminders(t *testing.T) {
	date := time.Now().UTC().AddDate(0, 1, 0).Truncate(time.Second)
	e := setupDelivery(t, date)
	ctx := context.Background()
	before := e.reminders(t)
	require.Len(t, before, 2)

	e.importGuests(t, 0, 3, false)
	_, err := e.db.ExecContext(ctx, "UPDATE attendees SET rsvp_status = 'attending' WHERE email <> 'g2@example.com'")
	require.NoError(t, err)

	cancel := "/api/v1/events/" + e.ev.ID + "/cancel"
	e.call(t, http.MethodPost, cancel, map[string]any{"notifyAttendees": true})
	rr := authedJSON(t, e.srv.http.Handler, e.session, http.MethodPost, cancel, map[string]any{"notifyAttendees": true})
	assert.Equal(t, http.StatusBadRequest, rr.Code)

	e.mail.waitFor(t, 2)
	time.Sleep(700 * time.Millisecond)
	assert.Len(t, e.mail.waitFor(t, 2), 2, "one notice for each guest who is coming")

	e.call(t, http.MethodPost, "/api/v1/events/"+e.ev.ID+"/reopen", nil)
	e.call(t, http.MethodPost, "/api/v1/events/"+e.ev.ID+"/publish", nil)
	assert.Equal(t, before, e.reminders(t))
}

func TestDefaultRemindersFollowTheDate(t *testing.T) {
	date := time.Now().UTC().AddDate(0, 1, 0).Truncate(time.Second)
	e := setupDelivery(t, date)
	// With 4 days the first reminder lands on the old time of the second.
	for _, days := range []int{4, -4, 10} {
		date = date.AddDate(0, 0, days)
		e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"eventDate": date.Format(time.RFC3339)})
		assert.Equal(t, []string{
			date.AddDate(0, 0, -7).Format(time.RFC3339),
			date.AddDate(0, 0, -3).Format(time.RFC3339),
		}, e.reminders(t), "moved by %d days", days)
	}
}

// Both change the message log and the outbox, and PostgreSQL refuses one of
// them if they do so in a different order.
func TestAccountDeletionWhileSending(t *testing.T) {
	for range 5 {
		e := setupDelivery(t, time.Date(2035, 2, 10, 22, 0, 0, 0, time.UTC))
		e.importGuests(t, 0, 500, true)
		e.mail.waitFor(t, 100)
		require.NoError(t, auth.NewStore(e.db).DeleteOrganizerCascade(context.Background(), e.orgID))
	}
}

func TestNewRSVPTellsHostAndGuestTheLocalTime(t *testing.T) {
	e := setupDelivery(t, time.Date(2035, 2, 10, 22, 0, 0, 0, time.UTC))
	e.call(t, http.MethodPost, "/api/v1/rsvp/public/"+e.ev.ShareToken, map[string]any{
		"name": "Ana", "email": "ana@example.com", "rsvpStatus": "attending", "contactMethod": "email",
	})
	for _, m := range e.mail.waitFor(t, 2) {
		assert.Contains(t, m, "February 10, 2035 at 2:00 PM PST")
	}
}
