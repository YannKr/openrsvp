package seating

import (
	"context"
	"math"
	"math/rand/v2"
)

// engine distributes units, which are people or whole parties, over groups,
// which are tables, so that the sum of three things is as large as possible: a
// value for each pair of units in one group, a value for each unit in a group,
// and a value for the number of people in a group.
//
// With units of one person and nothing but pair values this is the maximally
// diverse grouping problem, on which engine_mdgp_test.go measures it.
type engine struct {
	units, groups int
	size          []int32
	movable       []int32

	// The pair values: all of them, or for each unit only the others that matter
	// to it. Two parties at a wedding are mostly nothing to each other.
	dense  []float64
	sparse [][]pairValue

	// alone[g*units+u] is the value of unit u in group g. -Inf forbids it.
	alone []float64
	// load[g][n] is the value of n people in group g. A group cannot hold more
	// than the slice has entries for.
	load [][]float64

	at    []int32
	count []int32
	// sum[g*units+u] is alone plus the pair values of u with everybody in g.
	// Moving a unit changes two groups, so two pieces of memory.
	sum []float64
	// least is the smallest gain that is not a rounding error.
	least float64
	rng   *rand.Rand
}

type pairValue struct {
	unit  int32
	value float64
}

// start places the units and works out the sums.
func (e *engine) start(at []int32) {
	e.at = append(e.at[:0], at...)
	e.count = make([]int32, e.groups)
	for u, g := range e.at {
		e.count[g] += e.size[u]
	}
	e.recompute()
}

// recompute works the sums out again, without the rounding errors that a
// million changes leave.
func (e *engine) recompute() {
	e.sum = append(e.sum[:0], e.alone...)
	for u, g := range e.at {
		e.shift(int32(u), g, 1)
	}
}

// shift adds unit u to group g, or takes it away when sign is -1.
func (e *engine) shift(u, g int32, sign float64) {
	sum := e.sum[int(g)*e.units:][:e.units]
	if e.sparse != nil {
		for _, p := range e.sparse[u] {
			sum[p.unit] += sign * p.value
		}
		return
	}
	for v, value := range e.dense[int(u)*e.units:][:len(sum)] {
		sum[v] += sign * value
	}
}

func (e *engine) pair(u, v int32) float64 {
	if e.sparse != nil {
		for _, p := range e.sparse[u] {
			if p.unit == v {
				return p.value
			}
		}
		return 0
	}
	return e.dense[int(u)*e.units+int(v)]
}

func (e *engine) in(u, g int32) float64 { return e.sum[int(g)*e.units+int(u)] }

// loadChange returns what it is worth to have by more people in group g.
func (e *engine) loadChange(g, by int32) float64 {
	n := e.count[g] + by
	if int(n) >= len(e.load[g]) {
		return math.Inf(-1)
	}
	return e.load[g][n] - e.load[g][e.count[g]]
}

func (e *engine) moveGain(u, to int32) float64 {
	from := e.at[u]
	return e.in(u, to) - e.in(u, from) + e.loadChange(from, -e.size[u]) + e.loadChange(to, e.size[u])
}

func (e *engine) swapGain(u, v int32) float64 {
	a, b := e.at[u], e.at[v]
	gain := e.in(u, b) - e.in(u, a) + e.in(v, a) - e.in(v, b)
	if by := e.size[v] - e.size[u]; by != 0 {
		gain += e.loadChange(a, by) + e.loadChange(b, -by)
	}
	return gain
}

func (e *engine) move(u, to int32) {
	from := e.at[u]
	e.shift(u, from, -1)
	e.shift(u, to, 1)
	e.count[from] -= e.size[u]
	e.count[to] += e.size[u]
	e.at[u] = to
}

func (e *engine) swap(u, v int32) {
	a, b := e.at[u], e.at[v]
	if e.dense == nil {
		e.move(u, b)
		e.move(v, a)
		return
	}
	// Both moves at once touch the memory once.
	n := e.units
	du, dv := e.dense[int(u)*n:][:n], e.dense[int(v)*n:][:n]
	sa, sb := e.sum[int(a)*n:][:n], e.sum[int(b)*n:][:n]
	for i := range du {
		d := du[i] - dv[i]
		sa[i] -= d
		sb[i] += d
	}
	e.count[a] += e.size[v] - e.size[u]
	e.count[b] += e.size[u] - e.size[v]
	e.at[u], e.at[v] = b, a
}

