package seating

import (
	"cmp"
	"context"
	"math"
	"math/rand/v2"
	"slices"
)

// The planner seats everybody and then meets as much as it can of the rest, in
// this order: a rule that keeps people apart, no party at two tables, a place
// that somebody needs, then the wishes. A lower line never costs a higher one.
//
// Parties are its smallest units, because they should stay together. It cuts one
// only when there is no other way: a party larger than the largest table, a rule
// that keeps two of its own people apart, or tables that cannot be filled with
// whole parties.

const nowhere = -1

// problem is a plan in numbers. A person and a table are positions in slices.
type problem struct {
	people []person
	tables []Table
	// at is the table of each person, or nowhere.
	at       []int
	together [][]int
	apart    [][2]int
	// wishesFirst lets a repair move more people when that meets one more wish.
	wishesFirst bool
}

type person struct {
	party      int
	fixed      bool
	front      bool
	accessible bool
	// little is a child who should sit at a children's table.
	little bool
}

// Score says how good a plan is. Less is better, the first difference decides.
type Score struct {
	Unseated   int
	Apart      int // pairs at one table who should not be
	Splits     int // tables that parties use beyond one each
	Accessible int // people without the accessible place they need
	Moves      int // people who have to change the table, for a repair
	Wishes     float64
	Uneven     float64 // how unevenly the tables are filled, always less than a wish

	wishesFirst bool // See problem.
}

func (s Score) compare(o Score) int {
	about := func(a, b float64) int {
		if math.Abs(a-b) < 1e-6 {
			return 0
		}
		return cmp.Compare(a, b)
	}
	moves, wishes := cmp.Compare(s.Moves, o.Moves), about(s.Wishes, o.Wishes)
	if s.wishesFirst {
		moves, wishes = wishes, moves
	}
	return cmp.Or(cmp.Compare(s.Unseated, o.Unseated), cmp.Compare(s.Apart, o.Apart), cmp.Compare(s.Splits, o.Splits),
		cmp.Compare(s.Accessible, o.Accessible), moves, wishes, about(s.Uneven, o.Uneven))
}

// perfect reports whether nothing is left to improve but how evenly the tables
// are filled.
func (s Score) perfect() bool {
	return s.compare(Score{Uneven: s.Uneven}) == 0
}

// What a wish that is not met counts. All the tables together, half empty or
// crowded, count less than one of them.
const (
	wishTogether = 10.0 // for a rule about two people
	wishFront    = 6.0
	wishLittle   = 3.0
	leastWish    = 1.0
	wishEven     = 0.9
)

// evenness is what n people at a table cost when it would have target people if
// all were filled alike.
func (p *problem) evenness(table, n int, share float64) float64 {
	seats := float64(p.tables[table].Seats)
	off := (float64(n) - share*seats) / seats
	return wishEven * off * off / float64(len(p.tables))
}

// share is how full a table is when all are filled alike.
func (p *problem) share() float64 {
	seats := 0
	for _, t := range p.tables {
		seats += t.Seats
	}
	return min(1, float64(len(p.people))/float64(max(seats, 1)))
}

// score works out how good it is when each person sits at the table in at. home
// is where they sat before, for a repair, or nil.
func (p *problem) score(at, home []int) Score {
	s := Score{wishesFirst: p.wishesFirst}
	count := make([]int, len(p.tables))
	type side struct {
		party  int
		little bool
	}
	seen := map[[3]int]bool{}
	for i, t := range at {
		who := p.people[i]
		if t == nowhere {
			s.Unseated++
			continue
		}
		count[t]++
		if who.accessible && !p.tables[t].Accessible {
			s.Accessible++
		}
		if who.front && !p.tables[t].Front {
			s.Wishes += wishFront
		}
		little := 0
		if who.little {
			if p.tables[t].Children {
				little = 1
			} else {
				s.Wishes += wishLittle
			}
		}
		if home != nil && home[i] != nowhere && home[i] != t {
			s.Moves++
		}
		seen[[3]int{who.party, little, t}] = true
	}
	sides := map[side]bool{}
	for key := range seen {
		s.Splits++
		sides[side{key[0], key[1] == 1}] = true
	}
	s.Splits -= len(sides)
	for _, pair := range p.apart {
		if at[pair[0]] != nowhere && at[pair[0]] == at[pair[1]] {
			s.Apart++
		}
	}
	for _, group := range p.together {
		for i, a := range group {
			for _, b := range group[:i] {
				if at[a] == nowhere || at[a] != at[b] {
					s.Wishes += wishTogether * 2 / float64(len(group))
				}
			}
		}
	}
	share := p.share()
	for t, n := range count {
		s.Uneven += p.evenness(t, n, share)
	}
	return s
}

