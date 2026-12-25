package seating

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wedding makes up a wedding of about n people. Its tables have the given seats
// for each person, 1 for a room without a free chair.
func wedding(seed uint64, n int, seatsEach float64) *problem {
	rng := rand.New(rand.NewPCG(seed, 7))
	p := &problem{}
	for party := 0; len(p.people) < n; party++ {
		size := min([]int{1, 1, 2, 2, 2, 2, 3, 3, 4, 4, 5, 6}[rng.IntN(12)], n-len(p.people))
		for i := range size {
			p.people = append(p.people, person{party: party, little: i >= 2 && rng.IntN(3) > 0})
		}
	}
	size := []int{4, 6, 8, 10, 12}
	if n < 20 {
		size = []int{3, 4, 5, 6}
	}
	little := 0
	for _, who := range p.people {
		if who.little {
			little++
		}
	}
	seats := 0
	if little >= 3 && rng.IntN(2) == 0 {
		p.tables = append(p.tables, Table{Seats: little, Children: true})
		seats = little
	} else {
		for i := range p.people {
			p.people[i].little = false
		}
	}
	for float64(seats) < seatsEach*float64(n) {
		t := Table{Seats: size[rng.IntN(len(size))], Front: rng.IntN(4) == 0, Accessible: rng.IntN(3) == 0}
		p.tables = append(p.tables, t)
		seats += t.Seats
	}
	for range n / 12 {
		p.people[rng.IntN(n)].front = true
	}
	for range n / 30 {
		p.people[rng.IntN(n)].accessible = true
	}
	for range 1 + n/12 {
		a, b := rng.IntN(n), rng.IntN(n)
		if p.people[a].party != p.people[b].party {
			p.apart = append(p.apart, [2]int{a, b})
		}
	}
	for range 1 + n/12 {
		group := rng.Perm(n)[:min(n, 2+rng.IntN(2)*rng.IntN(4))]
		p.together = append(p.together, group)
	}
	p.at = make([]int, n)
	for i := range p.at {
		p.at[i] = nowhere
	}
	return p
}

// greedy is the plan a patient person makes from the list: the largest party
// first, each at the best table that takes all of it, and what is left over
// wherever there is a chair.
func (p *problem) greedy() []int {
	at := slices.Clone(p.at)
	parties := map[int][]int{}
	free := make([]int, len(p.tables))
	for t, table := range p.tables {
		free[t] = table.Seats
	}
	for i, t := range at {
		if t != nowhere {
			free[t]--
			continue
		}
		key := p.people[i].party * 2
		if p.people[i].little {
			key++
		}
		parties[key] = append(parties[key], i)
	}
	order := make([]int, 0, len(parties))
	for key := range parties {
		order = append(order, key)
	}
	slices.SortFunc(order, func(a, b int) int {
		if d := len(parties[b]) - len(parties[a]); d != 0 {
			return d
		}
		return a - b
	})
	seat := func(people []int) bool {
		best, bestScore := nowhere, Score{}
		for t := range p.tables {
			if free[t] < len(people) || p.tables[t].Children && !p.people[people[0]].little {
				continue
			}
			for _, i := range people {
				at[i] = t
			}
			// Everybody without a place yet counts alike at each table.
			if s := p.score(at, nil); best == nowhere || s.compare(bestScore) < 0 {
				best, bestScore = t, s
			}
		}
		for _, i := range people {
			at[i] = best
		}
		if best != nowhere {
			free[best] -= len(people)
		}
		return best != nowhere
	}
	for _, key := range order {
		if !seat(parties[key]) {
			for _, i := range parties[key] {
				seat([]int{i})
			}
		}
	}
	return at
}

// exact returns the best score there is, person by person. It gives up what
// cannot get better than bound.
func (p *problem) exact(home []int, bound Score) Score {
	n := len(p.people)
	at := slices.Clone(p.at)
	free := make([]int, len(p.tables))
	for t, table := range p.tables {
		free[t] = table.Seats
	}
	for i, who := range p.people {
		if who.fixed {
			free[at[i]]--
		} else {
			at[i] = nowhere
		}
	}
	// What the people up to i already cost. Nobody after them makes it cheaper.
	soFar := func(i int) Score {
		part := &problem{people: p.people[:i], tables: p.tables}
		for _, pair := range p.apart {
			if max(pair[0], pair[1]) < i {
				part.apart = append(part.apart, pair)
			}
		}
		s := part.score(at[:i], home)
		s.Wishes, s.Uneven = 0, 0
		for j, who := range p.people[:i] {
			if at[j] != nowhere && who.front && !p.tables[at[j]].Front {
				s.Wishes += wishFront
			}
		}
		for _, group := range p.together {
			for x, a := range group {
				for _, b := range group[:x] {
					if max(a, b) < i && (at[a] == nowhere || at[a] != at[b]) {
						s.Wishes += wishTogether * 2 / float64(len(group))
					}
				}
			}
		}
		return s
	}
	var visit func(i int)
	visit = func(i int) {
		if soFar(i).compare(bound) >= 0 {
			return
		}
		if i == n {
			if s := p.score(at, home); s.compare(bound) < 0 {
				bound = s
			}
			return
		}
		if p.people[i].fixed {
			visit(i + 1)
			return
		}
		for t := range p.tables {
			if free[t] > 0 && (!p.tables[t].Children || p.people[i].little) {
				free[t]--
				at[i] = t
				visit(i + 1)
				free[t]++
			}
		}
		at[i] = nowhere
		visit(i + 1)
	}
	visit(0)
	return bound
}

