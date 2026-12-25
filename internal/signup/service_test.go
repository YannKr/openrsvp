package signup_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/rsvp"
	"github.com/yannkr/openrsvp/internal/signup"
	"github.com/yannkr/openrsvp/internal/testutil"
)

type env struct {
	t      *testing.T
	db     database.DB
	svc    *signup.Service
	guests *rsvp.Store
}

func setup(t *testing.T, guests int) *env {
	t.Helper()
	db := testutil.NewTestDB(t)
	if db.Dialect() == "postgres" {
		db.Underlying().SetMaxOpenConns(8) // enough for races; the server of the tests takes 100 in all
	}
	e := &env{t: t, db: db, svc: signup.NewService(db, nil), guests: rsvp.NewStore(db)}
	e.exec("INSERT INTO organizers (id, email, name, created_at, updated_at) VALUES ('o', 'o@example.com', '', '2030-01-01T00:00:00Z', '2030-01-01T00:00:00Z')")
	for _, id := range []string{"e", "other"} {
		e.exec("INSERT INTO events (id, organizer_id, title, event_date, share_token, created_at, updated_at) VALUES (?, 'o', 'Party', '2030-01-01T00:00:00Z', ?, '2030-01-01T00:00:00Z', '2030-01-01T00:00:00Z')", id, id)
	}
	for i := range guests {
		id := fmt.Sprintf("g%d", i)
		require.NoError(t, e.guests.Create(t.Context(), &rsvp.Attendee{ID: id, EventID: "e", Name: "Guest " + id, RSVPStatus: "attending", RSVPToken: id, ContactMethod: "email"}))
	}
	return e
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	_, err := e.db.ExecContext(e.t.Context(), query, args...)
	require.NoError(e.t, err)
}

func (e *env) list() *signup.List {
	e.t.Helper()
	lists, err := e.svc.Lists(e.t.Context(), "e")
	require.NoError(e.t, err)
	require.Len(e.t, lists, 1)
	return lists[0]
}

func (e *env) create(items ...signup.SaveItem) *signup.List {
	e.t.Helper()
	require.NoError(e.t, e.svc.Create(e.t.Context(), "e", signup.SaveRequest{Title: "What to bring", Items: items}))
	return e.list()
}

// status does what a change of the reply does.
func (e *env) status(guest, status string) error {
	a, err := e.guests.FindByID(context.Background(), guest)
	if err != nil || a == nil { // removed
		return err
	}
	a.RSVPStatus = status
	return e.guests.Update(context.Background(), a)
}

func request(l *signup.List) signup.SaveRequest {
	req := signup.SaveRequest{Title: l.Title, Version: l.Version}
	for _, i := range l.Items {
		req.Items = append(req.Items, signup.SaveItem{ID: i.ID, Name: i.Name, Note: i.Note, StartsAt: i.StartsAt, EndsAt: i.EndsAt, Needed: i.Needed})
	}
	return req
}

func isConflict(err error) bool {
	var c signup.Conflict
	return errors.As(err, &c)
}

// atOnce runs do for each number at the same moment and returns the errors.
func atOnce(n int, do func(int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = do(i)
		})
	}
	close(start)
	wg.Wait()
	return errs
}

func TestTwoHundredGuestsForTenPlaces(t *testing.T) {
	e := setup(t, 200)
	item := e.create(signup.SaveItem{Name: "Salad", Needed: 10}).Items[0].ID
	took := 0
	for i, err := range atOnce(200, func(i int) error {
		return e.svc.SignUp(context.Background(), "e", item, fmt.Sprintf("g%d", i), signup.Request{Quantity: 1 + i%2})
	}) {
		if err == nil {
			took += 1 + i%2
		} else {
			assert.True(t, isConflict(err), "%v", err)
		}
	}
	got := e.list().Items[0]
	assert.Equal(t, 10, got.Taken)
	assert.Equal(t, took, got.Taken, "who was told yes has a place")
}

// The guest's own double click, or two open tabs.
func TestOneGuestManyTimes(t *testing.T) {
	e := setup(t, 1)
	item := e.create(signup.SaveItem{Name: "Drinks", Needed: 3}).Items[0].ID
	for _, err := range atOnce(20, func(i int) error {
		return e.svc.SignUp(context.Background(), "e", item, "g0", signup.Request{Quantity: 1 + i%3})
	}) {
		assert.NoError(t, err)
	}
	require.Len(t, e.list().Items[0].SignUps, 1)
}

