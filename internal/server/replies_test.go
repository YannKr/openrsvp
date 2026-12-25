package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/testutil"
)

// testMailbox is an IMAP server with TLS and one user.
type testMailbox struct {
	t    *testing.T
	user *imapmemserver.User
	port int
	tls  *tls.Config // trusts the server
}

func newTestMailbox(t *testing.T) *testMailbox {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)

	m := &testMailbox{t: t, user: imapmemserver.NewUser("party@example.com", "secret"), tls: &tls.Config{RootCAs: pool}}
	require.NoError(t, m.user.Create("INBOX", nil))
	backend := imapmemserver.New()
	backend.AddUser(m.user)
	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return backend.NewSession(), nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}},
		Logger: log.New(io.Discard, "", 0),
	})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	require.NoError(t, err)
	m.port = ln.Addr().(*net.TCPAddr).Port
	go func() { _ = server.Serve(ln) }()
	t.Cleanup(func() { _ = server.Close() })
	return m
}

func (m *testMailbox) deliver(raw string) {
	m.t.Helper()
	_, err := m.user.Append("INBOX", literal{strings.NewReader(raw), int64(len(raw))}, &imap.AppendOptions{Time: time.Now()})
	require.NoError(m.t, err)
}

func (m *testMailbox) count() uint32 {
	m.t.Helper()
	status, err := m.user.Status("INBOX", &imap.StatusOptions{NumMessages: true})
	require.NoError(m.t, err)
	return *status.NumMessages
}

type literal struct {
	io.Reader
	size int64
}

func (l literal) Size() int64 { return l.size }

