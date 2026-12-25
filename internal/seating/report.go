package seating

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Issue is something about a plan that the host may want to know: somebody
// without a place, or a wish that is not met.
type Issue struct {
	Kind   string   `json:"kind"`
	Text   string   `json:"text"`
	Reason string   `json:"reason,omitempty"` // why it cannot be met, when that is certain
	People []string `json:"people"`
	Table  string   `json:"table,omitempty"`
	Rule   string   `json:"rule,omitempty"`
}

// Kinds of Issue, the most important first.
const (
	IssueUnseated   = "unseated"
	IssueCrowded    = "crowded"
	IssueApart      = "apart"
	IssueSplit      = "split"
	IssueAccessible = "accessible"
	IssueTogether   = "together"
	IssueFront      = "front"
	IssueGrownUps   = "grownups"
	IssueChildren   = "children"
)

// issues lists what is not as it should be in a tidy plan.
func (plan *Plan) issues(guests []Guest) []Issue {
	p, people := plan.problem(guests)
	out := []Issue{}
	add := func(kind, text, reason string, who []int, table, rule string) {
		issue := Issue{Kind: kind, Text: text, Reason: reason, Table: table, Rule: rule, People: []string{}}
		for _, i := range who {
			issue.People = append(issue.People, people[i].ID)
		}
		out = append(out, issue)
	}
	named := func(who []int) string { return list(who, func(i int) string { return people[i].Name }) }

	seats, seatsForAll, largest := 0, 0, 0
	count := make([]int, len(p.tables))
	for _, t := range p.at {
		if t != nowhere {
			count[t]++
		}
	}
	for _, t := range p.tables {
		seats += t.Seats
		if !t.Children {
			seatsForAll += t.Seats
			largest = max(largest, t.Seats)
		}
	}
	where := func(match func(i int) bool) (who []int) {
		for i := range people {
			if match(i) {
				who = append(who, i)
			}
		}
		return who
	}

	if who := where(func(i int) bool { return p.at[i] == nowhere }); len(who) > 0 && len(p.tables) > 0 {
		reason := ""
		big := len(where(func(i int) bool { return !p.people[i].little }))
		if len(people) > seats {
			reason = fmt.Sprintf("There are %d places for %d people.", seats, len(people))
		} else if big > seatsForAll {
			reason = fmt.Sprintf("Without the children's tables there are %d places for %d people.", seatsForAll, big)
		}
		add(IssueUnseated, fmt.Sprintf("%s %s no place yet.", named(who), have(len(who))), reason, who, "", "")
	}
	for t, table := range p.tables {
		if count[t] > table.Seats {
			add(IssueCrowded, fmt.Sprintf("%s has %d people for %d places.", table.Name, count[t], table.Seats), "",
				where(func(i int) bool { return p.at[i] == t }), table.ID, "")
		}
	}

	index := map[string]int{}
	for i, g := range people {
		index[g.ID] = i
	}
	members := func(r Rule) (group []int) {
		for _, id := range r.People {
			if i, ok := index[id]; ok {
				group = append(group, i)
			}
		}
		return group
	}
	for _, r := range plan.Rules {
		if r.Kind != RuleApart {
			continue
		}
		group := members(r)
		for t, table := range p.tables {
			var who []int
			fixed := true
			for _, i := range group {
				if p.at[i] == t {
					who = append(who, i)
					fixed = fixed && p.people[i].fixed
				}
			}
			if len(who) < 2 {
				continue
			}
			reason := ""
			if fixed {
				reason = "You fixed their places yourself."
			} else if len(group) > len(p.tables) {
				reason = fmt.Sprintf("There are %d people to keep apart and %d tables.", len(group), len(p.tables))
			}
			add(IssueApart, fmt.Sprintf("%s are at %s, but should be kept apart.", named(who), table.Name), reason, who, table.ID, r.ID)
		}
	}

	// Who should not be with whom. Going through all pairs for each party would
	// take long with many wishes.
	enemies := map[int][]int{}
	for _, pair := range p.apart {
		enemies[pair[0]] = append(enemies[pair[0]], pair[1])
		enemies[pair[1]] = append(enemies[pair[1]], pair[0])
	}

	parties := map[int][]int{}
	for i, who := range p.people {
		parties[who.party] = append(parties[who.party], i)
	}
	for party := range len(parties) {
		all := parties[party]
		tables := map[int]int{}
		for _, i := range all {
			if t := p.at[i]; t != nowhere && (!p.people[i].little || !p.tables[t].Children) {
				tables[t]++
			}
		}
		if len(tables) < 2 {
			continue
		}
		if !p.dividedByAccident(all, tables) {
			continue
		}
		reason := ""
		if len(all) > largest {
			reason = fmt.Sprintf("They are %d, and the largest table has %d places.", len(all), largest)
		} else if slices.ContainsFunc(all, func(i int) bool {
			return slices.ContainsFunc(enemies[i], func(j int) bool { return p.people[j].party == party })
		}) {
			reason = "Some of them should be kept apart."
		}
		add(IssueSplit, fmt.Sprintf("The party of %s sits at %d tables.", people[all[0]].PartyName, len(tables)), reason, all, "", "")
	}

	for t, table := range p.tables {
		if !table.Children {
			continue
		}
		// Also those who were children when they got the place.
		who := where(func(i int) bool { return p.at[i] == t && !people[i].Child })
		if len(who) == 0 {
			continue
		}
		reason := ""
		if !slices.ContainsFunc(who, func(i int) bool { return !p.people[i].fixed }) {
			reason = "You fixed their places yourself."
		}
		text := fmt.Sprintf("%s are not children, but sit at %s.", named(who), table.Name)
		if len(who) == 1 {
			text = fmt.Sprintf("%s is not a child, but sits at %s.", named(who), table.Name)
		}
		add(IssueGrownUps, text, reason, who, table.ID, "")
	}

	flagged := func(need func(person) bool, has func(Table) bool) (missing []int, wanted, places int) {
		wanted = len(where(func(i int) bool { return need(p.people[i]) }))
		for _, t := range p.tables {
			if has(t) {
				places += t.Seats
			}
		}
		missing = where(func(i int) bool { return need(p.people[i]) && p.at[i] != nowhere && !has(p.tables[p.at[i]]) })
		return missing, wanted, places
	}
	if who, wanted, places := flagged(func(who person) bool { return who.accessible }, func(t Table) bool { return t.Accessible }); len(who) > 0 {
		reason := ""
		if places == 0 {
			reason = "No table is marked as easy to reach."
		} else if places < wanted {
			reason = fmt.Sprintf("The tables that are easy to reach have %d places for %d people.", places, wanted)
		}
		add(IssueAccessible, fmt.Sprintf("%s %s a place that is easy to reach.", named(who), need(len(who))), reason, who, "", "")
	}

	for _, r := range plan.Rules {
		if r.Kind != RuleTogether {
			continue
		}
		group := members(r)
		tables := map[int]bool{}
		seated := 0
		for _, i := range group {
			if p.at[i] != nowhere {
				tables[p.at[i]] = true
				seated++
			}
		}
		if len(tables) < 2 || seated < len(group) {
			continue // Who has no place yet is in another issue.
		}
		add(IssueTogether, fmt.Sprintf("%s wish to sit together, but are at %d tables.", named(group), len(tables)),
			p.whyNotTogether(group, parties, enemies, largest, people), group, "", r.ID)
	}

	if who, wanted, places := flagged(func(who person) bool { return who.front }, func(t Table) bool { return t.Front }); len(who) > 0 {
		reason := ""
		if places == 0 {
			reason = "No table is marked as near the front."
		} else if places < wanted {
			reason = fmt.Sprintf("The tables near the front have %d places for %d people.", places, wanted)
		}
		add(IssueFront, fmt.Sprintf("%s would like to sit near the front.", named(who)), reason, who, "", "")
	}
	if who, wanted, places := flagged(func(who person) bool { return who.little }, func(t Table) bool { return t.Children }); len(who) > 0 {
		reason := ""
		if places < wanted {
			reason = fmt.Sprintf("It has %d places for %d children.", places, wanted)
		}
		add(IssueChildren, fmt.Sprintf("%s %s not at the children's table.", named(who), are(len(who))), reason, who, "", "")
	}
	return out
}

