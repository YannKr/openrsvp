package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// box looks like a sealed record with n blocks of 2048 bytes and the 16 bytes
// of the tag.
func box(prefix string, n int) string {
	return prefix + "." + strings.Repeat("x", (n*2048+16+2)/3*4-[]int{0, 2, 1}[(n*2048+16)%3])
}

var (
	nonce = "1." + strings.Repeat("n", 16)
	point = "." + strings.Repeat("k", 87)
	locks = map[string]any{
		"passphraseLock": "1.600000." + strings.Repeat("s", 22) + "." + strings.Repeat("n", 16) + "." + strings.Repeat("c", 64),
		"recoveryLock":   nonce + "." + strings.Repeat("c", 64),
	}
)

// status calls the API and returns the status and the body.
func (h host) status(method, path string, body any) (int, string) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(h.t, err)
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.srv.http.Handler.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

func sealedPublic(date time.Time, rev int) map[string]any {
	return map[string]any{
		"title": "Private party", "eventDate": date.UTC().Format(time.RFC3339), "timezone": "Europe/Brussels",
		"retentionDays": 30, "details": box(nonce, rev), "rev": rev,
	}
}

func sealedCreate(date time.Time) map[string]any {
	body := sealedPublic(date, 1)
	maps.Copy(body, locks)
	body["keys"], body["vault"] = "1"+point+point, box(nonce, 1)
	return body
}

func sealedReply(seq, blocks int, token string) map[string]any {
	return map[string]any{"seq": seq, "reply": box("1"+point+point, blocks), "copy": box(nonce, blocks), "editToken": strings.Repeat(token, 43)}
}

func TestSealedEventLifecycle(t *testing.T) {
	alice, bob := newHosts(t)
	guest := host{t: t, srv: alice.srv}
	date := time.Now().Add(100 * 24 * time.Hour)
	var ev struct{ ID, ShareToken string }
	alice.json(http.MethodPost, "/sealed", sealedCreate(date), &ev)
	mine, public := "/sealed/"+ev.ID, "/sealed/public/"+ev.ShareToken
	slot := public + "/replies/" + strings.Repeat("a", 22)

	// What a guest gets has nothing for the host in it.
	code, body := guest.status(http.MethodGet, public, nil)
	assert.Equal(t, 200, code)
	assert.Contains(t, body, `"title":"Private party"`)
	for _, private := range []string{"vault", "Lock", "replies", ev.ID} {
		assert.NotContains(t, body, private)
	}

	expect := func(want int, method, path string, body any) string {
		t.Helper()
		code, answer := guest.status(method, path, body)
		assert.Equal(t, want, code, answer)
		return answer
	}
	expect(404, http.MethodGet, slot, nil)
	expect(409, http.MethodPut, slot, sealedReply(2, 1, "e"))
	first := sealedReply(1, 1, "e")
	expect(204, http.MethodPut, slot, first)
	expect(204, http.MethodPut, slot, first) // the same request again
	expect(409, http.MethodPut, slot, sealedReply(1, 2, "e"))
	expect(403, http.MethodPut, slot, sealedReply(2, 1, "f"))
	expect(204, http.MethodPut, slot, sealedReply(2, 2, "e"))
	expect(409, http.MethodPut, slot, sealedReply(2, 1, "e"))
	assert.Contains(t, expect(200, http.MethodGet, slot, nil), `"seq":2`)

	var got struct {
		Event   struct{ Rev int }
		Replies []struct {
			Slot, Reply string
			Seq         int
		}
	}
	alice.json(http.MethodGet, mine, nil, &got)
	require.Len(t, got.Replies, 1)
	assert.Equal(t, 2, got.Replies[0].Seq)
	assert.Contains(t, alice.get("/sealed"), `"replies":1`)

	// The event is the host's alone.
	for _, other := range []host{bob, guest} {
		want := []int{404}
		if other.token == "" {
			want = []int{401, 403} // 403 because of the missing CSRF token
		}
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, mine, nil},
			{http.MethodPut, mine + "/locks", locks},
			{http.MethodDelete, mine, nil},
			{http.MethodDelete, mine + "/replies/" + strings.Repeat("a", 22), nil},
		} {
			code, _ := other.status(c.method, c.path, c.body)
			assert.Contains(t, want, code, c.method+c.path)
		}
	}
	assert.NotContains(t, bob.get("/sealed"), ev.ID)
	code, _ = bob.status(http.MethodPut, mine, sealedPublic(date, 2))
	assert.Equal(t, 409, code)

	// Two open pages cannot overwrite each other, and a cancelled event is closed.
	alice.json(http.MethodPut, mine+"/locks", locks, nil)
	cancelled := sealedPublic(date, 2)
	cancelled["cancelled"] = true
	alice.json(http.MethodPut, mine, cancelled, nil)
	code, _ = alice.status(http.MethodPut, mine, sealedPublic(date, 2))
	assert.Equal(t, 409, code)
	expect(403, http.MethodPut, slot, sealedReply(3, 1, "e"))
	late := sealedPublic(date, 3)
	late["rsvpDeadline"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	alice.json(http.MethodPut, mine, late, nil)
	expect(403, http.MethodPut, slot, sealedReply(3, 1, "e"))

	assert.Contains(t, alice.get("/auth/me/export"), `"sealedReplies":[{"event_id":"`+ev.ID)
	assert.NotContains(t, bob.get("/auth/me/export"), ev.ID)
	alice.json(http.MethodDelete, mine+"/replies/"+strings.Repeat("a", 22), nil, nil)
	expect(404, http.MethodGet, slot, nil)
	alice.json(http.MethodDelete, mine, nil, nil)
	expect(404, http.MethodGet, public, nil)
}