// replyEnv is a server that receives answers by email, with a published event.
type replyEnv struct {
	*deliveryEnv
	t       *testing.T
	mailbox *testMailbox
	log     *safeBuffer
	seen    int // emails looked at so far
	sent    int // replies so far
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func setupReplies(t *testing.T, settings map[string]any, configure func(*config.Config)) *replyEnv {
	t.Helper()
	e := &replyEnv{t: t, mailbox: newTestMailbox(t), log: &safeBuffer{}}
	d := &deliveryEnv{mail: newSMTPCapture(t), db: testutil.NewTestDB(t)}
	cfg := testutil.TestConfig()
	cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPFrom = "127.0.0.1", d.mail.port(), "party@example.com"
	cfg.UploadsDir = t.TempDir()
	cfg.Replies = config.RepliesConfig{
		Address: "party+{token}@example.com", IMAPHost: "localhost", IMAPPort: e.mailbox.port,
		IMAPUsername: "party@example.com", IMAPPassword: "secret", IMAPFolder: "INBOX",
		CheckEvery: time.Hour, KeepDays: 14, TLS: e.mailbox.tls,
	}
	if configure != nil {
		configure(cfg)
	}
	d.srv = New(cfg, d.db, zerolog.New(e.log))
	require.NoError(t, d.srv.setupErr)
	d.srv.notifService.Start()
	t.Cleanup(func() {
		d.srv.notifService.Stop(time.Second)
		d.srv.securityMw.AuthRateLimiter.Stop()
		d.srv.securityMw.RSVPRateLimiter.Stop()
		d.srv.securityMw.GeneralRateLimiter.Stop()
	})
	e.deliveryEnv = d

	d.session = createSession(t, d.db, "host@example.com")
	require.NoError(t, d.db.QueryRowContext(context.Background(), "SELECT id FROM organizers WHERE email = 'host@example.com'").Scan(&d.orgID))
	d.events = event.NewService(event.NewStore(d.db), 30)
	body := map[string]any{"title": "Dinosaur Dig", "eventDate": time.Now().AddDate(0, 1, 0).UTC().Format(time.RFC3339), "timezone": "America/Los_Angeles"}
	for k, v := range settings {
		body[k] = v
	}
	var created struct{ Data *event.Event }
	require.NoError(t, json.Unmarshal([]byte(e.call(t, http.MethodPost, "/api/v1/events", body)), &created))
	d.ev = created.Data
	e.call(t, http.MethodPost, "/api/v1/events/"+d.ev.ID+"/publish", nil)
	e.visit() // the first visit passes over what is in the mailbox already
	return e
}

func auto() map[string]any { return map[string]any{"emailReplies": "auto"} }

// visit runs one visit to the mailbox.
func (e *replyEnv) visit() {
	e.t.Helper()
	require.NoError(e.t, e.srv.scheduler.RunNow(context.Background(), "replies"))
}

// sentMail is one of ours, decoded.
type sentMail struct{ to, subject, replyTo, id, inReplyTo, auto, text string }

// mails waits for n new emails.
func (e *replyEnv) mails(n int) []sentMail {
	e.t.Helper()
	e.mail.waitFor(e.t, e.seen+n)
	e.mail.mu.Lock()
	raw := e.mail.msgs[e.seen:] // waitFor undoes line breaks, also in the headers
	e.mail.mu.Unlock()
	e.seen += len(raw)
	var out []sentMail
	for _, m := range raw {
		msg, err := mail.ReadMessage(strings.NewReader(m))
		require.NoError(e.t, err)
		subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
		out = append(out, sentMail{to: msg.Header.Get("To"), subject: subject, replyTo: strings.Trim(msg.Header.Get("Reply-To"), "<>"),
			id: msg.Header.Get("Message-ID"), inReplyTo: msg.Header.Get("In-Reply-To"), auto: msg.Header.Get("Auto-Submitted"),
			text: plainPart(msg.Header.Get("Content-Type"), msg.Body)})
	}
	return out
}

// plainPart returns the plain text of a mail with several parts.
func plainPart(contentType string, body io.Reader) string {
	media, params, _ := mime.ParseMediaType(contentType)
	if media == "text/plain" {
		text, _ := io.ReadAll(body)
		return strings.TrimSpace(strings.ReplaceAll(string(text), "\r\n", "\n"))
	}
	for r := multipart.NewReader(body, params["boundary"]); strings.HasPrefix(media, "multipart/"); {
		part, err := r.NextPart() // decodes quoted-printable
		if err != nil {
			break
		}
		if text := plainPart(part.Header.Get("Content-Type"), part); text != "" {
			return text
		}
	}
	return ""
}

func (e *replyEnv) noMoreMails() {
	e.t.Helper()
	time.Sleep(700 * time.Millisecond) // longer than the outbox waits between two looks
	assert.Len(e.t, e.mail.waitFor(e.t, e.seen), e.seen, "an email that nobody expected")
}

// invite adds a guest and returns the invitation.
func (e *replyEnv) invite(name, address string) sentMail {
	e.t.Helper()
	e.call(e.t, http.MethodPost, "/api/v1/rsvp/event/"+e.ev.ID+"/import", map[string]any{"rows": []map[string]any{{"name": name, "email": address}}, "sendInvitations": true})
	return e.mails(1)[0]
}

// reply sends an answer to one of our emails and visits the mailbox.
func (e *replyEnv) reply(to sentMail, from, text string, headers ...string) {
	e.t.Helper()
	e.sent++
	quoted := ""
	for _, line := range strings.Split(to.text, "\n") {
		quoted += "> " + line + "\r\n"
	}
	e.mailbox.deliver("From: " + from + "\r\nTo: " + to.replyTo + "\r\nSubject: Re: " + to.subject + "\r\nMessage-ID: <" + fmt.Sprint(e.sent) + "@mail.example.org>\r\nIn-Reply-To: " + to.id + "\r\n" +
		strings.Join(append(headers, ""), "\r\n") + "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" + text +
		"\r\n\r\nOn Fri, Jan 5, 2035 at 9:12 AM <" + to.replyTo + "> wrote:\r\n" + quoted)
	e.visit()
}

type overview struct {
	Enabled bool
	Model   string
	Mailbox struct {
		CheckedAt string
		Failing   bool
	}
	Open []struct {
		ID       string
		Attendee struct {
			ID, Name, RSVPStatus, UpdatedAt string
		}
		Mails      []struct{ Text, Quoted, Sender string }
		Reasons    []string
		Problem    string
		Asked      string
		Health     bool
		Status     string
		Model      string
		Suggestion map[string]any
	}
	Done []struct{ Status, Entered, Text, Name string }
}

func (e *replyEnv) overview() overview {
	e.t.Helper()
	var out struct{ Data overview }
	require.NoError(e.t, json.Unmarshal([]byte(e.call(e.t, http.MethodGet, "/api/v1/replies/event/"+e.ev.ID, nil)), &out))
	return out.Data
}

// rsvp describes the RSVP of a guest, such as "attending 3/1 no nuts".
func (e *replyEnv) rsvp(address string) string {
	e.t.Helper()
	var status, diet string
	var plusOnes, children int
	require.NoError(e.t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_status, plus_ones, children, dietary_notes FROM attendees WHERE email = ?", address).Scan(&status, &plusOnes, &children, &diet))
	return strings.TrimSpace(fmt.Sprintf("%s %d/%d %s", status, 1+plusOnes, children, diet))
}

func (e *replyEnv) accept(card int, change func(map[string]any)) *httptest.ResponseRecorder {
	e.t.Helper()
	open := e.overview().Open[card]
	form := open.Suggestion
	form["attendeeUpdatedAt"] = open.Attendee.UpdatedAt
	if change != nil {
		change(form)
	}
	return authedJSON(e.t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+open.ID+"/accept", form)
}

func TestClearReplyIsEnteredAndConfirmed(t *testing.T) {
	e := setupReplies(t, auto(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	assert.Regexp(t, `^party\+[a-z2-7]{26}@example\.com$`, invitation.replyTo)
	assert.Contains(t, invitation.text, "answer this email in your own words")
	assert.Contains(t, invitation.text, "the host can read it too")
	assert.NotContains(t, invitation.text, "AI language model")
	assert.Equal(t, "auto-generated", invitation.auto)

	e.reply(invitation, "Anna Berg <anna@example.com>", "Yes, there will be 3 of us! See you there.")
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	confirmation := e.mails(1)[0]
	assert.Equal(t, "anna@example.com", confirmation.to)
	assert.Contains(t, confirmation.text, "3 people")
	assert.Contains(t, confirmation.text, "/r/")
	assert.Equal(t, "<1@mail.example.org>", confirmation.inReplyTo)
	assert.Equal(t, invitation.replyTo, confirmation.replyTo)
	view := e.overview()
	assert.True(t, view.Enabled)
	assert.NotEmpty(t, view.Mailbox.CheckedAt)
	assert.Empty(t, view.Open)
	require.Len(t, view.Done, 1)
	assert.Equal(t, "settled", view.Done[0].Status)
	assert.Equal(t, "Attending, 3 people", view.Done[0].Entered)
	assert.Equal(t, "Yes, there will be 3 of us! See you there.", view.Done[0].Text)

	// The same mail again, as a server can deliver it twice.
	e.sent--
	e.reply(invitation, "anna@example.com", "Yes, there will be 3 of us! See you there.")
	e.noMoreMails()

	// A change is entered too, and confirmed.
	e.reply(confirmation, "anna@example.com", "Sorry, we can't make it.")
	assert.Equal(t, "declined 1/0", e.rsvp("anna@example.com"))
	assert.Contains(t, e.mails(1)[0].text, "Can't make it")
	assert.NotContains(t, e.log.String(), "error")
}

func TestHostAcceptsEachReply(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": "ask", "childCountEnabled": true, "namedGuestsEnabled": true}, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "anna@example.com", "Yes! 2 adults and 1 child.")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	toHost := e.mails(1)[0]
	assert.Equal(t, "host@example.com", toHost.to)
	assert.Contains(t, toHost.text, "Yes! 2 adults and 1 child.")
	assert.Empty(t, toHost.replyTo, "the host must not answer as the guest")

	view := e.overview()
	require.Len(t, view.Open, 1)
	assert.Equal(t, []string{"mode"}, view.Open[0].Reasons)
	assert.EqualValues(t, "attending", view.Open[0].Suggestion["rsvpStatus"])
	assert.EqualValues(t, 2, view.Open[0].Suggestion["plusOnes"])
	assert.EqualValues(t, 1, view.Open[0].Suggestion["children"])

	// Somebody else changed the RSVP since the host looked.
	rr := e.accept(0, func(form map[string]any) { form["attendeeUpdatedAt"] = "2020-01-01T00:00:00Z" })
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	rr = e.accept(0, func(form map[string]any) {
		form["people"].([]any)[1].(map[string]any)["name"] = "Ben <b>Berg</b>"
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "attending 3/1", e.rsvp("anna@example.com"))
	confirmation := e.mails(1)[0]
	assert.Equal(t, "anna@example.com", confirmation.to)
	assert.Contains(t, confirmation.text, "the host entered")
	assert.Contains(t, confirmation.text, "Ben Berg")
	assert.Contains(t, confirmation.text, "2 adults, 1 child")
	assert.Empty(t, e.overview().Open)

	// A second click changes nothing.
	assert.Equal(t, http.StatusBadRequest, authedJSON(t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+view.Open[0].ID+"/accept", view.Open[0].Suggestion).Code)
	e.noMoreMails()
}

func TestAllergyGoesToTheHostInFull(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": "auto", "replyQuestion": true}, nil)
	const words = "Yes, there will be 3 of us! Mia can't have nuts, she carries an EpiPen."
	e.reply(e.invite("Anna Berg", "anna@example.com"), "anna@example.com", words)
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	toHost := e.mails(1)[0]
	assert.Contains(t, toHost.text, "Mia can't have nuts, she carries an EpiPen.")
	assert.Contains(t, toHost.text, "allergy")
	card := e.overview().Open[0]
	assert.True(t, card.Health)
	assert.Equal(t, words, card.Mails[0].Text)
	assert.Equal(t, "Mia can't have nuts, she carries an EpiPen.", card.Suggestion["dietaryNotes"])
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "attending 3/0 Mia can't have nuts, she carries an EpiPen.", e.rsvp("anna@example.com"))
	assert.Contains(t, e.mails(1)[0].text, "Mia can't have nuts")

	// Between the lines of our own email, where a mail program does not mark it.
	invitation := e.invite("Bob", "bob@example.com")
	e.mailbox.deliver("From: bob@example.com\r\nTo: " + invitation.replyTo + "\r\nSubject: Re: Dinosaur Dig\r\nMessage-ID: <inline@x>\r\n\r\nYes, I'll be there\r\n\r\nFrom: Party\r\nSent: Friday\r\nTo: Bob\r\nSubject: Dinosaur Dig\r\n\r\nYou've been invited!\r\nPeanuts are a problem for me\r\n")
	e.visit()
	assert.Equal(t, "pending 1/0", e.rsvp("bob@example.com"))
	assert.Contains(t, e.overview().Open[0].Mails[0].Quoted, "Peanuts are a problem")

	// Later mail that says nothing about it does not close the open one.
	e.reply(invitation, "bob@example.com", "Yes, I'll be there!")
	assert.Equal(t, "pending 1/0", e.rsvp("bob@example.com"))
	assert.Len(t, e.overview().Open[0].Mails, 2)
}

func TestOneQuestionBack(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": "auto", "replyQuestion": true}, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "anna@example.com", "Wir kommen gerne!")
	got := map[string]sentMail{}
	for _, m := range e.mails(2) {
		got[m.to] = m
	}
	question := got["anna@example.com"]
	assert.Contains(t, question.text, "Wie viele Personen kommen insgesamt")
	assert.Contains(t, question.text, "How many people are coming")
	assert.Contains(t, got["host@example.com"].text, "We asked the guest")
	assert.Equal(t, "count", e.overview().Open[0].Asked)

	e.reply(question, "anna@example.com", "4")
	assert.Equal(t, "attending 4/0", e.rsvp("anna@example.com"))
	assert.Contains(t, e.mails(1)[0].text, "4 people")
	assert.Empty(t, e.overview().Open)
	assert.Len(t, e.overview().Done, 2)

	// Never a second question.
	e.reply(question, "anna@example.com", "OK")
	assert.Equal(t, "host@example.com", e.mails(1)[0].to)
	assert.Empty(t, e.overview().Open[0].Asked)
	e.noMoreMails()
}

func TestNoQuestionWithoutTheHost(t *testing.T) {
	e := setupReplies(t, auto(), nil)
	e.reply(e.invite("Anna Berg", "anna@example.com"), "anna@example.com", "We'll be there!")
	assert.Equal(t, "host@example.com", e.mails(1)[0].to)
	e.noMoreMails()
}

func TestReplyFromAnotherAddress(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": "auto", "replyQuestion": true}, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "Mallory <mallory@example.net>", "Sorry, I can't come.")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	assert.Equal(t, "host@example.com", e.mails(1)[0].to)
	card := e.overview().Open[0]
	assert.Contains(t, card.Reasons, "sender")
	assert.Equal(t, "mallory@example.net", card.Mails[0].Sender)
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "anna@example.com", e.mails(1)[0].to, "the guest hears of it, and nobody else")

	// A guessed address and one of another guest in the subject lead nowhere.
	e.mailbox.deliver("From: anna@example.com\r\nTo: party+aaaaaaaaaaaaaaaaaaaaaaaaaa@example.com\r\nSubject: Re: Dinosaur Dig " + invitation.replyTo + "\r\n\r\nNo")
	e.visit()
	assert.Empty(t, e.overview().Open)
	// The server that received it says that the sender is false.
	e.reply(invitation, "anna@example.com", "Yes, I'll be there", "Authentication-Results: mx.example.com; spf=fail; dmarc=fail")
	assert.Contains(t, e.overview().Open[0].Reasons, "spoofed")
	assert.Equal(t, "declined 1/0", e.rsvp("anna@example.com"))
	e.mails(1)
	e.noMoreMails()
}

func TestRobotsGetNoAnswer(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": "auto", "replyQuestion": true}, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	for _, header := range []string{
		"Auto-Submitted: auto-replied", "X-Autoreply: yes", "Precedence: auto_reply", "Return-Path: <>",
		"X-Failed-Recipients: anna@example.com",
	} {
		e.reply(invitation, "anna@example.com", "I can't come to the office until Monday.", header)
	}
	e.reply(invitation, "MAILER-DAEMON@example.com", "Yes")
	assert.Empty(t, e.overview().Open)

	// Our own emails, should they ever come back.
	e.mailbox.deliver("From: party@example.com\r\nTo: " + invitation.replyTo + "\r\nAuto-Submitted: auto-generated\r\nSubject: x\r\n\r\nYes")
	e.visit()
	assert.Empty(t, e.overview().Open)
	e.noMoreMails()

	// Only the subject says so: a person may have written it, so the host looks.
	e.mailbox.deliver("From: anna@example.com\r\nTo: " + invitation.replyTo + "\r\nSubject: Automatische Antwort: Dinosaur Dig\r\nMessage-ID: <ooo@x>\r\n\r\nIch kann nicht")
	e.reply(invitation, "anna@example.com", "Yes, I'll be there", "List-Id: <family.example.com>")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	view := e.overview()
	require.Len(t, view.Open, 1)
	assert.Contains(t, view.Open[0].Reasons, "robot")
	assert.Contains(t, view.Open[0].Reasons, "list")
	for _, m := range e.mails(2) {
		assert.Equal(t, "host@example.com", m.to)
	}
	e.noMoreMails()
}

func TestTwoProgramsStopAnsweringEachOther(t *testing.T) {
	e := setupReplies(t, auto(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	for range 30 {
		e.reply(invitation, "anna@example.com", "Yes")
	}
	time.Sleep(time.Second)
	toGuest, toHost := 0, 0
	for _, m := range e.mails(len(e.mail.waitFor(t, 1)) - e.seen) {
		if m.to == "anna@example.com" {
			toGuest++
		} else {
			toHost++
		}
	}
	assert.Equal(t, 5, toGuest)
	assert.LessOrEqual(t, toHost, 8)
	var stored int
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM guest_replies").Scan(&stored))
	assert.Equal(t, 20, stored)
}

func TestHostsAnswerIsNotTheGuests(t *testing.T) {
	// A mailbox with one address, which is also where our emails come from.
	e := setupReplies(t, auto(), func(cfg *config.Config) { cfg.Replies.Address = "party@example.com" })
	invitation := e.invite("Anna Berg", "anna@example.com")
	assert.Equal(t, "party@example.com", invitation.replyTo)
	assert.Contains(t, invitation.text, "[code ")

	e.reply(invitation, "anna@example.com", "Is there parking?")
	toHost := e.mails(1)[0]
	assert.NotContains(t, toHost.text, "[code ")
	toHost.replyTo = "party@example.com"
	e.reply(toHost, "host@example.com", "Yes")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	assert.Len(t, e.overview().Open[0].Mails, 1)
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// The mail that is answered says whose answer it is.
	e.reply(invitation, "anna@example.com", "Yes, I'll be there")
	assert.Equal(t, "attending 1/0", e.rsvp("anna@example.com"))
	e.mails(1)
	// Without that, the code in the quoted text does.
	bob := e.invite("Bob", "bob@example.com")
	bob.id = ""
	e.reply(bob, "bob@example.com", "No, sorry")
	assert.Equal(t, "declined 1/0", e.rsvp("bob@example.com"))
	e.mails(1)
	// And a mail that has neither is not for us.
	e.mailbox.deliver("From: anna@example.com\r\nTo: party@example.com\r\nSubject: Dinosaur Dig\r\n\r\nNo")
	e.visit()
	assert.Equal(t, "attending 1/0", e.rsvp("anna@example.com"))
	e.noMoreMails()
}

func (e *replyEnv) dismiss(card int) *httptest.ResponseRecorder {
	e.t.Helper()
	return authedJSON(e.t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+e.overview().Open[card].ID+"/dismiss", nil)
}

func TestNothingChangesWhileRepliesAreOff(t *testing.T) {
	// On for the server, off for the event.
	e := setupReplies(t, nil, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	assert.Empty(t, invitation.replyTo)
	assert.Empty(t, invitation.auto)
	assert.NotContains(t, invitation.text, "own words")

	// Off for the server.
	d := setupDelivery(t, time.Now().AddDate(0, 1, 0))
	rr := authedJSON(t, d.srv.http.Handler, d.session, http.MethodPut, "/api/v1/events/"+d.ev.ID, map[string]any{"emailReplies": "auto"})
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	d.call(t, http.MethodPut, "/api/v1/events/"+d.ev.ID, map[string]any{"emailReplies": "off", "title": "Dig"})
	assert.Contains(t, d.call(t, http.MethodGet, "/api/v1/replies/event/"+d.ev.ID, nil), `"enabled":false`)
	assert.Contains(t, d.call(t, http.MethodGet, "/api/v1/config", nil), `"emailReplies":false`)
	d.importGuests(t, 0, 1, true)
	m := d.mail.waitFor(t, 1)[0]
	assert.NotContains(t, m, "Reply-To")
	assert.NotContains(t, m, "Auto-Submitted")
	assert.NotContains(t, m, "own words")
	var tokens int
	require.NoError(t, d.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM reply_addresses").Scan(&tokens))
	assert.Zero(t, tokens)
}

func TestRepliesFollowTheRulesOfTheForm(t *testing.T) {
	settings := auto()
	settings["maxCapacity"] = 2
	e := setupReplies(t, settings, nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "There will be 3 of us")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	card := e.overview().Open[0]
	assert.Equal(t, []string{"refused"}, card.Reasons)
	assert.Contains(t, card.Problem, "capacity")
	e.mails(1)
	rr := e.accept(0, nil)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "capacity")

	// The host can still enter an answer after the deadline.
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"maxCapacity": 0, "rsvpDeadline": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	e.reply(anna, "anna@example.com", "There will be 3 of us")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	for _, m := range e.mails(2) {
		assert.Empty(t, m.replyTo, "after the deadline there is no address to answer to")
	}

	// A guest who wants no email gets no confirmation, so nothing is entered.
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"rsvpDeadline": ""})
	_, err := e.db.ExecContext(context.Background(), "INSERT INTO email_suppressions (id, email, event_id, reason, created_at) VALUES ('s1', 'anna@example.com', NULL, 'unsubscribe', '2030-01-01T00:00:00Z')")
	require.NoError(t, err)
	e.reply(anna, "anna@example.com", "Sorry, I can't come")
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	assert.Contains(t, e.overview().Open[0].Reasons, "no-mail")
}

func TestNobodyWhomTheGuestDescribedIsLost(t *testing.T) {
	settings := auto()
	settings["namedGuestsEnabled"] = true
	e := setupReplies(t, settings, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees").Scan(&token))
	e.call(t, http.MethodPatch, "/api/v1/rsvp/public/token/"+token, map[string]any{"rsvpStatus": "attending", "people": []partyMember{{}, {Name: "Ben", DietaryNotes: "no nuts"}, {}}})

	e.reply(invitation, "anna@example.com", "Sorry, I can't come")
	e.reply(invitation, "anna@example.com", "2 people")
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	assert.Contains(t, e.overview().Open[0].Reasons, "less")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	e.reply(invitation, "anna@example.com", "Yes, there will be 4 of us")
	assert.Equal(t, "attending 4/0", e.rsvp("anna@example.com"))
	var diet string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT dietary_notes FROM party_people WHERE name = 'Ben'").Scan(&diet))
	assert.Equal(t, "no nuts", diet)
}

func TestTextOfRepliesGoesAway(t *testing.T) {
	e := setupReplies(t, auto(), nil)
	const secretWord = "Xylophonprobe"
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "Yes, I'll be there!")
	e.reply(anna, "mallory@example.net", secretWord+" "+secretWord)
	e.mails(2)
	bob := e.invite("Bob", "bob@example.com")
	e.reply(bob, "bob@example.com", secretWord+"! My insulin needs a fridge.")

	// In the export of the host, and nowhere that other people can read.
	export := e.call(t, http.MethodGet, "/api/v1/auth/me/export", nil)
	assert.Contains(t, export, "insulin needs a fridge")
	assert.Contains(t, export, "Yes, I'll be there!")
	assert.NotContains(t, e.log.String(), secretWord)
	assert.NotContains(t, e.log.String(), "insulin")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees WHERE email = 'bob@example.com'").Scan(&token))
	for _, page := range []string{"/api/v1/rsvp/public/" + e.ev.ShareToken, "/api/v1/rsvp/public/token/" + token, "/i/" + e.ev.ShareToken, "/r/" + token, "/api/v1/notifications/event/" + e.ev.ID} {
		rr := authedJSON(t, e.srv.http.Handler, e.session, http.MethodGet, page, nil)
		assert.NotContains(t, rr.Body.String(), secretWord, page)
		assert.NotContains(t, rr.Body.String(), "guest_replies", page)
	}
	other := createSession(t, e.db, "other@example.com")
	assert.Equal(t, http.StatusNotFound, authedJSON(t, e.srv.http.Handler, other, http.MethodGet, "/api/v1/replies/event/"+e.ev.ID, nil).Code)
	assert.NotContains(t, authedJSON(t, e.srv.http.Handler, other, http.MethodGet, "/api/v1/auth/me/export", nil).Body.String(), secretWord)

	// The text of what was dealt with goes after 14 days. What waits stays.
	ctx := context.Background()
	_, err := e.db.ExecContext(ctx, "UPDATE guest_replies SET decided_at = ? WHERE decided_at IS NOT NULL", time.Now().AddDate(0, 0, -15).UTC().Format(time.RFC3339))
	require.NoError(t, err)
	require.NoError(t, e.srv.scheduler.RunNow(ctx, "cleanup"))
	rows := func(where string) (n int) {
		require.NoError(t, e.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM guest_replies WHERE "+where).Scan(&n))
		return n
	}
	assert.Equal(t, 1, rows("status = 'settled' AND body = '' AND reading = '' AND entered = '' AND message_id = '' AND quoted = ''"))
	assert.Equal(t, 2, rows("status = 'open' AND body <> ''"))
	assert.Empty(t, e.overview().Done)
	// The same mail is still known.
	e.sent = 0
	e.reply(anna, "anna@example.com", "Yes, I'll be there!")
	assert.Equal(t, 3, rows("1 = 1"))

	var bobID string
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT id FROM attendees WHERE email = 'bob@example.com'").Scan(&bobID))
	e.call(t, http.MethodDelete, "/api/v1/rsvp/event/"+e.ev.ID+"/"+bobID, nil)
	assert.Equal(t, 2, rows("1 = 1"))
	e.call(t, http.MethodDelete, "/api/v1/auth/me", nil)
	assert.Zero(t, rows("1 = 1"))
	var addresses int
	require.NoError(t, e.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM reply_addresses").Scan(&addresses))
	assert.Zero(t, addresses)
}

func TestStrangeMailDoesNotStopTheMailbox(t *testing.T) {
	e := setupReplies(t, auto(), func(cfg *config.Config) { cfg.Replies.IMAPDelete = true })
	anna := e.invite("Anna Berg", "anna@example.com")
	to := "To: " + anna.replyTo + "\r\nFrom: anna@example.com\r\n"
	before := e.mailbox.count()
	for _, raw := range []string{
		"", "\r\n", "not a mail at all", ":\r\n\r\n", strings.Repeat("A: b\r\n", 40000) + "\r\nx",
		to + "Content-Type: multipart/mixed; boundary=\r\n\r\nx", to + "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n--b\r\n--b",
		to + "Subject: =?utf-8?B?////?=\r\nContent-Type: text/plain; charset=nonsense\r\nContent-Transfer-Encoding: base64\r\n\r\n!!!!",
		to + "Content-Type: message/rfc822\r\n\r\n" + to + "\r\nYes",
		to + "Content-Type: text/html\r\n\r\n" + strings.Repeat("<div>", 5000) + "hm",
		to + strings.Repeat("Content-Type: multipart/mixed; boundary=a\r\n\r\n--a\r\n", 30) + "\r\nhm",
		to + "\r\n\x00\x01\xff\xfe hm",
	} {
		e.mailbox.deliver(raw)
	}
	e.visit()
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	assert.False(t, e.overview().Mailbox.Failing, e.log.String())
	require.NotEmpty(t, e.overview().Open)
	assert.Greater(t, e.mailbox.count(), before, "only what was stored is deleted")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// A photo of 5 MB: the text counts, the photo is never opened.
	photo := base64.StdEncoding.EncodeToString(make([]byte, 5<<20))
	e.mailbox.deliver(to + "Subject: Re: Dinosaur Dig\r\nMessage-ID: <photo@x>\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nYes, I'll be there!\r\n--b\r\nContent-Type: image/jpeg; name=a.jpg\r\nContent-Disposition: attachment; filename=a.jpg\r\nContent-Transfer-Encoding: base64\r\n\r\n" + photo + "\r\n--b--\r\n")
	left := e.mailbox.count()
	e.visit()
	card := e.overview().Open[0]
	assert.Equal(t, []string{"files"}, card.Reasons)
	assert.Equal(t, "Yes, I'll be there!", card.Mails[0].Text)
	assert.Equal(t, left-1, e.mailbox.count(), "a stored reply is deleted when the owner wants that")
}

func TestMailboxProblemsShow(t *testing.T) {
	e := setupReplies(t, auto(), func(cfg *config.Config) { cfg.Replies.IMAPPassword = "wrong-pass" })
	e.visit()
	assert.True(t, e.overview().Mailbox.Failing)
	assert.Equal(t, 1, strings.Count(e.log.String(), "cannot read the mailbox"), "once, and not with every visit")
	assert.NotContains(t, e.log.String(), "wrong-pass")

	// A certificate that nobody vouches for is refused.
	e = setupReplies(t, auto(), func(cfg *config.Config) { cfg.Replies.TLS = nil })
	assert.True(t, e.overview().Mailbox.Failing)
	assert.Contains(t, e.log.String(), "certificate")
}

func TestWrongReplySettingsStopTheServer(t *testing.T) {
	for want, change := range map[string]func(*config.Config){
		"REPLY_ADDRESS":     func(cfg *config.Config) { cfg.Replies.Address = "party" },
		"cannot send email": func(cfg *config.Config) { cfg.NotificationEmailProvider, cfg.SMTPHost = "", "" },
		"must be openai or": func(cfg *config.Config) { cfg.Replies.ModelProvider = "x" },
		"must start with https": func(cfg *config.Config) {
			cfg.Replies.ModelProvider, cfg.Replies.ModelName, cfg.Replies.ModelURL = "openai", "m", "http://llm.example.com"
		},
		"the name of the model is": func(cfg *config.Config) { cfg.Replies.ModelProvider = "anthropic" },
	} {
		cfg := testutil.TestConfig()
		cfg.UploadsDir = t.TempDir()
		cfg.Replies.Address = "party+{token}@example.com"
		change(cfg)
		srv := New(cfg, testutil.NewTestDB(t), zerolog.Nop())
		assert.ErrorContains(t, srv.setupErr, want)
	}
}

// modelServer answers like a local language model with the given form.
func modelServer(t *testing.T, form *string, asked *int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*asked++
		if *form == "" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		text, _ := json.Marshal(*form)
		_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"content":%s}}]}`, text)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestModelReadsOnlyWhatGuestsWereToldAbout(t *testing.T) {
	form, asked := `{"status":"attending","total":2,"children":0,"people":[],"diet":"","answers":[],"health":false,"asks":false,"covered":true}`, 0
	url := modelServer(t, &form, &asked)
	e := setupReplies(t, auto(), func(cfg *config.Config) {
		cfg.Replies.ModelProvider, cfg.Replies.ModelURL, cfg.Replies.ModelName = "openai", url, "small"
	})
	assert.Contains(t, e.call(t, http.MethodGet, "/api/v1/config", nil), `"replyModel":"local"`)
	anna := e.invite("Anna Berg", "anna@example.com")
	assert.Contains(t, anna.text, "An AI language model that runs on this site’s own server reads your answer")

	// The built-in reader would leave this to the host.
	e.reply(anna, "anna@example.com", "Yes! The two of us will come along happily.")
	assert.Equal(t, 1, asked)
	assert.Equal(t, "attending 2/0", e.rsvp("anna@example.com"))
	e.mails(1)

	// It says that there is no allergy. The rules know better.
	e.reply(anna, "anna@example.com", "Yes! The two of us will come along happily, Mia is allergic to nuts.")
	card := e.overview().Open[0]
	assert.True(t, card.Health)
	assert.Contains(t, card.Mails[0].Text, "allergic to nuts")
	assert.Equal(t, "local", card.Model)
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	e.mails(1)

	// A guest who was told about another model, or none.
	_, err := e.db.ExecContext(context.Background(), "UPDATE reply_addresses SET told_model = 'llm.example.com'")
	require.NoError(t, err)
	asked = 0
	e.reply(anna, "anna@example.com", "Yes, there will be 3 of us")
	assert.Zero(t, asked)
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	e.mails(1) // which tells the guest about the model of today

	// Without a usable answer the built-in reader takes over, and after some
	// failures the model gets a rest.
	form = ""
	for n := range 3 {
		e.reply(anna, "anna@example.com", fmt.Sprintf("Yes, there will be %d of us", 2+n))
		assert.Equal(t, fmt.Sprintf("attending %d/0", 2+n), e.rsvp("anna@example.com"), e.log.String())
	}
	assert.Equal(t, 3, asked)
	e.reply(anna, "anna@example.com", "No")
	assert.Equal(t, 3, asked)
}
