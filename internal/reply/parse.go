package reply

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

const (
	maxPartBytes  = maxMailBytes // of the text in one part of a mail
	maxParts      = 200
	maxDepth      = 8
	maxLineOfHead = 16 << 10 // of one header that is searched for addresses
)

// Mail is what matters of a received mail.
type Mail struct {
	MessageID  string   // without angle brackets
	InReplyTo  string   // the mail that this one answers
	Refs       []string // that mail and the ones before it, the closest first
	Date       time.Time
	Recipients []string // every address that the mail was sent or delivered to
	From       string
	Subject    string

	Text        string // what the sender wrote
	Quoted      string // earlier mails and signatures, as far as they are recognized
	Attachments int    // files and pictures; they are counted and never opened
	Cut         bool   // a part of the text is missing here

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
// the rules or was cut off, and says when something is missing.
func parseMail(raw []byte) (*Mail, error) {
	header, body, err := readHeader(raw)
	if err != nil {
		return nil, err
	}
	m := &Mail{}
	m.readHeaders(header)

	c := &collector{}
	plain := c.part(textproto.MIMEHeader(header), body, 0)
	m.Attachments, m.Cut = c.attachments, c.cut
	m.Text, m.Quoted = splitQuote(plain)
	return m, nil
}

// readHeader returns the headers of a mail and a reader for the rest. Headers
// that are too long are cut: the ones that matter are short.
func readHeader(raw []byte) (mail.Header, *bytes.Reader, error) {
	// Some servers put a line of the mbox format in front.
	if bytes.HasPrefix(raw, []byte("From ")) {
		_, raw, _ = bytes.Cut(raw, []byte("\n"))
	}
	header := mail.Header{}
	name := ""
	var value []string
	size := 0
	add := func() {
		if name != "" {
			header[name] = append(header[name], strings.TrimSpace(clean(strings.Join(value, " "))))
		}
		name, value = "", nil
	}
	rest := raw
	for len(rest) > 0 {
		line, after, _ := bytes.Cut(rest, []byte("\n"))
		rest = after
		line = bytes.TrimRight(line, "\r")
		if len(line) == 0 {
			break
		}
		if size += len(line); size > maxHeaderBytes {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			value = append(value, string(bytes.TrimSpace(line)))
			continue
		}
		add()
		// A line that is no header is left out.
		if key, first, found := bytes.Cut(line, []byte(":")); found && len(key) > 0 && !bytes.ContainsAny(key, " \t") {
			name = textproto.CanonicalMIMEHeaderKey(string(key))
			value = []string{string(first)}
		}
	}
	add()
	if len(header) == 0 {
		return nil, nil, errors.New("no headers")
	}
	return header, bytes.NewReader(rest), nil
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
	all := func(name string) string {
		text := strings.Join(h[textproto.CanonicalMIMEHeaderKey(name)], " ")
		return text[:min(len(text), maxLineOfHead)]
	}

	if id := messageIDs.FindStringSubmatch(h.Get("Message-Id")); id != nil {
		m.MessageID = id[1]
	}
	for _, name := range []string{"In-Reply-To", "References"} {
		ids := messageIDs.FindAllStringSubmatch(all(name), 50)
		for i := len(ids) - 1; i >= 0; i-- {
			m.Refs = append(m.Refs, ids[i][1])
		}
	}
	if id := messageIDs.FindStringSubmatch(h.Get("In-Reply-To")); id != nil {
		m.InReplyTo = id[1]
	}
	m.Date, _ = h.Date()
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
	cut                bool
	compared           bool // two versions of a text were compared
}

// part returns the text of one part of a mail.
func (c *collector) part(h textproto.MIMEHeader, body io.Reader, depth int) string {
	if c.parts++; c.parts > maxParts || depth > maxDepth {
		c.cut = true
		return ""
	}
	media, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if media == "" {
		media = "text/plain"
	}
	disposition, _, _ := mime.ParseMediaType(h.Get("Content-Disposition"))

	if strings.HasPrefix(media, "multipart/") && params["boundary"] != "" {
		return c.multipart(media, multipart.NewReader(body, params["boundary"]), depth)
	}
	if disposition == "attachment" || (media != "text/plain" && media != "text/html") {
		if !strings.HasSuffix(media, "-signature") {
			c.attachments++
		}
		return ""
	}

	raw, err := io.ReadAll(io.LimitReader(body, maxPartBytes+1))
	if err != nil || len(raw) > maxPartBytes {
		c.cut = true
	}
	raw = raw[:min(len(raw), maxPartBytes)]
	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "", "7bit", "8bit", "binary":
	case "quoted-printable":
		raw = unquote(raw)
	case "base64":
		var whole bool
		if raw, whole = decode64(raw); !whole {
			c.cut = true
		}
	default:
		c.cut = true
	}
	text := decodeCharset(raw, params["charset"])
	if media == "text/html" {
		text, whole := htmlText(text)
		c.cut = c.cut || !whole
		return text
	}
	// Mail programs wrap long lines and mark the wrap with a space at the end.
	if strings.EqualFold(params["format"], "flowed") {
		text = unwrap(text)
	}
	return text
}

