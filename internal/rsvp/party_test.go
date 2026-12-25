package rsvp

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/event"
)

// setupParties returns a service and a published event with both options about
// the people in a party on, changed by configure.
func setupParties(t *testing.T, configure func(*event.CreateEventRequest)) (*Service, *event.Event) {
	t.Helper()
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	req := event.CreateEventRequest{
		Title: "Wedding", EventDate: "2036-06-15T14:00",
		ChildCountEnabled: boolPtr(true), NamedGuestsEnabled: boolPtr(true),
	}
	if configure != nil {
		configure(&req)
	}
	ev, err := eventSvc.Create(ctx, org.ID, req)
	require.NoError(t, err)
	ev, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)
	return svc, ev
}

func reply(t *testing.T, svc *Service, ev *event.Event, name string, people ...Person) *Attendee {
	t.Helper()
	a, err := svc.SubmitRSVP(context.Background(), ev.ShareToken, RSVPRequest{
		Name: name, Email: strPtr(strings.ToLower(name) + "@example.com"), RSVPStatus: "attending", People: people,
	})
	require.NoError(t, err)
	return stored(t, svc, a.ID)
}

func stored(t *testing.T, svc *Service, id string) *Attendee {
	t.Helper()
	a, err := svc.store.FindByID(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, a)
	return a
}

func names(a *Attendee) []string {
	var names []string
	for _, p := range a.People {
		name := p.Name
		if p.Child {
			name += "*"
		}
		names = append(names, name)
	}
	return names
}

func TestSubmitNamedParty(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna",
		Person{Name: "Anna"}, Person{Name: "  Ben \x00 Berg ", DietaryNotes: " vegan "}, Person{Name: "Tom", Child: true}, Person{})

	assert.Equal(t, []string{"Anna", "Ben Berg", "Tom*", ""}, names(a))
	assert.Equal(t, "vegan", a.People[1].DietaryNotes)
	assert.Equal(t, 3, a.PlusOnes)
	assert.Equal(t, 1, a.Children)
	assert.Equal(t, "Ben Berg (vegan), Tom (child), unnamed", a.OthersLabel(nil))

	everyone := a.Everyone()
	assert.Equal(t, "Anna", everyone[0].Name)
	assert.Equal(t, "Guest of Anna", everyone[3].Name)
}

// A birthday party with the options off stays as it was: a number.
func TestPeopleIgnoredWhenDisabled(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.NamedGuestsEnabled = nil })
	ctx := context.Background()
	a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Anna", Email: strPtr("anna@example.com"), RSVPStatus: "attending", PlusOnes: 2, Children: 1, People: []Person{{}, {Name: "Ben"}},
	})
	require.NoError(t, err)
	a, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{People: []Person{{}, {Name: "Ben"}}})
	require.NoError(t, err)
	assert.Empty(t, a.People)
	assert.Equal(t, 2, a.PlusOnes)
	assert.Equal(t, 1, a.Children)
	assert.Equal(t, []Person{{ID: a.ID + ":0", Name: "Anna"}, {ID: a.ID + ":1", Name: "Guest of Anna"}, {ID: a.ID + ":2", Name: "Guest of Anna", Child: true}}, a.Everyone())
}

func TestUndescribedPartyStaysANumber(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna", Person{}, Person{Child: true}, Person{})
	assert.Empty(t, a.People)
	assert.Equal(t, 2, a.PlusOnes)
	assert.Equal(t, 1, a.Children)

	// Here the guest is the child, which the numbers alone cannot say.
	b := reply(t, svc, ev, "Tom", Person{Child: true}, Person{})
	assert.Equal(t, []string{"*", ""}, names(b))
}

// A seating plan refers to people by their ID, also before they have a name.
func TestPeopleKeepTheirIDWhenTheyGetAName(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna", Person{}, Person{}, Person{})
	require.Empty(t, a.People)
	before := a.Everyone()
	_, err := svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{People: []Person{{}, {Name: "Ben"}, {}, {Name: "Eva"}}})
	require.NoError(t, err)
	after := stored(t, svc, a.ID).People
	for i, p := range before {
		assert.Equal(t, p.ID, after[i].ID)
	}
	// Later people get an ID that nobody had.
	_, err = svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{People: []Person{after[0], after[1], {Name: "Fay"}}})
	require.NoError(t, err)
	assert.NotContains(t, []string{after[2].ID, after[3].ID}, stored(t, svc, a.ID).People[2].ID)
}

