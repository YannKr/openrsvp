package main

import (
	"fmt"
	"html"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/yannkr/openrsvp/tests/replay/play"
)

// A difference between the two versions. Kind is the same for the same change in
// other parties, and is what changes.txt lists.
type difference struct {
	step     int
	kind     string
	old, new []string
}

// changes are the differences that are meant, from changes.txt.
type changes struct {
	release string
	list    []change
}

type change struct {
	why  string
	kind *regexp.Regexp
	stop bool // what follows in the same party cannot be compared
	line string
}

// readChanges reads the file: the release on a line "compare with v1.8.6", then
// for each change its reason, and indented below it the kinds of difference.
func readChanges(file string) (*changes, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("start this from the top of the repository: %w", err)
	}
	c := &changes{}
	why, listed := "", true
	for i, line := range strings.Split(string(raw), "\n") {
		text := strings.TrimSpace(line)
		switch {
		case text == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "compare with "):
			c.release = strings.TrimPrefix(text, "compare with ")
		case line[0] != ' ' && line[0] != '\t':
			if listed {
				why = ""
			}
			why, listed = strings.TrimSpace(why+" "+text), false
		default:
			if why == "" {
				return nil, fmt.Errorf("%s:%d: say why first", file, i+1)
			}
			kind, stop := strings.CutPrefix(text, "stop: ")
			pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(kind), `\*`, ".*") + "$"
			c.list = append(c.list, change{why, regexp.MustCompile(pattern), stop, text})
			listed = true
		}
	}
	return c, nil
}

func (c *changes) find(kind string) *change {
	for i := range c.list {
		if c.list[i].kind.MatchString(kind) {
			return &c.list[i]
		}
	}
	return nil
}

// A result is what one party showed.
type result struct {
	meant   map[*change]bool
	differs []difference // not declared, in the order of the story
	broken  []difference // rules that both versions break
	err     error
}

func (b *bench) compare(party *play.Party, c *changes) result {
	r := result{meant: map[*change]bool{}}
	now, err := b.play(b.new, party, "")
	if err != nil {
		r.err = err
		return r
	}
	var before []play.Note
	if b.old != nil {
		if before, err = b.play(b.old, party, ""); err != nil {
			r.err = err
			return r
		}
	}
	mask := masker(party)
	all, broken := diffNotes(before, now, mask, b.old == nil)
	r.broken = broken
	stop := len(party.Steps) + 1
	for _, d := range all {
		if d.step > stop {
			break
		}
		if m := c.find(d.kind); m != nil {
			r.meant[m] = true
			if m.stop {
				stop = d.step
			}
			continue
		}
		r.differs = append(r.differs, d)
	}
	return r
}

type noteKey struct {
	step int
	what string
	nth  int
}

func index(notes []play.Note) (map[noteKey]play.Note, []noteKey) {
	by := map[noteKey]play.Note{}
	var order []noteKey
	for _, n := range notes {
		k := noteKey{n.Step, n.What, 0}
		for {
			if _, taken := by[k]; !taken {
				break
			}
			k.nth++
		}
		by[k] = n
		order = append(order, k)
	}
	return by, order
}

// diffNotes lists what differs. A broken rule counts when only the new version
// breaks it, or when there is no old one.
func diffNotes(before, now []play.Note, mask func(string) string, alone bool) (all, broken []difference) {
	was, order := index(before)
	is, more := index(now)
	for _, k := range more {
		if _, ok := was[k]; !ok {
			order = append(order, k)
		}
	}
	for _, k := range order {
		o, inOld := was[k]
		n, inNew := is[k]
		where := place(k.what, mask)
		switch {
		case strings.HasPrefix(k.what, "RULE"):
			if inNew && !inOld {
				all = append(all, difference{k.step, where, nil, n.Lines})
			} else if inNew {
				broken = append(broken, difference{k.step, where, o.Lines, n.Lines})
			}
		case alone:
		case !inNew:
			all = append(all, difference{k.step, where + ": missing", o.Lines, nil})
		case !inOld:
			all = append(all, difference{k.step, where + ": new", nil, n.Lines})
		default:
			all = append(all, diffLines(k.step, where, o.Lines, n.Lines, mask)...)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].step < all[j].step })
	return all, broken
}

var (
	remembered = regexp.MustCompile(`\{[^{}]*?([a-z]+)\d*\}`)
	address    = regexp.MustCompile(`email to [^ :]+`)
)

// place describes where a note was made, without what only this party has.
func place(what string, mask func(string) string) string {
	if strings.HasPrefix(what, "email to ") {
		who := "a guest"
		if strings.Contains(address.FindString(what), "@hosts.example") {
			who = "a host"
		}
		return mask(address.ReplaceAllString(what, "email to "+who))
	}
	return remembered.ReplaceAllString(what, "{$1}")
}