func TestSignUpWhileDeclining(t *testing.T) {
	e := setup(t, 60)
	item := e.create(signup.SaveItem{Name: "Salad", Needed: 1000}).Items[0].ID
	leave := []string{"declined", "waitlisted", "maybe"}
	for i, err := range atOnce(180, func(i int) error {
		id := fmt.Sprintf("g%d", i/3)
		switch i % 3 {
		case 0:
			return e.svc.SignUp(context.Background(), "e", item, id, signup.Request{Quantity: 1})
		case 1:
			return e.status(id, leave[i%9/3])
		}
		if i%2 == 0 {
			return e.guests.Delete(context.Background(), id)
		}
		return nil
	}) {
		assert.True(t, err == nil || i%3 == 0 && (isConflict(err) || errors.Is(err, signup.ErrNotFound)), "%d: %v", i, err)
	}
	var left int
	require.NoError(t, e.db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM signups").Scan(&left))
	assert.Zero(t, left, "nobody is coming any more")
}

func TestShrinkWhileGuestsSignUp(t *testing.T) {
	for range 5 {
		t.Run("", func(t *testing.T) { // closes the database after each round
			e := setup(t, 40)
			list := e.create(signup.SaveItem{Name: "Chairs", Needed: 40}, signup.SaveItem{Name: "Cups", Needed: 40})
			smaller := request(list)
			smaller.Items[0].Needed = 5
			smaller.Items = smaller.Items[:1] // and Cups go
			errs := atOnce(41, func(i int) error {
				if i == 40 {
					return e.svc.Save(context.Background(), "e", list.ID, smaller)
				}
				return e.svc.SignUp(context.Background(), "e", list.Items[i%2].ID, fmt.Sprintf("g%d", i), signup.Request{Quantity: 1})
			})
			assert.True(t, errs[40] == nil || errcode.IsValidation(errs[40]), "%v", errs[40])
			for _, i := range e.list().Items {
				assert.LessOrEqual(t, i.Taken, i.Needed)
			}
			if errs[40] == nil {
				assert.Len(t, e.list().Items, 1)
			} else {
				assert.Equal(t, 40, e.list().Items[0].Taken+e.list().Items[1].Taken)
			}
		})
	}
}

func TestPlacesComeBack(t *testing.T) {
	e := setup(t, 4)
	ctx := t.Context()
	item := e.create(signup.SaveItem{Name: "Cake", Needed: 1}).Items[0].ID
	for i, leave := range []func(id string) error{
		func(id string) error { return e.status(id, "declined") },
		func(id string) error { return e.status(id, "waitlisted") },
		func(id string) error { return e.status(id, "maybe") },
		func(id string) error { return e.guests.Delete(ctx, id) },
	} {
		id, next := fmt.Sprintf("g%d", i), fmt.Sprintf("g%d", (i+1)%4)
		require.NoError(t, e.svc.SignUp(ctx, "e", item, id, signup.Request{Quantity: 1, Note: "apple"}))
		assert.EqualError(t, e.svc.SignUp(ctx, "e", item, next, signup.Request{Quantity: 1}), map[bool]string{true: "Sorry, all places for “Cake” are taken.", false: "Only guests who are coming can sign up."}[i < 3])
		require.NoError(t, leave(id))
		assert.Zero(t, e.list().Items[0].Taken)
	}
	// Who comes after all starts without a sign-up.
	require.NoError(t, e.status("g0", "attending"))
	assert.Zero(t, e.list().Items[0].Taken)
	assert.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 1}))
	// Other changes to a guest keep it.
	require.NoError(t, e.status("g0", "attending"))
	assert.Equal(t, 1, e.list().Items[0].Taken)
}

func TestSignUpIsForTheRightEvent(t *testing.T) {
	e := setup(t, 1)
	ctx := t.Context()
	list := e.create(signup.SaveItem{Name: "Cake", Needed: 3})
	item := list.Items[0].ID
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 2}))
	assert.ErrorIs(t, e.svc.SignUp(ctx, "other", item, "g0", signup.Request{Quantity: 1}), signup.ErrNotFound)
	assert.ErrorIs(t, e.svc.SignUp(ctx, "e", "nope", "g0", signup.Request{Quantity: 1}), signup.ErrNotFound)
	require.NoError(t, e.guests.Create(ctx, &rsvp.Attendee{ID: "x", EventID: "other", Name: "X", RSVPStatus: "attending", RSVPToken: "x", ContactMethod: "email"}))
	assert.ErrorIs(t, e.svc.SignUp(ctx, "other", item, "x", signup.Request{Quantity: 1}), signup.ErrNotFound)
	assert.ErrorIs(t, e.svc.Save(ctx, "other", list.ID, request(list)), signup.ErrNotFound)
	require.NoError(t, e.svc.Withdraw(ctx, "other", item, "g0"))
	require.NoError(t, e.svc.Delete(ctx, "other", list.ID))
	assert.True(t, isConflict(e.svc.Reorder(ctx, "other", []string{list.ID})))
	assert.Equal(t, 2, e.list().Items[0].Taken)

	assert.EqualError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 4}), "“Cake” has room for at most 3.")
	assert.True(t, errcode.IsValidation(e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 0})))
	assert.True(t, errcode.IsValidation(e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 1, Note: strings.Repeat("x", 501)})))
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 3, Note: " no nuts "}))
	assert.Equal(t, "no nuts", e.list().Items[0].SignUps[0].Note)
}