// check fails when a plan breaks what no plan may break.
func (p *problem) check(t *testing.T, at []int) {
	t.Helper()
	require.Len(t, at, len(p.people))
	count := make([]int, len(p.tables))
	fixed := make([]int, len(p.tables))
	for i, table := range at {
		if p.people[i].fixed {
			require.Equal(t, p.at[i], table, "a fixed person moved")
			fixed[table]++
		}
		if table != nowhere {
			count[table]++
			require.True(t, !p.tables[table].Children || p.people[i].little || p.people[i].fixed, "an adult at the children's table")
		}
	}
	for table, n := range count {
		require.LessOrEqual(t, n, max(p.tables[table].Seats, fixed[table]))
	}
}

func TestReportWeddings(t *testing.T) {
	if os.Getenv("SEATING_REPORT") == "" {
		t.Skip("SEATING_REPORT is not set")
	}
	var first, count int
	_, err := fmt.Sscan(os.Getenv("SEATING_REPORT"), &first, &count)
	require.NoError(t, err)
	ctx := context.Background()

	optimal, small, gap := 0, 0, 0.0
	hard := 0
	for seed := first; seed < first+count; seed++ {
		rng := rand.New(rand.NewPCG(uint64(seed), 1))
		p := wedding(uint64(seed), 7+rng.IntN(4), []float64{1, 1.1, 1.3}[rng.IntN(3)])
		if len(p.tables) > 4 {
			continue
		}
		at, got := p.solve(ctx, nil, p.enough())
		p.check(t, at)
		small++
		want := p.exact(nil, got)
		if want.compare(got) == 0 {
			optimal++
		} else {
			w, g := want, got
			w.Wishes, g.Wishes, w.Uneven, g.Uneven = 0, 0, 0, 0
			if w.compare(g) != 0 {
				hard++
			}
			gap += got.Wishes - want.Wishes
			fmt.Printf("seed %d: got %+v, best %+v\n", seed, got, want)
		}
	}
	fmt.Printf("small weddings: %d of %d at the exact optimum, %d worse in more than wishes\n", optimal, small, hard)

	for _, n := range []int{60, 120, 300, 1000} {
		for _, seats := range []float64{1, 1.05, 1.15} {
			wins, ties, losses := 0, 0, 0
			var us, them Score
			var slowest time.Duration
			for seed := first; seed < first+max(1, count/(3+n/60)); seed++ {
				p := wedding(uint64(seed), n, seats)
				started := time.Now()
				at, got := p.solve(ctx, nil, p.enough())
				slowest = max(slowest, time.Since(started))
				p.check(t, at)
				simple := p.score(p.greedy(), nil)
				switch c := got.compare(simple); {
				case c < 0:
					wins++
				case c == 0:
					ties++
				default:
					losses++
				}
				us, them = add(us, got), add(them, simple)
			}
			fmt.Printf("%4d people, %.2f seats each: %d better, %d same, %d worse than greedy; slowest %.1fs\n      planner %+v\n      greedy  %+v\n",
				n, seats, wins, ties, losses, slowest.Seconds(), us, them)
		}
	}
}

// upset changes a plan as life does: some cancel, a party joins, two fall out,
// and the host has fixed some places. It returns where people sit now.
func (p *problem) upset(rng *rand.Rand, at []int, leave, join int) []int {
	home := slices.Clone(at)
	drop := func(i int) {
		p.people = slices.Delete(p.people, i, i+1)
		home = slices.Delete(home, i, i+1)
		renumber := func(j int) int {
			if j > i {
				return j - 1
			}
			return j
		}
		p.apart = slices.DeleteFunc(p.apart, func(pair [2]int) bool { return pair[0] == i || pair[1] == i })
		for k, pair := range p.apart {
			p.apart[k] = [2]int{renumber(pair[0]), renumber(pair[1])}
		}
		for k, group := range p.together {
			group = slices.DeleteFunc(slices.Clone(group), func(j int) bool { return j == i })
			for x := range group {
				group[x] = renumber(group[x])
			}
			p.together[k] = group
		}
	}
	for range leave {
		drop(rng.IntN(len(p.people)))
	}
	for i := range p.people {
		p.people[i].fixed = home[i] != nowhere && rng.IntN(6) == 0
	}
	for range join {
		p.people = append(p.people, person{party: 100000})
		home = append(home, nowhere)
	}
	if a, b := rng.IntN(len(p.people)), rng.IntN(len(p.people)); p.people[a].party != p.people[b].party {
		p.apart = append(p.apart, [2]int{a, b})
	}
	p.at = home
	return home
}

