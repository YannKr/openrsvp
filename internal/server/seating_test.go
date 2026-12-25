package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type seatingState struct {
	Plan struct {
		Tables []map[string]any
		Places map[string]struct {
			Table string
			Fixed bool
		}
		Needs map[string]any
	}
	Version int
	Guests  []struct {
		ID, Name, PartyName, Status string
		Answers                     map[string]string
		Replied                     bool
	}
	Questions []struct {
		ID, Label string
		PerPerson bool
	}
	Issues []struct{ Kind, Text string }
}

func (s seatingState) id(t *testing.T, name string) string {
	t.Helper()
	for _, g := range s.Guests {
		if g.Name == name {
			return g.ID
		}
	}
	t.Fatalf("no guest %s", name)
	return ""
}

// A seating plan through its life: made from numbers alone, kept while guests
// give names and cancel, for the hosts only, and gone with the event.
func TestSeatingPlanFollowsTheGuests(t *testing.T) {
	alice, bob := newHosts(t)
	id := alice.createEvent(time.Now().Add(100 * 24 * time.Hour))
	var ev struct{ ShareToken string }
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"childCountEnabled": true, "namedGuestsEnabled": true}, nil)
	alice.json(http.MethodPost, "/events/"+id+"/publish", nil, &ev)
	var meal struct{ ID string }
	alice.json(http.MethodPost, "/events/"+id+"/questions", map[string]any{"label": "Extras", "type": "checkbox", "options": []string{"Cake", "Tea"}, "perPerson": true}, &meal)
	reply := func(name string, more map[string]any) (a partyReply) {
		body := map[string]any{"name": name, "email": name + "@example.com", "rsvpStatus": "attending"}
		for k, v := range more {
			body[k] = v
		}
		alice.json(http.MethodPost, "/rsvp/public/"+ev.ShareToken, body, &a)
		return a
	}
	anna := reply("Anna", map[string]any{"plusOnes": 2, "answers": map[string]string{meal.ID: `["Cake","Tea"]`}})
	olga := reply("Olga", nil)

	var allergies struct{ ID string }
	alice.json(http.MethodPost, "/events/"+id+"/questions", map[string]any{"label": "Any allergies?", "type": "text"}, &allergies)
	alice.json(http.MethodPatch, "/rsvp/public/token/"+anna.RSVPToken, map[string]any{"answers": map[string]string{allergies.ID: "nuts"}}, nil)

	path := "/seating/event/" + id
	var state seatingState
	alice.json(http.MethodGet, path, nil, &state)
	assert.Zero(t, state.Version)
	require.Len(t, state.Guests, 4)
	// A question for the whole party is with the one who answered it.
	require.Len(t, state.Questions, 2)
	assert.True(t, state.Questions[0].PerPerson)
	assert.False(t, state.Questions[1].PerPerson)
	for _, g := range state.Guests {
		assert.Equal(t, map[bool]string{true: "nuts"}[g.Name == "Anna"], g.Answers[allergies.ID])
		assert.Equal(t, g.Name == g.PartyName, g.Replied)
	}
	for _, g := range state.Guests {
		assert.Equal(t, map[bool]string{true: "Cake, Tea"}[g.Name == "Anna"], g.Answers[meal.ID])
	}

	plan := map[string]any{
		"tables": []map[string]any{{"id": "a", "name": "One", "shape": "round", "seats": 3}, {"id": "b", "name": "Two", "shape": "long", "seats": 4}},
		"places": map[string]any{}, "needs": map[string]any{state.id(t, "Olga"): map[string]any{"front": true}},
	}
	var suggestion struct {
		Places map[string]any
		Moves  []any
	}
	alice.json(http.MethodPost, path+"/suggest", map[string]any{"plan": plan}, &suggestion)
	assert.Len(t, suggestion.Places, 4)
	plan["places"] = suggestion.Places
	var saved struct {
		Version int
		Issues  []struct{ Kind string }
	}
	alice.json(http.MethodPut, path, map[string]any{"plan": plan, "version": 0}, &saved)
	assert.Equal(t, 1, saved.Version)
	assert.Len(t, saved.Issues, 1)

	// A co-host who has not seen this version cannot overwrite it.
	for _, version := range []int{0, 7} {
		rr := authedJSON(t, alice.srv.http.Handler, alice.token, http.MethodPut, "/api/v1"+path, map[string]any{"plan": plan, "version": version})
		assert.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rr := authedJSON(t, bob.srv.http.Handler, bob.token, method, "/api/v1"+path, map[string]any{"plan": plan, "version": 1})
		assert.Equal(t, http.StatusNotFound, rr.Code, method)
	}

	// The others in the party get names, and keep their places. Olga cancels.
	alice.json(http.MethodPatch, "/rsvp/public/token/"+anna.RSVPToken, map[string]any{"people": []partyMember{{}, {Name: "=Ben", DietaryNotes: "nuts"}, {Name: "Tom", Child: true}}}, nil)
	alice.json(http.MethodPatch, "/rsvp/public/token/"+olga.RSVPToken, map[string]any{"rsvpStatus": "declined"}, nil)
	state = seatingState{}
	alice.json(http.MethodGet, path, nil, &state)
	table := state.Plan.Places[state.id(t, "Anna")].Table
	assert.NotEmpty(t, table)
	assert.Equal(t, table, state.Plan.Places[state.id(t, "=Ben")].Table)
	assert.Equal(t, table, state.Plan.Places[state.id(t, "Tom")].Table)
	assert.NotContains(t, state.Plan.Places, state.id(t, "Olga"))
	assert.Len(t, state.Plan.Needs, 1, "she may come after all")
	assert.Empty(t, state.Issues)

	// Without the names, each party answers once, also what is meant for each
	// person.
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"namedGuestsEnabled": false}, nil)
	state = seatingState{}
	alice.json(http.MethodGet, path, nil, &state)
	assert.False(t, state.Questions[0].PerPerson)
	alice.json(http.MethodPut, "/events/"+id, map[string]any{"namedGuestsEnabled": true}, nil)

	name := map[string]string{"a": "One", "b": "Two"}[table]
	assert.Equal(t, [][]string{
		{"Table", "Name", "Party", "Adult or Child", "Dietary Notes", "Extras", "Any allergies? (for the party)"},
		{name, "'=Ben", "Anna", "Adult", "nuts", "", ""},
		{name, "Anna", "Anna", "Adult", "", "Cake, Tea", "nuts"},
		{name, "Tom", "Anna", "Child", "", "", ""},
	}, alice.csv(path+"/export"))
	assert.Contains(t, alice.get("/auth/me/export"), `"seatingPlans":[{`)

	assert.Equal(t, 1, alice.count("SELECT COUNT(*) FROM seating_plans"))
	alice.expire(id)
	alice.cleanup()
	assert.Zero(t, alice.count("SELECT COUNT(*) FROM seating_plans"))
}
