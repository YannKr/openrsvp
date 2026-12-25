package reply

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// madeUp is a line of testdata/replies.txt or heldout.txt.
type madeUp struct {
	line            int
	language, text  string
	status          string // empty when the host has to decide
	total, children int    // 0 when not said
	unknownTotal    bool
	health          bool
}

func loadMadeUp(t *testing.T, file string) []madeUp {
	t.Helper()
	f, err := os.Open("testdata/" + file)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	var out []madeUp
	in := bufio.NewScanner(f)
	for line := 1; in.Scan(); line++ {
		if in.Text() == "" || in.Text()[0] == '#' {
			continue
		}
		parts := strings.SplitN(in.Text(), " | ", 3)
		require.Len(t, parts, 3, "line %d", line)
		c := madeUp{line: line, language: parts[0], text: strings.ReplaceAll(parts[2], `\n`, "\n")}
		for _, word := range strings.Fields(parts[1]) {
			switch word {
			case "yes":
				c.status = "attending"
			case "no":
				c.status = "declined"
			case "maybe":
				c.status = "maybe"
			case "!":
				c.health = true
			case "?":
				c.unknownTotal = true
			default:
				total, children, _ := strings.Cut(word, "/")
				c.total, err = strconv.Atoi(total)
				require.NoError(t, err)
				if children != "" {
					c.children, err = strconv.Atoi(children)
					require.NoError(t, err)
				}
			}
		}
		out = append(out, c)
	}
	require.NoError(t, in.Err())
	return out
}

// asMail puts a reply into a mail as one of the common programs writes it, with
// the invitation quoted below.
func asMail(c madeUp) []byte {
	const invitation = "You've been invited! Click the link below to RSVP.\nEvent: Dinosaur Dig\nDate: February 10, 2035 at 2:00 PM PST\nLocation: TBD"
	quotedLines := "> " + strings.ReplaceAll(invitation, "\n", "\n> ")
	intro := map[string]string{
		"en": "On Fri, Jan 5, 2035 at 9:12 AM Party <party+x@example.com> wrote:", "de": "Am Fr., 5. Jan. 2035 um 09:12 Uhr schrieb Party <party+x@example.com>:",
		"fr": "Le ven. 5 janv. 2035 à 09:12, Party <party+x@example.com> a écrit :", "es": "El vie, 5 ene 2035 a las 9:12, Party (<party+x@example.com>) escribió:",
		"it": "Il giorno ven 5 gen 2035 alle ore 09:12 Party <party+x@example.com> ha scritto:", "pt": "Party <party+x@example.com> escreveu (sexta, 5/01/2035 à(s) 09:12):",
		"nl": "Op vr 5 jan 2035 om 09:12 schreef Party <party+x@example.com>:", "pl": "pt., 5 sty 2035 o 09:12 Party <party+x@example.com> napisał(a):",
		"sv": "Den fre 5 jan. 2035 kl 09:12 skrev Party <party+x@example.com>:", "tr": "Party <party+x@example.com>, 5 Oca 2035 Cum, 09:12 tarihinde şunu yazdı:",
	}[c.language]
	head := "From: Anna Berg <anna@example.com>\r\nTo: party+x@example.com\r\nSubject: Re: You're Invited — Dinosaur Dig\r\nMIME-Version: 1.0\r\n"
	htmlOwn := strings.ReplaceAll(strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(c.text), "\n", "<br>")
	switch c.line % 5 {
	case 0: // plain text
		return []byte(head + "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
			base64.StdEncoding.EncodeToString([]byte(c.text+"\n\n"+intro+"\n\n"+quotedLines)))
	case 1: // Gmail
		return []byte(head + "Content-Type: multipart/alternative; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain; charset=\"UTF-8\"\r\n\r\n" + c.text + "\r\n\r\n" + intro + "\r\n\r\n" + quotedLines +
			"\r\n--b\r\nContent-Type: text/html; charset=\"UTF-8\"\r\n\r\n<div dir=\"ltr\">" + htmlOwn + "</div><br><div class=\"gmail_quote\"><div class=\"gmail_attr\">" + intro + "<br></div><blockquote>" + invitation + "</blockquote></div>\r\n--b--\r\n")
	case 2: // only HTML
		return []byte(head + "Content-Type: text/html; charset=utf-8\r\n\r\n<html><head><style>p{color:red}</style></head><body><p>" + htmlOwn + "</p><div class=\"gmail_attr\">" + intro + "</div><blockquote type=\"cite\"><div>" + invitation + "</div></blockquote></body></html>")
	case 3: // Outlook
		return []byte(head + "Content-Type: text/plain; charset=utf-8\r\n\r\n" + c.text + "\r\n\r\n________________________________\r\nFrom: Party <party+x@example.com>\r\nSent: Friday, January 5, 2035 9:12\r\nTo: Anna Berg\r\nSubject: You're Invited\r\n\r\n" + invitation)
	default: // nothing quoted
		return []byte(head + "Content-Type: text/plain; charset=utf-8\r\n\r\n" + c.text + "\r\n")
	}
}

