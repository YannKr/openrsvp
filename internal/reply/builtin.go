package reply

import (
	"context"
	_ "embed"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

//go:embed lexicon.txt
var lexiconSource string

// Builtin reads replies without any other service. It knows a list of phrases in
// ten languages and nothing about grammar. So it suggests an answer only when the
// guest says it in a phrase of its own and nothing in the reply speaks against
// it, and a number only when it is said. It leaves the rest empty for the host.
type Builtin struct{}

// lexicon has the phrases of one language. A key is the words of a phrase with a
// space between them, and # stands for a number. A $ at its end means that only
// punctuation may follow.
type lexicon struct {
	language string
	phrases  map[string]string // the class
	numbers  map[string]int
	longest  int // words in the longest phrase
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
			lex = &lexicon{language: strings.Trim(line, "[]"), phrases: map[string]string{}, numbers: map[string]int{}}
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
				lex.longest = max(lex.longest, strings.Count(phrase, " ")+1)
				if final {
					phrase += "$"
				}
				if _, taken := lex.phrases[phrase]; taken {
					continue // the class that comes first wins
				}
				lex.phrases[phrase] = class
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
	final  bool // a single "yes" or "no"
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
	number := 0
	for i, t := range tokens {
		words[i] = t.word
		number = max(number, t.number)
		if t.number > 0 && t.word != "+#" {
			words[i] = "#"
		}
	}
	look := func(number int) (found, bool) {
		key := strings.Join(words, " ")
		if last {
			if class, ok := l.phrases[key+"$"]; ok {
				return found{class, number, true, tokens}, true
			}
		}
		class, ok := l.phrases[key]
		return found{class, number, false, tokens}, ok
	}
	if f, ok := look(number); ok {
		return f, true
	}
	// A number can be a word, such as "two". One of them is enough.
	for i, t := range tokens {
		if n, ok := l.numbers[t.word]; ok {
			words[i] = "#"
			if f, ok := look(n); ok {
				return f, true
			}
			words[i] = t.word
		}
	}
	return found{}, false
}

// detectLanguage returns the language that most words of a text belong to, or ""
// when that is not clear.
func detectLanguage(text string) string {
	// The start is enough to tell, and a mail can be long.
	best, bestLeft := "", 0
	tie := false
	tokens := tokenize(truncate(text, 4000))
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
	// A sentence about an allergy or an illness has many words that the lists do
	// not know, and so has a question. The rest is read without them.
	var parts textParts
	for _, sentence := range sentences(req.Text) {
		switch {
		case mentionsHealth(sentence):
			parts.health = append(parts.health, sentence)
		case strings.ContainsAny(sentence, "?？"):
			parts.questions = append(parts.questions, sentence)
		default:
			parts.rest = append(parts.rest, sentence)
		}
	}
	var best *Reading
	bestLeft, tie := 0, false
	for _, lex := range loadLexicons() {
		r, left := lex.understand(parts, req.GuestName)
		switch {
		case best == nil || left < bestLeft:
			best, bestLeft, tie = r, left, false
		case left == bestLeft:
			// The same words can mean different things in two languages.
			if best.Status != r.Status || best.Total != r.Total || !equalCounts(best.Children, r.Children) {
				if best.Status == "" && r.Status != "" {
					best = r
				} else if r.Status != "" {
					tie = true
				}
			}
		}
	}
	if tie {
		best.Status, best.Total, best.Children = "", 0, nil
		best.unclear(ReasonStatus)
	}
	if best.Language != detectLanguage(req.Text) {
		best.Language = ""
	}
	if len(parts.health) > 0 || mentionsHealth(req.Text) {
		best.Health = true
		best.unclear(ReasonHealth)
		best.Diet = healthSentences(req.Text)
	}
	if best.Status == "attending" {
		best.pickOptions(req)
	}
	return best, nil
}

func equalCounts(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (r *Reading) unclear(reason Reason) {
	r.Clear = false
	if !slices.Contains(r.Unclear, reason) {
		r.Unclear = append(r.Unclear, reason)
	}
}

// tally is what a text has of each class.
type tally struct {
	phrases []found
	count   map[string]int // how often a class occurs
	number  map[string]int // the sum of its numbers
	strong  map[string]int // like count, without a single "yes" or "no"
	left    int            // words that no phrase has
	digits  bool           // one of them is a number
	asks    bool
}

// turkishIf finds the ending that means "if", as in "bulursam".
var turkishIf = regexp.MustCompile(`^\p{L}{3,}(sam|sem|san|sen|sak|sek|rsa|rse|yorsa)$`)

func (l *lexicon) tally(text, guest string) *tally {
	t := &tally{count: map[string]int{}, number: map[string]int{}, strong: map[string]int{}}
	t.phrases = l.match(tokenize(text))
	l.skipNames(t.phrases, guest)
	for _, f := range t.phrases {
		switch f.class {
		case "break":
			t.asks = t.asks || strings.ContainsRune("?？¿", f.tokens[0].mark)
			continue
		case "":
			t.left++
			_, word := l.numbers[f.tokens[0].word]
			if l.language == "tr" && turkishIf.MatchString(f.tokens[0].word) {
				t.count["cond"]++
			}
			t.digits = t.digits || f.tokens[0].number > 0 || word && l.numbers[f.tokens[0].word] > 1
		}
		for class := range strings.SplitSeq(f.class, "+") {
			t.count[class]++
			t.number[class] += f.number
			if !f.final {
				t.strong[class]++
			}
		}
	}
	return t
}

// textParts are the sentences of a reply by what they are about.
type textParts struct {
	rest, health, questions []string
}

// understand reads a text as one language. It returns also how many words do not
// belong to any phrase.
func (l *lexicon) understand(parts textParts, guest string) (*Reading, int) {
	r := &Reading{Clear: true, Language: l.language}
	text := strings.Join(parts.rest, "\n")
	t := l.tally(text, guest)
	left := t.left
	r.Status = l.status(t)
	if aside := strings.Join(append(slices.Clone(parts.health), parts.questions...), "\n"); aside != "" {
		a := l.tally(aside, guest)
		left += a.left
		switch {
		case r.Status == "" && len(parts.health) > 0:
			// "We have to cancel, the little one has a fever."
			t = l.tally(text+"\n"+strings.Join(parts.health, "\n"), guest)
			if !t.asks {
				r.Status = l.status(t)
			}
		case a.count["no"]+a.count["maybe"]+a.count["cond"]+a.count["but"]+a.count["wish"]+a.count["yes"]+a.count["yes1"]+a.count["yesw"] > 0:
			// "But if there are nuts, we cannot come."
			r.Status = ""
		}
		t.left += a.left + 1 // who comes can stand in that sentence too
		t.asks = t.asks || a.asks
	}
	names, words := l.names(t)
	if len(names) > 0 && r.Status != "declined" {
		for _, name := range names {
			r.People = append(r.People, Named{Name: name})
		}
		r.unclear(ReasonNames)
	}

	if r.Status == "" {
		r.unclear(ReasonStatus)
	}
	if r.Status == "attending" || r.Status == "maybe" {
		if r.Total, r.Children = l.size(t, len(names), words); r.Total == 0 {
			r.unclear(ReasonCount)
		}
	}
	if t.asks {
		r.unclear(ReasonQuestion)
	}
	if left > words {
		r.unclear(ReasonMore)
	}
	return r, left
}

// status says whether the guest comes, or "" when the text does not say it, says
// two things, or has a word that can turn the answer around.
func (l *lexicon) status(t *tally) string {
	c := t.count
	yes := c["yes"] + c["yes1"] + c["yesw"]
	strongYes := t.strong["yes1"] + t.strong["yesw"]
	company := c["total"] + c["adults"] + c["child"] + c["plus"] + c["both"] + c["alone"]
	others := c["partner"] + c["kids"] + c["adults"] + c["child"]
	names, words := l.names(t)
	unknown := t.left > words

	if c["cond"] > 0 {
		return ""
	}
	if c["no"] > 0 {
		switch {
		case yes > 0, c["maybe"] > 0, company > 0:
			return ""
		case c["partner"] > 0 && c["self"] == 0, c["kids"] > 0:
			return "" // "My wife cannot come" does not say what the guest does
		case unknown && (c["but"] > 0 || t.strong["no"] == 0 || others > 0):
			return ""
		}
		return "declined"
	}
	if c["doubt"] > 0 || c["but"] > 0 {
		return ""
	}
	if c["maybe"] > 0 {
		if yes > 0 || company > 0 || unknown || len(names) > 0 {
			return ""
		}
		return "maybe"
	}
	if c["regret"] > 0 || c["away"] > 0 {
		if yes == 0 && company == 0 && c["away"] > 0 && !unknown && c["wish"] == 0 && c["ok"] == 0 {
			return "declined"
		}
		return ""
	}
	switch {
	case yes > 0 && !unknown:
		if c["partner"] > 0 && c["self"]+c["yes1"]+c["with"]+c["alone"]+c["and"]+c["yes"]+c["yesw"] == 0 {
			return ""
		}
		return "attending"
	case strongYes > 0 && others == 0 && len(names) == 0, yes > 0 && c["total"] > 0 && others == 0:
		return "attending"
	case yes == 0 && c["wish"]+c["ok"] == 0 && !unknown && c["total"]+c["adults"] > 0:
		// "There will be 3 of us" is an answer.
		return "attending"
	case yes == 0 && c["wish"]+c["ok"] == 0 && !unknown && c["plus"] > 0 && c["self"] > 0:
		return "attending"
	}
	return ""
}

// size returns how many people come and how many of them are children, or 0 and
// nil when the text does not say it plainly. "We" is a number that is not said.
func (l *lexicon) size(t *tally, names, words int) (total int, children *int) {
	c, n := t.count, t.number
	adults, kids := n["adults"], n["child"]
	if t.digits || t.asks || c["kids"] > 0 || c["total"] > 1 || c["alone"] > 1 || c["both"] > 1 || c["alone"]+c["both"]+c["total"] > 1 && c["both"] == 0 {
		return 0, nil
	}
	parts := c["partner"] + c["plus"] + c["adults"] + c["child"] + names
	stated := n["total"]
	if c["both"] > 0 {
		stated = 2
	}
	// "Just me and my husband" is about two people.
	self := c["self"]+c["yes1"]+c["alone"] > 0
	we := c["yesw"] > 0

	sum := 0
	switch {
	case t.left > words:
		// A word that is not known can bring somebody along.
	case c["plus"] > 0 && (we || adults+kids+c["partner"]+names > 0 && !self):
	case c["partner"]+c["plus"]+names > 0:
		// "We are coming with a friend" leaves open how many "we" are.
		if (self || c["with"] > 0 && !we || c["plus"] > 0) && adults == 0 {
			sum = 1 + c["partner"] + n["plus"] + kids + names
		}
	case adults > 0 && !self && c["with"] == 0:
		sum = adults + kids
	case kids > 0 && self && !we && adults == 0:
		sum = 1 + kids
	case parts == 0 && self && !we:
		sum = 1
	}
	switch {
	case stated == 0:
		total = sum
	case parts == 0 && c["alone"] == 0:
		total = stated
	case sum == stated:
		total = stated
	}
	if total < 1 || total > maxParty {
		return 0, nil
	}
	none := 0
	switch {
	case c["child"] > 0 && kids < total:
		children = &kids
	case c["child"] > 0:
		return 0, nil
	case total == 1, c["adults"] > 0, c["partner"] > 0 && total == 1+c["partner"]:
		children = &none
	}
	return total, children
}

// maxParty is the largest party that the RSVP form takes.
const maxParty = 21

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

// names returns the people that the guest seems to name, as in "Tom and I" or "I
// come with Tom and Mia". It is a guess: "with Cake" looks the same.
func (l *lexicon) names(t *tally) (names []string, words int) {
	for i := 0; i < len(t.phrases); i++ {
		if t.phrases[i].class == "bye" {
			break // what follows is a signature
		}
		if !isName(t.phrases, i) || !l.linked(t.phrases, i) {
			continue
		}
		name := t.phrases[i].tokens[0].raw
		for words++; isName(t.phrases, i+1); i++ {
			name += " " + t.phrases[i+1].tokens[0].raw
			words++
		}
		names = append(names, name)
	}
	if len(names) > 6 {
		return nil, 0
	}
	return names, words
}

func isName(phrases []found, i int) bool {
	return i >= 0 && i < len(phrases) && phrases[i].class == "" && phrases[i].tokens[0].capital
}

// linked reports whether a word stands next to "and" together with the guest or
// with another name, or after "with". German writes every noun with a capital,
// so "with" says nothing there.
func (l *lexicon) linked(phrases []found, i int) bool {
	is := func(j int, classes ...string) bool {
		return j >= 0 && j < len(phrases) && slices.Contains(classes, phrases[j].class)
	}
	comma := func(j int) bool { return is(j, "break") && phrases[j].tokens[0].mark == ',' }
	prev, next := i-1, i+1
	for isName(phrases, next) {
		next++
	}
	for is(prev, "the") {
		prev--
	}
	if is(next, "and") {
		for next++; is(next, "the"); next++ {
		}
		return is(next, "self", "partner") || isName(phrases, next)
	}
	if comma(next) && isName(phrases, next+1) && l.linked(phrases, next+1) {
		return true
	}
	if is(prev, "and") {
		for prev--; is(prev, "the"); prev-- {
		}
		return is(prev, "self", "partner") || isName(phrases, prev)
	}
	return is(prev, "with") && l.language != "de"
}

// pickOptions suggests an option of the host that the guest wrote out, when it is
// the only one of its question. With more than one person it may be for another.
func (r *Reading) pickOptions(req Request) {
	if r.Total != 1 {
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
			if words != "" && !answersInvitation(option) && strings.Contains(text, " "+words+" ") {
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

// answersInvitation reports whether an option of a question, such as "Yes", is
// also something that people say to an invitation. The "Yes" in "Yes, I'll be
// there" does not order a hotel room.
func answersInvitation(option string) bool {
	tokens := tokenize(option)
	return slices.ContainsFunc(loadLexicons(), func(l *lexicon) bool {
		return !slices.ContainsFunc(l.match(tokens), func(f found) bool { return f.class == "" })
	})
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