// A parent can reply for a child and not come along.
func TestSomebodyElseComesInsteadOfTheGuest(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna", Person{Name: "Tom", Child: true})
	assert.Equal(t, 0, a.PlusOnes)
	assert.Equal(t, 1, a.Children)
	assert.Len(t, a.Everyone(), 1)
	assert.Equal(t, "Tom", a.Everyone()[0].Name)
	assert.True(t, a.Everyone()[0].Child)
	assert.Equal(t, "Anna", a.Name)
}

func TestGuestChangesOwnParty(t *testing.T) {
	svc, ev := setupParties(t, nil)
	ctx := context.Background()
	a := reply(t, svc, ev, "Anna", Person{}, Person{Name: "Ben", DietaryNotes: "nuts"}, Person{Name: "Tom", Child: true})
	ben, tom := a.People[1], a.People[2]

	// Ben leaves, Tom gets another name, and Eva joins. Her ID is made up.
	tom.Name = "Thomas"
	_, err := svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{People: []Person{a.People[0], tom, {ID: "mine", Name: "Eva"}, {ID: tom.ID, Name: "Twin"}}})
	require.NoError(t, err)
	got := stored(t, svc, a.ID)
	assert.Equal(t, []string{"", "Thomas*", "Eva", "Twin"}, names(got))
	assert.Equal(t, 3, got.PlusOnes)
	assert.Equal(t, 1, got.Children)
	assert.Equal(t, a.People[0].ID, got.People[0].ID)
	assert.Equal(t, tom.ID, got.People[1].ID)
	assert.NotContains(t, []string{"mine", tom.ID, ben.ID}, got.People[2].ID)
	assert.NotContains(t, []string{"mine", tom.ID, ben.ID}, got.People[3].ID)

	// The person of another party stays there.
	other := reply(t, svc, ev, "Olga", Person{}, Person{Name: "Paul"})
	_, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{People: []Person{got.People[0], other.People[1]}})
	require.NoError(t, err)
	assert.Equal(t, other.People, stored(t, svc, other.ID).People)

	// Removing the guest who replied would move somebody's diet note.
	_, err = svc.UpdateByToken(ctx, other.RSVPToken, UpdateRSVPRequest{People: other.People[1:]})
	assert.ErrorContains(t, err, "cannot be removed")
	_, err = svc.UpdateByToken(ctx, other.RSVPToken, UpdateRSVPRequest{People: []Person{{DietaryNotes: "nuts"}}})
	assert.ErrorContains(t, err, "dietaryNotes")
	assert.Equal(t, other.People, stored(t, svc, other.ID).People)
}

func TestNamedPartyValidation(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna", Person{}, Person{Name: "Ben"})
	for want, people := range map[string][]Person{
		"at most 21 people":            make([]Person, 22),
		"name must be 200":             {{}, {Name: strings.Repeat("x", 201)}},
		"dietaryNotes must be 500":     {{}, {DietaryNotes: strings.Repeat("x", 501)}},
		"diet note and the answers of": {{Answers: map[string]string{"q": "a"}}},
	} {
		_, err := svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{People: people})
		assert.ErrorContains(t, err, want)
		assert.Equal(t, a.People, stored(t, svc, a.ID).People)
	}
}

