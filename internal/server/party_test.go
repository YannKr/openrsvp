package server

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type partyMember struct {
	ID           string            `json:"id,omitempty"`
	Name         string            `json:"name"`
	Child        bool              `json:"child"`
	DietaryNotes string            `json:"dietaryNotes"`
	Answers      map[string]string `json:"answers"`
}

type partyReply struct {
	ID        string
	RSVPToken string
	PlusOnes  int
	Children  int
	People    []partyMember
}

func (h host) get(path string) string {
	h.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
	req.Header.Set("Authorization", "Bearer "+h.token)
	rr := httptest.NewRecorder()
	h.srv.http.Handler.ServeHTTP(rr, req)
	require.Equal(h.t, http.StatusOK, rr.Code, rr.Body.String())
	return rr.Body.String()
}

func (h host) csv(path string) [][]string {
	h.t.Helper()
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(h.get(path), "\ufeff"))).ReadAll()
	require.NoError(h.t, err)
	return rows
}

// The whole way of a named party: the questions, the reply, the lists and files
// the host gets, and its end.
func TestNamedPartyFromReplyToPurge(t *testing.T) {
	alice, _ := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	event := "/events/" + id
	var ev struct{ ShareToken string }
	alice.json(http.MethodPut, event, map[string]any{"childCountEnabled": true, "namedGuestsEnabled": true, "showGuestList": true}, nil)
	alice.json(http.MethodPost, event+"/publish", nil, &ev)

	var meal, song struct {
		ID        string
		PerPerson bool
	}
	alice.json(http.MethodPost, event+"/questions", map[string]any{"label": "Meal", "type": "select", "options": []string{"Fish", "Pasta"}, "required": true, "perPerson": true}, &meal)
	alice.json(http.MethodPost, event+"/questions", map[string]any{"label": "Song", "type": "text"}, &song)
	require.True(t, meal.PerPerson)
	require.False(t, song.PerPerson)

	send := map[string]any{
		"name": "Anna", "email": "anna@example.com", "rsvpStatus": "attending", "dietaryNotes": "no fish",
		"answers": map[string]string{meal.ID: "Pasta", song.ID: "Waterloo"},
		"people": []partyMember{
			{}, {Name: "=Ben", DietaryNotes: "nuts", Answers: map[string]string{meal.ID: "Soup"}}, {Name: "Tom", Child: true, Answers: map[string]string{meal.ID: "Pasta", song.ID: "ignored"}},
		},
	}
	refuse := func(want string) {
		t.Helper()
		raw, err := json.Marshal(send)
		require.NoError(t, err)
		rr := doJSON(alice.srv.http.Handler, http.MethodPost, "/api/v1/rsvp/public/"+ev.ShareToken, raw)
		assert.Equal(t, http.StatusBadRequest, rr.Code)
		assert.Contains(t, rr.Body.String(), want)
	}
	refuse("invalid option")
	send["people"].([]partyMember)[1].Answers = map[string]string{meal.ID: " "}
	refuse("answer required for question: Meal")
	send["people"].([]partyMember)[1].Answers = map[string]string{meal.ID: "Fish"}
	var anna partyReply
	alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, send, &anna)

	// Another client knows only the number.
	alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{"name": "Olga", "email": "olga@example.com", "rsvpStatus": "maybe", "plusOnes": 1}, nil)

	// The guest renames Tom and does not send the answers again.
	require.Len(t, anna.People, 3)
	anna.People[2].Name, anna.People[2].Answers = "Thomas", nil
	alice.json(http.MethodPatch, "/rsvp/public/token/"+anna.RSVPToken, map[string]any{"people": anna.People}, nil)
	var page struct{ Attendee partyReply }
	alice.json(http.MethodGet, "/rsvp/public/token/"+anna.RSVPToken, nil, &page)
	assert.Equal(t, 2, page.Attendee.PlusOnes)
	assert.Equal(t, 1, page.Attendee.Children)
	assert.Equal(t, map[string]string{meal.ID: "Pasta"}, page.Attendee.People[2].Answers)
	require.Equal(t, "Thomas", page.Attendee.People[2].Name)

	public := alice.get("/rsvp/public/" + ev.ShareToken)
	assert.Contains(t, public, "Anna")
	assert.NotContains(t, public, "Thomas")
	assert.NotContains(t, public, "nuts")

	date := time.Now().UTC().Format("2006-01-02")
	people := alice.csv("/rsvp/event/" + id + "/export?rows=people")
	for _, row := range people[1:] {
		assert.True(t, strings.HasPrefix(row[6], date), row[6])
		row[6] = ""
	}
	assert.ElementsMatch(t, [][]string{
		{"Name", "Party", "RSVP Status", "Dietary Notes", "Email", "Phone", "RSVP Date", "Adult or Child", "Meal", "Song"},
		{"Anna", "Anna", "attending", "no fish", "anna@example.com", "", "", "Adult", "Pasta", "Waterloo"},
		{"'=Ben", "Anna", "attending", "nuts", "", "", "", "Adult", "Fish", ""},
		{"Thomas", "Anna", "attending", "", "", "", "", "Child", "Pasta", ""},
		{"Olga", "Olga", "maybe", "", "olga@example.com", "", "", "Adult", "", ""},
		{"Guest of Olga", "Olga", "maybe", "", "", "", "", "Adult", "", ""},
	}, people)
	parties := alice.csv("/rsvp/event/" + id + "/export?status=attending")
	assert.Equal(t, []string{"Name", "Email", "Phone", "RSVP Status", "Dietary Notes", "Plus Ones", "RSVP Date", "Adults", "Children", "Others in Party", "Meal", "Song"}, parties[0])
	assert.Equal(t, "'=Ben (nuts, Meal: Fish), Thomas (child, Meal: Pasta)", parties[1][9])

	account := alice.get("/auth/me/export")
	assert.Contains(t, account, "Thomas")
	assert.Contains(t, account, "Waterloo")

	assert.Equal(t, 3, alice.count("SELECT COUNT(*) FROM party_people"))
	alice.expire(id)
	alice.cleanup()
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM events"))
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM party_people"))
}

