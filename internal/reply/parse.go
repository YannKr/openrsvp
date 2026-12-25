package reply

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

const (
	maxPartBytes = 256 << 10 // of the text in one part of a mail
	maxParts     = 60
	maxDepth     = 8
)

// Mail is what matters of a received mail.
type Mail struct {
	MessageID  string   // without angle brackets
	Refs       []string // the mails that this one answers, the closest first
	Recipients []string // every address that the mail was sent or delivered to
	From       string
	Subject    string

	Text        string // what the sender wrote
	Quoted      string // earlier mails and signatures, as far as they are recognized
	Attachments int    // they are counted and never opened

	// Robot is set when a program sent the mail: a bounce, a receipt, or an
	// automatic reply that says so.
	Robot bool
	// MaybeRobot is set when only the subject looks like an automatic reply.
	MaybeRobot bool
	List       bool // came through a mailing list
	Forwarded  bool
	Spoofed    bool // the receiving server says that the sender is false
}

// parseMail reads a mail. It takes whatever it can get out of a mail that breaks
// the rules or was cut off.
func parseMail(raw []byte) (*Mail, error) {
	header, body, err := readHeader(raw)
	if err != nil {
		return nil, err
	}
	m := &Mail{}
	m.readHeaders(header)

	c := &collector{}
	plain := c.part(textproto.MIMEHeader(header), body, 0)
	m.Attachments = c.attachments
	m.Text, m.Quoted = splitQuote(plain)
	return m, nil
}

// readHeader returns the headers of a mail and a reader for the rest.
func readHeader(raw []byte) (mail.Header, io.Reader, error) {
	// Some servers put a line of the mbox format in front.
	if bytes.HasPrefix(raw, []byte("From ")) {
		_, raw, _ = bytes.Cut(raw, []byte("\n"))
	}
	r := bufio.NewReader(bytes.NewReader(raw))
	header := mail.Header{}
	key := ""
	size := 0
	for {
		line, err := r.ReadString('\n')
		if size += len(line); size > 512<<10 {
			return nil, nil, errors.New("headers are too long")
		}
		text := strings.TrimRight(line, "\r\n")
		switch {
		case text == "":
			if err != nil && len(header) == 0 {
				return nil, nil, errors.New("no headers")
			}
			if len(header) == 0 {
				return nil, nil, errors.New("no headers")
			}
			return header, r, nil
		case text[0] == ' ' || text[0] == '\t':
			if values := header[key]; key != "" && len(values) > 0 {
				values[len(values)-1] += " " + strings.TrimSpace(clean(text))
			}
		default:
			name, value, found := strings.Cut(text, ":")
			key = ""
			// A line that is no header is left out.
			if found && name != "" && !strings.ContainsAny(name, " \t") {
				key = textproto.CanonicalMIMEHeaderKey(name)
				header[key] = append(header[key], strings.TrimSpace(clean(value)))
			}
		}
		if err != nil {
			return header, r, nil
		}
	}
}

var (
	messageIDs = regexp.MustCompile(`<([^<>\s]{3,400})>`)
	addresses  = regexp.MustCompile(`[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]+@[A-Za-z0-9.-]+`)
	// The start of the subject of a reply or a forward, in several languages.
	subjectPrefix = regexp.MustCompile(`(?i)^\s*((re|aw|sv|vs|antw|odp|rif|ref|res|ynt|yan|wg|fwd?|tr|enc|pd|vb|doorst|ilt|rv|i|r)(\[\d+\])?\s*:\s*)`)
	forwardPrefix = regexp.MustCompile(`(?i)^\s*(wg|fwd?|tr|enc|pd|vb|doorst|ilt|rv|i)(\[\d+\])?\s*:`)
	robotSubject  = regexp.MustCompile(`(?i)^\W*(out of (the )?office|auto(matic|mated)?[- ]?(reply|response)|autoreply|automatische (antwort|antwoord)|abwesenheit|réponse automatique|absence|absent du bureau|respuesta automática|fuera de la oficina|risposta automatica|fuori sede|assente|resposta automática|ausência|fora do escritório|automatisch antwoord|afwezig|automatyczna odpowiedź|autosvar|automatiskt svar|frånvar|otomatik yanıt|ofis dışında|undeliver|delivery status|mail delivery|unzustellbar|returned mail|failure notice|自動返信|自动回复)`)
)