// A client that knows only the numbers must not make them differ from the people.
func TestNumbersChangeANamedParty(t *testing.T) {
	svc, ev := setupParties(t, nil)
	ctx := context.Background()
	party := []Person{{}, {Name: "Ben"}, {}, {Name: "Tom", Child: true}}
	for name, tc := range map[string]struct {
		req  UpdateRSVPRequest
		want []string
	}{
		"nothing":        {UpdateRSVPRequest{DietaryNotes: strPtr("x")}, []string{"", "Ben", "", "Tom*"}},
		"one more":       {UpdateRSVPRequest{PlusOnes: intPtr(4)}, []string{"", "Ben", "", "Tom*", ""}},
		"one less":       {UpdateRSVPRequest{PlusOnes: intPtr(2)}, []string{"", "Ben", "Tom*"}},
		"two less":       {UpdateRSVPRequest{PlusOnes: intPtr(1)}, []string{"", "Ben"}},
		"alone":          {UpdateRSVPRequest{PlusOnes: intPtr(0)}, []string{""}},
		"more children":  {UpdateRSVPRequest{Children: intPtr(2)}, []string{"", "Ben", "*", "Tom*"}},
		"all children":   {UpdateRSVPRequest{Children: intPtr(4)}, []string{"*", "Ben*", "*", "Tom*"}},
		"no children":    {UpdateRSVPRequest{Children: intPtr(0)}, []string{"", "Ben", "", "Tom"}},
		"both":           {UpdateRSVPRequest{PlusOnes: intPtr(5), Children: intPtr(3)}, []string{"", "Ben", "", "Tom*", "*", "*"}},
		"not the guest":  {UpdateRSVPRequest{PlusOnes: intPtr(1), Children: intPtr(1)}, []string{"", "Ben*"}},
		"people decide":  {UpdateRSVPRequest{PlusOnes: intPtr(9), Children: intPtr(9), People: []Person{{}, {Name: "Eva"}}}, []string{"", "Eva"}},
		"an empty list":  {UpdateRSVPRequest{People: []Person{}}, []string{"", "Ben", "", "Tom*"}},
		"cannot come":    {UpdateRSVPRequest{RSVPStatus: strPtr("declined")}, nil},
		"only the reply": {UpdateRSVPRequest{RSVPStatus: strPtr("maybe")}, []string{"", "Ben", "", "Tom*"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := reply(t, svc, ev, strings.ReplaceAll(name, " ", "-"), party...)
			_, err := svc.UpdateByToken(ctx, a.RSVPToken, tc.req)
			require.NoError(t, err)
			assert.Equal(t, tc.want, names(stored(t, svc, a.ID)))
		})
	}
}

func TestOrganizerNamesPeopleWithoutTheOptions(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.NamedGuestsEnabled, r.ChildCountEnabled = nil, nil })
	a := reply(t, svc, ev, "Anna")
	_, err := svc.UpdateAttendeeAsOrganizer(context.Background(), ev.ID, a.ID, OrganizerUpdateAttendeeRequest{People: []Person{{}, {Name: "Ben", Child: true}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"", "Ben"}, names(stored(t, svc, a.ID)), "nobody is counted as a child here")
	// The guest's page knows only the number then.
	_, err = svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{PlusOnes: intPtr(2)})
	require.NoError(t, err)
	a = stored(t, svc, a.ID)
	assert.Equal(t, []string{"", "Ben", ""}, names(a))
	_, err = svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{People: a.People[:2]})
	require.NoError(t, err)
	assert.Equal(t, []string{"", "Ben"}, names(stored(t, svc, a.ID)))
}

func TestNamedPartyCapacityAndWaitlist(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.MaxCapacity, r.WaitlistEnabled = intPtr(3), boolPtr(true) })
	ctx := context.Background()
	anna := reply(t, svc, ev, "Anna", Person{}, Person{Name: "Ben"})
	carl := reply(t, svc, ev, "Carl", Person{}, Person{Name: "Dora"})
	assert.Equal(t, "attending", anna.RSVPStatus)
	assert.Equal(t, "waitlisted", carl.RSVPStatus)

	_, err := svc.UpdateByToken(ctx, anna.RSVPToken, UpdateRSVPRequest{People: append(anna.People, Person{Name: "Eva"}, Person{Name: "Fay"})})
	assert.ErrorContains(t, err, "at capacity")
	assert.Equal(t, anna.People, stored(t, svc, anna.ID).People)

	// Ben stays at home, which leaves room for the next party on the waitlist.
	_, err = svc.UpdateByToken(ctx, anna.RSVPToken, UpdateRSVPRequest{People: anna.People[:1]})
	require.NoError(t, err)
	carl = stored(t, svc, carl.ID)
	assert.Equal(t, "attending", carl.RSVPStatus)
	assert.Equal(t, []string{"", "Dora"}, names(carl))
}