// refused sends body as a guest and expects an error that contains want.
func (h host) refused(method, path string, body any, want string) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(h.t, err)
	rr := doJSON(h.srv.http.Handler, method, "/api/v1"+path, raw)
	assert.Equal(h.t, http.StatusBadRequest, rr.Code, rr.Body.String())
	assert.Contains(h.t, rr.Body.String(), want)
}

// Everybody who comes answers what is required, but guests who replied before
// the question was there, or with a client that does not know it, are not stuck.
func TestRequiredQuestionForEachPerson(t *testing.T) {
	alice, _ := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	event := "/events/" + id
	var ev struct{ ShareToken string }
	alice.json(http.MethodPut, event, map[string]any{"namedGuestsEnabled": true}, nil)
	alice.json(http.MethodPost, event+"/publish", nil, &ev)
	submit := "/rsvp/public/" + ev.ShareToken

	var old, numbers partyReply
	alice.json(http.MethodPost, submit, map[string]any{"name": "Old", "email": "old@example.com", "rsvpStatus": "attending", "people": []partyMember{{}, {Name: "Ben"}}}, &old)
	alice.json(http.MethodPost, submit, map[string]any{"name": "Number", "email": "number@example.com", "rsvpStatus": "attending", "plusOnes": 1}, &numbers)

	var drinks, song struct{ ID string }
	alice.json(http.MethodPost, event+"/questions", map[string]any{"label": "Drinks", "type": "checkbox", "options": []string{"Wine", "Water"}, "required": true, "perPerson": true}, &drinks)
	alice.json(http.MethodPost, event+"/questions", map[string]any{"label": "Song", "type": "text"}, &song)
	type answers = map[string]string
	water, none := answers{drinks.ID: `["Water"]`}, answers{drinks.ID: "[]"}
	const missing = "answer required for question: Drinks"
	rsvp := func(email, status string, own any, people ...partyMember) map[string]any {
		return map[string]any{"name": "Anna", "email": email + "@example.com", "rsvpStatus": status, "answers": own, "people": people}
	}

	for _, own := range []answers{none, {song.ID: "Waterloo"}} {
		alice.refused(http.MethodPost, submit, rsvp("anna", "attending", own), missing)
	}
	for _, other := range []answers{{}, none} {
		alice.refused(http.MethodPost, submit, rsvp("anna", "attending", water, partyMember{}, partyMember{Name: "Tom", Answers: other}), missing)
	}
	alice.refused(http.MethodPost, submit, rsvp("anna", "maybe", answers{}), missing)
	alice.json(http.MethodPost, submit, rsvp("declined", "declined", answers{song.ID: "Waterloo"}), nil)
	alice.json(http.MethodPost, submit, map[string]any{"name": "Client", "email": "client@example.com", "rsvpStatus": "attending", "plusOnes": 2}, nil)
	var anna partyReply
	alice.json(http.MethodPost, submit, rsvp("anna", "attending", water, partyMember{}, partyMember{Name: "Tom", Answers: answers{drinks.ID: `["Wine","Water"]`}}), &anna)
	manage := "/rsvp/public/token/" + anna.RSVPToken

	// A part of the answers does not lose the others, nor asks for them again.
	alice.json(http.MethodPatch, manage, map[string]any{"answers": answers{song.ID: "Waterloo"}}, nil)
	alice.refused(http.MethodPatch, manage, map[string]any{"answers": none}, missing)
	tom := anna.People[1]
	tom.Answers = none
	alice.refused(http.MethodPatch, manage, map[string]any{"people": []partyMember{anna.People[0], tom}}, missing)

	// The first reply to an invitation answers for everybody.
	attendee := "/rsvp/event/" + id + "/" + numbers.ID
	alice.json(http.MethodPatch, attendee, map[string]any{"rsvpStatus": "pending"}, nil)
	alice.refused(http.MethodPatch, "/rsvp/public/token/"+numbers.RSVPToken, map[string]any{"rsvpStatus": "attending", "answers": water, "people": []partyMember{{}, {Answers: none}}}, missing)
	alice.json(http.MethodPatch, attendee, map[string]any{"rsvpStatus": "attending"}, nil)

	// What was missing before may stay so, but not for somebody who joins.
	for _, guest := range []partyReply{old, numbers} {
		manage := "/rsvp/public/token/" + guest.RSVPToken
		party := append([]partyMember{}, guest.People...)
		if len(party) == 0 {
			party = make([]partyMember, 2)
		}
		party[1].Answers = none
		alice.json(http.MethodPatch, manage, map[string]any{"dietaryNotes": "vegan"}, nil)
		alice.refused(http.MethodPatch, manage, map[string]any{"answers": answers{}, "people": party}, missing)
		alice.refused(http.MethodPatch, manage, map[string]any{"answers": water, "people": append(party, partyMember{Name: "Eva", Answers: none})}, missing)
		var changed partyReply
		alice.json(http.MethodPatch, manage, map[string]any{"answers": water, "people": party}, &changed)
		assert.Equal(t, 1, changed.PlusOnes)
		alice.json(http.MethodPatch, manage, map[string]any{"rsvpStatus": "declined", "answers": none, "people": append(party, partyMember{Answers: none})}, &changed)
		assert.Zero(t, changed.PlusOnes)
	}

	// Without the names it is a question like any other: one answer for a party.
	alice.json(http.MethodPut, event, map[string]any{"namedGuestsEnabled": false}, nil)
	alice.refused(http.MethodPost, submit, rsvp("single", "attending", answers{}), missing)
	alice.json(http.MethodPost, submit, rsvp("single", "attending", water), nil)
	eva := []partyMember{anna.People[0], anna.People[1], {Name: "Eva", Answers: answers{}}}
	alice.json(http.MethodPatch, manage, map[string]any{"people": eva}, nil)

	parties := alice.csv("/rsvp/event/" + id + "/export")
	for _, row := range parties[1:] {
		if row[1] == "anna@example.com" {
			assert.Equal(t, "Tom (Drinks: Wine and Water), Eva", row[7])
		}
	}
}