func TestSaveList(t *testing.T) {
	e := setup(t, 2)
	ctx := t.Context()
	list := e.create(signup.SaveItem{Name: "Salad", Needed: 2}, signup.SaveItem{Name: "Drinks", Needed: 3})
	salad, drinks := list.Items[0].ID, list.Items[1].ID
	require.NoError(t, e.svc.SignUp(ctx, "e", drinks, "g0", signup.Request{Quantity: 2}))

	smaller := request(list)
	smaller.Items[1].Needed = 1
	assert.EqualError(t, e.svc.Save(ctx, "e", list.ID, smaller), "2 of “Drinks” are taken, so it cannot go down to 1. Take somebody off first.")
	without := request(list)
	without.Items = without.Items[:1]
	assert.EqualError(t, e.svc.Save(ctx, "e", list.ID, without), "Somebody signed up for “Drinks”. Take them off before you remove it.")
	assert.Equal(t, list.Version, e.list().Version, "a refused change changes nothing")

	// Exactly as many as taken, a new item, one gone, and another order.
	next := request(list)
	next.Title = "Food"
	next.Items = []signup.SaveItem{{Name: "Cake", Needed: 1, StartsAt: "09:00"}, next.Items[1]}
	next.Items[1].Needed = 2
	require.NoError(t, e.svc.Save(ctx, "e", list.ID, next))
	got := e.list()
	require.Len(t, got.Items, 2)
	assert.Equal(t, []string{"Food", "Cake", "Drinks"}, []string{got.Title, got.Items[0].Name, got.Items[1].Name})
	assert.Equal(t, drinks, got.Items[1].ID)
	assert.Equal(t, 2, got.Items[1].Taken)
	assert.True(t, isConflict(e.svc.Save(ctx, "e", list.ID, next)), "a co-host saved the older version")
	assert.ErrorIs(t, e.svc.SignUp(ctx, "e", salad, "g1", signup.Request{Quantity: 1}), signup.ErrNotFound)

	for want, change := range map[string]func(*signup.SaveRequest){
		"Give the list a name.":                   func(r *signup.SaveRequest) { r.Title = " " },
		"Add at least one thing to the list.":     func(r *signup.SaveRequest) { r.Items = nil },
		"Give everything on the list a name.":     func(r *signup.SaveRequest) { r.Items[0].Name = "" },
		"How many of “Cake” are needed?":          func(r *signup.SaveRequest) { r.Items[0].Needed = 0 },
		"“Cake” has an end but no start.":         func(r *signup.SaveRequest) { r.Items[0].StartsAt, r.Items[0].EndsAt = "", "10:00" },
		"The time of “Cake” is not valid.":        func(r *signup.SaveRequest) { r.Items[0].StartsAt = "9 am" },
		"“Cake” ends at the same time as it star": func(r *signup.SaveRequest) { r.Items[0].EndsAt = "09:00" },
		"“Cake” is not on this list.":             func(r *signup.SaveRequest) { r.Items[0].ID = salad },
	} {
		req := request(e.list())
		change(&req)
		err := e.svc.Save(ctx, "e", list.ID, req)
		assert.True(t, errcode.IsValidation(err), "%s: %v", want, err)
		assert.ErrorContains(t, err, want)
	}
}