// dividedByAccident reports whether somebody of a divided party is away from most
// of the others without the host's doing. tables has how many sit at each table.
// When two tables have as many, either can be the one that is away.
func (p *problem) dividedByAccident(party []int, tables map[int]int) bool {
	most := 0
	for _, n := range tables {
		most = max(most, n)
	}
	for main, n := range tables {
		if n == most && slices.ContainsFunc(party, func(i int) bool {
			t := p.at[i]
			return t != main && tables[t] > 0 && !p.people[i].fixed && (!p.people[i].little || !p.tables[t].Children)
		}) {
			return true
		}
	}
	return false
}

// whyNotTogether says why a group cannot be at one table, or "" when nothing is
// certain.
func (p *problem) whyNotTogether(group []int, parties, enemies map[int][]int, largest int, people []Guest) string {
	come := map[int]bool{} // the group with their parties
	for _, i := range group {
		for _, j := range parties[p.people[i].party] {
			if !p.people[j].little {
				come[j] = true
			}
		}
	}
	for _, a := range slices.Sorted(maps.Keys(come)) {
		for _, b := range enemies[a] {
			if come[b] {
				return fmt.Sprintf("%s and %s should be kept apart.", people[a].Name, people[b].Name)
			}
		}
	}
	if len(come) > largest {
		return fmt.Sprintf("With their parties they are %d, and the largest table has %d places.", len(come), largest)
	}
	fixed := map[int]bool{}
	for i := range come {
		if p.people[i].fixed {
			fixed[p.at[i]] = true
		}
	}
	if len(fixed) > 1 {
		return "You fixed their places yourself."
	}
	return ""
}

// list joins names as in "Anna, Ben and 3 others".
func list(who []int, name func(int) string) string {
	const most = 4
	names := make([]string, 0, most+1)
	for _, i := range who {
		if len(names) == most && len(who) > most+1 {
			names = append(names, fmt.Sprintf("%d others", len(who)-most))
			break
		}
		names = append(names, name(i))
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func are(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func have(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}

func need(n int) string {
	if n == 1 {
		return "needs"
	}
	return "need"
}
