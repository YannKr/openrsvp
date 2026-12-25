package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yannkr/openrsvp/tests/replay/play"
)

// A group is one kind of difference with the parties where it comes first. What
// comes with it or later is often only a consequence, so it is just listed.
type group struct {
	kind    string
	parties int
	example *play.Party // the one that shows it soonest
	first   difference
	with    map[string]bool // other kinds in the same step
	later   map[string]bool
}

type report struct {
	*bench
	changes *changes
	parties int
	mu      sync.Mutex
	groups  map[string]*group
	meant   map[*change]int
	broken  map[string]int
	all     map[string]int
	crashes []string
	// Shrinking all examples together takes no longer than this.
	shrinkUntil time.Time
	differ      int // parties with a difference that is not declared
	stopped     int // parties that a declared change made another story
}

func (r *report) add(party *play.Party, x result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.meant == nil {
		r.meant, r.broken, r.all = map[*change]int{}, map[string]int{}, map[string]int{}
	}
	for m := range x.meant {
		r.meant[m]++
	}
	seen := map[string]bool{}
	for _, d := range x.broken {
		if !seen[d.kind] {
			r.broken[d.kind]++
			seen[d.kind] = true
		}
	}
	if x.stop <= len(party.Steps) {
		r.stopped++
	}
	if x.err != nil {
		r.crashes = append(r.crashes, fmt.Sprintf("party %d: %v", party.Seed, x.err))
	}
	if len(x.differs) == 0 {
		return
	}
	r.differ++
	d := x.differs[0]
	g := r.groups[d.kind]
	if g == nil {
		g = &group{kind: d.kind, with: map[string]bool{}, later: map[string]bool{}}
		r.groups[d.kind] = g
	}
	g.parties++
	if g.example == nil || d.step < g.first.step || d.step == g.first.step && party.Seed < g.example.Seed {
		g.example, g.first = party, d
	}
	counted := map[string]bool{}
	for _, l := range x.differs {
		if l.step > d.step {
			g.later[l.kind] = true
		} else if l.kind != d.kind {
			g.with[l.kind] = true
		}
		if !counted[l.kind] {
			r.all[l.kind]++
			counted[l.kind] = true
		}
	}
}

const shownGroups = 8

// print writes the report and says whether all is well.
func (r *report) print(shrink bool, work string) bool {
	for i := range r.changes.list {
		c := &r.changes.list[i]
		if r.old == nil || r.meant[c] == 0 && r.parties < 100 {
			continue
		}
		if r.meant[c] == 0 {
			fmt.Printf("declared, but not seen: %s (%s)\n", c.line, c.why)
		} else {
			if i == 0 || r.changes.list[i-1].why != c.why {
				fmt.Printf("meant: %s\n", c.why)
			}
			fmt.Printf("%7d parties: %s\n", r.meant[c], c.line)
		}
	}
	if r.stopped > 0 {
		fmt.Printf("%d of %d parties were compared to the end, the others up to a declared \"stop\"\n", r.parties-r.stopped, r.parties)
	}
	for _, kind := range sortedCount(r.broken) {
		fmt.Printf("in %d parties, %s\n", r.broken[kind], kind)
	}
	for i, c := range r.crashes {
		if i < 3 {
			fmt.Printf("\nCRASH, %s\n", c)
		}
	}
	if len(r.groups) == 0 {
		if len(r.crashes) == 0 {
			fmt.Println("no other difference")
		}
		return len(r.crashes) == 0
	}

	groups := make([]*group, 0, len(r.groups))
	for _, g := range r.groups {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].parties != groups[j].parties {
			return groups[i].parties > groups[j].parties
		}
		return groups[i].kind < groups[j].kind
	})
	r.shrinkUntil = time.Now().Add(2 * time.Minute)
	fmt.Printf("\n%d parties differ, in %d ways that changes.txt does not explain.\n", r.differ, len(groups))
	for i, g := range groups {
		if i == shownGroups {
			fmt.Printf("\nand %d more:\n", len(groups)-i)
		}
		if i >= shownGroups {
			fmt.Printf("  %s (%d parties)\n", g.kind, g.parties)
			continue
		}
		fmt.Printf("\n%d. %s\n   first difference in %d of %d parties", i+1, g.kind, g.parties, r.parties)
		if len(g.later) > 0 {
			fmt.Printf(", followed by %d others", len(g.later))
		}
		fmt.Println()
		for i, kind := range slices.Sorted(maps.Keys(g.with)) {
			if i == 12 {
				fmt.Printf("   and %d more\n", len(g.with)-i)
				break
			}
			fmt.Printf("   with it: %s\n", kind)
		}
		party, d := g.example, g.first
		if shrink {
			party, d = r.smallest(party, d)
		}
		r.story(party, d, work, i+1)
	}
	var all strings.Builder
	for _, kind := range sortedCount(r.all) {
		fmt.Fprintf(&all, "%5d %s\n", r.all[kind], kind)
	}
	list := filepath.Join(work, "differences.txt")
	if err := os.WriteFile(list, []byte(all.String()), 0o644); err != nil {
		fmt.Println(err)
	}
	fmt.Printf("\nAll %d kinds of difference, with the number of parties: %s\n", len(r.all), list)
	fmt.Println("If a difference is meant, add the lines above to tests/replay/changes.txt, with the reason.")
	return false
}

