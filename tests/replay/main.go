// Command replay plays the same invented parties against two versions of
// OpenRSVP and prints everything that people would notice. See README.md.
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/yannkr/openrsvp/tests/replay/play"
)

func main() {
	old := flag.String("old", "", "version to compare with: a tag, a commit or a directory (default: the release in changes.txt)")
	new := flag.String("new", ".", "version to check")
	n := flag.Int("n", 300, "number of parties")
	seed := flag.Int64("seed", 1, "number of the first party")
	jobs := flag.Int("j", runtime.NumCPU(), "parties to play at once")
	file := flag.String("party", "", "play only the party in this file")
	alone := flag.Bool("alone", false, "do not compare, only check the rules in the new version")
	postgres := flag.String("postgres", "", "use this PostgreSQL server, as in postgres://user@host/db?sslmode=disable")
	shrink := flag.Bool("shrink", true, "look for the smallest party that shows a difference")
	list := flag.String("changes", "", "the differences that are meant (default: changes.txt, unless you name another old version)")
	flag.Parse()
	changes := &changes{}
	listed, err := readChanges(cmp.Or(*list, "tests/replay/changes.txt"))
	if err != nil {
		fail(err)
	}
	if *old = cmp.Or(*old, listed.release); *old == listed.release || *list != "" {
		changes = listed
	}

	work, err := filepath.Abs(".replay")
	if err != nil {
		fail(err)
	}
	b := &bench{jobs: *jobs, postgres: *postgres, scratch: scratchDir(work)}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() { <-stop; _ = os.RemoveAll(b.scratch); os.Exit(130) }()
	defer func() { _ = os.RemoveAll(b.scratch) }()

	if *alone {
		*old = ""
	}
	if err := b.build(work, *old, *new); err != nil {
		_ = os.RemoveAll(b.scratch)
		fail(err)
	}

	var parties []*play.Party
	if *file != "" {
		p, err := readParty(*file)
		if err != nil {
			fail(err)
		}
		parties = append(parties, p)
	} else {
		for i := range int64(*n) {
			parties = append(parties, play.New(*seed+i))
			if i%4 == 0 {
				parties = append(parties, play.NewWithSignups(*seed+i))
			}
		}
	}

	begin := time.Now()
	r := &report{bench: b, changes: changes, parties: len(parties), groups: map[string]*group{}}
	b.each(len(parties), func(i int) { r.add(parties[i], b.compare(parties[i], changes)) })
	fmt.Printf("%d parties, %s, %.0f seconds\n", len(parties), b.title(), time.Since(begin).Seconds())
	ok := r.print(*shrink, work)
	_ = os.RemoveAll(b.scratch)
	if !ok {
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "replay:", err)
	os.Exit(2)
}

// scratchDir is in memory where possible: SQLite waits for the disk after every
// change, and nothing here needs to survive.
func scratchDir(fallback string) string {
	parent := "/dev/shm"
	if _, err := os.Stat(parent); err != nil {
		parent = fallback
		_ = os.MkdirAll(parent, 0o755)
	}
	dir, err := os.MkdirTemp(parent, "replay-")
	if err != nil {
		fail(err)
	}
	return dir
}

func readParty(file string) (*play.Party, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	p := &play.Party{}
	return p, json.Unmarshal(raw, p)
}

// each runs fn for 0 to n-1, as many at once as there are jobs.
func (b *bench) each(n int, fn func(int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, b.jobs)
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() { fn(i); <-slots })
	}
	wg.Wait()
}

func (b *bench) title() string {
	db := "SQLite"
	if b.postgres != "" {
		db = "PostgreSQL"
	}
	now := b.new.name
	if now == "." {
		now = "the working tree"
	}
	if b.old == nil {
		return fmt.Sprintf("only the rules in %s, %s", now, db)
	}
	return fmt.Sprintf("%s against %s, %s", b.old.name, now, db)
}
