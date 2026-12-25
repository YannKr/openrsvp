package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type signupList struct {
	ID, Title string
	Version   int
	Items     []struct {
		ID, Name, Time      string
		Needed, Taken, Left int
		SignUps             []struct{ AttendeeID, Name, Note string }
		Mine                *struct{ Quantity int }
		Others              []struct{ Name string }
	}
}

// Sign-up lists through their life: made by the host, filled by guests with
// their personal links, copied without people, and gone with the event.
func TestSignupListsFromStartToPurge(t *testing.T) {
	alice, bob := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	var ev struct{ ShareToken string }
	alice.json(http.MethodPost, "/events/"+id+"/publish", nil, &ev)
	reply := func(name, status string) (a partyReply) {
		alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{"name": name, "email": strings.TrimPrefix(name, "=") + "@example.com", "rsvpStatus": status}, &a)
		return a
	}
	anna, ben := reply("=Anna", "attending"), reply("Ben", "attending")
	own := func(a partyReply) string { return alice.get("/rsvp/public/token/" + a.RSVPToken) }

	// Nothing shows before there is a list.
	assert.NotContains(t, strings.ToLower(own(anna)+alice.get("/rsvp/public/"+ev.ShareToken)), "signup")

	path := "/signup-lists/event/" + id
	list := map[string]any{"title": "What to bring", "items": []map[string]any{
		{"name": "Salad", "needed": 2}, {"name": "Setup", "needed": 3, "startsAt": "09:00", "endsAt": "10:00"},
	}}
	var lists []signupList
	alice.json(http.MethodPost, path, list, &lists)
	alice.json(http.MethodPost, path, map[string]any{"title": "Helpers", "items": []map[string]any{{"name": "Tickets", "needed": 1}}}, &lists)
	require.Len(t, lists, 2)
	salad := lists[0].Items[0].ID

	// Only the hosts of the event get in.
	assert.Equal(t, http.StatusUnauthorized, doJSON(alice.srv.http.Handler, http.MethodGet, "/api/v1"+path, nil).Code)
	for _, call := range [][2]string{
		{http.MethodGet, path}, {http.MethodPost, path}, {http.MethodPut, path + "/order"}, {http.MethodGet, path + "/export"},
		{http.MethodPut, path + "/lists/" + lists[0].ID}, {http.MethodDelete, path + "/lists/" + lists[0].ID},
		{http.MethodPut, path + "/items/" + salad + "/guests/" + anna.ID}, {http.MethodDelete, path + "/items/" + salad + "/guests/" + anna.ID},
	} {
		rr := authedJSON(t, bob.srv.http.Handler, bob.token, call[0], "/api/v1"+call[1], list)
		assert.Equal(t, http.StatusNotFound, rr.Code, call)
	}

	// Guests take their places without signing in, and without a CSRF token.
	guest := func(method string, a partyReply, body string) (int, string) {
		rr := doJSON(alice.srv.http.Handler, method, "/api/v1/signup-lists/public/"+a.RSVPToken+"/items/"+salad, []byte(body))
		return rr.Code, rr.Body.String()
	}
	code, body := guest(http.MethodPut, anna, `{"quantity":2,"note":"potato, no nuts"}`)
	assert.Equal(t, http.StatusOK, code, body)
	code, body = guest(http.MethodPut, ben, `{"quantity":1}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "Sorry, all places for “Salad” are taken.")
	code, _ = guest(http.MethodPut, partyReply{RSVPToken: "nope"}, `{"quantity":1}`)
	assert.Equal(t, http.StatusNotFound, code)

	// Ben sees that nothing is left, but not who has it unless the host shows the
	// guest list. The note is for the host.
	assert.Contains(t, own(ben), `"left":0`)
	assert.NotContains(t, own(ben), "Anna")
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"showGuestList": true}, nil)
	assert.Contains(t, own(ben), `"others":[{"name":"=Anna","quantity":2}]`)
	assert.NotContains(t, own(ben), "potato")
	assert.NotContains(t, own(ben), anna.ID)
	assert.Contains(t, alice.get("/rsvp/public/"+ev.ShareToken), `"hasSignupLists":true`)
	assert.NotContains(t, alice.get("/rsvp/public/"+ev.ShareToken), "Salad")

	assert.Equal(t, [][]string{
		{"List", "Item", "Details", "Time", "Name", "Quantity", "Note"},
		{"What to bring", "Salad", "", "", "'=Anna", "2", "potato, no nuts"},
		{"What to bring", "Setup", "", "9:00 – 10:00 AM", "(still open)", "3", ""},
		{"Helpers", "Tickets", "", "", "(still open)", "1", ""},
	}, alice.csv(path+"/export"))
	export := alice.get("/auth/me/export")
	for _, want := range []string{`"signupLists":[{`, `"signupItems":[{`, `"signups":[{`, "potato, no nuts"} {
		assert.Contains(t, export, want)
	}

	// The copy has the lists, in their order, and nobody on them.
	alice.json(http.MethodPut, path+"/order", map[string]any{"lists": []string{lists[1].ID, lists[0].ID}}, &lists)
	assert.Equal(t, "Helpers", lists[0].Title)
	var copied []signupList
	alice.json(http.MethodGet, "/signup-lists/event/"+alice.duplicate(id), nil, &copied)
	require.Len(t, copied, 2)
	assert.Equal(t, []string{"Helpers", "What to bring"}, []string{copied[0].Title, copied[1].Title})
	assert.Equal(t, "9:00 – 10:00 AM", copied[1].Items[1].Time)
	assert.Zero(t, copied[1].Items[0].Taken)
	assert.Equal(t, 1, alice.count("SELECT COUNT(*) FROM signups"))

	// Anna cannot come. Her places are free, and the lists leave her page.
	alice.json(http.MethodPatch, "/rsvp/public/token/"+anna.RSVPToken, map[string]any{"rsvpStatus": "declined"}, nil)
	assert.NotContains(t, own(anna), "Salad")
	code, body = guest(http.MethodPut, anna, `{"quantity":1}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "Only guests who are coming can sign up.")
	code, body = guest(http.MethodPut, ben, `{"quantity":2}`)
	assert.Equal(t, http.StatusOK, code, body)

	// The host takes Ben off and puts him on for one.
	entry := path + "/items/" + salad + "/guests/" + ben.ID
	alice.json(http.MethodDelete, entry, nil, &lists)
	assert.Zero(t, lists[1].Items[0].Taken)
	alice.json(http.MethodPut, entry, map[string]any{"quantity": 1}, &lists)
	assert.Equal(t, 1, lists[1].Items[0].Taken)

	// Removed by the host.
	alice.json(http.MethodDelete, "/rsvp/event/"+id+"/"+ben.ID, nil, nil)
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM signups"))

	carl := reply("Carl", "attending")
	_, _ = guest(http.MethodPut, carl, `{"quantity":1}`)
	alice.json(http.MethodPost, "/events/"+id+"/cancel", map[string]any{}, nil)
	assert.NotContains(t, own(carl), "Salad")
	code, body = guest(http.MethodPut, carl, `{"quantity":2}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "closed")

	require.Equal(t, 4, alice.count("SELECT COUNT(*) FROM signup_lists"))
	alice.expire(id)
	alice.cleanup()
	assert.Equal(t, 2, alice.count("SELECT COUNT(*) FROM signup_lists"))
	assert.Equal(t, 3, alice.count("SELECT COUNT(*) FROM signup_items"))
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM signups"))
	alice.json(http.MethodDelete, "/auth/me", map[string]any{"confirm": "alice@example.com", "email": "alice@example.com"}, nil)
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM signup_lists")+alice.count("SELECT COUNT(*) FROM signup_items"))
}

func TestReminderNamesTheSignUps(t *testing.T) {
	e := setupDelivery(t, time.Now().AddDate(0, 0, 30))
	lists := "/api/v1/signup-lists/event/" + e.ev.ID
	e.call(t, http.MethodPost, lists, map[string]any{"title": "Helping hands", "items": []map[string]any{{"name": "Setup & tables", "needed": 3, "startsAt": "09:00", "endsAt": "10:00"}}})
	for _, name := range []string{"ana", "bea"} {
		e.call(t, http.MethodPost, "/api/v1/rsvp/public/"+e.ev.ShareToken, map[string]any{"name": name, "email": name + "@example.com", "rsvpStatus": "attending"})
	}
	var ana, item string
	ctx := context.Background()
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT id FROM attendees WHERE name = 'ana'").Scan(&ana))
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT id FROM signup_items").Scan(&item))
	e.call(t, http.MethodPut, lists+"/items/"+item+"/guests/"+ana, map[string]any{"quantity": 2, "note": "with Tom"})

	e.mail.waitFor(t, 4)
	_, err := e.db.ExecContext(ctx, "UPDATE reminders SET remind_at = ? WHERE id = (SELECT MIN(id) FROM reminders)", time.Now().UTC().Add(-time.Minute).Format(time.RFC3339))
	require.NoError(t, err)
	require.NoError(t, e.srv.scheduler.RunNow(ctx, "reminder"))
	for _, m := range e.mail.waitFor(t, 6)[4:] {
		assert.Contains(t, m, "Event Reminder")
		assert.Equal(t, strings.Contains(m, "To: ana@"), strings.Contains(strings.ToLower(m), "you signed up for"), m)
		if strings.Contains(m, "To: ana@") {
			assert.Contains(t, m, "Tom)")
			assert.Contains(t, m, "10:00 AM")
		}
	}
}

// The hours of the tasks move with the party, and the reminder tells the new
// ones.
func TestTasksMoveWithTheEvent(t *testing.T) {
	e := setupDelivery(t, time.Date(2035, 2, 10, 18, 0, 0, 0, time.UTC)) // 10 AM in Los Angeles
	lists := "/api/v1/signup-lists/event/" + e.ev.ID
	e.call(t, http.MethodPost, lists, map[string]any{"title": "Helping hands", "items": []map[string]any{
		{"name": "Set up", "needed": 3, "startsAt": "09:00", "endsAt": "10:00"}, {"name": "Night watch", "needed": 1, "startsAt": "22:00", "endsAt": "23:00"},
	}})
	assert.NotContains(t, e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"eventDate": "2035-02-11T18:00:00Z", "title": "New"}), "movedTasks")
	assert.Contains(t, e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"eventDate": "2035-02-10T22:00:00Z"}),
		`"movedTasks":{"minutes":240,"moved":1,"check":["Night watch"]}`)
	body := e.call(t, http.MethodGet, lists, nil)
	assert.Contains(t, body, "1:00 – 2:00 PM")
	assert.Contains(t, body, "10:00 – 11:00 PM")
	assert.NotContains(t, e.call(t, http.MethodGet, "/api/v1/events/"+e.ev.ID, nil), "movedTasks")
}

// After the end or without a reply that says so, a guest changes nothing and
// sees no lists.
func TestGuestCannotWithdrawWhenItIsOver(t *testing.T) {
	alice, _ := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	var ev struct{ ShareToken string }
	alice.json(http.MethodPost, "/events/"+id+"/publish", nil, &ev)
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"showGuestList": true}, nil)
	reply := func(name string) (a partyReply) {
		alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{"name": name, "email": name + "@example.com", "rsvpStatus": "attending"}, &a)
		return a
	}
	anna, ben := reply("Anna"), reply("Ben")
	var lists []signupList
	alice.json(http.MethodPost, "/signup-lists/event/"+id, map[string]any{"title": "What to bring", "items": []map[string]any{{"name": "Salad", "needed": 3}}}, &lists)
	call := func(method string, a partyReply, body string) (int, string) {
		rr := doJSON(alice.srv.http.Handler, method, "/api/v1/signup-lists/public/"+a.RSVPToken+"/items/"+lists[0].Items[0].ID, []byte(body))
		return rr.Code, rr.Body.String()
	}
	code, body := call(http.MethodPut, anna, `{"quantity":1}`)
	require.Equal(t, http.StatusOK, code, body)

	// The host took Ben off, and his page does not know it.
	code, body = call(http.MethodPut, ben, `{"quantity":1,"change":true}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, body, "You are no longer signed up for “Salad”.")

	// The RSVP deadline does not close the lists.
	alice.exec("UPDATE events SET rsvp_deadline = '2020-01-01T00:00:00Z' WHERE id = ?", id)
	code, body = call(http.MethodPut, ben, `{"quantity":1}`)
	assert.Equal(t, http.StatusOK, code, body)
	alice.exec("UPDATE events SET rsvp_deadline = NULL WHERE id = ?", id)

	alice.json(http.MethodPatch, "/rsvp/public/token/"+ben.RSVPToken, map[string]any{"rsvpStatus": "declined"}, nil)
	code, body = call(http.MethodDelete, ben, "")
	assert.Equal(t, http.StatusConflict, code)
	assert.NotContains(t, body, "Anna")

	for _, over := range []string{"status = 'cancelled'", "status = 'archived'", "status = 'published', event_date = '2020-01-01T00:00:00Z'"} {
		alice.exec("UPDATE events SET "+over+" WHERE id = ?", id)
		code, body = call(http.MethodDelete, anna, "")
		assert.Equal(t, http.StatusConflict, code, over)
		assert.NotContains(t, body, "Salad", over)
	}
	assert.Equal(t, 1, alice.count("SELECT COUNT(*) FROM signups"))
}

// PostgreSQL cannot store the character NUL.
func TestNULInTexts(t *testing.T) {
	alice, _ := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	path := "/signup-lists/event/" + id
	var lists []signupList
	alice.json(http.MethodPost, path, map[string]any{"title": "Fo\x00od", "items": []map[string]any{{"name": "Sal\x00ad", "note": "\x00", "needed": 3}}}, &lists)
	assert.Equal(t, "Food", lists[0].Title)
	assert.Equal(t, "Salad", lists[0].Items[0].Name)
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"title": "Par\x00ty", "description": "\x00"}, nil)
	assert.Contains(t, alice.get("/events/"+id), `"title":"Party"`)
}