func (m *Mail) readHeaders(h mail.Header) {
	decode := func(s string) string {
		out, err := (&mime.WordDecoder{CharsetReader: charsetReader}).DecodeHeader(s)
		if err != nil {
			return s
		}
		return out
	}
	all := func(name string) string { return strings.Join(h[textproto.CanonicalMIMEHeaderKey(name)], " ") }

	if id := messageIDs.FindStringSubmatch(h.Get("Message-Id")); id != nil {
		m.MessageID = id[1]
	}
	for _, name := range []string{"In-Reply-To", "References"} {
		ids := messageIDs.FindAllStringSubmatch(all(name), 50)
		for i := len(ids) - 1; i >= 0; i-- {
			m.Refs = append(m.Refs, ids[i][1])
		}
	}
	for _, name := range []string{"To", "Cc", "Delivered-To", "X-Original-To", "X-Delivered-To", "Envelope-To", "X-Envelope-To", "X-Forwarded-To", "X-Original-Recipient", "X-Rcpt-To", "Received"} {
		m.Recipients = append(m.Recipients, addresses.FindAllString(all(name), 200)...)
	}
	if from, err := mail.ParseAddress(h.Get("From")); err == nil {
		m.From = strings.ToLower(from.Address)
	} else if found := addresses.FindAllString(h.Get("From"), -1); len(found) > 0 {
		m.From = strings.ToLower(found[len(found)-1])
	}
	m.Subject = strings.Join(strings.Fields(clean(decode(h.Get("Subject")))), " ")

	media, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	local, _, _ := strings.Cut(m.From, "@")
	auto := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted")))
	precedence := strings.ToLower(strings.TrimSpace(h.Get("Precedence")))
	switch {
	case media == "multipart/report", params["report-type"] != "",
		local == "mailer-daemon", local == "postmaster", h.Get("X-Failed-Recipients") != "",
		strings.TrimSpace(h.Get("Return-Path")) == "<>",
		auto != "" && !strings.HasPrefix(auto, "no"),
		h.Get("X-Autoreply") != "", h.Get("X-Autorespond") != "", h.Get("X-Auto-Reply") != "",
		precedence == "auto_reply", precedence == "auto-reply":
		m.Robot = true
	case robotSubject.MatchString(m.PlainSubject()), h.Get("X-Auto-Response-Suppress") != "":
		m.MaybeRobot = true
	}
	m.List = h.Get("List-Id") != "" || h.Get("List-Unsubscribe") != "" || h.Get("List-Post") != "" ||
		precedence == "list" || precedence == "bulk" || precedence == "junk"
	m.Forwarded = forwardPrefix.MatchString(m.Subject)

	// Only the first one can be from the server that received the mail. It is
	// used against a mail and never in its favor, because a server that writes
	// none lets one through that the sender made up.
	if results := h["Authentication-Results"]; len(results) > 0 {
		m.Spoofed = strings.Contains(strings.ToLower(results[0]), "dmarc=fail")
	}
}

// PlainSubject returns the subject without "Re:" and the like.
func (m *Mail) PlainSubject() string {
	s := m.Subject
	for range 10 {
		loc := subjectPrefix.FindStringIndex(s)
		if loc == nil {
			break
		}
		s = s[loc[1]:]
	}
	return strings.TrimSpace(s)
}

// collector gathers the text of a mail and counts the attachments.
type collector struct {
	parts, attachments int
}

