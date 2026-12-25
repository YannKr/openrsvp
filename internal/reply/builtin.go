package reply

import (
	"context"
	_ "embed"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

//go:embed lexicon.txt
var lexiconSource string

// Builtin reads replies without any other service. It knows a list of phrases in
// ten languages and nothing about grammar. So it takes a reply for clear only
// when it knows every word of it, and leaves the rest to the host.
type Builtin struct{}

// lexicon has the phrases of one language. A key is the words of a phrase with a
// space between them, and # stands for a number.
type lexicon struct {
	language string
	phrases  map[string]phraseClass
	numbers  map[string]int
	longest  int // words in the longest phrase
}

type phraseClass struct {
	class string
	final bool // only before punctuation or the end
}

var loadLexicons = sync.OnceValue(parseLexicons)

func parseLexicons() []*lexicon {
	var all []*lexicon
	var lex *lexicon
	for line := range strings.Lines(lexiconSource) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			lex = &lexicon{language: strings.Trim(line, "[]"), phrases: map[string]phraseClass{}, numbers: map[string]int{}}
			all = append(all, lex)
			continue
		}
		class, patterns, ok := strings.Cut(line, ": ")
		if !ok {
			panic("lexicon.txt: " + line)
		}
		if class == "numbers" {
			for _, group := range strings.Fields(patterns) {
				words, value, _ := strings.Cut(group, "=")
				n, err := strconv.Atoi(value)
				if err != nil {
					panic("lexicon.txt: " + group)
				}
				for _, word := range strings.Split(words, "|") {
					lex.numbers[word] = n
				}
			}
			continue
		}
		for _, pattern := range splitTop(patterns) {
			pattern, final := strings.CutSuffix(strings.TrimSpace(pattern), "$")
			for _, phrase := range expand(pattern) {
				phrase = strings.Join(strings.Fields(fold(phrase)), " ")
				if phrase == "" {
					continue
				}
				if _, taken := lex.phrases[phrase]; taken {
					continue // the class that comes first wins
				}
				lex.phrases[phrase] = phraseClass{class, final}
				lex.longest = max(lex.longest, strings.Count(phrase, " ")+1)
			}
		}
	}
	return all
}

// splitTop splits at each | that is not inside brackets.
func splitTop(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case '|':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// expand returns every phrase that a pattern stands for. "[a] (b|c)" gives "b",
// "c", "a b" and "a c".
func expand(pattern string) []string {
	open := strings.IndexAny(pattern, "([")
	if open < 0 {
		return []string{pattern}
	}
	depth, end := 0, -1
	for i := open; i < len(pattern) && end < 0; i++ {
		switch pattern[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth--; depth == 0 {
				end = i
			}
		}
	}
	if end < 0 {
		panic("lexicon.txt: brackets do not match in " + pattern)
	}
	var choices []string
	for _, choice := range splitTop(pattern[open+1 : end]) {
		choices = append(choices, expand(choice)...)
	}
	rest := pattern[end+1:]
	if pattern[open] == '[' || strings.HasPrefix(rest, "?") {
		choices = append(choices, "")
		rest = strings.TrimPrefix(rest, "?")
	}
	var out []string
	for _, tail := range expand(rest) {
		for _, choice := range choices {
			out = append(out, pattern[:open]+choice+tail)
		}
	}
	return out
}

// token is a word, a number or a punctuation mark.
type token struct {
	word    string // folded; empty for punctuation
	number  int    // 0 when it is none
	break_  bool   // punctuation or the end of a line
	mark    rune
	capital bool
	raw     string // as the guest wrote it
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}

// happy are signs that say no more than a smile does.
const happy = "🎉🥳😀😃😄😁😊🙂😉😍🥰❤♥🧡💛💚💙💜🙏🎂🎈🎁🤗💕💖✨😎🥂🍾💃🕺👋"

var smileys = strings.NewReplacer(":-)", " ", ":)", " ", ";-)", " ", ";)", " ", ":-D", " ", ":D", " ", "<3", " ", "^^", " ", "\ufe0f", "")

// tokenize splits a text into words and punctuation.
func tokenize(text string) []token {
	text = smileys.Replace(text)
	var tokens []token
	runes := []rune(text)
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case r == '\n':
			tokens = append(tokens, token{break_: true, mark: '\n'})
			i++
		case unicode.IsSpace(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Pd, r), strings.ContainsRune(happy, r):
			i++
		case isWordRune(r), r == '+' && i+1 < len(runes) && unicode.IsDigit(runes[i+1]):
			start := i
			i++
			for i < len(runes) && (isWordRune(runes[i]) || isApostrophe(runes[i]) && i+1 < len(runes) && isWordRune(runes[i+1])) {
				i++
			}
			raw := string(runes[start:i])
			t := token{word: fold(raw), capital: unicode.IsUpper(runes[start]), raw: raw}
			// "sí" and "sì" say yes. "si" can mean "if".
			if lower := strings.ToLower(raw); lower == "sí" || lower == "sì" {
				t.word = "sii"
			}
			if n, err := strconv.Atoi(strings.TrimPrefix(t.word, "+")); err == nil && n > 0 && n < 1000 {
				t.number = n
				if t.word[0] == '+' {
					t.word = "+#"
				}
			}
			tokens = append(tokens, t)
		case r == '&':
			tokens = append(tokens, token{word: "&"})
			i++
		case unicode.IsPunct(r):
			tokens = append(tokens, token{break_: true, mark: r})
			i++
		default:
			// A sign nobody planned for, such as a sad face, is a word that no
			// phrase has.
			tokens = append(tokens, token{word: string(r)})
			i++
		}
	}
	return tokens
}

