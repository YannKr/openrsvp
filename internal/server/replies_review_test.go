package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/config"
)

// The tests in this file stand for what an independent review found.

// A sender can write any date. A mail that says it is older than the one on the
// screen must not be closed with it.
func TestAMailTheHostDidNotSeeStaysOpen(t *testing.T) {
	e := setupReplies(t, on(), nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "Yes, there will be 2 of us")
	seen := e.overview().Open[0]
	e.reply(anna, "anna@example.com", "Leo has a severe peanut allergy!", "Date: "+time.Now().Add(-5*time.Minute).Format(time.RFC1123Z))
	require.Equal(t, seen.ID, e.overview().Open[0].ID, "the old mail is still the last one by date")

	path := "/api/v1/replies/event/" + e.ev.ID + "/" + seen.ID
	form := map[string]any{"rsvpStatus": "attending", "plusOnes": 1, "attendeeUpdatedAt": seen.Attendee.UpdatedAt, "mails": seen.mailIDs()}
	for _, action := range []string{"/accept", "/dismiss"} {
		w := authedJSON(t, e.srv.http.Handler, e.session, http.MethodPost, path+action, form)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "wrote again")
		delete(form, "mails")
		assert.Equal(t, http.StatusBadRequest, authedJSON(t, e.srv.http.Handler, e.session, http.MethodPost, path+action, form).Code, "nothing seen")
		form["mails"] = seen.mailIDs()
	}
	require.Len(t, e.overview().Open[0].Mails, 2)
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Contains(t, e.rsvp("anna@example.com"), "peanut allergy")
}

// The guest's own answer on the RSVP page wins over an older one by email.
func TestAcceptNeverOverwritesANewerAnswer(t *testing.T) {
	e := setupReplies(t, on(), nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees").Scan(&token))
	for range 12 {
		// The time of a change has only seconds, so the last one is some time ago.
		_, err := e.db.ExecContext(context.Background(), "UPDATE attendees SET rsvp_status = 'pending', plus_ones = 0, updated_at = '2026-01-01T00:00:00Z'")
		require.NoError(t, err)
		e.reply(anna, "anna@example.com", "Yes, there will be 2 of us")
		card := e.overview().Open[0]
		var accepted, declined *httptest.ResponseRecorder
		var both sync.WaitGroup
		both.Go(func() {
			accepted = authedJSON(t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+card.ID+"/accept",
				map[string]any{"rsvpStatus": "attending", "plusOnes": 1, "attendeeUpdatedAt": card.Attendee.UpdatedAt, "mails": card.mailIDs()})
		})
		both.Go(func() {
			declined = authedJSON(t, e.srv.http.Handler, "", http.MethodPut, "/api/v1/rsvp/public/token/"+token, map[string]any{"rsvpStatus": "declined"})
		})
		both.Wait()
		require.Equal(t, http.StatusOK, declined.Code, declined.Body.String())
		assert.Contains(t, e.rsvp("anna@example.com"), "declined", "accept answered %d", accepted.Code)
		if accepted.Code != http.StatusOK {
			assert.Contains(t, accepted.Body.String(), "changed in the meantime")
			require.Equal(t, http.StatusOK, e.dismiss(0).Code)
		}
		_, err = e.db.ExecContext(context.Background(), "DELETE FROM guest_replies")
		require.NoError(t, err)
	}
}

// capturingModel answers like a language model and keeps what it was sent.
func capturingModel(t *testing.T) (url string, sent func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(body))
		mu.Unlock()
		answer, _ := json.Marshal(`{"status":"attending","total":1,"total_words":"I'll","children":0,"people":[],"diet":"","answers":[],"health":false,"asks":false,"covered":true}`)
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":` + string(answer) + `}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string { mu.Lock(); defer mu.Unlock(); return got }
}