// Turning the option off hides who is a child, but forgets it no more than a
// client that sends only the numbers does.
func TestUnnamedPartyKeepsChildrenThatAreNoLongerCounted(t *testing.T) {
	svc, ev := setupParties(t, nil)
	ctx := context.Background()
	a := reply(t, svc, ev, "Anna", Person{}, Person{}, Person{Child: true}, Person{Child: true})
	require.Empty(t, a.People)
	_, err := svc.eventService.Update(ctx, ev.ID, ev.OrganizerID, event.UpdateEventRequest{ChildCountEnabled: boolPtr(false)})
	require.NoError(t, err)

	for _, step := range []struct {
		people []Person
		want   int
	}{
		{make([]Person, 4), 2},
		{make([]Person, 5), 2},
		{make([]Person, 1), 0},
	} {
		_, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{People: step.people})
		require.NoError(t, err)
		got := stored(t, svc, a.ID)
		assert.Equal(t, len(step.people)-1, got.PlusOnes)
		assert.Equal(t, step.want, got.Children, "%d people", len(step.people))
	}

	b := reply(t, svc, ev, "Olga", make([]Person, 3)...)
	_, err = svc.store.db.ExecContext(ctx, "UPDATE attendees SET children = 1 WHERE id = ?", b.ID)
	require.NoError(t, err)
	_, err = svc.UpdateByToken(ctx, b.RSVPToken, UpdateRSVPRequest{People: []Person{{}, {Name: "Ben"}, {Name: "Tom"}, {Name: "Eva"}}})
	require.NoError(t, err)
	assert.Equal(t, []string{"", "Ben", "Tom*", "Eva"}, names(stored(t, svc, b.ID)), "who joins is not the child")
}

// A place that comes free after the start helps nobody, and an email about it
// would be odd.
func TestNobodyMovesUpAfterTheStart(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.MaxCapacity, r.WaitlistEnabled = intPtr(4), boolPtr(true) })
	ctx := context.Background()
	anna := reply(t, svc, ev, "Anna", Person{}, Person{Name: "Ben"}, Person{Name: "Tom"})
	olga := reply(t, svc, ev, "Olga")
	carl := reply(t, svc, ev, "Carl")
	require.Equal(t, "waitlisted", carl.RSVPStatus)
	start := func(at time.Time) {
		_, err := svc.store.db.ExecContext(ctx, "UPDATE events SET event_date = ? WHERE id = ?", at.UTC().Format(time.RFC3339), ev.ID)
		require.NoError(t, err)
	}

	start(time.Now().Add(-time.Hour))
	_, err := svc.UpdateByToken(ctx, anna.RSVPToken, UpdateRSVPRequest{PlusOnes: intPtr(1)})
	require.NoError(t, err)
	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, anna.ID, OrganizerUpdateAttendeeRequest{PlusOnes: intPtr(0)})
	require.NoError(t, err)
	require.NoError(t, svc.RemoveAttendee(ctx, ev.ID, olga.ID))
	assert.Equal(t, "waitlisted", stored(t, svc, carl.ID).RSVPStatus)

	start(time.Now().Add(time.Hour))
	_, err = svc.UpdateByToken(ctx, anna.RSVPToken, UpdateRSVPRequest{RSVPStatus: strPtr("declined")})
	require.NoError(t, err)
	assert.Equal(t, "attending", stored(t, svc, carl.ID).RSVPStatus)
}

// The public guest list shows what it always did.
func TestPublicPageDoesNotShowPeople(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.ShowGuestList, r.ShowHeadcount = boolPtr(true), boolPtr(true) })
	reply(t, svc, ev, "Anna", Person{Name: "Zoe"}, Person{Name: "Ben", DietaryNotes: "nuts"})
	data, err := svc.GetPublicInvite(context.Background(), ev.ShareToken)
	require.NoError(t, err)
	assert.Equal(t, &PublicAttendance{Headcount: 2, Names: []string{"Anna"}}, data.Attendance)
	assert.True(t, data.Event.NamedGuestsEnabled)
}