// piece is one unit for the engine: people of one party who sit together.
type piece struct {
	party  int
	people []int
	little bool
	table  int // where they start, or nowhere
	fixed  bool
}

// pieces puts the people who stay together into units. With keep, as for a
// repair, those who sit at different tables now are different units.
func (p *problem) pieces(at []int, keep bool) []piece {
	// People who are kept apart from others of their party. Children for a
	// children's table are on their own too: one can be there and another one with
	// the family.
	inner := map[int]bool{}
	for i, who := range p.people {
		inner[i] = who.little
	}
	for _, pair := range p.apart {
		if p.people[pair[0]].party == p.people[pair[1]].party {
			inner[pair[0]], inner[pair[1]] = true, true
		}
	}
	largest := map[bool]int{}
	for _, t := range p.tables {
		largest[t.Children] = max(largest[t.Children], t.Seats)
	}

	type key struct {
		party, table, alone int
		little, fixed       bool
	}
	index := map[key]int{}
	var pieces []piece
	for i, who := range p.people {
		k := key{party: who.party, table: nowhere, alone: nowhere, little: who.little, fixed: who.fixed}
		if keep || who.fixed {
			k.table = at[i]
		}
		if inner[i] {
			k.alone = i
		}
		n, ok := index[k]
		if ok && !who.fixed && len(pieces[n].people) >= max(1, largest[who.little]) {
			ok = false
		}
		if !ok {
			n = len(pieces)
			index[k] = n
			pieces = append(pieces, piece{party: who.party, little: who.little, table: k.table, fixed: who.fixed})
		}
		pieces[n].people = append(pieces[n].people, i)
	}
	return pieces
}

// weights turns the order of Score into numbers.
type weights struct {
	seat, apart, party, accessible, move, wish float64
}

// gentle weights let the search give something up for a moment on the way to a
// better plan.
var gentle = weights{seat: 60, apart: 60, party: 40, accessible: 30, move: 20, wish: 1}

// strict weights make each line of Score worth more than all below it.
func (p *problem) strict(repair bool) weights {
	n := float64(len(p.people))
	all, moves, accessible := leastWish, 0.0, 0.0
	for _, who := range p.people {
		if who.front {
			all += wishFront
		}
		if who.little {
			all += wishLittle
		}
		if who.accessible {
			accessible++
		}
	}
	for _, group := range p.together {
		all += wishTogether * float64(len(group))
	}
	if repair {
		moves = n
	}
	w := weights{move: math.Ceil(all) + 1, wish: 1}
	w.accessible = w.move*(moves+1) + 1
	if p.wishesFirst {
		w.move, w.wish = 1, n+1
		w.accessible = w.wish*math.Ceil(all) + n + 1
	}
	w.party = w.accessible*(accessible+1) + 1
	w.apart = w.party*n + 1
	w.seat = w.apart*float64(len(p.apart)+1) + 1
	return w
}

