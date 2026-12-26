package reply

import (
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

// fold makes texts comparable: small letters, no accents, no invisible
// characters, and one space between words. Apostrophes go, because people leave
// them out, and hyphens become spaces.
func fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r), unicode.Is(unicode.Cf, r), r == '\'', r == '’', r == '‘', r == 'ʼ', r == '`', r == '´':
			continue
		case unicode.IsSpace(r), unicode.Is(unicode.Pd, r):
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		switch r {
		case 'ß':
			b.WriteString("ss")
		case 'ł':
			b.WriteByte('l')
		case 'ø':
			b.WriteByte('o')
		case 'æ':
			b.WriteString("ae")
		case 'œ':
			b.WriteString("oe")
		case 'ı':
			b.WriteByte('i')
		case 'đ', 'ð':
			b.WriteByte('d')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// htmlText turns the HTML of a mail into plain text. Quoted mail gets "> " in
// front, as in a plain text mail. Nothing is loaded and no link is followed. It
// reports false when a part of the text is missing.
func htmlText(src string) (text string, whole bool) {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return bareText(src) // the parser gives up on elements that are nested too deep
	}
	var lines []string
	var line strings.Builder
	depth := 0
	flush := func(force bool) {
		text := strings.Join(strings.FieldsFunc(line.String(), func(r rune) bool { return unicode.IsSpace(r) }), " ")
		line.Reset()
		if text == "" && !force {
			return
		}
		if depth > 0 {
			text = "> " + text
		}
		lines = append(lines, text)
	}
	nodes := 0
	whole = true
	var walk func(n *html.Node, level int)
	walk = func(n *html.Node, level int) {
		if nodes++; nodes > maxNodes || level > maxLevel {
			whole = false
			return
		}
		switch n.Type {
		case html.TextNode:
			line.WriteString(n.Data)
			return
		case html.ElementNode:
		default:
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, level+1)
			}
			return
		}
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript, atom.Textarea, atom.Select:
			return
		case atom.Br:
			flush(true)
			return
		case atom.Img:
			// What stands in the place of a picture can be a word.
			for _, a := range n.Attr {
				if a.Key == "alt" && strings.TrimSpace(a.Val) != "" {
					line.WriteString(" [" + a.Val + "] ")
				}
			}
			return
		case atom.Td, atom.Th:
			line.WriteByte(' ')
		}
		quoted := n.DataAtom == atom.Blockquote || hasClass(n, "gmail_attr", "moz-cite-prefix", "yahoo-quoted-begin")
		block := quoted
		switch n.DataAtom {
		case atom.P, atom.Div, atom.Tr, atom.Li, atom.Ul, atom.Ol, atom.Table, atom.Hr, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Pre, atom.Section, atom.Body:
			block = true
		}
		if block {
			flush(false)
		}
		if quoted {
			depth++
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, level+1)
		}
		if block {
			flush(false)
		}
		if quoted {
			depth--
		}
		if n.DataAtom == atom.P {
			lines = append(lines, "")
		}
	}
	walk(doc, 0)
	flush(false)
	return strings.TrimSpace(strings.Join(lines, "\n")), whole
}

const (
	maxNodes = 200_000
	maxLevel = 600
)

// bareText returns the text of HTML without a look at its structure.
func bareText(src string) (text string, whole bool) {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(src))
	hidden := ""
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.TrimSpace(b.String()), errors.Is(z.Err(), io.EOF)
		case html.StartTagToken:
			if name, _ := z.TagName(); hidden == "" && (string(name) == "script" || string(name) == "style") {
				hidden = string(name)
			}
			b.WriteByte('\n')
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == hidden {
				hidden = ""
			}
		case html.TextToken:
			if hidden == "" {
				b.WriteString(strings.Join(strings.Fields(string(z.Text())), " "))
			}
		}
	}
}

func hasClass(n *html.Node, classes ...string) bool {
	for _, a := range n.Attr {
		if a.Key != "class" {
			continue
		}
		for _, have := range strings.Fields(a.Val) {
			for _, want := range classes {
				if have == want {
					return true
				}
			}
		}
	}
	return false
}

// Lines that start the copy of an earlier mail. Mail programs write them in the
// language of the guest.
var (
	// "-----Original Message-----", "---------- Forwarded message ---------"
	ruledTitle = regexp.MustCompile(`^\s*[-_]{3,}\s*\p{L}[\p{L}\p{M} :.]{3,60}[-_]{3,}\s*$`)
	headFrom   = regexp.MustCompile(`(?i)^[\s*_]*(from|von|de|da|van|od|från|fra|kimden|gönderen|от|від|od koga|odesílatel|lähettäjä|feladó|de la|από|šalje|expéditeur|mittente|remetente|afzender|nadawca|avsändare)[\s*_]*:`)
	headOther  = regexp.MustCompile(`(?i)^[\s*_]*(sent|date|to|subject|gesendet|datum|an|betreff|envoyé|à|objet|enviado|fecha|para|asunto|inviato|data|a|oggetto|assunto|verzonden|aan|onderwerp|wysłano|wysłane|do|temat|skickat|till|ämne|gönderilen|tarih|kime|konu|sendt|til|emne|odesláno|komu|předmět|lähetetty|vastaanottaja|päivämäärä|aihe|küldve|címzett|tárgy|trimis|către|subiect|στάλθηκε|προς|θέμα|отправлено|кому|тема|надіслано|poslano|prima|predmet)[\s*_]*:`)
	// "On Friday, Anna wrote:" and the like, when the quoted lines have no ">".
	attribution = regexp.MustCompile(`(?i)(wrote|schrieb|a écrit|escribió|ha scritto|escreveu|schreef|napisał\(?a?\)?|skrev|şunu yazdı|yazdı|kirjoitti|написал\(?а?\)?)[^\n:]{0,120}:\s*$`)
	// "Sent from my iPhone" in the languages of the reader.
	sentWith = regexp.MustCompile(`(?i)^\W{0,3}(sent|get|gesendet|von mein|diese nachricht|envoyé|obtenez|enviado|enviada|obtén|obtener|inviato|scarica|verstuurd|verzonden|wysłane|wysłano|skickat|hämta|gönderildi|iphone|ipad).{0,60}(iphone|ipad|android|outlook|samsung|galaxy|huawei|xiaomi|gmail|yahoo|gmx|web\.de|proton|thunderbird|blackberry|handy|mobil|smartphone).{0,30}$`)
	ourMail  = regexp.MustCompile(`^\W{0,3}(Event|Your RSVP): `)
)