// diffLines compares two notes. Each field ("status = 200") that differs is a
// difference of its own. In a text ("html | <p>Hello</p>") all lines together are
// one.
func diffLines(step int, where string, old, new []string, mask func(string) string) []difference {
	var out []difference
	gone, came := lineDiff(old, new)
	texts := map[string]*difference{}
	text := func(line string) *difference {
		kind, _, ok := strings.Cut(line, " | ")
		if !ok || strings.Contains(kind, " = ") {
			return nil
		}
		if texts[kind] == nil {
			texts[kind] = &difference{step: step}
		}
		return texts[kind]
	}
	for _, o := range gone {
		if t := text(o); t != nil {
			t.old = append(t.old, o)
			continue
		}
		field, _, _ := strings.Cut(o, " = ")
		at := slices.IndexFunc(came, func(n string) bool { return strings.HasPrefix(n, field+" = ") })
		if at < 0 {
			out = append(out, difference{step, where + ": " + field + " gone", []string{o}, nil})
			continue
		}
		out = append(out, difference{step, where + ": " + field + " changed", []string{o}, []string{came[at]}})
		came = slices.Delete(came, at, at+1)
	}
	for _, n := range came {
		if t := text(n); t != nil {
			t.new = append(t.new, n)
			continue
		}
		field, _, _ := strings.Cut(n, " = ")
		out = append(out, difference{step, where + ": " + field + " added", nil, []string{n}})
	}
	for _, kind := range slices.Sorted(maps.Keys(texts)) {
		t := texts[kind]
		t.kind = fmt.Sprintf("%s: %s, %d lines gone and %d new:", where, kind, len(t.old), len(t.new))
		if len(t.old) > 0 {
			t.kind += " - " + mask(strings.TrimSpace(strings.TrimPrefix(t.old[0], kind+" | ")))
		}
		if len(t.new) > 0 {
			t.kind += " + " + mask(strings.TrimSpace(strings.TrimPrefix(t.new[0], kind+" | ")))
		}
		out = append(out, *t)
	}
	if len(out) > 1 { // Of course the bytes differ when the content does.
		out = slices.DeleteFunc(out, func(d difference) bool { return strings.HasSuffix(d.kind, "json bytes changed") })
	}
	return out
}

// lineDiff returns the lines that are only in a and only in b, in order.
func lineDiff(a, b []string) (gone, came []string) {
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a)*len(b) > 4e6 { // Too much to align: compare as sets.
		left := map[string]int{}
		for _, l := range b {
			left[l]++
		}
		for _, l := range a {
			if left[l]--; left[l] < 0 {
				gone = append(gone, l)
			}
		}
		for _, l := range b {
			if left[l] > 0 {
				left[l]--
				came = append(came, l)
			}
		}
		return gone, came
	}
	// The longest common subsequence.
	same := make([][]int32, len(a)+1)
	for i := range same {
		same[i] = make([]int32, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				same[i][j] = same[i+1][j+1] + 1
			} else {
				same[i][j] = max(same[i+1][j], same[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && same[i+1][j] >= same[i][j+1]:
			gone = append(gone, a[i])
			i++
		default:
			came = append(came, b[j])
			j++
		}
	}
	return gone, came
}

var (
	named  = regexp.MustCompile(`‹[^›]*›`)
	dates  = regexp.MustCompile(`\b(Mon|Tues?|Wed(nes)?|Thu(rs)?|Fri|Sat(ur)?|Sun)(day)?\b|\b(Jan(uary)?|Feb(ruary)?|Mar(ch)?|Apr(il)?|May|June?|July?|Aug(ust)?|Sep(tember)?|Oct(ober)?|Nov(ember)?|Dec(ember)?)\b|\b[AP]M\b`)
	digits = regexp.MustCompile(`[0-9]+`)
	clock  = regexp.MustCompile(`(0:0 \S+ )(GMT[+-]0(:0)?|[A-Z]{3,5})`)
)

// masker removes from a line what only this party has: its texts, times and ids.
func masker(party *play.Party) func(string) string {
	var pairs []string
	texts := append([]string{}, party.Texts...)
	for _, p := range party.People {
		texts = append(texts, p.Name, p.Email)
	}
	sort.Slice(texts, func(i, j int) bool { return len(texts[i]) > len(texts[j]) })
	for _, t := range texts {
		for _, t := range append(strings.Split(t, "\n"), t) {
			if t != "" {
				pairs = append(pairs, t, "…", html.EscapeString(t), "…")
			}
		}
	}
	replace := strings.NewReplacer(pairs...)
	return func(s string) string {
		s = replace.Replace(s)
		s = named.ReplaceAllString(s, "‹id›")
		s = dates.ReplaceAllString(s, "#")
		s = digits.ReplaceAllString(s, "0")
		s = clock.ReplaceAllString(s, "${1}ZONE")
		if r := []rune(s); len(r) > 100 {
			s = string(r[:100]) + "…"
		}
		return s
	}
}
