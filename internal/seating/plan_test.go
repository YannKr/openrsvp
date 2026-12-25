package seating

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func party(id string, names ...string) []Guest {
	guests := make([]Guest, 0, len(names))
	for _, name := range names {
		child := name[0] == '*'
		if child {
			name = name[1:]
		}
		guests = append(guests, Guest{ID: name, Name: name, Party: id, PartyName: names[0], Child: child, Status: "attending"})
	}
	return guests
}

func table(id string, seats int) Table {
	return Table{ID: id, Name: "Table " + id, Shape: ShapeRound, Seats: seats}
}

func kinds(issues []Issue) (kinds []string) {
	for _, i := range issues {
		kinds = append(kinds, i.Kind)
	}
	return kinds
}

func suggest(t *testing.T, plan *Plan, guests []Guest, repair bool) *Suggestion {
	t.Helper()
	require.NoError(t, plan.check())
	plan.tidy(guests)
	s, err := plan.suggest(context.Background(), guests, repair, &effort{rounds: 10, steps: 2000})
	require.NoError(t, err)
	return s
}

func TestPlanMeetsTheWishes(t *testing.T) {
	guests := slices.Concat(party("a", "Anna", "Ben", "*Tom"), party("b", "Carl", "Dora"), party("c", "Eva", "*Finn", "*Gus"), party("d", "Hana"))
	guests = append(guests, Guest{ID: "Ivo", Name: "Ivo", Party: "e", Status: "declined"})
	plan := &Plan{
		Tables: []Table{table("1", 4), table("2", 4), table("3", 3)},
		Rules:  []Rule{{ID: "x", Kind: RuleApart, People: []string{"Anna", "Carl"}}, {ID: "y", Kind: RuleTogether, People: []string{"Carl", "Hana"}}},
		Needs:  map[string]Need{"Hana": {Front: true}, "Eva": {Accessible: true}, "Gus": {WithFamily: true}},
	}
	plan.Tables[1].Front, plan.Tables[0].Accessible, plan.Tables[2].Children = true, true, true
	s := suggest(t, plan, guests, false)
	assert.Empty(t, s.Issues)
	assert.Len(t, s.Places, 9)
	at := func(name string) string { return s.Places[name].Table }
	assert.Equal(t, []string{"3", "3"}, []string{at("Tom"), at("Finn")})
	assert.Equal(t, at("Eva"), at("Gus"))
	assert.Equal(t, "1", at("Eva"))
	assert.Equal(t, []string{"2", "2", "2"}, []string{at("Carl"), at("Dora"), at("Hana")})
	assert.NotEqual(t, at("Anna"), at("Carl"))
}

func TestPlanSaysWhatItCouldNotMeet(t *testing.T) {
	five := party("a", "Anna", "Ben", "Carl", "Dora", "Eva")
	pair := party("b", "Finn", "Gus")
	for name, tc := range map[string]struct {
		guests []Guest
		plan   Plan
		kinds  []string
		reason string
	}{
		"too few places": {
			slices.Concat(five, pair), Plan{Tables: []Table{table("1", 6)}},
			[]string{IssueUnseated}, "There are 6 places for 7 people.",
		},
		"only children's places": {
			pair, Plan{Tables: []Table{{ID: "1", Name: "Kids", Shape: ShapeLong, Seats: 4, Children: true}}},
			[]string{IssueUnseated}, "Without the children's tables there are 0 places for 2 people.",
		},
		"a large party": {
			five, Plan{Tables: []Table{table("1", 4), table("2", 4)}},
			[]string{IssueSplit}, "They are 5, and the largest table has 4 places.",
		},
		"a quarrel in the party": {
			pair, Plan{Tables: []Table{table("1", 4), table("2", 4)}, Rules: []Rule{{ID: "x", Kind: RuleApart, People: []string{"Finn", "Gus"}}}},
			[]string{IssueSplit}, "Some of them should be kept apart.",
		},
		"one table": {
			slices.Concat(five, pair), Plan{Tables: []Table{table("1", 9)}, Rules: []Rule{{ID: "x", Kind: RuleApart, People: []string{"Finn", "Anna"}}}},
			[]string{IssueApart}, "There are 2 people to keep apart and 1 tables.",
		},
		"friends of enemies": {
			slices.Concat(five, pair, party("c", "Hana")), Plan{Tables: []Table{table("1", 9), table("2", 9)}, Rules: []Rule{
				{ID: "x", Kind: RuleApart, People: []string{"Finn", "Anna"}}, {ID: "y", Kind: RuleTogether, People: []string{"Gus", "Ben"}},
			}},
			[]string{IssueTogether}, "Anna and Finn should be kept apart.",
		},
		"nowhere easy to reach": {
			pair, Plan{Tables: []Table{table("1", 4)}, Needs: map[string]Need{"Finn": {Accessible: true}}},
			[]string{IssueAccessible}, "No table is marked as easy to reach.",
		},
		"a full front": {
			slices.Concat(five, pair), Plan{
				Tables: []Table{{ID: "1", Name: "Top", Shape: ShapeLong, Seats: 2, Front: true}, table("2", 9)},
				Needs:  map[string]Need{"Finn": {Front: true}, "Gus": {Front: true}, "Anna": {Front: true}},
			},
			[]string{IssueFront}, "The tables near the front have 2 places for 3 people.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := suggest(t, &tc.plan, tc.guests, false)
			assert.Equal(t, tc.kinds, kinds(s.Issues))
			if len(s.Issues) > 0 {
				assert.Equal(t, tc.reason, s.Issues[0].Reason)
			}
		})
	}
}