func isApostrophe(r rune) bool {
	return r == '\'' || r == '’' || r == '‘' || r == 'ʼ' || r == '`' || r == '´'
}

// found is a phrase in the text.
type found struct {
	class  string
	number int
	tokens []token
}

// match splits the tokens into the phrases of a language, the longest first.
// Words that belong to none come back with the class "".
func (l *lexicon) match(tokens []token) []found {
	var out []found
	for i := 0; i < len(tokens); {
		if tokens[i].break_ {
			out = append(out, found{class: "break", tokens: tokens[i : i+1]})
			i++
			continue
		}
		f := l.at(tokens, i)
		out = append(out, f)
		i += len(f.tokens)
	}
	return out
}

func (l *lexicon) at(tokens []token, i int) found {
	end := i
	for end < len(tokens) && end-i < l.longest && !tokens[end].break_ {
		end++
	}
	for ; end > i; end-- {
		last := end == len(tokens) || tokens[end].break_
		if f, ok := l.phrase(tokens[i:end], last); ok {
			return f
		}
	}
	return found{tokens: tokens[i : i+1]}
}

func (l *lexicon) phrase(tokens []token, last bool) (found, bool) {
	words := make([]string, len(tokens))
	for i, t := range tokens {
		words[i] = t.word
		if t.number > 0 && t.word != "+#" {
			words[i] = "#"
		}
	}
	key := strings.Join(words, " ")
	if c, ok := l.phrases[key]; ok && (!c.final || last) {
		n := 0
		for _, t := range tokens {
			n = max(n, t.number)
		}
		return found{c.class, n, tokens}, true
	}
	// A number can be a word, such as "two". One of them is enough.
	for i, t := range tokens {
		n, ok := l.numbers[t.word]
		if !ok {
			continue
		}
		words[i] = "#"
		c, ok := l.phrases[strings.Join(words, " ")]
		words[i] = t.word
		if ok && (!c.final || last) {
			return found{c.class, n, tokens}, true
		}
	}
	return found{}, false
}

