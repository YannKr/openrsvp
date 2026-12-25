package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/notification"
)

const (
	smtpDialTimeout = 15 * time.Second
	// smtpTimeout limits a whole SMTP session, the dial included.
	smtpTimeout = 60 * time.Second
	// smtpQuitTimeout limits the goodbye after the server took the message.
	smtpQuitTimeout = 5 * time.Second
)

// smtpStep names a step of an SMTP session.
type smtpStep string

const (
	stepGreeting  smtpStep = "greeting"
	stepHello     smtpStep = "hello"
	stepStartTLS  smtpStep = "starttls"
	stepAuth      smtpStep = "auth"
	stepSender    smtpStep = "mail from"
	stepRecipient smtpStep = "rcpt to"
	stepData      smtpStep = "data"
	stepMessage   smtpStep = "message"
)

// stepError says which step of an SMTP session failed. The step decides which
// setting Explain points at.
type stepError struct {
	step smtpStep
	err  error
}

func (e *stepError) Error() string { return string(e.step) + ": " + e.err.Error() }
func (e *stepError) Unwrap() error { return e.err }

// errNoAuth is the auth error for a server that offers no login.
var errNoAuth = errors.New("server doesn't support AUTH")

// SMTPProvider sends emails via SMTP.
type SMTPProvider struct {
	host        string
	port        string
	username    string
	password    string
	from        string
	implicitTLS bool          // TLS from the first byte, instead of STARTTLS
	sesReply    bool          // the server is Amazon SES, which assigns its own message id
	timeout     time.Duration // limit for one session
	tlsConfig   *tls.Config   // nil means the defaults; tests add their CA here
}

// NewSMTPProvider creates a new SMTPProvider with the given SMTP configuration.
// Port 465 uses implicit TLS. Other ports use STARTTLS when the server offers it.
// from is an address with an optional display name, as in "Party <a@b.com>".
func NewSMTPProvider(host, port, username, password, from string) *SMTPProvider {
	return &SMTPProvider{
		host:        host,
		port:        port,
		username:    username,
		password:    password,
		from:        from,
		implicitTLS: port == "465",
		sesReply:    strings.Contains(host, ".amazonaws.com"),
		timeout:     smtpTimeout,
	}
}

// Name returns the provider identifier.
func (p *SMTPProvider) Name() string {
	return "smtp"
}

// Channel returns which channel this provider serves.
func (p *SMTPProvider) Channel() notification.Channel {
	return notification.ChannelEmail
}