// Two people who can only be apart when a party is divided.
func TestKeepingApartMayDivideAParty(t *testing.T) {
	guests := slices.Concat(party("a", "Anna", "Ben", "Carl"), party("b", "Dora", "Eva", "Finn"))
	plan := &Plan{
		Tables: []Table{table("1", 5), table("2", 1)},
		Rules:  []Rule{{ID: "x", Kind: RuleApart, People: []string{"Anna", "Dora"}}},
	}
	for _, repair := range []bool{false, true} {
		s := suggest(t, plan, guests, repair)
		assert.Equal(t, []string{IssueSplit}, kinds(s.Issues), "repair: %v", repair)
		assert.NotEqual(t, s.Places["Anna"].Table, s.Places["Dora"].Table)
		assert.Len(t, s.Places, 6)
		plan.Places = map[string]Place{}
		for _, g := range guests[:5] {
			plan.Places[g.ID] = Place{Table: "1"}
		}
	}
}

func TestRepairMovesFewAndNeverTheFixed(t *testing.T) {
	guests := slices.Concat(party("a", "Anna", "Ben"), party("b", "Carl"), party("c", "Dora"), party("d", "Eva", "Finn"))
	plan := &Plan{
		Tables: []Table{table("1", 3), table("2", 3)},
		Places: map[string]Place{"Anna": {Table: "1"}, "Ben": {Table: "1"}, "Carl": {Table: "2", Fixed: true}, "Dora": {Table: "2"}, "gone": {Table: "2"}},
	}
	s := suggest(t, plan, guests, true)
	assert.Empty(t, s.Issues)
	assert.ElementsMatch(t, []Move{{"Dora", "2", "1"}, {"Eva", "", "2"}, {"Finn", "", "2"}}, s.Moves)
	assert.Equal(t, Place{Table: "2", Fixed: true}, s.Places["Carl"])

	plan.Places = s.Places
	assert.Empty(t, suggest(t, plan, guests, true).Moves, "nothing left to do")
}

func TestRepairMovesPeopleForAWish(t *testing.T) {
	guests := slices.Concat(party("a", "Anna", "Ben"), party("b", "Carl"), party("c", "Dora", "Eva"))
	plan := &Plan{
		Tables: []Table{table("1", 3), table("2", 3)},
		Places: map[string]Place{"Anna": {Table: "1"}, "Ben": {Table: "1"}, "Carl": {Table: "1"}, "Dora": {Table: "2"}, "Eva": {Table: "2"}},
		Rules:  []Rule{{ID: "x", Kind: RuleTogether, People: []string{"Carl", "Dora"}}},
	}
	assert.Equal(t, []Move{{"Carl", "1", "2"}}, suggest(t, plan, guests, true).Moves)
}

func TestRepairAfterATableGotSmaller(t *testing.T) {
	guests := slices.Concat(party("a", "Anna", "Ben"), party("b", "Carl", "Dora"), party("c", "*Eva"))
	plan := &Plan{Tables: []Table{table("1", 2), table("2", 4), table("3", 1)}, Places: map[string]Place{
		"Anna": {Table: "1"}, "Ben": {Table: "1"}, "Carl": {Table: "1"}, "Dora": {Table: "1"}, "Eva": {Table: "3"},
	}}
	s := suggest(t, plan, guests, true)
	assert.Empty(t, s.Issues)
	assert.Len(t, s.Moves, 2)

	// Table 1 is for children now, so four people have to leave it.
	plan.Tables[0].Children = true
	s = suggest(t, plan, guests, true)
	assert.Empty(t, s.Issues)
	assert.Len(t, s.Moves, 5)
}