// anneal looks for a better plan from the current one: at first it accepts
// many changes for the worse, then ever fewer. It ends when done returns 1 or
// more; done says how much of the work is over. better is called with the plans
// that are the best so far by the values of the engine.
//
// See Kirkpatrick et al., Optimization by Simulated Annealing, 1983. The order
// of the swaps, one unit against each other one, follows the sweeps that work
// well for grouping problems.
func (e *engine) anneal(ctx context.Context, hot, cold float64, done func() float64, better func()) {
	n := len(e.movable)
	if n == 0 || e.groups < 2 {
		better()
		return
	}
	temp := hot
	current, best := 0.0, 0.0
	better()
	// While it is hot a best plan never lasts, so it is not worth keeping.
	keep := math.Sqrt(hot * cold)
	first, second, left := int32(0), 0, 0
	for i := 0; ; i++ {
		if i&1023 == 0 {
			d := done()
			if d >= 1 || ctx.Err() != nil {
				break
			}
			temp = hot * math.Pow(cold/hot, d)
		}
		if left == 0 {
			first, second, left = e.movable[e.rng.IntN(n)], e.rng.IntN(n), n
		}
		left--

		if i&7 == 0 {
			to := int32(e.rng.IntN(e.groups))
			if to == e.at[first] {
				continue
			}
			if gain := e.moveGain(first, to); e.accept(gain, temp) {
				e.move(first, to)
				current += gain
			}
		} else {
			if second++; second >= n {
				second = 0
			}
			v := e.movable[second]
			if e.at[v] == e.at[first] {
				continue
			}
			gain := e.swapGain(first, v)
			if gain < -12*temp || math.IsNaN(gain) {
				continue
			}
			if e.dense != nil || len(e.sparse[first]) > 0 {
				gain -= 2 * e.pair(first, v)
			}
			if e.accept(gain, temp) {
				e.swap(first, v)
				current += gain
			}
		}
		if temp < keep && current > best+1e-6 {
			best = current
			better()
		}
	}
	e.recompute()
	e.descend(ctx)
	better()
}

func (e *engine) accept(gain, temp float64) bool {
	if gain >= 0 {
		return true
	}
	return gain > -12*temp && e.rng.Float64() < math.Exp(gain/temp)
}

// descend makes changes for the better until it finds no more.
func (e *engine) descend(ctx context.Context) {
	for improved := true; improved && ctx.Err() == nil; improved = improved || e.passOn() {
		improved = false
		for i, u := range e.movable {
			for g := range int32(e.groups) {
				if g != e.at[u] && e.moveGain(u, g) > e.least {
					e.move(u, g)
					improved = true
				}
			}
			for _, v := range e.movable[i+1:] {
				if e.at[u] != e.at[v] {
					if gain := e.swapGain(u, v); gain > e.least && gain-2*e.pair(u, v) > e.least {
						e.swap(u, v)
						improved = true
					}
				}
			}
		}
	}
}

// passOn moves one unit to a group and another one from there to a third, when
// both together are for the better. It finds the seat that one person has to
// free for another. It reports whether it found something.
func (e *engine) passOn() bool {
	type target struct {
		group int32
		value float64
	}
	// The two best groups for each unit to go on to. One of them can be where
	// the other unit comes from, whose place is then not taken into account.
	onward := make([][2]target, len(e.movable))
	for i, v := range e.movable {
		two := [2]target{{-1, math.Inf(-1)}, {-1, math.Inf(-1)}}
		for g := range int32(e.groups) {
			if g == e.at[v] {
				continue
			}
			if value := e.in(v, g) + e.loadChange(g, e.size[v]); value > two[0].value {
				two = [2]target{{g, value}, two[0]}
			} else if value > two[1].value {
				two[1] = target{g, value}
			}
		}
		onward[i] = two
	}
	for _, u := range e.movable {
		from := e.at[u]
		leave := e.loadChange(from, -e.size[u]) - e.in(u, from)
		for i, v := range e.movable {
			to := e.at[v]
			if to == from {
				continue
			}
			next := onward[i][0]
			if next.group == from {
				next = onward[i][1]
			}
			if next.group < 0 {
				continue
			}
			gain := leave + e.in(u, to) - e.in(v, to) + next.value + e.loadChange(to, e.size[u]-e.size[v])
			if gain > e.least && gain-e.pair(u, v) > e.least {
				e.move(v, next.group)
				e.move(u, to)
				return true
			}
		}
	}
	return false
}