// Send composes a proper MIME email and delivers it via SMTP.
// When attachments are present, the structure is:
//
//	multipart/mixed
//	  multipart/alternative
//	    text/plain
//	    text/html
//	  attachment(s)
//
// Without attachments, the structure is just multipart/alternative.
func (p *SMTPProvider) Send(ctx context.Context, msg *notification.Message) (*notification.SendResult, error) {
	from, err := mail.ParseAddress(p.from)
	if err != nil {
		return nil, fmt.Errorf("smtp send: invalid sender address %q: %w", p.from, err)
	}
	if strings.ContainsAny(msg.To, "\r\n") {
		return nil, &notification.PermanentError{Err: errors.New("smtp send: recipient contains CR or LF")}
	}
	messageID := newMessageID(msg.ID, from.Address)

	var buf bytes.Buffer
	// Defensive: strip CR/LF from header values to defeat header injection
	// even if upstream validation is bypassed. mime.QEncoding handles the
	// Subject separately by encoding non-printable bytes.
	buf.WriteString(fmt.Sprintf("From: %s\r\n", from.String()))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", stripCRLF(msg.To)))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", mime.QEncoding.Encode("utf-8", stripCRLF(msg.Subject))))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString(fmt.Sprintf("Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z)))
	buf.WriteString(fmt.Sprintf("Message-ID: <%s>\r\n", messageID))
	if msg.UnsubscribeURL != "" {
		buf.WriteString(fmt.Sprintf("List-Unsubscribe: <%s>\r\n", stripCRLF(msg.UnsubscribeURL)))
	}

	if msg.ReplyTo != "" {
		buf.WriteString(fmt.Sprintf("Reply-To: <%s>\r\n", stripCRLF(msg.ReplyTo)))
		// Asks vacation programs not to answer (RFC 3834).
		buf.WriteString("Auto-Submitted: auto-generated\r\n")
	}
	if msg.InReplyTo != "" {
		id := stripCRLF(msg.InReplyTo)
		buf.WriteString(fmt.Sprintf("In-Reply-To: <%s>\r\nReferences: <%s>\r\n", id, id))
	}

	altBoundary := fmt.Sprintf("==OpenRSVP-alt==%d==", time.Now().UnixNano())

	if len(msg.Attachments) > 0 {
		// Wrap in multipart/mixed when attachments are present.
		mixedBoundary := fmt.Sprintf("==OpenRSVP-mix==%d==", time.Now().UnixNano())
		buf.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=\"%s\"\r\n", mixedBoundary))
		buf.WriteString("\r\n")

		// Start the alternative part inside mixed.
		buf.WriteString(fmt.Sprintf("--%s\r\n", mixedBoundary))
		buf.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n", altBoundary))
		buf.WriteString("\r\n")

		writeAlternativeParts(&buf, msg, altBoundary)

		buf.WriteString(fmt.Sprintf("--%s--\r\n", altBoundary))

		// Write each attachment.
		for _, att := range msg.Attachments {
			buf.WriteString(fmt.Sprintf("--%s\r\n", mixedBoundary))
			buf.WriteString(fmt.Sprintf("Content-Type: %s; name=\"%s\"\r\n", att.ContentType, att.Filename))
			buf.WriteString("Content-Transfer-Encoding: base64\r\n")
			buf.WriteString(fmt.Sprintf("Content-Disposition: attachment; filename=\"%s\"\r\n", att.Filename))
			buf.WriteString("\r\n")
			encoded := base64.StdEncoding.EncodeToString(att.Data)
			// Wrap base64 at 76 characters per line (RFC 2045).
			for i := 0; i < len(encoded); i += 76 {
				end := i + 76
				if end > len(encoded) {
					end = len(encoded)
				}
				buf.WriteString(encoded[i:end])
				buf.WriteString("\r\n")
			}
		}

		buf.WriteString(fmt.Sprintf("--%s--\r\n", mixedBoundary))
	} else {
		// No attachments — just multipart/alternative.
		buf.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n", altBoundary))
		buf.WriteString("\r\n")

		writeAlternativeParts(&buf, msg, altBoundary)

		buf.WriteString(fmt.Sprintf("--%s--\r\n", altBoundary))
	}

	var reply string
	err = p.session(ctx, func(conn net.Conn, c *smtp.Client) error {
		var err error
		if reply, err = p.deliver(c, from.Address, msg.To, buf.Bytes()); err != nil {
			return err
		}
		// The server has the message now. A failed goodbye changes nothing.
		_ = conn.SetDeadline(time.Now().Add(smtpQuitTimeout))
		_ = c.Quit()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("smtp send: %w", err)
	}

	// SES replaces our Message-ID and answers "250 Ok <id>". Its delivery
	// webhooks report that id.
	if f := strings.Fields(reply); p.sesReply && len(f) == 2 {
		messageID = f[1]
	}
	return &notification.SendResult{MessageID: messageID}, nil
}

// newMessageID returns a Message-ID, without the angle brackets, in the domain
// of the sender. It is the same for every attempt to send the message with
// this id, and random if id is empty.
func newMessageID(id, sender string) string {
	if id == "" {
		id = uuid.NewString()
	}
	return stripCRLF(id) + sender[strings.LastIndex(sender, "@"):]
}

// session connects to the server, greets it, turns on TLS and runs fn. The end
// of ctx or of the session time limit interrupts any step.
func (p *SMTPProvider) session(ctx context.Context, fn func(net.Conn, *smtp.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	dialer := &net.Dialer{Timeout: smtpDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(p.host, p.port))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	// net/smtp knows no context. Closing the connection unblocks it.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	c, err := p.greet(conn)
	if err == nil {
		err = fn(conn, c)
	}
	if err != nil && ctx.Err() != nil {
		return fmt.Errorf("%w: %w", ctx.Err(), err)
	}
	return err
}

// greet reads the greeting, says EHLO and turns on TLS.
func (p *SMTPProvider) greet(conn net.Conn) (*smtp.Client, error) {
	tlsConfig := &tls.Config{}
	if p.tlsConfig != nil {
		tlsConfig = p.tlsConfig.Clone()
	}
	tlsConfig.ServerName = p.host
	if p.implicitTLS {
		conn = tls.Client(conn, tlsConfig)
	}

	c, err := smtp.NewClient(conn, p.host)
	if err != nil {
		return nil, &stepError{stepGreeting, err}
	}
	if err := c.Hello("localhost"); err != nil {
		return nil, &stepError{stepHello, err}
	}
	if ok, _ := c.Extension("STARTTLS"); ok && !p.implicitTLS {
		if err := c.StartTLS(tlsConfig); err != nil {
			return nil, &stepError{stepStartTLS, err}
		}
	}
	return c, nil
}

// begin authenticates and announces the sender. Nothing up to here depends on
// who the message is for.
func (p *SMTPProvider) begin(c *smtp.Client, from string) error {
	if p.username != "" && p.password != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return &stepError{stepAuth, errNoAuth}
		}
		// PlainAuth refuses to send the password without TLS, except to localhost.
		if err := c.Auth(smtp.PlainAuth("", p.username, p.password, p.host)); err != nil {
			return &stepError{stepAuth, err}
		}
	}
	if err := c.Mail(from); err != nil {
		// About the sender, not this guest, so worth another try.
		return &stepError{stepSender, err}
	}
	return nil
}