func TestTheModelGetsNoSecretsAndNoMailOfOthers(t *testing.T) {
	url, sent := capturingModel(t)
	e := setupReplies(t, on(), func(cfg *config.Config) {
		cfg.Replies.ModelProvider, cfg.Replies.ModelURL, cfg.Replies.ModelName = "openai", url, "small"
	})
	anna := e.invite("Anna Berg", "anna@example.com")
	var token, share string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees").Scan(&token))
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT share_token FROM events").Scan(&share))

	// The copy of our email, below headers that nobody recognizes.
	link := "http://localhost:8080/r/" + token
	e.reply(anna, "anna@example.com", "I'll be there\r\n\r\nXyz: Party\r\nOpen "+link+" or http://localhost:8080/i/"+share+
		"\r\nhttps://safe.example/?url="+strings.NewReplacer(":", "%3A", "/", "%2F").Replace(link)+"&x=1\r\nhttp://localhost:8080/unsubscribe?token=abcdefgh")
	require.Len(t, sent(), 1)
	stored := e.overview().Open[0].Mails[0]
	for _, secret := range []string{token, share, "abcdefgh"} {
		assert.NotContains(t, sent()[0], secret)
		assert.NotContains(t, stored.Text+stored.Quoted, secret)
	}
	assert.Contains(t, stored.Text, "I'll be there")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// Mail that a stranger, a list or a forger sent is not for the model.
	e.reply(anna, "stranger@example.org", "I'll be there!")
	e.reply(anna, "anna@example.com", "I'll be there!", "List-Id: <x.example.org>")
	e.reply(anna, "anna@example.com", "I'll be there!", "Authentication-Results: mx.example.com; dmarc=fail")
	e.reply(anna, "anna@example.com", strings.Repeat("I'll be there! ", 600))
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"emailReplies": false})
	e.reply(anna, "anna@example.com", "I'll be there!")
	assert.Len(t, sent(), 1)
}

func TestSuggestionsOnTheWaitlistAndAboutChildren(t *testing.T) {
	settings := on()
	settings["childCountEnabled"] = true
	e := setupReplies(t, settings, nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	set := func(query string) {
		_, err := e.db.ExecContext(context.Background(), query)
		require.NoError(t, err)
	}
	set("UPDATE attendees SET rsvp_status = 'waitlisted', updated_at = '2026-01-01T00:00:00Z'")
	e.reply(anna, "anna@example.com", "Yes, I'll be there!")
	card := e.overview().Open[0]
	assert.Nil(t, card.Suggestion)
	assert.False(t, card.Clear)
	assert.Contains(t, card.Reasons, "waitlist")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	set("UPDATE attendees SET rsvp_status = 'attending', plus_ones = 2, children = 0, updated_at = '2026-01-01T00:00:00Z'")
	e.reply(anna, "anna@example.com", "Yes, 2 adults and 1 child")
	card = e.overview().Open[0]
	require.NotNil(t, card.Suggestion)
	assert.EqualValues(t, 1, card.Suggestion["children"])
	assert.False(t, card.Clear, "it changes the number of children")
}

// Reading a reply and removing its guest take their locks in the same order.
func TestAGuestCanBeRemovedWhileAReplyIsRead(t *testing.T) {
	e := setupReplies(t, on(), nil)
	for n := range 10 {
		address := string(rune('a'+n)) + "@example.com"
		guest := e.invite("Anna Berg", address)
		var id string
		require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT id FROM attendees WHERE email = ?", address).Scan(&id))
		var both sync.WaitGroup
		both.Go(func() { e.reply(guest, address, "Yes, there will be 2 of us") })
		both.Go(func() {
			time.Sleep(time.Duration(n) * 4 * time.Millisecond)
			w := authedJSON(t, e.srv.http.Handler, e.session, http.MethodDelete, "/api/v1/rsvp/event/"+e.ev.ID+"/"+id, nil)
			assert.Less(t, w.Code, 300, w.Body.String())
		})
		both.Wait()
	}
	assert.NotContains(t, e.log.String(), "deadlock")
}

// The host can enter what the guest wrote, also when a required question about
// somebody else is still open.
func TestAcceptWithoutEveryAnswerOfAPerson(t *testing.T) {
	settings := on()
	settings["namedGuestsEnabled"] = true
	e := setupReplies(t, settings, nil)
	ids := map[string]string{}
	for _, label := range []string{"Meal", "Bus"} {
		var made struct{ Data struct{ ID string } }
		require.NoError(t, json.Unmarshal([]byte(e.call(t, http.MethodPost, "/api/v1/events/"+e.ev.ID+"/questions",
			map[string]any{"label": label, "type": "text", "required": true, "perPerson": true})), &made))
		ids[label] = made.Data.ID
	}
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "Ben and I will be there! Ben takes the pasta")
	w := e.accept(0, func(form map[string]any) {
		form["rsvpStatus"] = "attending"
		form["people"] = []any{map[string]any{"name": "Anna Berg"}, map[string]any{"name": "Ben", "answers": map[string]string{ids["Meal"]: "pasta"}}}
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "pasta")
}