// Whatever guests, hosts and clients that know only numbers do, the numbers, the
// people and the totals say the same, and nobody disappears who was not removed.
func TestRandomPartyChanges(t *testing.T) {
	svc, ev := setupParties(t, func(r *event.CreateEventRequest) { r.MaxCapacity, r.WaitlistEnabled = intPtr(40), boolPtr(true) })
	ctx := context.Background()
	rng := rand.New(rand.NewSource(1))
	var ids []string
	for i := range 12 {
		ids = append(ids, reply(t, svc, ev, fmt.Sprintf("Guest%d", i)).ID)
	}

	for step := range 1500 {
		before := stored(t, svc, ids[rng.Intn(len(ids))])
		var plusOnes, children *int
		var status *string
		var people []Person
		switch rng.Intn(6) {
		case 0:
			plusOnes = intPtr(rng.Intn(7))
		case 1:
			children = intPtr(rng.Intn(before.PlusOnes + 2))
		case 2:
			status = strPtr([]string{"attending", "maybe", "declined"}[rng.Intn(3)])
		case 3: // add
			people = append(slices.Clone(before.Everyone()), Person{Name: fmt.Sprintf("P%d", step), Child: rng.Intn(3) == 0, DietaryNotes: "d"})
		case 4: // remove
			people = slices.Clone(before.Everyone())
			if len(people) > 1 {
				i := 1 + rng.Intn(len(people)-1)
				people = slices.Delete(people, i, i+1)
			}
		case 5: // rename, and move
			people = slices.Clone(before.Everyone())
			people[rng.Intn(len(people))].Name = fmt.Sprintf("N%d", step)
			rng.Shuffle(len(people)-1, func(i, j int) { people[i+1], people[j+1] = people[j+1], people[i+1] })
		}
		if len(people) > 0 {
			people[0].DietaryNotes = ""
		}

		var err error
		if rng.Intn(2) == 0 {
			_, err = svc.UpdateByToken(ctx, before.RSVPToken, UpdateRSVPRequest{RSVPStatus: status, PlusOnes: plusOnes, Children: children, People: people})
		} else {
			_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, before.ID, OrganizerUpdateAttendeeRequest{RSVPStatus: status, PlusOnes: plusOnes, Children: children, People: people})
		}
		after := stored(t, svc, before.ID)
		if err != nil {
			require.Equal(t, before.People, after.People, "step %d: %v", step, err)
			require.Equal(t, before.PlusOnes, after.PlusOnes)
		} else if len(people) > 0 && after.RSVPStatus != "declined" {
			require.Len(t, after.Everyone(), len(people), "step %d", step)
			if len(after.People) > 0 {
				for i, p := range people[1:] {
					require.Equal(t, p.Name, after.People[i+1].Name, "step %d", step)
					require.Equal(t, p.DietaryNotes, after.People[i+1].DietaryNotes, "step %d", step)
				}
			}
		}

		// Read straight from the tables, without the repair on reading.
		var wrong int
		require.NoError(t, svc.store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM attendees a WHERE EXISTS (SELECT 1 FROM party_people WHERE attendee_id = a.id)
			AND (1 + a.plus_ones != (SELECT COUNT(*) FROM party_people WHERE attendee_id = a.id)
				OR a.children != (SELECT SUM(is_child) FROM party_people WHERE attendee_id = a.id))`).Scan(&wrong))
		require.Zero(t, wrong, "step %d", step)

		if step%25 == 0 {
			stats, err := svc.GetStats(ctx, ev.ID)
			require.NoError(t, err)
			attendees, err := svc.ListByEvent(ctx, ev.ID)
			require.NoError(t, err)
			heads, kids := 0, 0
			for _, a := range attendees {
				if a.RSVPStatus == "attending" {
					heads += len(a.Everyone())
					kids += countChildren(a.Everyone())
				}
			}
			require.Equal(t, stats.AttendingHeadcount, heads)
			require.Equal(t, stats.AttendingChildren, kids)
		}
	}
}

// Two changes at the same time end as one of them, not as a mix of both.
func TestConcurrentPartyChanges(t *testing.T) {
	svc, ev := setupParties(t, nil)
	a := reply(t, svc, ev, "Anna", Person{}, Person{Name: "Ben"})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			people := []Person{{}}
			for j := range i % 5 {
				people = append(people, Person{Name: fmt.Sprintf("P%d-%d", i, j)})
			}
			_, err := svc.UpdateByToken(context.Background(), a.RSVPToken, UpdateRSVPRequest{People: people})
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	var rows, size int
	require.NoError(t, svc.store.db.QueryRowContext(context.Background(),
		"SELECT (SELECT COUNT(*) FROM party_people WHERE attendee_id = a.id), 1 + plus_ones FROM attendees a WHERE id = ?", a.ID).Scan(&rows, &size))
	assert.Equal(t, size, rows)
}
