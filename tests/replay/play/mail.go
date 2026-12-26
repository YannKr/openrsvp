package play

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// A MailServer accepts every email and keeps it. It must be started outside the
// synctest bubble: the clock of the bubble then stands still during a delivery.
type MailServer struct {
	Port  string
	mu    sync.Mutex
	mode  string
	mails []letter
}

type letter struct {
	to  string // from the envelope
	raw []byte
}

func NewMailServer() (*MailServer, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	s := &MailServer{Port: port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(textproto.NewConn(c))
		}
	}()
	return s, nil
}

func (s *MailServer) SetMode(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

func (s *MailServer) serve(c *textproto.Conn) {
	defer func() { _ = c.Close() }()
	say := func(line string) { _ = c.PrintfLine("%s", line) }
	say("220 replay")
	to := ""
	for {
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		s.mu.Lock()
		mode := s.mode
		s.mu.Unlock()
		switch verb := strings.ToUpper(line[:min(4, len(line))]); {
		case verb == "EHLO":
			say("250-replay")
			say("250 8BITMIME")
		case verb == "RCPT" && mode == "mail down":
			say("451 4.3.0 try again later")
		case verb == "RCPT" && mode == "mail refuses":
			say("550 5.1.1 no such mailbox")
		case verb == "RCPT":
			to = strings.Trim(line[strings.Index(line, "<"):], "<> ")
			say("250 ok")
		case verb == "DATA":
			say("354 go on")
			raw, err := c.ReadDotBytes()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.mails = append(s.mails, letter{to, raw})
			s.mu.Unlock()
			say("250 accepted")
		case verb == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// take returns the new mail.
func (s *MailServer) take() []letter {
	s.mu.Lock()
	defer s.mu.Unlock()
	mails := s.mails
	s.mails = nil
	return mails
}

type email struct {
	to, subject, plain, html string
	lines                    []string
}

// boundary separates the parts of an email. It is made from the clock.
var boundary = regexp.MustCompile(`boundary="?[^";]*"?`)

var link = regexp.MustCompile(`https?://[^\s"'<>]*/(verify|r|i|unsubscribe)(?:/|\?token=)([0-9A-Za-z]+)`)

// collectMail writes down what arrived since the last time.
func (p *player) collectMail() {
	var mails []*email
	for _, l := range p.mail.take() {
		mails = append(mails, p.read(l))
	}
	// Several are sent at once, so the order of arrival says nothing.
	sort.Slice(mails, func(i, j int) bool {
		a, b := mails[i], mails[j]
		return a.to+"\x00"+a.subject+"\x00"+strings.Join(a.lines, "\n") < b.to+"\x00"+b.subject+"\x00"+strings.Join(b.lines, "\n")
	})
	for _, m := range mails {
		p.note("email to "+m.to+": "+p.names.in(m.subject), m.lines)
	}
	p.checkMail(mails)
}

// read takes an email apart. Every header, every part and every line counts.
func (p *player) read(l letter) *email {
	m := &email{to: l.to}
	msg, err := mail.ReadMessage(bytes.NewReader(l.raw))
	if err != nil {
		m.lines = []string{"unreadable = " + err.Error()}
		return m
	}
	m.subject, err = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		m.lines = append(m.lines, "unreadable subject = "+err.Error())
	}
	header := func(kind string, h textproto.MIMEHeader) {
		for _, k := range sortedKeys(h) {
			value := boundary.ReplaceAllString(strings.Join(h[k], "; "), "boundary=…")
			m.lines = append(m.lines, kind+k+" = "+p.names.in(value))
		}
	}
	var walk func(h textproto.MIMEHeader, body io.Reader)
	walk = func(h textproto.MIMEHeader, body io.Reader) {
		kind, params, err := mime.ParseMediaType(h.Get("Content-Type"))
		if err != nil {
			m.lines = append(m.lines, "unreadable part = "+err.Error())
			return
		}
		if strings.HasPrefix(kind, "multipart/") {
			parts := multipart.NewReader(body, params["boundary"])
			for {
				part, err := parts.NextRawPart()
				if err != nil {
					if err != io.EOF {
						m.lines = append(m.lines, "unreadable part = "+err.Error())
					}
					return
				}
				header("part ", part.Header)
				walk(part.Header, part)
			}
		}
		switch h.Get("Content-Transfer-Encoding") {
		case "quoted-printable":
			body = quotedprintable.NewReader(body)
		case "base64":
			body = base64.NewDecoder(base64.StdEncoding, body)
		}
		content, err := io.ReadAll(body)
		if err != nil {
			m.lines = append(m.lines, "unreadable part = "+err.Error())
		}
		text := string(content)
		switch kind {
		case "text/plain":
			m.plain += text
		case "text/html":
			m.html += text
		}
		p.learnLinks(m.to, text)
		m.lines = append(m.lines, textLines(strings.TrimPrefix(kind, "text/"), p.names.in(text))...)
	}
	header("header ", textproto.MIMEHeader(msg.Header))
	walk(textproto.MIMEHeader(msg.Header), msg.Body)
	return m
}

// learnLinks remembers the links somebody got, to open them later.
func (p *player) learnLinks(to, text string) {
	for _, l := range link.FindAllStringSubmatch(text, -1) {
		kind, token := l[1], l[2]
		p.memory[to+":"+kind] = token
		p.names.give(token, kind+" link of "+to)
		if kind != "r" {
			continue
		}
		for _, a := range p.query("SELECT rsvp_token AS token, event_id AS event, COALESCE(email, '') AS email FROM attendees") {
			if a["token"] == token && strings.EqualFold(a["email"], to) {
				p.memory[p.partyKey(a["event"])+":"+strings.ToLower(to)+".r"] = token
			}
		}
	}
}