// splitQuote separates what the guest wrote from the copy of earlier mails and
// from signatures. In doubt it takes a line for the guest's: the built-in reader
// then does not understand it, and the host sees it.
func splitQuote(text string) (own, quoted string) {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	isQuoted := make([]bool, len(lines))
	blank := func(i int) bool { return strings.TrimSpace(lines[i]) == "" }
	marked := func(i int) bool { return strings.HasPrefix(strings.TrimSpace(lines[i]), ">") }

	cut := len(lines)
scan:
	for i := range lines {
		switch line := strings.TrimRight(lines[i], " \t"); {
		case marked(i), blank(i):
		case ruledTitle.MatchString(line):
			cut = i
			break scan
		case headFrom.MatchString(line):
			// A block of headers, as Outlook copies it.
			found := 0
			for j := i + 1; j < min(i+7, len(lines)); j++ {
				if headOther.MatchString(lines[j]) {
					found++
				}
			}
			if found >= 2 {
				cut = i
				for cut > 0 && (blank(cut-1) || strings.Trim(lines[cut-1], " _-") == "") {
					cut--
				}
				break scan
			}
		case strings.Contains(line, "@") && headers(lines[i:]) >= 4:
			// The same block in a language that is not known here.
			cut = i
			break scan
		case attribution.MatchString(line) && !followedByMark(lines, i):
			if hasDateOrAddress(line) {
				cut = i
				break scan
			}
			if i > 0 && hasDateOrAddress(lines[i-1]) && !marked(i-1) { // the line was wrapped
				cut = i - 1
				break scan
			}
		case ourMail.MatchString(line) && i+1 < len(lines) && (strings.Contains(lines[i+1], "Date: ") || strings.Contains(lines[i+1], "When: ")):
			// Our own email, copied without any mark. It starts with a title.
			cut = i
			for cut > 0 && blank(cut-1) {
				cut--
			}
			if cut > 0 && cut < i {
				cut--
			}
			break scan
		}
	}
	for i := cut; i < len(lines); i++ {
		isQuoted[i] = true
	}

	inSignature := false
	for i := range cut {
		if marked(i) {
			isQuoted[i] = true
			inSignature = false
			// The lines above the first quoted one say who wrote it.
			if i == 0 || !isQuoted[i-1] {
				markAttribution(lines, isQuoted, i)
			}
			continue
		}
		if line := strings.TrimSpace(lines[i]); lines[i] == "-- " || line == "--" {
			inSignature = true
		} else if sentWith.MatchString(line) {
			isQuoted[i] = true
		}
		if inSignature {
			isQuoted[i] = true
		}
	}

	var mine, theirs []string
	for i, line := range lines {
		if isQuoted[i] {
			theirs = append(theirs, line)
		} else {
			mine = append(mine, strings.TrimRight(line, " \t"))
		}
	}
	return tidy(mine), tidy(theirs)
}

var headAny = regexp.MustCompile(`^[\s*_]*\p{L}[\p{L}\p{M} ]{0,24}[*_]*[ \x{a0}]?:[*_]*\s*\S`)

// headers counts the lines at the start that look like headers of a mail.
func headers(lines []string) int {
	n := 0
	for n < min(len(lines), 6) && headAny.MatchString(lines[n]) {
		n++
	}
	return n
}

func followedByMark(lines []string, i int) bool {
	for _, line := range lines[i+1:] {
		if line = strings.TrimSpace(line); line != "" {
			return strings.HasPrefix(line, ">")
		}
	}
	return false
}

func hasDateOrAddress(line string) bool {
	return strings.ContainsAny(line, "@0123456789")
}

// markAttribution marks the lines before a quoted block that introduce it, such
// as "On Friday, Anna <anna@example.com> wrote:". Any language will do: the last
// line ends with a colon, and there is an address or a number in it.
func markAttribution(lines []string, isQuoted []bool, first int) {
	i := first - 1
	for i >= 0 && strings.TrimSpace(lines[i]) == "" {
		i--
	}
	if i < 0 || !strings.HasSuffix(strings.TrimSpace(lines[i]), ":") {
		return
	}
	for start := i; start >= 0 && start > i-3 && strings.TrimSpace(lines[start]) != ""; start-- {
		if hasDateOrAddress(lines[start]) && (start == i || attribution.MatchString(lines[i]) || strings.Contains(lines[i], "@") || strings.Contains(lines[start], "@")) {
			for j := start; j <= i; j++ {
				isQuoted[j] = true
			}
			// A long line can start one line higher.
			if start > 0 && start == i && strings.Contains(lines[start], "@") && hasDateOrAddress(lines[start-1]) && len(lines[start-1]) > 40 {
				isQuoted[start-1] = true
			}
			return
		}
	}
}

func tidy(lines []string) string {
	text := strings.Join(lines, "\n")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(text)
}
