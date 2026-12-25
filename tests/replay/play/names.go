package play

import (
	"encoding/json"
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
	number = regexp.MustCompile(`^[0-9]+$`)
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
		if random.MatchString(id) && !number.MatchString(id) {
			return "‹id›"
		}
		return id
	})
}

// inOrder sorts the answers of a guest by question. The server stores them in the
// random order of a Go map and shows them as stored.
func inOrder(text string) string {
	const start = `"answers":`
	at := strings.Index(text, start+"[")
	if at < 0 {
		return text
	}
	at += len(start)
	var answers []json.RawMessage
	d := json.NewDecoder(strings.NewReader(text[at:]))
	if d.Decode(&answers) != nil {
		return text
	}
	question := func(a json.RawMessage) string {
		_, id, _ := strings.Cut(string(a), `"questionId":`)
		return id
	}
	slices.SortFunc(answers, func(a, b json.RawMessage) int { return strings.Compare(question(a), question(b)) })
	sorted, err := json.Marshal(answers)
	if err != nil {
		return text
	}
	return text[:at] + string(sorted) + text[at+int(d.InputOffset()):]
}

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
