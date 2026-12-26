package seating

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yannkr/openrsvp/internal/errcode"
)

// Limits of a plan. They are far above any real party and keep one request from
// occupying the server.
const (
	maxTables      = 300
	maxSeats       = 500
	maxRules       = 300
	maxRulePeople  = 50
	maxAllRules    = 3000 // people in all rules together
	maxTableName   = 60
	maxPlanPeople  = 2000
	maxIDLen       = 60
	statusMaybe    = "maybe"
	statusPending  = "pending"
	statusComing   = "attending"
	roomPercentage = 100
)

// check refuses what no page of ours sends, and brings the rest into one form.
func (plan *Plan) check() error {
	if len(plan.Tables) > maxTables {
		return errcode.Validationf("a plan can have at most %d tables", maxTables)
	}
	if len(plan.Rules) > maxRules {
		return errcode.Validationf("a plan can have at most %d wishes", maxRules)
	}
	seen := map[string]bool{}
	for i := range plan.Tables {
		t := &plan.Tables[i]
		t.Name = strings.Join(strings.Fields(t.Name), " ")
		if t.ID == "" || len(t.ID) > maxIDLen || seen[t.ID] {
			return errcode.Validationf("each table needs an id of its own")
		}
		seen[t.ID] = true
		if t.Name == "" || utf8.RuneCountInString(t.Name) > maxTableName {
			return errcode.Validationf("each table needs a name of at most %d characters", maxTableName)
		}
		if t.Seats < 1 || t.Seats > maxSeats {
			return errcode.Validationf("a table has 1 to %d seats", maxSeats)
		}
		if t.Shape != ShapeRound && t.Shape != ShapeLong && t.Shape != ShapeSquare {
			return errcode.Validationf("the shape of a table is round, long or square")
		}
		t.X, t.Y = min(max(t.X, 0), roomPercentage), min(max(t.Y, 0), roomPercentage)
	}
	seen = map[string]bool{}
	all := 0
	for i := range plan.Rules {
		r := &plan.Rules[i]
		if r.ID == "" || len(r.ID) > maxIDLen || seen[r.ID] {
			return errcode.Validationf("each wish needs an id of its own")
		}
		seen[r.ID] = true
		if r.Kind != RuleTogether && r.Kind != RuleApart {
			return errcode.Validationf("a wish is together or apart")
		}
		if len(r.People) > maxRulePeople {
			return errcode.Validationf("a wish can be about at most %d people", maxRulePeople)
		}
		if all += len(r.People); all > maxAllRules {
			return errcode.Validationf("all wishes together can name at most %d people", maxAllRules)
		}
	}
	for i, status := range plan.Include {
		if i > 1 || status != statusMaybe && status != statusPending || slices.Contains(plan.Include[:i], status) {
			return errcode.Validationf("include can have maybe and pending, each once")
		}
	}
	return nil
}

// coming reports whether a guest gets a place.
func (plan *Plan) coming(g Guest) bool {
	return g.Status == statusComing || slices.Contains(plan.Include, g.Status)
}

// tidy removes what the plan says about people and tables that are gone. After
// it, everybody in Places comes and has a table that exists. Whoever comes and
// is not in Places has no place yet: nobody can be lost.
func (plan *Plan) tidy(guests []Guest) {
	tables := map[string]bool{}
	for _, t := range plan.Tables {
		tables[t.ID] = true
	}
	known, coming := map[string]bool{}, map[string]bool{}
	for _, g := range guests {
		known[g.ID] = true
		coming[g.ID] = plan.coming(g)
	}
	if plan.Tables == nil {
		plan.Tables = []Table{}
	}
	if plan.Include == nil {
		plan.Include = []string{}
	}
	places := map[string]Place{}
	for id, place := range plan.Places {
		if coming[id] && tables[place.Table] {
			places[id] = place
		}
	}
	plan.Places = places
	// Wishes stay for people who do not come now: they may change their mind.
	needs := map[string]Need{}
	for id, need := range plan.Needs {
		if known[id] && need != (Need{}) {
			needs[id] = need
		}
	}
	plan.Needs = needs
	rules := []Rule{}
	for _, r := range plan.Rules {
		var people []string
		for _, id := range r.People {
			if known[id] && !slices.Contains(people, id) {
				people = append(people, id)
			}
		}
		if len(people) > 1 {
			rules = append(rules, Rule{ID: r.ID, Kind: r.Kind, People: people})
		}
	}
	plan.Rules = rules
}

// problem turns a tidy plan into numbers. The second result has the guest of
// each person.
func (plan *Plan) problem(guests []Guest) (*problem, []Guest) {
	p := &problem{tables: plan.Tables}
	tables := map[string]int{}
	little := false
	for i, t := range plan.Tables {
		tables[t.ID] = i
		little = little || t.Children
	}
	var people []Guest
	index, parties := map[string]int{}, map[string]int{}
	for _, g := range guests {
		if !plan.coming(g) {
			continue
		}
		if _, ok := parties[g.Party]; !ok {
			parties[g.Party] = len(parties)
		}
		index[g.ID] = len(people)
		people = append(people, g)
		need := plan.Needs[g.ID]
		who := person{
			party:      parties[g.Party],
			front:      need.Front,
			accessible: need.Accessible,
			little:     little && g.Child && !need.WithFamily,
		}
		at := nowhere
		if place, ok := plan.Places[g.ID]; ok {
			at, who.fixed = tables[place.Table], place.Fixed
		}
		p.people = append(p.people, who)
		p.at = append(p.at, at)
	}
	for _, r := range plan.Rules {
		var group []int
		for _, id := range r.People {
			if i, ok := index[id]; ok {
				group = append(group, i)
			}
		}
		if len(group) < 2 {
			continue
		}
		if r.Kind == RuleTogether {
			p.together = append(p.together, group)
			continue
		}
		for i, a := range group {
			for _, b := range group[:i] {
				p.apart = append(p.apart, [2]int{b, a})
			}
		}
	}
	return p, people
}
