package play

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// names replaces the random parts of a text. Ids, tokens and secrets differ in
// every run, so each gets a name that says where it was first seen. A wrong id
// in the right place still shows, because it has another name.
type names struct {
	known map[string]string
	// While the mail server is down, retries wait a random time. For a quarter of
	// an hour after these moments, times are written down as "about then".
	unsure []time.Time
}

const unsureFor = 15 * minute

var (
	isID        = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{32,})$`)
	secretField = regexp.MustCompile(`(?i)(token|secret)$`)
	// anID also finds ids inside other text. Its last part finds the short
	// tokens, which are replaced only when their name is known.
	anID   = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|\b(whsec_)?[0-9a-f]{16,}\b|\(ref: [0-9A-Za-z-]+\)|\b[0-9A-Za-z]{8,}\b`)
	random = regexp.MustCompile(`^((whsec_)?[0-9a-f]{16,}|[0-9a-f]{8}-[0-9a-f-]{27})$`)
	clock  = regexp.MustCompile(`^[0-9]{19}$`) // nanoseconds, the same in every run
	aTime  = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(Z|\+00:00)?|\w{3}, \d\d \w{3} \d{4} \d\d:\d\d:\d\d \+0000`)
)

func (n *names) give(value, name string) {
	if n.known == nil {
		n.known = map[string]string{}
	}
	if _, ok := n.known[value]; !ok && value != "" {
		n.known[value] = name
	}
}

// in returns text with every id replaced by its name.
func (n *names) in(text string) string {
	if len(n.unsure) > 0 {
		text = aTime.ReplaceAllStringFunc(text, n.roughly)
	}
	return anID.ReplaceAllStringFunc(text, func(id string) string {
		if name, ok := n.known[id]; ok {
			return "‹" + name + "›"
		}
		if strings.HasPrefix(id, "(ref: ") {
			return "(ref: ‹id›)"
		}
		if random.MatchString(id) && !clock.MatchString(id) {
			return "‹id›"
		}
		return id
	})
}

// inOrder gives list entries of the same second a fixed order. The server sorts
// by a time in seconds, so the order of such entries is left to the database, and
// for the answers of a guest to the random order of a Go map.
func (n *names) inOrder(text string) string {
	d := json.NewDecoder(strings.NewReader(text))
	start, err := d.Token()
	if err != nil || start != json.Delim('[') && start != json.Delim('{') {
		return text
	}
	type entry struct{ text, time string }
	var entries []entry
	for d.More() {
		var e entry
		if start == json.Delim('{') {
			key, err := d.Token()
			if err != nil {
				return text
			}
			e.text = fmt.Sprintf("%q:", key)
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return text
		}
		if at := created.FindSubmatch(raw); at != nil && start == json.Delim('[') {
			if e.time = string(at[2]); string(at[1]) == "created_at" {
				e.time = "any" // The download of all data has no order at all.
			}
		}
		e.text += n.inOrder(string(raw))
		entries = append(entries, e)
	}
	if _, err := d.Token(); err != nil {
		return text
	}
	for from, to := 0, 0; from < len(entries); from = to {
		for to < len(entries) && entries[to].time == entries[from].time {
			to++
		}
		if to-from > 1 && entries[from].time != "" {
			slices.SortStableFunc(entries[from:to], func(a, b entry) int { return strings.Compare(n.in(a.text), n.in(b.text)) })
		}
	}
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.text
	}
	open, end := "[", "]"
	if start == json.Delim('{') {
		open, end = "{", "}"
	}
	return open + strings.Join(parts, ",") + end + text[d.InputOffset():]
}

var created = regexp.MustCompile(`"(createdAt|CreatedAt|created_at)":"([^"]*)"`)

func (n *names) roughly(text string) string {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC1123Z} {
		t, err := time.Parse(layout, text)
		if err != nil {
			continue
		}
		for _, from := range n.unsure {
			if !t.Before(from.Truncate(time.Second)) && t.Before(from.Add(unsureFor)) {
				return "‹about " + from.Format("2 Jan 15:04") + "›"
			}
		}
	}
	return text
}