// engine sets the problem up for the pieces. The last group is for people
// without a place. home is as in score.
func (p *problem) engine(pieces []piece, w weights, home []int, rng *rand.Rand) *engine {
	groups := len(p.tables) + 1
	bench := groups - 1
	n := len(pieces)
	e := &engine{units: n, groups: groups, alone: make([]float64, n*groups), sparse: make([][]pairValue, n), rng: rng}
	e.least = max(1e-7, w.seat*4e-14)

	of := make([]int, len(p.people)) // the piece of each person
	parties := map[int][]int{}
	for u, piece := range pieces {
		e.size = append(e.size, int32(len(piece.people)))
		if !piece.fixed {
			e.movable = append(e.movable, int32(u))
		}
		parties[piece.party] = append(parties[piece.party], u)
		for _, i := range piece.people {
			of[i] = u
			who := p.people[i]
			for t, table := range p.tables {
				value := &e.alone[t*n+u]
				if who.accessible && !table.Accessible {
					*value -= w.accessible
				}
				if who.front && !table.Front {
					*value -= w.wish * wishFront
				}
				if home != nil && home[i] != nowhere && home[i] != t {
					*value -= w.move
				}
				if who.little && !table.Children {
					*value -= w.wish * wishLittle
				}
			}
			e.alone[bench*n+u] -= w.seat
		}
		for t, table := range p.tables {
			if table.Children && !piece.little && !piece.fixed {
				e.alone[t*n+u] = math.Inf(-1)
			}
			// At the children's table, the family is not missed.
			if table.Children && piece.little {
				e.alone[t*n+u] += w.party
			}
		}
	}

	pairs := map[[2]int]float64{}
	add := func(u, v int, value float64) {
		if u != v {
			pairs[[2]int{min(u, v), max(u, v)}] += value
		}
	}
	for _, party := range parties {
		family := 0
		for _, u := range party {
			if !pieces[u].little {
				family++
			}
		}
		for i, u := range party {
			for _, v := range party[:i] {
				switch one, two := pieces[u].little, pieces[v].little; {
				case family > 0 && one && two:
					add(u, v, leastWish)
				case one != two:
					// The whole family is worth as much as the children's table.
					add(u, v, w.party/float64(family))
				default:
					add(u, v, w.party)
				}
			}
		}
	}
	for _, pair := range p.apart {
		add(of[pair[0]], of[pair[1]], -w.apart)
	}
	for _, group := range p.together {
		for i, a := range group {
			for _, b := range group[:i] {
				add(of[a], of[b], w.wish*wishTogether*2/float64(len(group)))
			}
		}
	}
	for pair, value := range pairs {
		e.sparse[pair[0]] = append(e.sparse[pair[0]], pairValue{int32(pair[1]), value})
		e.sparse[pair[1]] = append(e.sparse[pair[1]], pairValue{int32(pair[0]), value})
	}
	// The same every time, so that the same plan gives the same answer.
	for _, others := range e.sparse {
		slices.SortFunc(others, func(a, b pairValue) int { return cmp.Compare(a.unit, b.unit) })
	}

	fixed := make([]int, groups)
	for _, piece := range pieces {
		if piece.fixed {
			fixed[piece.table] += len(piece.people)
		}
	}
	share := p.share()
	for t, table := range p.tables {
		// The host can put more people at a table than it has seats.
		load := make([]float64, max(table.Seats, fixed[t])+1)
		for i := range load {
			load[i] = -p.evenness(t, i, share)
		}
		e.load = append(e.load, load)
	}
	e.load = append(e.load, make([]float64, len(p.people)+1))
	return e
}

// place seats the pieces that have no table one after the other, the largest
// first, each where it fits best now. It is the start of the search, and the
// simple plan that the search is measured against.
func (e *engine) place(pieces []piece) {
	at := make([]int32, len(pieces))
	bench := int32(e.groups - 1)
	var waiting []int32
	for u, piece := range pieces {
		at[u] = int32(piece.table)
		if piece.table == nowhere {
			at[u] = bench
			waiting = append(waiting, int32(u))
		}
	}
	e.start(at)
	slices.SortStableFunc(waiting, func(a, b int32) int { return cmp.Compare(e.size[b], e.size[a]) })
	for _, u := range waiting {
		best, gain := bench, 0.0
		for g := range bench {
			if better := e.moveGain(u, g); better > gain {
				best, gain = g, better
			}
		}
		if best != bench {
			e.move(u, best)
		}
	}
}