func TestHostMayCrowdATableOrDivideAParty(t *testing.T) {
	guests := party("a", "Anna", "Ben", "Carl")
	plan := &Plan{Tables: []Table{table("1", 1), table("2", 2)}, Places: map[string]Place{
		"Anna": {Table: "1", Fixed: true}, "Ben": {Table: "1", Fixed: true}, "Carl": {Table: "2", Fixed: true},
	}}
	s := suggest(t, plan, guests, false)
	assert.Equal(t, plan.Places, s.Places)
	assert.Equal(t, []string{IssueCrowded}, kinds(s.Issues))
	assert.Equal(t, "Table 1 has 2 people for 1 places.", s.Issues[0].Text)
}

// A plan is silent about a divided party only when the host divided it.
func TestSplitByHandAndByAccident(t *testing.T) {
	guests := party("a", "Anna", "Ben", "*Tom")
	at := func(table string, fixed bool) Place { return Place{Table: table, Fixed: fixed} }
	for name, tc := range map[string]struct {
		places []Place
		kinds  []string
	}{
		"a child joins a party seated by hand":   {[]Place{at("1", true), at("1", true), at("2", false)}, []string{IssueSplit}},
		"the host put one person elsewhere":      {[]Place{at("1", false), at("1", false), at("2", true)}, nil},
		"the host chose all places":              {[]Place{at("1", true), at("3", true), at("2", true)}, nil},
		"nobody can say who is away from whom":   {[]Place{at("1", true), at("2", false)}, []string{IssueSplit}},
		"one by hand and one by accident":        {[]Place{at("1", false), at("3", true), at("2", false)}, []string{IssueSplit}},
		"together at a table chosen by the host": {[]Place{at("1", true), at("1", false), at("1", false)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			some := guests[:len(tc.places)]
			plan := &Plan{Tables: []Table{table("1", 4), table("2", 4), table("3", 4)}, Places: map[string]Place{}}
			for i, place := range tc.places {
				plan.Places[some[i].ID] = place
			}
			plan.tidy(some)
			assert.Equal(t, tc.kinds, kinds(plan.issues(some)))
		})
	}
}

func TestGrownUpsAtTheChildrensTableAreReported(t *testing.T) {
	// Tom and Tim were children when they got their places.
	guests := slices.Concat(party("a", "Anna", "Tom", "Tim"), party("b", "*Eva"))
	kids := table("2", 4)
	kids.Name, kids.Children = "Kids", true
	plan := &Plan{Tables: []Table{table("1", 4), kids}, Places: map[string]Place{
		"Anna": {Table: "1"}, "Tom": {Table: "2"}, "Tim": {Table: "2", Fixed: true}, "Eva": {Table: "2"},
	}}
	plan.tidy(guests)
	issues := plan.issues(guests)
	require.Contains(t, kinds(issues), IssueGrownUps)
	i := slices.Index(kinds(issues), IssueGrownUps)
	assert.Equal(t, "Tom and Tim are not children, but sit at Kids.", issues[i].Text)
	assert.Equal(t, []string{"Tom", "Tim"}, issues[i].People)
	// The planner can only move the one whom the host did not fix.
	s := suggest(t, plan, guests, true)
	assert.Equal(t, []Move{{"Tom", "2", "1"}}, s.Moves)
}

func TestPlanCheck(t *testing.T) {
	for want, change := range map[string]func(*Plan){
		"id of its own":      func(p *Plan) { p.Tables[1].ID = "1" },
		"needs a name":       func(p *Plan) { p.Tables[0].Name = " " },
		"1 to 500 seats":     func(p *Plan) { p.Tables[0].Seats = 0 },
		"round, long":        func(p *Plan) { p.Tables[0].Shape = "star" },
		"together or apart":  func(p *Plan) { p.Rules = []Rule{{ID: "x", Kind: "near"}} },
		"maybe and pending":  func(p *Plan) { p.Include = []string{"declined"} },
		"include can have":   func(p *Plan) { p.Include = []string{"maybe", "maybe"} },
		"at most 300 tables": func(p *Plan) { p.Tables = make([]Table, 301) },
		"at most 50 people":  func(p *Plan) { p.Rules = []Rule{{ID: "x", Kind: RuleApart, People: make([]string, 51)}} },
		"each wish needs an": func(p *Plan) { p.Rules = []Rule{{Kind: RuleApart}} },
		"at most 300 wishes": func(p *Plan) { p.Rules = make([]Rule, 301) },
	} {
		plan := &Plan{Tables: []Table{table("1", 4), table("2", 4)}}
		require.NoError(t, plan.check())
		change(plan)
		assert.ErrorContains(t, plan.check(), want)
	}
}