func (c *collector) multipart(media string, r *multipart.Reader, depth int) string {
	var plain, rich []string
	for {
		p, err := r.NextRawPart()
		if err != nil {
			// The end of the last part is missing, so there can have been more.
			c.cut = c.cut || !errors.Is(err, io.EOF) || c.parts == 0
			break
		}
		if c.parts >= maxParts {
			c.cut = true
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
	a, b := strings.Join(plain, "\n"), strings.Join(rich, "\n")
	// No mail program puts versions into versions. That is only worth the work
	// once.
	if c.compared && a != "" && b != "" {
		return a + "\n\n" + b
	}
	c.compared = true
	return pick(a, b)
}

// unquote undoes quoted-printable. What does not follow its rules stays as it is,
// where the package of the standard library would stop.
func unquote(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '=' {
			out = append(out, raw[i])
			continue
		}
		// "=" at the end of a line joins it with the next one.
		end := i + 1
		for end < len(raw) && (raw[end] == ' ' || raw[end] == '\t' || raw[end] == '\r') {
			end++
		}
		if end >= len(raw) || raw[end] == '\n' {
			i = end
			continue
		}
		if i+2 < len(raw) {
			if b, err := hex.DecodeString(string(raw[i+1 : i+3])); err == nil {
				out = append(out, b...)
				i += 2
				continue
			}
		}
		out = append(out, '=')
	}
	return out
}

// decode64 undoes base64 and reports whether everything could be read. Some
// servers add a note below, which is no base64.
func decode64(raw []byte) (out []byte, whole bool) {
	whole = true
	var piece []byte
	flush := func() {
		if len(piece)%4 == 1 {
			piece, whole = piece[:len(piece)-1], false
		}
		decoded, err := base64.RawStdEncoding.DecodeString(string(piece))
		out, piece, whole = append(out, decoded...), nil, whole && err == nil
	}
	for _, b := range raw {
		switch {
		case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9', b == '+', b == '/':
			piece = append(piece, b)
		case b == '=':
			flush()
		case b != ' ' && b != '\t' && b != '\r' && b != '\n':
			whole = false
		}
	}
	flush()
	return out, whole
}

var pictureName = regexp.MustCompile(`\[[^\[\]\n]{0,200}\]`)

// pick chooses between two versions of the same text. Programs do not always
// make them equal, so the one that says more wins, or mentions an allergy. When
// they say different things, the host gets both.
func pick(plain, rich string) string {
	switch {
	case strings.TrimSpace(plain) == "":
		return rich
	case strings.TrimSpace(rich) == "":
		return plain
	}
	ownPlain, _ := splitQuote(plain)
	ownRich, _ := splitQuote(rich)
	// The names of pictures are only in one of them.
	bare := func(s string) string { return strings.Join(wordsOf(pictureName.ReplaceAllString(s, " ")), " ") }
	a, b := bare(ownPlain), bare(ownRich)
	if a != b && (!differs(b, a, 0) || mentionsHealth(ownRich) && !mentionsHealth(ownPlain)) {
		return rich
	}
	if differs(a, b, len(strings.Fields(b))/4) {
		return ownPlain + "\n\n" + rich
	}
	return plain
}

// differs reports whether more than some words of b are not in a.
func differs(a, b string, some int) bool {
	have, more := map[string]bool{}, 0
	for word := range strings.FieldsSeq(a) {
		have[word] = true
	}
	for word := range strings.FieldsSeq(b) {
		if !have[word] {
			have[word] = true
			more++
		}
	}
	return more > some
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