// deliver hands one message to the server and returns the server's reply to it.
func (p *SMTPProvider) deliver(c *smtp.Client, from, to string, data []byte) (string, error) {
	if err := p.begin(c, from); err != nil {
		return "", err
	}
	if err := c.Rcpt(to); err != nil {
		return "", replyError(stepRecipient, err)
	}

	// Not c.Data, because it drops the text of the final reply.
	if err := c.Text.PrintfLine("DATA"); err != nil {
		return "", &stepError{stepData, err}
	}
	if _, _, err := c.Text.ReadResponse(354); err != nil {
		return "", replyError(stepData, err)
	}
	// Ignore write errors: a server that hangs up early may have said why, and
	// if it did not, the read fails too.
	w := c.Text.DotWriter()
	_, _ = w.Write(data)
	_ = w.Close()
	_, reply, err := c.Text.ReadResponse(250)
	if err != nil {
		return "", replyError(stepMessage, err)
	}
	return reply, nil
}

// replyError wraps the refusal of a recipient or a message. A 5xx reply is
// permanent, unless it is about the sender: an account that must sign in, has
// reached its sending limit (5.4.x) or is not allowed to send (5.7.x) would
// otherwise fail every guest who is left on the list.
func replyError(step smtpStep, err error) error {
	wrapped := &stepError{step, err}
	var reply *textproto.Error
	if !errors.As(err, &reply) || reply.Code < 500 {
		return wrapped
	}
	switch reply.Code {
	case 503, 530, 534, 535, 538:
		return wrapped
	}
	if strings.HasPrefix(reply.Msg, "5.4.") || strings.HasPrefix(reply.Msg, "5.7.") {
		return wrapped
	}
	return &notification.PermanentError{Err: wrapped}
}

// writeAlternativeParts writes the text/plain and text/html MIME parts inside
// a multipart/alternative boundary.
func writeAlternativeParts(buf *bytes.Buffer, msg *notification.Message, boundary string) {
	plain := msg.Plain
	if plain == "" {
		plain = msg.Body
	}

	buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	buf.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n")
	buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n")
	buf.WriteString("\r\n")
	qpw := quotedprintable.NewWriter(buf)
	_, _ = qpw.Write([]byte(plain))
	_ = qpw.Close()
	buf.WriteString("\r\n")

	if msg.Body != "" && msg.Body != plain {
		buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		buf.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\n")
		buf.WriteString("Content-Transfer-Encoding: quoted-printable\r\n")
		buf.WriteString("\r\n")
		qpw = quotedprintable.NewWriter(buf)
		_, _ = qpw.Write([]byte(msg.Body))
		_ = qpw.Close()
		buf.WriteString("\r\n")
	}
}

// SendBatch delivers multiple notifications by iterating and sending each
// one individually.
func (p *SMTPProvider) SendBatch(ctx context.Context, msgs []*notification.Message) ([]*notification.SendResult, []error) {
	results := make([]*notification.SendResult, len(msgs))
	errs := make([]error, len(msgs))
	for i, msg := range msgs {
		results[i], errs[i] = p.Send(ctx, msg)
	}
	return results, errs
}

// stripCRLF removes carriage returns and line feeds from a header value to
// prevent SMTP header injection. We replace with empty string rather than
// space because legitimate header values do not contain raw CR/LF.
func stripCRLF(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	r := strings.NewReplacer("\r", "", "\n", "")
	return r.Replace(s)
}

// HealthCheck does everything that sending does up to the recipient: connect,
// turn on TLS, sign in and announce the sender. It sends no message.
func (p *SMTPProvider) HealthCheck(ctx context.Context) error {
	from, err := mail.ParseAddress(p.from)
	if err != nil {
		return fmt.Errorf("smtp health check: invalid sender address %q: %w", p.from, err)
	}
	err = p.session(ctx, func(_ net.Conn, c *smtp.Client) error {
		if err := p.begin(c, from.Address); err != nil {
			return err
		}
		// The answer is known. A failed goodbye changes nothing.
		_ = c.Reset()
		_ = c.Quit()
		return nil
	})
	if err != nil {
		return fmt.Errorf("smtp health check: %w", err)
	}
	return nil
}