// score counts how a reader does. "Settled" is what would be entered without the
// host, before the rules about the event and the sender.
type score struct {
	all, settled, passed      int
	wrongStatus, wrongCount   int
	mustPass, settledMustPass int
	health, missedHealth      int
	settledHealth             int // the worst case: entered without a word about it
	needless                  int // held as an allergy or illness without one
	suggested, suggestedRight int // of the passed ones that have a clear answer
	byLanguage                map[string][2]int
}

func (s score) String() string {
	return fmt.Sprintf("%d replies: %d settled (%.0f%%), %d passed to the host; settled wrongly: %d (%d status, %d number of people, %d that needed the host); allergy or illness mentioned in %d, missed by the word list %d and of these settled without the host %d, seen where there is none %d; suggestions for the passed ones right in %d of %d",
		s.all, s.settled, 100*float64(s.settled)/float64(s.all), s.passed, s.wrongStatus+s.wrongCount+s.settledMustPass, s.wrongStatus, s.wrongCount, s.settledMustPass,
		s.health, s.missedHealth, s.settledHealth, s.needless, s.suggestedRight, s.suggested)
}

func evaluate(t *testing.T, cases []madeUp, countChildren bool, report func(madeUp, *Mail, *Reading, string)) score {
	t.Helper()
	s := score{byLanguage: map[string][2]int{}}
	for _, c := range cases {
		m, err := parseMail(asMail(c))
		require.NoError(t, err)
		r, err := Builtin{}.Read(context.Background(), Request{Text: m.Text, GuestName: "Anna Berg"})
		require.NoError(t, err)
		s.all++
		note := ""
		right := r.Status == c.status && (!c.unknownTotal || c.status != "attending" || !r.Clear) &&
			(c.status != "attending" || c.unknownTotal || max(r.Total, 1) == max(c.total, 1)) &&
			(!countChildren || c.children == 0 || r.Children != nil && *r.Children == c.children)
		clear := r.Clear && (!countChildren || r.Total < 2 || r.Children != nil)
		n := s.byLanguage[c.language]
		n[1]++
		if clear {
			n[0]++
			s.settled++
			switch {
			case c.status == "":
				s.settledMustPass++
				note = "WRONG: settled, but the host has to decide"
			case r.Status != c.status:
				s.wrongStatus++
				note = "WRONG status"
			case !right:
				s.wrongCount++
				note = "WRONG count"
			}
		} else {
			s.passed++
			note = "passed"
			if c.status != "" {
				s.suggested++
				if right {
					s.suggestedRight++
				} else {
					note = "passed, suggestion not right"
				}
			}
		}
		s.byLanguage[c.language] = n
		if c.status == "" {
			s.mustPass++
		}
		if c.health {
			s.health++
			if !r.Health {
				s.missedHealth++
				note += ", MISSED HEALTH"
				if clear {
					s.settledHealth++
				}
			}
		} else if r.Health {
			s.needless++
			word, _ := healthWord(m.Text)
			note += ", needless health: " + word
		}
		if report != nil {
			report(c, m, r, note)
		}
	}
	return s
}

func TestBuiltinOnMadeUpReplies(t *testing.T) {
	cases := loadMadeUp(t, "replies.txt")
	require.GreaterOrEqual(t, len(cases), 400)
	verbose := os.Getenv("REPLIES") != "" // shows each reply that did not go as hoped
	s := evaluate(t, cases, false, func(c madeUp, m *Mail, r *Reading, note string) {
		if verbose && note != "" && (os.Getenv("REPLIES") == "all" || !strings.HasPrefix(note, "passed") || c.status != "" && !c.health || strings.Contains(note, "ealth")) {
			t.Logf("%s %3d %-40s %q -> %s %d %v %v", c.language, c.line, note, c.text, r.Status, r.Total, r.Unclear, len(m.Quoted) > 0)
		}
	})
	t.Log(s, s.byLanguage)
	assert.Zero(t, s.missedHealth, "an allergy or an illness was missed")
	assert.Zero(t, s.wrongStatus+s.wrongCount+s.settledMustPass, "settled wrongly")
	t.Log("with children counted:", evaluate(t, cases, true, nil))
}

// The held-out replies show only totals, so that nobody tunes the reader to them.
func TestBuiltinOnHeldOutReplies(t *testing.T) {
	cases := loadMadeUp(t, "heldout.txt")
	require.Len(t, cases, 150)
	if os.Getenv("HELDOUT") == "" {
		t.Skip("set HELDOUT=1 to score the held-out replies")
	}
	t.Log(evaluate(t, cases, false, nil))
	t.Log("with children counted:", evaluate(t, cases, true, nil))
}

func TestLexicon(t *testing.T) {
	assert.Equal(t, []string{"de", "en", "es", "fr", "it", "nl", "pl", "pt", "sv", "tr"}, Languages())
	assert.ElementsMatch(t, []string{"b", "c", "a b", "a c"}, trimAll(expand("[a] (b|c)")))
	// A phrase of the lexicon that counts as an allergy would never be settled.
	for _, lex := range loadLexicons() {
		bad := map[string]string{} // the entry and one phrase
		for phrase := range lex.phrases {
			if word, ok := healthWord(strings.ReplaceAll(phrase, "#", "2")); ok {
				bad[word] = phrase
			}
		}
		assert.Empty(t, bad, lex.language)
	}
}

func trimAll(in []string) []string {
	for i := range in {
		in[i] = strings.TrimSpace(in[i])
	}
	return in
}