func TestSameTimeIsAWarning(t *testing.T) {
	e := setup(t, 2)
	ctx := t.Context()
	list := e.create(
		signup.SaveItem{Name: "Setup", Needed: 3, StartsAt: "09:00", EndsAt: "10:00"},
		signup.SaveItem{Name: "Tickets", Needed: 2, StartsAt: "09:30", EndsAt: "11:00"},
		signup.SaveItem{Name: "Salad", Needed: 2},
	)
	for _, i := range list.Items {
		require.NoError(t, e.svc.SignUp(ctx, "e", i.ID, "g0", signup.Request{Quantity: 1}))
	}
	require.NoError(t, e.svc.SignUp(ctx, "e", list.Items[1].ID, "g1", signup.Request{Quantity: 1}))
	items := e.list().Items
	assert.Equal(t, []string{"Tickets"}, items[0].SignUps[0].SameTimeAs)
	for _, by := range items[1].SignUps {
		assert.Equal(t, map[string][]string{"g0": {"Setup"}}[by.AttendeeID], by.SameTimeAs)
	}
	assert.Nil(t, items[2].SignUps[0].SameTimeAs)

	lines, err := e.svc.Lines(ctx, "e")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"g0": {"Setup, 9:00 – 10:00 AM", "Tickets, 9:30 – 11:00 AM", "Salad"}, "g1": {"Tickets, 9:30 – 11:00 AM"}}, lines)
}

func TestGuestSeesNamesOnlyWithTheGuestList(t *testing.T) {
	e := setup(t, 2)
	ctx := t.Context()
	item := e.create(signup.SaveItem{Name: "Salad", Needed: 4}).Items[0].ID
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 1, Note: "mine"}))
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g1", signup.Request{Quantity: 2, Note: "for the host only"}))
	lists, err := e.svc.ForGuest(ctx, &signup.Guest{ID: "g0", EventID: "e"})
	require.NoError(t, err)
	got := lists[0].Items[0]
	assert.Equal(t, 1, got.Left)
	assert.Equal(t, &signup.Mine{Quantity: 1, Note: "mine"}, got.Mine)
	assert.Nil(t, got.Others)
	lists, err = e.svc.ForGuest(ctx, &signup.Guest{ID: "g0", EventID: "e", ShowNames: true})
	require.NoError(t, err)
	assert.Equal(t, []signup.Other{{Name: "Guest g1", Quantity: 2}}, lists[0].Items[0].Others)
}

func TestDeclineWhileTheListGoes(t *testing.T) {
	for round := range 20 {
		t.Run("", func(t *testing.T) { // closes the database after each round
			e := setup(t, 12)
			var items []signup.SaveItem
			for i := range 12 {
				items = append(items, signup.SaveItem{Name: fmt.Sprint("i", i), Needed: 20})
			}
			list := e.create(items...)
			for g := range 12 {
				for _, i := range rand.Perm(12) {
					require.NoError(t, e.svc.SignUp(t.Context(), "e", list.Items[i].ID, fmt.Sprint("g", g), signup.Request{Quantity: 1}))
				}
			}
			for i, err := range atOnce(13, func(i int) error {
				ctx, id := context.Background(), fmt.Sprint("g", i)
				switch {
				case i == 12 && round%2 == 0:
					return e.svc.Delete(ctx, "e", list.ID)
				case i == 12:
					_, err := e.db.ExecContext(ctx, "DELETE FROM events WHERE id = 'e'")
					return err
				case i%3 == 0:
					return e.guests.Delete(ctx, id)
				case i%3 == 1:
					return e.status(id, "declined")
				}
				for _, item := range list.Items {
					if err := e.svc.SignUp(ctx, "e", item.ID, id, signup.Request{Quantity: 3}); err != nil && !errors.Is(err, signup.ErrNotFound) {
						return err
					}
				}
				return nil
			}) {
				assert.NoError(t, err, "%d", i)
			}
		})
	}
}

// Somebody took the guest off while the page still showed the sign-up.
func TestChangeDoesNotSignUpAgain(t *testing.T) {
	e := setup(t, 1)
	ctx := t.Context()
	item := e.create(signup.SaveItem{Name: "Cake", Needed: 3}).Items[0].ID
	err := e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 1, Change: true})
	assert.True(t, isConflict(err))
	assert.EqualError(t, err, "This guest is no longer signed up for “Cake”.")
	assert.Empty(t, e.list().Items[0].SignUps)
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 1}))
	require.NoError(t, e.svc.SignUp(ctx, "e", item, "g0", signup.Request{Quantity: 2, Change: true}))
	assert.Equal(t, 2, e.list().Items[0].Taken)
}