// Whatever guests and the host do, everybody who comes has one place or is
// listed as without one, and nobody else has any.
func TestRandomChangesLoseNobody(t *testing.T) {
	sequences := 200
	if n, err := strconv.Atoi(os.Getenv("SEATING_SEQUENCES")); err == nil {
		sequences = n
	}
	quick := effort{rounds: 2, steps: 300}
	for seed := range sequences {
		rng := rand.New(rand.NewPCG(uint64(seed), 5))
		next := 0
		newGuest := func(party string) Guest {
			next++
			return Guest{
				ID: strconv.Itoa(next), Name: "P" + strconv.Itoa(next), Party: party, Child: rng.IntN(4) == 0,
				Status: []string{"attending", "attending", "attending", "maybe", "declined", "pending"}[rng.IntN(6)],
			}
		}
		var guests []Guest
		join := func() {
			party := "p" + strconv.Itoa(next)
			for range 1 + rng.IntN(5) {
				guests = append(guests, newGuest(party))
			}
		}
		for range 1 + rng.IntN(8) {
			join()
		}
		plan := &Plan{Places: map[string]Place{}, Needs: map[string]Need{}}
		for i := range rng.IntN(6) {
			plan.Tables = append(plan.Tables, Table{ID: fmt.Sprint("t", i), Name: "T", Shape: ShapeRound, Seats: 1 + rng.IntN(8), Children: rng.IntN(5) == 0})
		}
		for step := range 12 {
			var some string
			if len(guests) > 0 {
				some = guests[rng.IntN(len(guests))].ID
			}
			switch rng.IntN(10) {
			case 0:
				join()
			case 1: // somebody leaves
				guests = slices.DeleteFunc(guests, func(g Guest) bool { return g.ID == some })
			case 2: // a party replies differently
				for i := range guests {
					if guests[i].Party == guests[rng.IntN(len(guests))].Party {
						guests[i].Status = []string{"attending", "maybe", "declined"}[rng.IntN(3)]
					}
				}
			case 3: // the host puts somebody somewhere, also where no seat is free
				if len(plan.Tables) > 0 {
					plan.Places[some] = Place{Table: plan.Tables[rng.IntN(len(plan.Tables))].ID, Fixed: rng.IntN(3) > 0}
				}
			case 4:
				plan.Rules = append(plan.Rules, Rule{ID: fmt.Sprint("r", next, step), Kind: []string{RuleApart, RuleTogether}[rng.IntN(2)], People: []string{some, "1", "2", some}})
			case 5:
				plan.Needs[some] = Need{Front: rng.IntN(2) == 0, Accessible: rng.IntN(2) == 0, WithFamily: rng.IntN(2) == 0}
			case 6:
				if len(plan.Tables) > 0 {
					plan.Tables = slices.Delete(plan.Tables, 0, 1)
				} else {
					plan.Tables = append(plan.Tables, Table{ID: fmt.Sprint("n", step), Name: "N", Shape: ShapeLong, Seats: 6})
				}
			case 7:
				plan.Include = [][]string{nil, {"maybe"}, {"maybe", "pending"}}[rng.IntN(3)]
			case 8:
				if len(plan.Tables) > 0 {
					plan.Tables[0].Seats = 1 + rng.IntN(8)
				}
			}
			require.NoError(t, plan.check())
			plan.tidy(guests)
			before := plan.Places
			fixed := map[string]int{}
			for _, place := range before {
				if place.Fixed {
					fixed[place.Table]++
				}
			}
			s, err := plan.suggest(context.Background(), guests, rng.IntN(3) > 0, &quick)
			require.NoError(t, err)

			unseated := []string{}
			for _, issue := range s.Issues {
				if issue.Kind == IssueUnseated {
					unseated = issue.People
				}
			}
			coming, count := 0, map[string]int{}
			for _, g := range guests {
				place, seated := s.Places[g.ID]
				if !plan.coming(g) {
					require.False(t, seated, "sequence %d: a place for somebody who does not come", seed)
					continue
				}
				coming++
				count[place.Table]++
				if len(plan.Tables) > 0 {
					require.NotEqual(t, seated, slices.Contains(unseated, g.ID), "sequence %d: %s is lost", seed, g.ID)
				}
				if before[g.ID].Fixed {
					require.Equal(t, before[g.ID], place, "sequence %d: a fixed person moved", seed)
				}
			}
			require.Len(t, s.Places, coming-count[""], "sequence %d: a place for nobody", seed)
			for _, table := range plan.Tables {
				require.LessOrEqual(t, count[table.ID], max(table.Seats, fixed[table.ID]), "sequence %d: two people on one chair", seed)
			}
			for _, m := range s.Moves {
				require.Equal(t, before[m.Person].Table, m.From)
				require.Equal(t, s.Places[m.Person].Table, m.To)
			}
			if rng.IntN(4) > 0 {
				plan.Places = s.Places
			}
		}
	}
}