// detectLanguage returns the language that most words of a text belong to, or ""
// when that is not clear.
func detectLanguage(text string) string {
	best, bestLeft := "", 0
	tie := false
	tokens := tokenize(text)
	words := 0
	for _, t := range tokens {
		if !t.break_ {
			words++
		}
	}
	if words == 0 {
		return ""
	}
	for _, lex := range loadLexicons() {
		left := 0
		for _, f := range lex.match(tokens) {
			if f.class == "" {
				left++
			}
		}
		switch {
		case best == "" || left < bestLeft:
			best, bestLeft, tie = lex.language, left, false
		case left == bestLeft:
			tie = true
		}
	}
	if tie || bestLeft*2 > words {
		return ""
	}
	return best
}

// Read implements Reader.
func (Builtin) Read(_ context.Context, req Request) (*Reading, error) {
	tokens := tokenize(req.Text)
	var best *Reading
	bestLeft := 0
	for _, lex := range loadLexicons() {
		r, left := lex.read(tokens, req)
		switch {
		case best == nil || left < bestLeft:
			best, bestLeft = r, left
		case left == bestLeft && left == 0 && r.Clear && best.Clear && !sameAnswer(r, best):
			// The same words mean different things in two languages.
			best.unclear(ReasonConflict)
		case left == bestLeft && r.Clear && !best.Clear:
			best = r
		}
	}
	if best.Language != detectLanguage(req.Text) {
		best.Language = ""
	}
	if mentionsHealth(req.Text) {
		best.Health = true
		best.unclear(ReasonHealth)
		best.Diet = healthSentences(req.Text)
	}
	if best.Status == "attending" {
		best.pickOptions(req)
	}
	return best, nil
}

func sameAnswer(a, b *Reading) bool {
	kids := func(r *Reading) int {
		if r.Children == nil {
			return -1
		}
		return *r.Children
	}
	return a.Status == b.Status && a.Total == b.Total && kids(a) == kids(b)
}

func (r *Reading) unclear(reason Reason) {
	r.Clear = false
	if !slices.Contains(r.Unclear, reason) {
		r.Unclear = append(r.Unclear, reason)
	}
}

// read understands a text as one language. It returns also how many words do not
// belong to any phrase.
func (l *lexicon) read(tokens []token, req Request) (*Reading, int) {
	phrases := l.match(tokens)
	l.skipNames(phrases, req.GuestName)

	r := &Reading{Clear: true, Language: l.language}
	count := map[string]int{}   // how often each class occurs
	numbers := map[string]int{} // the sum of its numbers
	left := 0
	for _, f := range phrases {
		switch f.class {
		case "break":
			if f.tokens[0].mark == '?' || f.tokens[0].mark == '？' {
				r.unclear(ReasonQuestion)
			}
			continue
		case "":
			left++
			if req.Asked == AskCount && len(tokens) <= 3 && f.tokens[0].number > 0 && f.tokens[0].number <= 1+20 {
				left--
				f.class, f.number = "total", f.tokens[0].number
				count["answer"]++
			}
		}
		for class := range strings.SplitSeq(f.class, "+") {
			count[class]++
			numbers[class] += f.number
		}
	}
	if req.Asked == AskCount && left > 0 && len(tokens) <= 3 {
		// "two", as the whole answer
		for _, t := range tokens {
			if n, ok := l.numbers[t.word]; ok && left == 1 {
				left--
				count["total"]++
				count["answer"]++
				numbers["total"] += n
			}
		}
	}

	yes := count["yes"] + count["yes1"] + count["yesw"]
	comes := yes + count["wish"] + count["ok"]
	company := count["total"] + count["adults"] + count["child"] + count["plus"] + count["both"]
	switch {
	case count["no"] > 0 && (yes > 0 || count["maybe"] > 0):
		r.unclear(ReasonConflict)
	case count["no"] > 0:
		r.Status = "declined"
		// "Two of us cannot come" does not say what the others do.
		if company > 0 || count["alone"] > 0 || count["kids"] > 0 || count["partner"] > 0 && count["self"] == 0 {
			r.unclear(ReasonConflict)
		}
	case count["maybe"] > 0:
		r.Status = "maybe"
		if comes > 0 {
			r.unclear(ReasonConflict)
		}
	case comes > 0:
		r.Status = "attending"
		if count["regret"] > 0 || count["but"] > 0 {
			r.unclear(ReasonConflict)
		}
		if yes+count["wish"] == 0 {
			r.unclear(ReasonStatus) // "OK" can mean "got it"
		}
	case company > 0 && count["answer"] == 0:
		// "3 of us" is an answer. A number of guests is only given by those who come.
		r.Status = "attending"
		if count["regret"] > 0 || count["but"] > 0 {
			r.unclear(ReasonConflict)
		}
		if count["plus"] == company && count["self"] == 0 {
			r.unclear(ReasonStatus) // "+1" alone can mean "me too"
		}
	case count["answer"] > 0:
	case count["alone"] > 0:
		r.Status = "attending"
		if req.Asked != AskCount {
			r.unclear(ReasonStatus)
		}
	case count["regret"] > 0:
		// "We are away that weekend" most likely means no.
		r.Status = "declined"
		r.unclear(ReasonStatus)
	default:
		r.unclear(ReasonStatus)
	}

	if r.Status == "attending" || r.Status == "maybe" || count["answer"] > 0 {
		l.count(r, count, numbers)
	}
	if left > 0 {
		r.unclear(ReasonMore)
		r.addNames(phrases, req)
	}
	return r, left
}