// The server refuses anything that could be readable: a mistake in the browser's
// code must not end in the database.
func TestSealedEventsRefuseReadableText(t *testing.T) {
	alice, _ := newHosts(t)
	date := time.Now().Add(24 * time.Hour)
	var ev struct{ ID, ShareToken string }
	alice.json(http.MethodPost, "/sealed", sealedCreate(date), &ev)
	slot := "/sealed/public/" + ev.ShareToken + "/replies/" + strings.Repeat("a", 22)

	refused := func(method, path string, good map[string]any, field string, value any) {
		t.Helper()
		body := maps.Clone(good)
		body[field] = value
		code, answer := alice.status(method, path, body)
		assert.Equal(t, 400, code, "%s %s %.40v", path, field, value)
		assert.NotContains(t, answer, "Garden Lane")
	}
	for _, text := range []string{"", "12 Garden Lane", "1.Garden.Lane", nonce + ".Garden", box(nonce, 1) + "x", box(nonce, 80)} {
		for _, field := range []string{"details", "vault", "keys", "passphraseLock", "recoveryLock"} {
			refused(http.MethodPost, "/sealed", sealedCreate(date), field, text)
		}
		refused(http.MethodPut, "/sealed/"+ev.ID, sealedPublic(date, 2), "details", text)
		refused(http.MethodPut, "/sealed/"+ev.ID+"/locks", locks, "recoveryLock", text)
		for _, field := range []string{"reply", "copy", "editToken"} {
			refused(http.MethodPut, slot, sealedReply(1, 1, "e"), field, text)
		}
	}
	for _, field := range []string{"location", "description", "endDate"} {
		refused(http.MethodPost, "/sealed", sealedCreate(date), field, "12 Garden Lane")
		refused(http.MethodPut, "/sealed/"+ev.ID, sealedPublic(date, 2), field, "12 Garden Lane")
	}
	for _, field := range []string{"name", "rsvpStatus", "plusOnes"} {
		refused(http.MethodPut, slot, sealedReply(1, 1, "e"), field, "12 Garden Lane")
	}
	code, _ := alice.status(http.MethodPut, strings.TrimSuffix(slot, "a")+"*", sealedReply(1, 1, "e"))
	assert.Equal(t, 400, code)
}