// effort is how long the search goes on.
type effort struct {
	rounds int
	steps  int // for each piece and round
}

// enough is the effort that a host waits for: a second or two for 120 people,
// a few seconds for 1,000.
func (p *problem) enough() effort {
	return effort{rounds: min(40, 8+2500/(1+len(p.people))), steps: 20000}
}

// solve looks for the best plan. With home, where people sit now, it is a
// repair: it moves as few of them as it can.
func (p *problem) solve(ctx context.Context, home []int, much effort) ([]int, Score) {
	rng := rand.New(rand.NewPCG(1, uint64(len(p.people))))
	start := p.start(home != nil)
	best, bestScore := start, p.score(start, home)
	if len(p.tables) == 0 {
		return best, bestScore
	}
	whole := p.pieces(start, home != nil)
	// The first round also runs without time left: it makes the simple plan.
	for round := 0; round < much.rounds && (round == 0 || ctx.Err() == nil); round++ {
		pieces := whole
		if round%2 == 1 && bestScore.Apart > 0 {
			// Perhaps two people can only be kept apart when one leaves the party.
			pieces = p.cutOut(whole, best, rng)
		}
		if round%4 > 1 && bestScore.Splits > 0 {
			// Some party has to be cut. Try others than those that were left over.
			pieces = cutAny(pieces, rng)
		}
		if at, s := p.search(ctx, pieces, home, much.steps, rng); s.compare(bestScore) < 0 {
			best, bestScore = at, s
		}
		if bestScore.perfect() && round > 0 {
			break
		}
	}
	return best, bestScore
}

// start returns where the search begins: with the fixed people at their tables
// and, for a repair, the others too. Who sits where the planner may not put
// anybody, because the table got smaller or is for children now, gets up.
func (p *problem) start(repair bool) []int {
	at := make([]int, len(p.people))
	free := make([]int, len(p.tables))
	for t, table := range p.tables {
		free[t] = table.Seats
	}
	for i, who := range p.people {
		at[i] = nowhere
		if who.fixed {
			at[i] = p.at[i]
			free[at[i]]--
		}
	}
	for i, who := range p.people {
		if t := p.at[i]; repair && !who.fixed && t != nowhere && free[t] > 0 && (who.little || !p.tables[t].Children) {
			at[i] = t
			free[t]--
		}
	}
	return at
}

// search makes one plan, and cuts parties when they do not fit as a whole.
func (p *problem) search(ctx context.Context, pieces []piece, home []int, steps int, rng *rand.Rand) ([]int, Score) {
	strict := p.strict(home != nil)
	var from []int32
	var best []int
	var bestScore Score
	for cuts := 0; ; cuts++ {
		loose := gentle
		if p.wishesFirst {
			loose.move = 1
		}
		soft := p.engine(pieces, loose, home, rng)
		hot, length := 40.0, 1+steps*len(soft.movable)/1024
		if from == nil {
			soft.place(pieces)
		} else {
			// Only a little has changed since the last time.
			soft.start(from)
			hot, length = 12, 1+length/8
		}
		done := 0
		progress := func() float64 { done++; return float64(done) / float64(length) }
		from = slices.Clone(soft.at)
		soft.anneal(ctx, hot, 0.4, progress, func() { copy(from, soft.at) })

		// The same again by the real order, from the best plan of the first part.
		hard := p.engine(pieces, strict, home, rng)
		hard.start(from)
		hard.descend(ctx)
		done, length = 0, 1+length/3
		hard.anneal(ctx, 4, 0.05, progress, func() { copy(from, hard.at) })

		at := p.unpack(pieces, from)
		p.exchange(ctx, at, home)
		if s := p.score(at, home); best == nil || s.compare(bestScore) < 0 {
			best, bestScore = at, s
		}
		hard.start(from)
		cut := p.cut(pieces, hard, rng)
		if cut == nil || ctx.Err() != nil {
			return best, bestScore
		}
		pieces, from = cut, append(from, int32(hard.groups-1))
	}
}