// count works out how many people come.
func (l *lexicon) count(r *Reading, count, numbers map[string]int) {
	adults, children := numbers["adults"], numbers["child"]
	self := count["self"] > 0 || count["yes1"] > 0
	we := count["yesw"] > 0
	// With "with", the numbers come on top of the guest.
	onTop := count["with"] > 0 || count["partner"] > 0 || count["plus"] > 0 || self
	others := count["partner"] + numbers["plus"] + adults + children

	sum := 0 // from the parts, if they are all known
	switch {
	case count["kids"] > 0:
	case count["partner"] > 0 && !self && count["with"] == 0:
		// "My wife will come" says nothing about the guest.
	case count["partner"] > 0 || count["plus"] > 0:
		sum = 1 + others
	case adults > 0 && !onTop:
		sum = adults + children
	case children > 0 && onTop && self && !we && adults == 0:
		sum = 1 + children
	}
	known := []int{}
	if count["total"] > 1 || count["alone"] > 1 {
		r.unclear(ReasonConflict)
	}
	if count["total"] > 0 {
		known = append(known, numbers["total"]/count["total"])
	}
	if count["both"] > 0 {
		known = append(known, 2)
	}
	if count["alone"] > 0 {
		known = append(known, 1)
	}
	if sum > 0 {
		known = append(known, sum)
	}

	switch {
	case len(known) > 0:
		r.Total = known[0]
		for _, n := range known {
			if n != r.Total {
				r.unclear(ReasonConflict)
			}
		}
		if count["child"] > 0 {
			r.Children = &children
			if children >= r.Total {
				r.unclear(ReasonCount)
			}
		} else if adults > 0 && adults == r.Total || r.Total == 1 || count["partner"] > 0 && r.Total == 2 {
			none := 0
			r.Children = &none
		}
		if count["kids"] > 0 || we && r.Total == 1 {
			r.unclear(ReasonCount)
		}
	case we || others > 0 || count["kids"] > 0:
		// "We" are at least two, but how many?
		r.We = we && others == 0 && count["kids"] == 0
		r.unclear(ReasonCount)
	}
	if r.Total > 1+20 {
		r.Total = 0
		r.unclear(ReasonCount)
	}
}