// An option that the host removed must not hold the guests who chose it.
func TestStoredAnswerStaysAfterItsOptionIsGone(t *testing.T) {
	alice, _ := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	event := "/events/" + id
	var ev struct{ ShareToken string }
	alice.json(http.MethodPost, event+"/publish", nil, &ev)
	var meal struct{ ID string }
	alice.json(http.MethodPost, event+"/questions", map[string]any{"label": "Meal", "type": "select", "options": []string{"Fish", "Pasta"}, "required": true}, &meal)
	fish := map[string]string{meal.ID: "Fish"}
	var anna partyReply
	alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{"name": "Anna", "email": "anna@example.com", "rsvpStatus": "attending", "answers": fish}, &anna)
	alice.json(http.MethodPut, event+"/questions/"+meal.ID, map[string]any{"options": []string{"Soup", "Pasta"}}, nil)

	alice.refused(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{"name": "Olga", "email": "olga@example.com", "rsvpStatus": "attending", "answers": fish}, "invalid option")
	alice.json(http.MethodPatch, "/rsvp/public/token/"+anna.RSVPToken, map[string]any{"rsvpStatus": "declined", "answers": fish}, nil)
}

func TestOrganizerEmailNamesTheMeals(t *testing.T) {
	e := setupDelivery(t, time.Now().AddDate(0, 1, 0))
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"namedGuestsEnabled": true})
	var meal struct{ Data struct{ ID string } }
	require.NoError(t, json.Unmarshal([]byte(e.call(t, http.MethodPost, "/api/v1/events/"+e.ev.ID+"/questions",
		map[string]any{"label": "Which meal?", "type": "text", "perPerson": true})), &meal))
	e.call(t, http.MethodPost, "/api/v1/rsvp/public/"+e.ev.ShareToken, map[string]any{
		"name": "Anna", "email": "anna@example.com", "rsvpStatus": "attending",
		"people": []partyMember{{}, {Name: "Tom", Answers: map[string]string{meal.Data.ID: "Pasta"}}},
	})
	for _, m := range e.mail.waitFor(t, 2) {
		if strings.Contains(m, "To: host@example.com") {
			assert.Contains(t, m, "2 people, with Tom (Which meal? Pasta)")
			return
		}
	}
	t.Fatal("no email to the organizer")
}

func TestDeletedAccountTakesThePeopleAlong(t *testing.T) {
	alice, bob := newHosts(t)
	for _, h := range []host{alice, bob} {
		id := h.createEvent(time.Now().Add(100 * 24 * time.Hour))
		var ev struct{ ShareToken string }
		h.json(http.MethodPut, "/events/"+id, map[string]any{"namedGuestsEnabled": true}, nil)
		h.json(http.MethodPost, "/events/"+id+"/publish", nil, &ev)
		h.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, map[string]any{
			"name": "Anna", "email": "anna@example.com", "rsvpStatus": "attending", "people": []partyMember{{}, {Name: "Ben"}},
		}, nil)
	}
	assert.NotContains(t, alice.get("/auth/me/export"), bobsPeople(bob))
	alice.json(http.MethodDelete, "/auth/me", nil, nil)
	assert.Equal(t, 2, bob.count("SELECT COUNT(*) FROM party_people"))
}

// bobsPeople returns the ID of one of the people at the event of h.
func bobsPeople(h host) string {
	var export struct{ People []struct{ ID string } }
	require.NoError(h.t, json.Unmarshal([]byte(h.get("/auth/me/export")), &export))
	require.Len(h.t, export.People, 2)
	return export.People[0].ID
}
