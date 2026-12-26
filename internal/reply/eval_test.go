package reply

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// madeUp is a line of a file in testdata.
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

// quality counts how good the suggestions are. One that is empty costs the host a
// look, and one that is wrong can be accepted by mistake.
type quality struct {
	all, right, wrong, empty int
	wrongKinds               map[string]int
	clear, clearWrong        int // what the host sees in the fast list
	statusOnly               int // of the right ones, those with an empty number
	health, missedHealth     int
	needless                 int // marked as an allergy or illness without one
}

func (s quality) String() string {
	kinds := []string{}
	for _, kind := range slices.Sorted(maps.Keys(s.wrongKinds)) {
		kinds = append(kinds, fmt.Sprintf("%s: %d", kind, s.wrongKinds[kind]))
	}
	return fmt.Sprintf("%d replies: %d suggestions right (%d of them without the number), %d wrong %v, %d empty; %d in the fast list, %d of these wrong; allergy or illness in %d, missed %d, seen where there is none %d",
		s.all, s.right, s.statusOnly, s.wrong, kinds, s.empty, s.clear, s.clearWrong, s.health, s.missedHealth, s.needless)
}

func evaluate(t *testing.T, cases []madeUp, report func(madeUp, *Reading, string)) quality {
	t.Helper()
	return evaluateWith(t, cases, func(req Request) *Reading {
		r, err := Builtin{}.Read(context.Background(), req)
		require.NoError(t, err)
		return r
	}, report)
}

func evaluateWith(t *testing.T, cases []madeUp, read func(Request) *Reading, report func(madeUp, *Reading, string)) quality {
	t.Helper()
	s := quality{wrongKinds: map[string]int{}}
	for _, c := range cases {
		m, err := parseMail(asMail(c))
		require.NoError(t, err)
		r := read(Request{Text: m.Text, GuestName: "Anna Berg"})
		s.all++
		note := ""
		// What a person reads in "I'll be there" is one, also when the list says
		// only that the guest comes.
		said := c.total
		if (c.status == "attending" || c.status == "maybe") && !c.unknownTotal && said == 0 {
			said = max(r.Total, 1)
			if r.Total > 1 {
				said = 1
			}
		}
		switch {
		case r.Status == "":
			s.empty++
			note = "empty"
		case c.status == "":
			note = "answer where there is none"
		case r.Status != c.status:
			note = r.Status + " instead of " + c.status
		case r.Total > 0 && c.unknownTotal:
			note = "number where none is said"
		case r.Total > 0 && r.Total != said:
			note = "number"
		case r.Children != nil && *r.Children != c.children && c.total > 0:
			note = "children"
		default:
			s.right++
			if r.Status == "attending" && r.Total == 0 {
				s.statusOnly++
			}
		}
		if note != "" && note != "empty" {
			s.wrong++
			s.wrongKinds[note]++
			note = "WRONG " + note
		}
		if r.Clear {
			s.clear++
			if strings.HasPrefix(note, "WRONG") {
				s.clearWrong++
			}
		}
		switch {
		case c.health && !r.Health:
			s.missedHealth++
			note += " MISSED HEALTH"
			s.health++
		case c.health:
			s.health++
		case r.Health:
			s.needless++
		}
		if report != nil {
			report(c, r, note)
		}
	}
	return s
}

// The lists that the reader was written with. A suggestion may be empty here, but
// a wrong one is a bug.
func TestBuiltinOnMadeUpReplies(t *testing.T) {
	for _, file := range []string{"replies.txt", "heldout.txt"} {
		s := evaluate(t, loadMadeUp(t, file), func(c madeUp, r *Reading, note string) {
			if strings.Contains(note, "WRONG") || strings.Contains(note, "MISSED") || os.Getenv("REPLIES") != "" && note == "empty" && c.status != "" {
				t.Logf("%s %3d %-30s %q -> %s %d %v", c.language, c.line, note, c.text, r.Status, r.Total, r.Unclear)
			}
		})
		t.Log(file, s)
		assert.Zero(t, s.missedHealth, "an allergy or an illness was missed")
		assert.Zero(t, s.wrong)
	}
}

// Totals for replies that the reader was not written with. There are no checks:
// a reader that is changed until this looks good is measured no more.
func TestBuiltinOnFreshReplies(t *testing.T) {
	cases := loadMadeUp(t, "fresh.txt")
	require.Len(t, cases, 150)
	t.Log(evaluate(t, cases, nil))
}

func TestLexicon(t *testing.T) {
	assert.Equal(t, []string{"de", "en", "es", "fr", "it", "nl", "pl", "pt", "sv", "tr"}, Languages())
	assert.ElementsMatch(t, []string{"b", "c", "a b", "a c"}, trimAll(expand("[a] (b|c)")))
	// A phrase of the lexicon that counts as an allergy would never be settled.
	for _, lex := range loadLexicons() {
		bad := map[string]string{} // the entry and one phrase
		for phrase, class := range lex.phrases {
			if class == "cond" || class == "doubt" {
				continue
			}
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