func TestReportRepairs(t *testing.T) {
	if os.Getenv("SEATING_REPORT") == "" {
		t.Skip("SEATING_REPORT is not set")
	}
	var first, count int
	_, err := fmt.Sscan(os.Getenv("SEATING_REPORT"), &first, &count)
	require.NoError(t, err)
	ctx := context.Background()
	small, optimal, moreMoves, hard := 0, 0, 0, 0
	for seed := first; seed < first+count; seed++ {
		rng := rand.New(rand.NewPCG(uint64(seed), 3))
		p := wedding(uint64(seed), 8+rng.IntN(3), []float64{1, 1.1, 1.3}[rng.IntN(3)])
		if len(p.tables) > 4 {
			continue
		}
		at, _ := p.solve(ctx, nil, p.enough())
		home := p.upset(rng, at, 1+rng.IntN(3), rng.IntN(3))
		at, got := p.solve(ctx, home, p.enough())
		p.check(t, at)
		small++
		want := p.exact(home, got)
		if want.compare(got) == 0 {
			optimal++
			continue
		}
		w, g := want, got
		w.Wishes, g.Wishes, w.Uneven, g.Uneven = 0, 0, 0, 0
		if w.compare(g) != 0 {
			moreMoves++
			w.Moves, g.Moves = 0, 0
			if w.compare(g) != 0 {
				hard++
			}
		}
		fmt.Printf("repair seed %d: got %+v, best %+v\n", seed, got, want)
	}
	fmt.Printf("small repairs: %d of %d at the exact optimum, %d need more moves or worse, %d worse\n", optimal, small, moreMoves, hard)

	for _, n := range []int{120, 1000} {
		var repaired, again Score
		var slowest time.Duration
		runs := max(1, count/(3+n/60))
		for seed := first; seed < first+runs; seed++ {
			rng := rand.New(rand.NewPCG(uint64(seed), 3))
			p := wedding(uint64(seed), n, 1.05)
			at, _ := p.solve(ctx, nil, p.enough())
			home := p.upset(rng, at, n/20, 4)
			started := time.Now()
			at, got := p.solve(ctx, home, p.enough())
			slowest = max(slowest, time.Since(started))
			p.check(t, at)
			repaired = add(repaired, got)
			at, _ = p.solve(ctx, nil, p.enough())
			again = add(again, p.score(at, home))
		}
		fmt.Printf("%4d people, %d repairs, slowest %.1fs\n      repair    %+v\n      from zero %+v\n", n, runs, slowest.Seconds(), repaired, again)
	}
}

func add(a, b Score) Score {
	return Score{a.Unseated + b.Unseated, a.Apart + b.Apart, a.Splits + b.Splits, a.Accessible + b.Accessible, a.Moves + b.Moves, a.Wishes + b.Wishes, a.Uneven + b.Uneven, a.wishesFirst}
}

// The first four lines of the score are what the planner promises. Wishes may
// be a little off; TestReportWeddings counts how often.
func TestSmallWeddingsAreOptimal(t *testing.T) {
	ctx := context.Background()
	for seed := uint64(200); seed < 230; seed++ {
		p := wedding(seed, 9, 1+float64(seed%3)/10)
		if len(p.tables) > 3 {
			continue
		}
		at, got := p.solve(ctx, nil, p.enough())
		p.check(t, at)
		assert.Equal(t, got, p.score(at, nil))
		want := p.exact(nil, got)
		got.Wishes, want.Wishes, got.Uneven, want.Uneven = 0, 0, 0, 0
		assert.Equal(t, want, got, "seed %d", seed)

		home := p.upset(rand.New(rand.NewPCG(seed, 2)), at, 2, int(seed%3))
		at, got = p.solve(ctx, home, p.enough())
		p.check(t, at)
		want = p.exact(home, got)
		got.Wishes, want.Wishes, got.Uneven, want.Uneven = 0, 0, 0, 0
		assert.Equal(t, want, got, "repair of seed %d", seed)

		p.wishesFirst = true
		at, got = p.solve(ctx, home, p.enough())
		p.check(t, at)
		want = p.exact(home, got)
		got.Uneven, want.Uneven = 0, 0
		assert.Equal(t, want, got, "repair for the wishes of seed %d", seed)
	}
}

func TestLargeWeddingInSeconds(t *testing.T) {
	p := wedding(1, 1000, 1.1)
	started := time.Now()
	at, got := p.solve(context.Background(), nil, p.enough())
	assert.Less(t, time.Since(started), 30*time.Second, "usually 4 seconds")
	p.check(t, at)
	got.Accessible, got.Wishes, got.Uneven = 0, 0, 0
	assert.Equal(t, Score{}, got)

	// It also stops when nobody waits any more.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started = time.Now()
	at, _ = p.solve(ctx, nil, effort{rounds: 1000, steps: 100000})
	assert.Less(t, time.Since(started), 5*time.Second)
	p.check(t, at)
}