// part returns the text of one part of a mail.
func (c *collector) part(h textproto.MIMEHeader, body io.Reader, depth int) string {
	if c.parts++; c.parts > maxParts || depth > maxDepth {
		return ""
	}
	media, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if media == "" {
		media = "text/plain"
	}
	disposition, _, _ := mime.ParseMediaType(h.Get("Content-Disposition"))

	if strings.HasPrefix(media, "multipart/") && params["boundary"] != "" {
		var plain, rich []string
		r := multipart.NewReader(body, params["boundary"])
		for c.parts <= maxParts {
			// A mail that was cut off ends with an error. What came before counts.
			p, err := r.NextRawPart()
			if err != nil {
				break
			}
			text := c.part(p.Header, p, depth+1)
			if strings.TrimSpace(text) == "" {
				continue
			}
			partMedia, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
			if media == "multipart/alternative" && partMedia != "text/plain" && partMedia != "" {
				rich = append(rich, text)
			} else {
				plain = append(plain, text)
			}
		}
		if media != "multipart/alternative" {
			return strings.Join(plain, "\n")
		}
		return pick(strings.Join(plain, "\n"), strings.Join(rich, "\n"))
	}

	if disposition == "attachment" || (media != "text/plain" && media != "text/html") {
		// Pictures inside a signature and digital signatures say nothing.
		inline := strings.HasPrefix(media, "image/") && disposition != "attachment" && h.Get("Content-Id") != ""
		if !inline && !strings.HasSuffix(media, "-signature") {
			c.attachments++
		}
		return ""
	}

	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, &onlyBase64{r: body})
	}
	raw, _ := io.ReadAll(io.LimitReader(body, maxPartBytes))
	text := decodeCharset(raw, params["charset"])
	if media == "text/html" {
		return htmlText(text)
	}
	// Mail programs wrap long lines and mark the wrap with a space at the end.
	if strings.EqualFold(params["format"], "flowed") {
		text = unwrap(text)
	}
	return text
}

// pick chooses between two versions of the same text. Programs do not always
// make them equal, so a version that mentions an allergy wins.
func pick(plain, rich string) string {
	switch {
	case strings.TrimSpace(plain) == "":
		return rich
	case strings.TrimSpace(rich) == "":
		return plain
	}
	ownPlain, _ := splitQuote(plain)
	ownRich, _ := splitQuote(rich)
	if ownPlain == "" && ownRich != "" || mentionsHealth(ownRich) && !mentionsHealth(ownPlain) {
		return rich
	}
	return plain
}

func unwrap(text string) string {
	var out strings.Builder
	for line := range strings.Lines(strings.ReplaceAll(text, "\r\n", "\n")) {
		bare := strings.TrimSuffix(line, "\n")
		if strings.HasSuffix(bare, " ") && bare != "-- " && !strings.HasPrefix(bare, ">") {
			out.WriteString(bare)
			continue
		}
		out.WriteString(line)
	}
	return out.String()
}

// onlyBase64 leaves out what does not belong to base64, such as spaces and the
// notes that some servers add.
type onlyBase64 struct{ r io.Reader }

func (o *onlyBase64) Read(p []byte) (int, error) {
	for {
		n, err := o.r.Read(p)
		kept := 0
		for _, b := range p[:n] {
			if b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '+' || b == '/' || b == '=' {
				p[kept] = b
				kept++
			}
		}
		if kept > 0 || err != nil {
			return kept, err
		}
	}
}

func charsetReader(charset string, r io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(r), nil
}

func decodeCharset(raw []byte, charset string) string {
	if charset != "" && !strings.EqualFold(charset, "utf-8") && !strings.EqualFold(charset, "us-ascii") {
		if enc, err := htmlindex.Get(charset); err == nil {
			if out, err := enc.NewDecoder().Bytes(raw); err == nil {
				return clean(string(out))
			}
		}
	}
	if utf8.Valid(raw) || charset != "" && strings.EqualFold(charset, "utf-8") {
		return clean(string(raw))
	}
	out, _ := charmap.Windows1252.NewDecoder().Bytes(raw)
	return clean(string(out))
}

// clean removes what no database and no page wants in a text. PostgreSQL refuses
// a zero byte and broken UTF-8.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(strings.ReplaceAll(s, "\r\n", "\n"), "\uFFFD"))
}
