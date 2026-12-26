package reply

import (
	_ "embed"
	"regexp"
	"strings"
	"sync"
)

//go:embed health.txt
var healthSource string

// healthWords are the entries of health.txt. The ones marked with ~ are common
// words of another language, so they count only for a text in their own, or in
// one that is not known.
type healthWords struct {
	always []string
	local  map[string][]string // by language
}

var healthEntry = regexp.MustCompile(`"[^"]+"~?|\S+`)

var loadHealth = sync.OnceValue(func() *healthWords {
	w := &healthWords{local: map[string][]string{}}
	language := ""
	for line := range strings.Lines(healthSource) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			language = strings.Trim(line, "[]")
			continue
		}
		for _, entry := range healthEntry.FindAllString(line, -1) {
			entry, local := strings.CutSuffix(entry, "~")
			entry = strings.Trim(entry, `"`)
			// The text has a space around each word.
			anywhere := strings.HasPrefix(entry, "*")
			whole := strings.HasSuffix(entry, "$")
			entry = fold(strings.Trim(entry, "*$"))
			if !anywhere {
				entry = " " + entry
			}
			if whole {
				entry += " "
			}
			if local {
				w.local[language] = append(w.local[language], entry)
			} else {
				w.always = append(w.always, entry)
			}
		}
	}
	return w
})

// iWill finds "I'll", which is "ill" for people who leave out the apostrophe.
var iWill = regexp.MustCompile("(?i)\\bi(?:['’‘´`]ll\\s|ll\\s+(?:be|come|join|let|have to|attend|make it|bring|see|check|try|confirm|miss|pass)(?:\\s|$))")

// mentionsHealth reports whether a text mentions an allergy, what can set one
// off, an illness or a medicine. It would rather be wrong ten times than miss
// one.
func mentionsHealth(text string) bool {
	_, found := healthWord(text)
	return found
}

func healthWord(text string) (string, bool) {
	words := loadHealth()
	text = iWill.ReplaceAllString(text, "i will ")
	padded := " " + strings.Join(strings.FieldsFunc(fold(text), func(r rune) bool { return !isWordRune(r) }), " ") + " "
	if strings.TrimSpace(padded) == "" {
		return "", false
	}
	for _, entry := range words.always {
		if strings.Contains(padded, entry) {
			return entry, true
		}
	}
	language := detectLanguage(text)
	for local, entries := range words.local {
		if language != "" && language != local {
			continue
		}
		for _, entry := range entries {
			if strings.Contains(padded, entry) {
				return entry, true
			}
		}
	}
	return "", false
}