// Everything that needs a readable guest list answers as if the event did not
// exist, and nothing is sent or planned.
func TestSealedEventsHaveNoOrdinaryFeatures(t *testing.T) {
	alice, _ := newHosts(t)
	date := time.Now().Add(100 * 24 * time.Hour)
	var ev struct{ ID, ShareToken string }
	alice.json(http.MethodPost, "/sealed", sealedCreate(date), &ev)
	alice.json(http.MethodPut, "/sealed/public/"+ev.ShareToken+"/replies/"+strings.Repeat("a", 22), sealedReply(1, 1, "e"), nil)

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/events/" + ev.ID, nil},
		{http.MethodPut, "/events/" + ev.ID, map[string]any{"location": "x"}},
		{http.MethodPost, "/events/" + ev.ID + "/publish", nil},
		{http.MethodPost, "/events/" + ev.ID + "/duplicate", nil},
		{http.MethodGet, "/events/" + ev.ID + "/cohosts", nil},
		{http.MethodPost, "/events/" + ev.ID + "/questions", map[string]any{"label": "x", "type": "text"}},
		{http.MethodGet, "/rsvp/public/" + ev.ShareToken, nil},
		{http.MethodPost, "/rsvp/public/" + ev.ShareToken, map[string]any{"name": "x", "email": "x@example.com", "rsvpStatus": "attending"}},
		{http.MethodGet, "/rsvp/public/" + ev.ShareToken + "/calendar.ics", nil},
		{http.MethodGet, "/rsvp/event/" + ev.ID, nil},
		{http.MethodGet, "/rsvp/event/" + ev.ID + "/export", nil},
		{http.MethodPost, "/rsvp/event/" + ev.ID + "/import", map[string]any{"rows": []any{}}},
		{http.MethodGet, "/seating/event/" + ev.ID, nil},
		{http.MethodPost, "/messages/event/" + ev.ID, map[string]any{"subject": "x", "body": "x"}},
		{http.MethodPost, "/reminders/event/" + ev.ID, map[string]any{"eventId": ev.ID, "remindAt": date, "message": "x"}},
		{http.MethodPost, "/webhooks/event/" + ev.ID, map[string]any{"url": "https://example.com", "eventTypes": []string{"rsvp.created"}}},
		{http.MethodPost, "/comments/public/" + ev.ShareToken, map[string]any{"body": "x"}},
	} {
		code, body := alice.status(c.method, c.path, c.body)
		assert.True(t, code >= 400 && code < 500, "%s %s: %d %s", c.method, c.path, code, body)
	}
	for _, table := range []string{"events", "attendees", "reminders", "notification_log", "webhook_deliveries", "messages"} {
		var n int
		require.NoError(t, alice.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n))
		assert.Zero(t, n, table)
	}
}

func TestSealedEventsGoAfterTheirRetentionPeriodAndWithTheAccount(t *testing.T) {
	alice, bob := newHosts(t)
	count := func() (events, replies int) {
		require.NoError(t, alice.db.QueryRowContext(context.Background(),
			"SELECT (SELECT COUNT(*) FROM sealed_events), (SELECT COUNT(*) FROM sealed_replies)").Scan(&events, &replies))
		return events, replies
	}
	create := func(h host, age int) {
		var ev struct{ ShareToken string }
		h.json(http.MethodPost, "/sealed", sealedCreate(time.Now().AddDate(0, 0, -age)), &ev)
		h.json(http.MethodPut, "/sealed/public/"+ev.ShareToken+"/replies/"+strings.Repeat("a", 22), sealedReply(1, 1, "e"), nil)
	}
	create(alice, 31)
	create(alice, 29)
	create(bob, 0)
	require.NoError(t, alice.srv.scheduler.RunNow(context.Background(), "sealed-cleanup"))
	events, replies := count()
	assert.Equal(t, []int{2, 2}, []int{events, replies})
	alice.json(http.MethodDelete, "/auth/me", nil, nil)
	events, replies = count()
	assert.Equal(t, []int{1, 1}, []int{events, replies})
}

func TestSealedPagePolicy(t *testing.T) {
	r := chi.NewRouter()
	mountSealedPage(r, []byte("<head><script>\n\ta()\n</script></head><script>b()</script>"))
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/s/abc", nil))
	policy := rr.Header().Get("Content-Security-Policy")
	for _, script := range []string{"\n\ta()\n", "b()"} {
		sum := sha256.Sum256([]byte(script))
		assert.Contains(t, policy, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	assert.Contains(t, policy, "default-src 'none'")
	assert.Equal(t, "no-referrer", rr.Header().Get("Referrer-Policy"))
}