func sortedCount(m map[string]int) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] || m[keys[i]] == m[keys[j]] && keys[i] < keys[j] })
	return keys
}

func (r *report) story(party *play.Party, d difference, work string, n int) {
	fmt.Printf("   Party %d, %d steps:\n", party.Seed, len(party.Steps))
	for i, s := range party.Steps {
		if i > 25 && i != d.step {
			continue
		}
		who := s.Who
		if who == "" && s.Call != "" {
			who = "Somebody"
		}
		detail := s.Call
		if s.Body != nil {
			body, _ := json.Marshal(s.Body)
			detail += " " + cut(string(body), 160)
		}
		at := party.Start.Add(s.At).Format("2 Jan 15:04")
		mark := " "
		if i == d.step {
			mark = ">"
		}
		fmt.Printf("   %s %s  %s\n                     %s\n", mark, at, strings.TrimSpace(who+" "+s.Say), detail)
	}
	if d.step == len(party.Steps) {
		fmt.Println("   > a minute later")
	}
	for side, lines := range [][]string{d.old, d.new} {
		for i, l := range lines {
			if i == 6 {
				fmt.Printf("          and %d more lines\n", len(lines)-i)
				break
			}
			fmt.Printf("     %s: %s\n", []string{"old", "new"}[side], cut(l, 300))
		}
	}
	file := filepath.Join(work, fmt.Sprintf("difference-%d.json", n))
	raw, err := json.MarshalIndent(party, "", " ")
	if err == nil {
		err = os.WriteFile(file, raw, 0o644)
	}
	if err != nil {
		fmt.Println("   could not save it:", err)
		return
	}
	again := "go run ./tests/replay"
	if r.old != nil {
		again += " -old " + r.old.name
	} else {
		again += " -alone"
	}
	if rel, err := filepath.Rel(filepath.Dir(work), file); err == nil {
		file = rel
	}
	fmt.Printf("   Once more: %s -new %s -party %s\n", again, r.new.name, file)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// smallest leaves out every step without which the difference still shows.
func (r *report) smallest(party *play.Party, d difference) (*play.Party, difference) {
	try := func(steps []play.Step) *difference {
		p := *party
		p.Steps = steps
		for _, x := range r.compare(&p, r.changes).differs {
			if x.kind == d.kind {
				return &x
			}
		}
		return nil
	}
	steps := party.Steps
	if d.step+1 < len(steps) {
		if x := try(steps[:d.step+1]); x != nil {
			steps, d = steps[:d.step+1], *x
		}
	}
	until := time.Now().Add(30 * time.Second)
	if r.shrinkUntil.Before(until) {
		until = r.shrinkUntil
	}
	for size := (len(steps) + 1) / 2; size > 0; size /= 2 {
		for at := 0; at < len(steps) && time.Now().Before(until); {
			// Try the next few places at once and keep the first that works.
			var tries [][]play.Step
			for i := range r.jobs {
				if from := at + i*size; from < len(steps) {
					tries = append(tries, append(append([]play.Step{}, steps[:from]...), steps[min(len(steps), from+size):]...))
				}
			}
			found := make([]*difference, len(tries))
			r.each(len(tries), func(i int) { found[i] = try(tries[i]) })
			at += len(tries) * size
			for i, x := range found {
				if x != nil {
					steps, d = tries[i], *x
					at -= (len(tries) - i) * size
					break
				}
			}
		}
	}
	p := *party
	p.Steps = steps
	return &p, d
}