// unpack returns the table of each person when the pieces are at the tables in
// from.
func (p *problem) unpack(pieces []piece, from []int32) []int {
	at := make([]int, len(p.people))
	for u, piece := range pieces {
		t := int(from[u])
		if t == len(p.tables) {
			t = nowhere
		}
		for _, i := range piece.people {
			at[i] = t
		}
	}
	return at
}

// exchange lets two people of a divided party change places when that is better.
// A cut decides how many go where, not who.
func (p *problem) exchange(ctx context.Context, at, home []int) {
	parties := map[int][]int{}
	for i, who := range p.people {
		if !who.fixed {
			parties[who.party] = append(parties[who.party], i)
		}
	}
	current := p.score(at, home)
	if current.Splits == 0 && current.Unseated == 0 {
		return
	}
	for party := range len(p.people) {
		people := parties[party]
		if ctx.Err() != nil {
			return
		}
		for x, a := range people {
			for _, b := range people[:x] {
				if at[a] == at[b] || p.people[a].little != p.people[b].little {
					continue
				}
				at[a], at[b] = at[b], at[a]
				if s := p.score(at, home); s.compare(current) < 0 {
					current = s
				} else {
					at[a], at[b] = at[b], at[a]
				}
			}
		}
	}
}

// cut divides one piece that has no place although there are free seats. It
// returns nil when there is none.
func (p *problem) cut(pieces []piece, e *engine, rng *rand.Rand) []piece {
	most := map[bool]int{} // the most free seats at one table, by children's table
	free := false
	for t, table := range p.tables {
		most[table.Children] = max(most[table.Children], table.Seats-int(e.count[t]))
		free = free || int(e.count[t]) < table.Seats
	}
	var waiting []int
	for u, piece := range pieces {
		if int(e.at[u]) == len(p.tables) && len(piece.people) > 1 && free {
			waiting = append(waiting, u)
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	// The next round starts again from whole parties and may choose better.
	chosen := waiting[rng.IntN(len(waiting))]
	whole := pieces[chosen]
	seats := most[false]
	if whole.little {
		seats = max(seats, most[true])
	}
	// A seat that is free only at the children's table can become one for a
	// grown-up when a child moves there.
	seats = min(max(seats, 1), len(whole.people)-1)
	if rng.IntN(3) == 0 {
		seats = 1 + rng.IntN(seats)
	}
	return cutAt(pieces, chosen, seats)
}

// cutOut takes one of each two people who are together in at but should be apart
// out of the party.
func (p *problem) cutOut(pieces []piece, at []int, rng *rand.Rand) []piece {
	for _, pair := range p.apart {
		if at[pair[0]] == nowhere || at[pair[0]] != at[pair[1]] {
			continue
		}
		who := pair[rng.IntN(2)]
		for u, piece := range pieces {
			i := slices.Index(piece.people, who)
			if i < 0 || piece.fixed || len(piece.people) == 1 {
				continue
			}
			people := slices.Clone(piece.people)
			people[0], people[i] = people[i], people[0]
			pieces = slices.Clone(pieces)
			pieces[u].people = people
			pieces = cutAt(pieces, u, 1)
			break
		}
	}
	return pieces
}

// cutAny divides one piece at random.
func cutAny(pieces []piece, rng *rand.Rand) []piece {
	var large []int
	for u, piece := range pieces {
		if !piece.fixed && len(piece.people) > 1 {
			large = append(large, u)
		}
	}
	if len(large) == 0 {
		return pieces
	}
	u := large[rng.IntN(len(large))]
	return cutAt(pieces, u, 1+rng.IntN(len(pieces[u].people)-1))
}

func cutAt(pieces []piece, u, n int) []piece {
	first, second := pieces[u], pieces[u]
	first.people, second.people = pieces[u].people[:n], pieces[u].people[n:]
	pieces = slices.Clone(pieces)
	pieces[u] = first
	return append(pieces, second)
}
