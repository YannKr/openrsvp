package seating

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMDGPLIB measures the engine on the public instances of the maximally
// diverse grouping problem, for which others have published their results. It
// needs the files, so it runs only by hand:
//
//	MDGP_FILES="dir/*_n120_ds_06.txt" MDGP_SECONDS=3 go test -run MDGPLIB -v ./internal/seating
func TestMDGPLIB(t *testing.T) {
	pattern := os.Getenv("MDGP_FILES")
	if pattern == "" {
		t.Skip("MDGP_FILES is not set")
	}
	var limit float64
	_, err := fmt.Sscan(os.Getenv("MDGP_SECONDS"), &limit)
	require.NoError(t, err)
	for part := range strings.FieldsSeq(pattern) {
		files, err := filepath.Glob(part)
		require.NoError(t, err)
		for _, file := range files {
			value := solveMDGP(t, file, time.Duration(limit*float64(time.Second)))
			fmt.Printf("%s %.4f\n", strings.TrimSuffix(filepath.Base(file), ".txt"), value)
		}
	}
}

func solveMDGP(t *testing.T, file string, limit time.Duration) float64 {
	f, err := os.Open(file)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, 1<<20)
	var n, groups int
	var kind string
	_, err = fmt.Fscan(r, &n, &groups, &kind)
	require.NoError(t, err)
	least, most := make([]int, groups), make([]int, groups)
	for g := range groups {
		_, err = fmt.Fscan(r, &least[g], &most[g])
		require.NoError(t, err)
	}
	dist := make([]float64, n*n)
	mean := 0.0
	for range n * (n - 1) / 2 {
		var a, b int
		var d float64
		_, err = fmt.Fscan(r, &a, &b, &d)
		require.NoError(t, err)
		dist[a*n+b], dist[b*n+a] = d, d
		mean += d
	}
	mean /= float64(n * (n - 1) / 2)

	started := time.Now()
	e := &engine{units: n, groups: groups, dense: dist, alone: make([]float64, n*groups), least: 1e-7, rng: rand.New(rand.NewPCG(1, 2))}
	for u := range n {
		e.size = append(e.size, 1)
		e.movable = append(e.movable, int32(u))
	}
	for g := range groups {
		load := make([]float64, most[g]+1)
		for i := range load {
			if i < least[g] {
				load[i] = math.Inf(-1)
			}
		}
		e.load = append(e.load, load)
	}

	// The sizes that give the most pairs, filled at random.
	sizes := groupSizes(n, least, most)
	order := e.rng.Perm(n)
	at := make([]int32, n)
	for g, size := range sizes {
		for _, u := range order[:size] {
			at[u] = int32(g)
		}
		order = order[size:]
	}
	e.start(at)

	// The noise in what a swap changes: the distances without what is typical
	// for each of the two.
	row := make([]float64, n)
	for u := range n {
		for v := range n {
			row[u] += dist[u*n+v] / float64(n-1)
		}
	}
	rest := 0.0
	for u := range n {
		for v := range u {
			d := dist[u*n+v] - row[u] - row[v] + mean
			rest += d * d
		}
	}
	noise := math.Sqrt(rest/float64(n*(n-1)/2)) * math.Sqrt(float64(n)/float64(groups))
	hot, cold := 0.3, 0.03
	if s := os.Getenv("MDGP_TEMP"); s != "" {
		_, err = fmt.Sscanf(s, "%f,%f", &hot, &cold)
		require.NoError(t, err)
	}

	best := append([]int32(nil), at...)
	e.anneal(context.Background(), noise*hot, noise*cold,
		func() float64 { return time.Since(started).Seconds() / (limit.Seconds() * 0.98) },
		func() { copy(best, e.at) })

	// From the distances alone, with the limits checked.
	value, count := 0.0, make([]int, groups)
	for u := range n {
		count[best[u]]++
		for v := range u {
			if best[u] == best[v] {
				value += dist[u*n+v]
			}
		}
	}
	for g := range groups {
		require.GreaterOrEqual(t, count[g], least[g])
		require.LessOrEqual(t, count[g], most[g])
	}
	return value
}

// groupSizes returns the sizes within the limits with the largest sum of
// squares.
func groupSizes(n int, least, most []int) []int {
	groups := len(least)
	value := make([][]int, groups+1)
	choice := make([][]int, groups+1)
	for g := range value {
		value[g], choice[g] = make([]int, n+1), make([]int, n+1)
		for i := range value[g] {
			value[g][i] = -1
		}
	}
	value[0][0] = 0
	for g := range groups {
		for total, v := range value[g] {
			for size := least[g]; v >= 0 && size <= most[g] && total+size <= n; size++ {
				if v+size*size > value[g+1][total+size] {
					value[g+1][total+size], choice[g+1][total+size] = v+size*size, size
				}
			}
		}
	}
	sizes := make([]int, groups)
	for g, total := groups, n; g > 0; g-- {
		sizes[g-1] = choice[g][total]
		total -= sizes[g-1]
	}
	return sizes
}