func TestReorderTakesOnlyListsOfTheEvent(t *testing.T) {
	e := setup(t, 0)
	ctx := t.Context()
	for _, title := range []string{"A", "B", "C"} {
		require.NoError(t, e.svc.Create(ctx, "e", signup.SaveRequest{Title: title, Items: []signup.SaveItem{{Name: "x", Needed: 1}}}))
	}
	order := func() (titles string, ids []string) {
		lists, err := e.svc.Lists(ctx, "e")
		require.NoError(t, err)
		for _, l := range lists {
			titles, ids = titles+l.Title, append(ids, l.ID)
		}
		return titles, ids
	}
	_, ids := order()
	assert.True(t, errcode.IsValidation(e.svc.Reorder(ctx, "e", make([]string, 340_000))))
	assert.True(t, errcode.IsValidation(e.svc.Reorder(ctx, "e", []string{ids[1], ids[1]})))
	assert.True(t, isConflict(e.svc.Reorder(ctx, "e", []string{ids[1], "nope"})), "a co-host may have deleted it")
	titles, _ := order()
	assert.Equal(t, "ABC", titles)
	// One that a co-host just added comes last.
	require.NoError(t, e.svc.Reorder(ctx, "e", []string{ids[2], ids[1]}))
	titles, _ = order()
	assert.Equal(t, "CBA", titles)
}

func TestTimesFollowTheEvent(t *testing.T) {
	const start = "2030-04-17T14:00:00Z" // 10 AM in New York
	for name, tc := range map[string]struct {
		to, zone string
		want     string // the times of Set up, Clean up, Night watch and Lunch
		check    []string
	}{
		"later":                    {"2030-04-17T18:00:00Z", "America/New_York", "13:00-14:00 18:00-19:00 22:00-01:00 16:00-", []string{"Night watch"}},
		"another day":              {"2030-04-20T14:00:00Z", "America/New_York", "09:00-10:00 14:00-15:00 22:00-01:00 12:00-", nil},
		"another day, earlier":     {"2030-04-20T13:30:00Z", "America/New_York", "08:30-09:30 13:30-14:30 21:30-00:30 11:30-", nil},
		"over a clock change":      {"2030-12-17T15:00:00Z", "America/New_York", "09:00-10:00 14:00-15:00 22:00-01:00 12:00-", nil},
		"zone with the same clock": {"2030-04-17T17:00:00Z", "America/Los_Angeles", "09:00-10:00 14:00-15:00 22:00-01:00 12:00-", nil},
		"only the zone":            {start, "America/Los_Angeles", "06:00-07:00 11:00-12:00 22:00-01:00 09:00-", []string{"Night watch"}},
		"past midnight":            {"2030-04-18T00:00:00Z", "America/New_York", "19:00-20:00 14:00-15:00 22:00-01:00 22:00-", []string{"Clean up", "Night watch"}},
		"before the morning":       {"2030-04-17T04:30:00Z", "America/New_York", "09:00-10:00 04:30-05:30 22:00-01:00 02:30-", []string{"Set up", "Night watch"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t, 0)
			e.exec("UPDATE events SET event_date = ?, timezone = 'America/New_York' WHERE id = 'e'", start)
			before := e.create(
				signup.SaveItem{Name: "Set up", Needed: 1, StartsAt: "09:00", EndsAt: "10:00"},
				signup.SaveItem{Name: "Clean up", Needed: 1, StartsAt: "14:00", EndsAt: "15:00"},
				signup.SaveItem{Name: "Night watch", Needed: 1, StartsAt: "22:00", EndsAt: "01:00"},
				signup.SaveItem{Name: "Lunch", Needed: 1, StartsAt: "12:00"},
				signup.SaveItem{Name: "Salad", Needed: 1},
			)
			to, err := time.Parse(time.RFC3339, tc.to)
			require.NoError(t, err)
			ev := &event.Event{ID: "e", EventDate: to, Timezone: tc.zone}
			move := func() {
				require.NoError(t, database.InTx(t.Context(), e.db, func(ctx context.Context, tx database.Tx) error {
					if err := e.svc.FollowEvent(ctx, tx, ev); err != nil {
						return err
					}
					_, err := tx.ExecContext(ctx, "UPDATE events SET event_date = ?, timezone = ? WHERE id = 'e'", tc.to, tc.zone)
					return err
				}))
			}
			move()
			list := e.list()
			var got []string
			for _, i := range list.Items[:4] {
				got = append(got, i.StartsAt+"-"+i.EndsAt)
			}
			assert.Equal(t, tc.want, strings.Join(got, " "))
			assert.Empty(t, list.Items[4].StartsAt)
			moved := tc.want != "09:00-10:00 14:00-15:00 22:00-01:00 12:00-"
			assert.Equal(t, moved, list.Version != before.Version, "an open editor has old times")
			if moved {
				require.NotNil(t, ev.MovedTasks)
				assert.Equal(t, tc.check, ev.MovedTasks.Check)
				assert.Equal(t, 4-len(tc.check), ev.MovedTasks.Moved)
			} else {
				assert.Nil(t, ev.MovedTasks)
			}
			// The same change again, as from a second co-host, moves nothing.
			move()
			assert.Equal(t, list.Items, e.list().Items)
		})
	}
}