// skipNames takes the names after a greeting and in a signature out of the words
// that need to be understood, and the guest's own name everywhere.
func (l *lexicon) skipNames(phrases []found, guest string) {
	own := map[string]bool{}
	for _, t := range tokenize(guest) {
		own[t.word] = true
	}
	for i := range phrases {
		if phrases[i].class == "" && own[phrases[i].tokens[0].word] {
			phrases[i].class = "fill"
		}
	}
	name := func(f found) bool { return f.class == "" && f.tokens[0].capital }
	for i, f := range phrases {
		switch f.class {
		case "hi":
			// "Hi Maria," but not "Hi Maria comes".
			j := i + 1
			for j < len(phrases) && j <= i+3 && name(phrases[j]) {
				j++
			}
			if j > i+1 && j < len(phrases) && phrases[j].class == "break" {
				for k := i + 1; k < j; k++ {
					phrases[k].class = "fill"
				}
			}
		case "bye":
			// One name at the very end. Two can be two people.
			j := i + 1
			for j < len(phrases) && phrases[j].class == "break" {
				j++
			}
			if j < len(phrases) && name(phrases[j]) {
				rest := phrases[j+1:]
				if !slices.ContainsFunc(rest, func(f found) bool { return f.class != "break" }) {
					phrases[j].class = "fill"
				}
			}
		}
	}
}

// addNames suggests the people whom the guest seems to name, as in "Tom and I" or
// "with Tom and Mia". It is a guess, so the reading is not clear.
func (r *Reading) addNames(phrases []found, req Request) {
	if r.Status == "declined" {
		return
	}
	company := func(i int) bool {
		if i < 0 || i >= len(phrases) {
			return false
		}
		switch c := phrases[i].class; c {
		case "with", "and", "self", "partner", "the":
			return true
		case "break":
			return phrases[i].tokens[0].mark == ','
		}
		return false
	}
	linked := func(i int) bool { // next to "with" or "and", also past other names
		for j := i - 1; j >= 0 && company(j); j-- {
			if phrases[j].class != "break" {
				return true
			}
		}
		return i+1 < len(phrases) && phrases[i+1].class == "and"
	}
	var names []string
	for i, f := range phrases {
		if f.class != "" || !f.tokens[0].capital || !linked(i) {
			continue
		}
		names = append(names, f.tokens[0].raw)
	}
	if len(names) == 0 || len(names) > 6 {
		return
	}
	for _, name := range names {
		r.People = append(r.People, Named{Name: name})
	}
	r.Total = max(r.Total, 1+len(names))
	r.unclear(ReasonNames)
}

// pickOptions suggests an option of the host that the guest wrote out, when it is
// the only one of its question. With more than one person it may be for another.
func (r *Reading) pickOptions(req Request) {
	if r.Total > 1 {
		return
	}
	text := " " + strings.Join(wordsOf(req.Text), " ") + " "
	for _, q := range req.Questions {
		if q.Type != "select" {
			continue
		}
		picked := ""
		for _, option := range q.Options {
			words := strings.Join(wordsOf(option), " ")
			if words != "" && strings.Contains(text, " "+words+" ") {
				if picked != "" {
					picked = ""
					break
				}
				picked = option
			}
		}
		if picked != "" {
			if r.Answers == nil {
				r.Answers = map[string]string{}
			}
			r.Answers[q.ID] = picked
		}
	}
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(fold(text), func(r rune) bool { return !isWordRune(r) })
}

// healthSentences returns the sentences that mention an allergy or an illness,
// word for word.
func healthSentences(text string) string {
	var out []string
	for _, sentence := range sentences(text) {
		if mentionsHealth(sentence) {
			out = append(out, sentence)
		}
	}
	if len(out) == 0 {
		return strings.Join(strings.Fields(text), " ")
	}
	return strings.Join(out, " ")
}

// sentences splits a text at the end of each sentence and line.
func sentences(text string) []string {
	var out []string
	start := 0
	add := func(end int) {
		if s := strings.Join(strings.Fields(text[start:end]), " "); s != "" {
			out = append(out, s)
		}
		start = end
	}
	runes := []rune(text)
	at := 0
	for i, r := range runes {
		at += len(string(r))
		next := i+1 == len(runes) || unicode.IsSpace(runes[i+1])
		if r == '\n' || r == '。' || (r == '.' || r == '!' || r == '?' || r == '…') && next {
			add(at)
		}
	}
	add(len(text))
	return out
}

// Languages returns the languages that the built-in reader knows.
func Languages() []string {
	known := map[string]bool{}
	for _, l := range loadLexicons() {
		known[l.language] = true
	}
	return slices.Sorted(maps.Keys(known))
}
