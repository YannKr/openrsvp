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
	"sync/atomic"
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

	arrived    time.Time    // when the next mails arrived, if not now
	refuse     atomic.Int32 // so many loads of a mail fail
	refuseBody atomic.Bool  // only headers can be loaded
}

// refusing is a session of a server that cannot give a mail at the moment.
type refusing struct {
	imapserver.Session
	m *testMailbox
}

func (r refusing) Fetch(w *imapserver.FetchWriter, set imap.NumSet, options *imap.FetchOptions) error {
	body := len(options.BodySection) > 0 && options.BodySection[0].Specifier == imap.PartSpecifierNone
	if r.m.refuse.Load() > 0 && r.m.refuse.Add(-1) >= 0 || body && r.m.refuseBody.Load() {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Code: "UNAVAILABLE", Text: "try again later"}
	}
	return r.Session.Fetch(w, set, options)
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
			return refusing{backend.NewSession(), m}, nil, nil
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
	arrived := m.arrived
	if arrived.IsZero() {
		arrived = time.Now()
	}
	_, err := m.user.Append("INBOX", literal{strings.NewReader(raw), int64(len(raw))}, &imap.AppendOptions{Time: arrived})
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

func on() map[string]any { return map[string]any{"emailReplies": true} }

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

type openCard struct {
	ID       string
	Attendee struct {
		ID, Name, RSVPStatus, UpdatedAt string
	}
	Mails      []struct{ ID, Subject, Text, Quoted, Sender string }
	Reasons    []string
	Clear      bool
	Model      string
	Suggestion map[string]any
}

func (c openCard) mailIDs() []string {
	var ids []string
	for _, m := range c.Mails {
		ids = append(ids, m.ID)
	}
	return ids
}

type overview struct {
	Enabled bool
	Mailbox struct {
		CheckedAt string
		Failing   bool
	}
	Open []openCard
	Done []struct {
		Status, Entered, Name string
		Mail                  struct{ Text string }
	}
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

// accept enters the suggestion of a card, after a change to it if there is one.
func (e *replyEnv) accept(card int, change func(map[string]any)) *httptest.ResponseRecorder {
	e.t.Helper()
	open := e.overview().Open[card]
	form := open.Suggestion
	if form == nil {
		form = map[string]any{}
	}
	form["attendeeUpdatedAt"], form["mails"] = open.Attendee.UpdatedAt, open.mailIDs()
	if change != nil {
		change(form)
	}
	return authedJSON(e.t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+open.ID+"/accept", form)
}

func (e *replyEnv) dismiss(card int) *httptest.ResponseRecorder {
	e.t.Helper()
	open := e.overview().Open[card]
	return authedJSON(e.t, e.srv.http.Handler, e.session, http.MethodPost, "/api/v1/replies/event/"+e.ev.ID+"/"+open.ID+"/dismiss", map[string]any{"mails": open.mailIDs()})
}

// suggested describes what the first card suggests, such as "attending 3".
func (e *replyEnv) suggested() string {
	e.t.Helper()
	form := e.overview().Open[0].Suggestion
	if form == nil {
		return "nothing"
	}
	number := "?"
	if n, ok := form["plusOnes"].(float64); ok {
		number = fmt.Sprint(1 + int(n))
	}
	return strings.TrimSpace(fmt.Sprint(form["rsvpStatus"], " ", number))
}

// to returns the emails to one address out of the next n.
func (e *replyEnv) to(address string, n int) (found []sentMail) {
	e.t.Helper()
	for _, m := range e.mails(n) {
		if m.to == address {
			found = append(found, m)
		}
	}
	return found
}

func (e *replyEnv) scores() map[string]int {
	e.t.Helper()
	rows, err := e.db.QueryContext(context.Background(), "SELECT outcome, count FROM reply_scores")
	require.NoError(e.t, err)
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var outcome string
		var n int
		require.NoError(e.t, rows.Scan(&outcome, &n))
		out[outcome] = n
	}
	require.NoError(e.t, rows.Err())
	return out
}

func TestNothingIsEnteredWithoutTheHost(t *testing.T) {
	e := setupReplies(t, on(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	assert.Regexp(t, `^party\+[a-z2-7]{26}@example\.com$`, invitation.replyTo)
	assert.Contains(t, invitation.text, "answer this email in your own words")
	assert.Contains(t, invitation.text, "The host reads your answer")
	assert.NotContains(t, invitation.text, "AI language model")
	assert.Equal(t, "auto-generated", invitation.auto)

	e.reply(invitation, "Anna Berg <anna@example.com>", "Yes, there will be 3 of us! See you there.")
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	got := e.mails(2)
	for _, m := range got {
		switch m.to {
		case "host@example.com":
			assert.Contains(t, m.text, "Yes, there will be 3 of us! See you there.")
			assert.Empty(t, m.replyTo, "the host must not answer as the guest")
		case "anna@example.com":
			assert.Contains(t, m.subject, "Your message about")
			assert.Contains(t, m.text, "The host reads it and enters your answer")
			assert.Equal(t, "<1@mail.example.org>", m.inReplyTo)
			assert.NotEqual(t, invitation.replyTo, m.replyTo, "an answer to this is no answer to the invitation")
		}
	}
	view := e.overview()
	assert.True(t, view.Enabled)
	assert.NotEmpty(t, view.Mailbox.CheckedAt)
	require.Len(t, view.Open, 1)
	assert.True(t, view.Open[0].Clear, view.Open[0].Reasons)
	assert.Equal(t, "attending 3", e.suggested())

	// Somebody changed the RSVP since the host looked.
	rr := e.accept(0, func(form map[string]any) { form["attendeeUpdatedAt"] = "2020-01-01T00:00:00Z" })
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	rr = e.accept(0, nil)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), `"rsvpStatus":"attending"`)
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	confirmation := e.mails(1)[0]
	assert.Equal(t, "anna@example.com", confirmation.to)
	assert.Contains(t, confirmation.text, "the host entered")
	assert.Contains(t, confirmation.text, "3 people")
	assert.Contains(t, confirmation.text, "/r/")
	view = e.overview()
	assert.Empty(t, view.Open)
	require.Len(t, view.Done, 1)
	assert.Equal(t, "accepted", view.Done[0].Status)
	assert.Equal(t, "Attending, 3 people", view.Done[0].Entered)

	// The same mail again, as a server can deliver it twice.
	e.sent--
	e.reply(invitation, "anna@example.com", "Yes, there will be 3 of us! See you there.")
	e.noMoreMails()
	assert.NotContains(t, e.log.String(), `"level":"error"`)

	// A later answer goes to the host again. The guest hears of it when it is
	// entered, and gets no second note.
	e.reply(invitation, "anna@example.com", "Sorry, we can't make it.")
	assert.Equal(t, "declined 1", e.suggested())
	assert.False(t, e.overview().Open[0].Clear, "it turns a yes into a no")
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	assert.Equal(t, "host@example.com", e.mails(1)[0].to)
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "declined 1/0", e.rsvp("anna@example.com"))
	assert.Contains(t, e.mails(1)[0].text, "Can't make it")
	e.noMoreMails()
}

func TestHostCorrectsASuggestion(t *testing.T) {
	e := setupReplies(t, map[string]any{"emailReplies": true, "childCountEnabled": true, "namedGuestsEnabled": true}, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "anna@example.com", "Yes! 2 adults and 1 child.")
	e.mails(2)
	form := e.overview().Open[0].Suggestion
	assert.EqualValues(t, 2, form["plusOnes"])
	assert.EqualValues(t, 1, form["children"])
	rr := e.accept(0, func(form map[string]any) {
		form["people"].([]any)[1].(map[string]any)["name"] = "Ben <b>Berg</b>"
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "attending 3/1", e.rsvp("anna@example.com"))
	confirmation := e.mails(1)[0]
	assert.Contains(t, confirmation.text, "Ben Berg")
	assert.Contains(t, confirmation.text, "2 adults, 1 child")
	assert.Equal(t, map[string]int{"completed": 1}, e.scores())

	// How many of them are children is not said, so the host has to say it.
	e.reply(e.invite("Bob", "bob@example.com"), "bob@example.com", "There will be 4 of us")
	e.mails(2)
	form = e.overview().Open[0].Suggestion
	assert.EqualValues(t, 3, form["plusOnes"])
	assert.Nil(t, form["children"])
	noPeople := func(children any) func(map[string]any) {
		return func(form map[string]any) { delete(form, "people"); form["children"] = children }
	}
	rr = e.accept(0, noPeople(nil))
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "children")
	require.Equal(t, http.StatusOK, e.accept(0, noPeople(2)).Code)
	assert.Equal(t, "attending 4/2", e.rsvp("bob@example.com"))
}

func TestWhatIsNotSaidStaysEmpty(t *testing.T) {
	e := setupReplies(t, on(), func(cfg *config.Config) { cfg.AdminEmails = []string{"host@example.com"} })
	e.reply(e.invite("Anna Berg", "anna@example.com"), "anna@example.com", "Count us in!")
	assert.Equal(t, "attending ?", e.suggested())
	assert.False(t, e.overview().Open[0].Clear)
	rr := e.accept(0, nil)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "how many")
	require.Equal(t, http.StatusOK, e.accept(0, func(form map[string]any) { form["plusOnes"] = 3 }).Code)
	assert.Equal(t, "attending 4/0", e.rsvp("anna@example.com"))
	e.mails(3)

	e.reply(e.invite("Bob", "bob@example.com"), "bob@example.com", "Wir wären so gerne gekommen.")
	assert.Equal(t, "?", e.suggested())
	assert.Equal(t, http.StatusBadRequest, e.accept(0, nil).Code)
	require.Equal(t, http.StatusOK, e.accept(0, func(form map[string]any) { form["rsvpStatus"] = "declined" }).Code)
	e.mails(3)
	e.reply(e.invite("Cleo", "cleo@example.com"), "cleo@example.com", "No, sorry")
	require.Equal(t, http.StatusOK, e.accept(0, func(form map[string]any) { form["rsvpStatus"], form["plusOnes"] = "attending", 0 }).Code)
	e.mails(3)
	e.reply(e.invite("Dan", "dan@example.com"), "dan@example.com", "No, sorry")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	assert.Equal(t, "pending 1/0", e.rsvp("dan@example.com"))
	e.mails(2)
	e.reply(e.invite("Eve", "eve@example.com"), "eve@example.com", "I'll be there!")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)

	// Only counts are kept, and the owner sees them.
	assert.Equal(t, map[string]int{"completed": 1, "empty": 1, "corrected": 1, "dismissed": 1, "unchanged": 1}, e.scores())
	assert.Contains(t, e.call(t, http.MethodGet, "/api/v1/admin/stats", nil), `"suggestions":{"unchanged":1,"completed":1,"corrected":1,"dismissed":1,"empty":1}`)
}

// "No, thanks!" declines an invitation. As the answer to anything else it does
// not.
func TestOnlyAnswersToAnInvitationSuggestOne(t *testing.T) {
	e := setupReplies(t, on(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "anna@example.com", "Yes, there will be 4 of us")
	note := e.to("anna@example.com", 2)[0]
	e.reply(note, "anna@example.com", "No, thanks!")
	card := e.overview().Open[0]
	assert.Nil(t, card.Suggestion, "the last mail counts, and it says nothing about coming")
	assert.Len(t, card.Mails, 2)
	assert.Contains(t, card.Reasons, "earlier")
	require.Equal(t, http.StatusOK, e.accept(0, func(form map[string]any) { form["rsvpStatus"], form["plusOnes"] = "attending", 3 }).Code)
	confirmation := e.to("anna@example.com", 2)[0]
	assert.Contains(t, confirmation.text, "Is something wrong")

	e.call(t, http.MethodPost, "/api/v1/messages/event/"+e.ev.ID, map[string]any{"subject": "Dinosaur Dig: parking", "body": "Do you need a parking space?", "recipientType": "group", "recipientId": "attending"})
	message := e.mails(1)[0]
	for _, m := range []sentMail{confirmation, message} {
		e.reply(m, "anna@example.com", "No, thanks!")
		toHost := e.mails(1)[0]
		assert.Contains(t, toHost.subject, "wrote to you")
		card := e.overview().Open[0]
		assert.Nil(t, card.Suggestion)
		assert.Contains(t, card.Reasons, "message")
		assert.False(t, card.Clear)
		// The address of an invitation from the address book changes nothing.
		m.replyTo = invitation.replyTo
		time.Sleep(200 * time.Millisecond) // until the message ID is in the log
		e.reply(m, "anna@example.com", "No, thank you!")
		e.mails(1)
		assert.Nil(t, e.overview().Open[0].Suggestion)
		require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	}
	// A new mail to the address of the invitation answers nothing that we know.
	e.mailbox.deliver("From: anna@example.com\r\nTo: " + invitation.replyTo + "\r\nSubject: Hello\r\nMessage-ID: <new@x>\r\n\r\nNo")
	e.visit()
	assert.Nil(t, e.overview().Open[0].Suggestion)
	assert.Equal(t, "Hello", e.overview().Open[0].Mails[0].Subject)
	assert.Equal(t, "attending 4/0", e.rsvp("anna@example.com"))

	// A reminder asks again.
	bob := e.invite("Bob", "bob@example.com")
	_ = bob
	_, err := e.db.ExecContext(context.Background(), "UPDATE reminders SET remind_at = ? WHERE event_id = ?", time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), e.ev.ID)
	require.NoError(t, err)
	require.NoError(t, e.srv.scheduler.RunNow(context.Background(), "reminder"))
	reminder := e.to("bob@example.com", 1)
	for len(reminder) == 0 {
		reminder = e.to("bob@example.com", 1)
	}
	e.reply(reminder[0], "bob@example.com", "No, thanks!")
	open := e.overview().Open
	assert.Equal(t, "declined", open[len(open)-1].Suggestion["rsvpStatus"])
}

func TestAnOldMailDoesNotBeatANewerAnswer(t *testing.T) {
	e := setupReplies(t, on(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees").Scan(&token))
	e.call(t, http.MethodPatch, "/api/v1/rsvp/public/token/"+token, map[string]any{"rsvpStatus": "declined"})

	// It lay in the mailbox while the server was down.
	e.mailbox.arrived = time.Now().Add(-2 * time.Hour)
	e.reply(invitation, "anna@example.com", "Yes, I'll be there!")
	card := e.overview().Open[0]
	assert.Contains(t, card.Reasons, "stale")
	assert.Nil(t, card.Suggestion)
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// Or it was under way for two days, which only the sender's date says.
	e.mailbox.arrived = time.Time{}
	e.reply(invitation, "anna@example.com", "Yes, I'll be there!", "Date: "+time.Now().Add(-48*time.Hour).Format(time.RFC1123Z))
	assert.Contains(t, e.overview().Open[0].Reasons, "stale")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// The guest answers on the page after the mail, and before the host looks.
	e.reply(invitation, "anna@example.com", "Yes, I'll be there!")
	assert.Equal(t, "attending 1", e.suggested())
	time.Sleep(1100 * time.Millisecond) // times are kept in seconds
	e.call(t, http.MethodPatch, "/api/v1/rsvp/public/token/"+token, map[string]any{"rsvpStatus": "maybe"})
	assert.Equal(t, "nothing", e.suggested())
	assert.Equal(t, "maybe 1/0", e.rsvp("anna@example.com"))
}

func TestAllergyIsAlwaysShown(t *testing.T) {
	e := setupReplies(t, on(), nil)
	const words = "Yes, there will be 3 of us! Mia can't have nuts, she carries an EpiPen."
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", words)
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	toHost := e.to("host@example.com", 2)[0]
	assert.Contains(t, toHost.text, "Mia can't have nuts, she carries an EpiPen.")
	assert.Contains(t, toHost.text, "allergy")
	card := e.overview().Open[0]
	assert.Contains(t, card.Reasons, "health")
	assert.False(t, card.Clear)
	assert.Equal(t, words, card.Mails[0].Text)
	assert.Equal(t, "Mia can't have nuts, she carries an EpiPen.", card.Suggestion["dietaryNotes"])

	// A later mail that says nothing about it does not hide it.
	e.reply(anna, "anna@example.com", "Yes, there will be 4 of us")
	card = e.overview().Open[0]
	assert.Contains(t, card.Reasons, "health")
	assert.Len(t, card.Mails, 2)
	assert.Equal(t, "Mia can't have nuts, she carries an EpiPen.", card.Suggestion["dietaryNotes"])
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "attending 4/0 Mia can't have nuts, she carries an EpiPen.", e.rsvp("anna@example.com"))
	e.mails(2)

	head := func(to sentMail, subject string) string {
		e.sent++
		return "From: bob@example.com\r\nTo: " + to.replyTo + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + fmt.Sprint(e.sent) + "@h>\r\nIn-Reply-To: " + to.id + "\r\n"
	}
	bob := e.invite("Bob", "bob@example.com")
	for name, raw := range map[string]string{
		"between the lines of our email":    head(bob, "Re: "+bob.subject) + "\r\nYes, I'll be there\r\n\r\nFrom: Party\r\nSent: Friday\r\nTo: Bob\r\nSubject: Dinosaur Dig\r\n\r\nYou've been invited!\r\nPeanuts are a problem for me\r\n",
		"in the subject":                    head(bob, "Re: "+bob.subject+" - Bob has a severe NUT ALLERGY") + "\r\nYes, I'll be there!",
		"after broken quoted-printable":     head(bob, "Re: "+bob.subject) + "Content-Transfer-Encoding: quoted-printable\r\n\r\nYes, I'll be there!\r\nPS =) I am allergic to peanuts\r\n",
		"after a big picture":               head(bob, "Re: "+bob.subject) + "Content-Type: text/html\r\n\r\n<p>Yes, I'll be there!</p><img src=\"data:image/png;base64," + strings.Repeat("QUJD", 80000) + "\"><p>I am severely allergic to peanuts</p>",
		"at the end of a long earlier mail": head(bob, "Re: "+bob.subject) + "\r\nYes, I'll be there!\r\n\r\nOn Friday a@b.c wrote:\r\n" + strings.Repeat("> hello hello hello\r\n", 3000) + "> I am allergic to peanuts\r\n",
	} {
		e.mailbox.deliver(raw)
		e.visit()
		card := e.overview().Open[0]
		assert.Contains(t, card.Reasons, "health", name)
		assert.False(t, card.Clear, name)
		require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	}
}

func TestWhatIsMissingIsSaid(t *testing.T) {
	e := setupReplies(t, on(), func(cfg *config.Config) { cfg.Replies.IMAPDelete = true })
	anna := e.invite("Anna Berg", "anna@example.com")
	to := "To: " + anna.replyTo + "\r\nFrom: anna@example.com\r\nIn-Reply-To: " + anna.id + "\r\nSubject: Re: " + "Dinosaur Dig" + "\r\n"
	photo := base64.StdEncoding.EncodeToString(make([]byte, 5<<20))
	picture := func(disposition string) string {
		return "--b\r\nContent-Type: image/jpeg\r\nContent-Id: <a>\r\nContent-Disposition: " + disposition + "\r\nContent-Transfer-Encoding: base64\r\n\r\n"
	}
	text := to + "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nYes, I'll be there!\r\n"
	for name, c := range map[string]struct {
		raw  string
		want string
	}{
		"a photo of 5 MB":         {text + picture("attachment; filename=a.jpg") + photo + "\r\n--b--\r\n", "cut"},
		"a picture in the text":   {text + picture("inline") + "QUJD\r\n--b--\r\n", "files"},
		"a very long text":        {to + "\r\nYes, I'll be there!\r\n" + strings.Repeat("Hello again and again. ", 2000), "cut"},
		"text that is not base64": {to + "Content-Transfer-Encoding: base64\r\n\r\n!!!!", "cut"},
	} {
		e.mailbox.deliver("Message-ID: <" + strings.ReplaceAll(name, " ", "") + "@x>\r\n" + c.raw)
		left := e.mailbox.count()
		e.visit()
		card := e.overview().Open[0]
		assert.Contains(t, card.Reasons, c.want, name)
		assert.False(t, card.Clear, name)
		assert.Equal(t, left, e.mailbox.count(), "%s: the host is sent to the mailbox, so the mail must stay there", name)
		require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	}
	left := e.mailbox.count()
	e.reply(anna, "anna@example.com", "Yes, I'll be there!")
	assert.Equal(t, left, e.mailbox.count(), "a whole reply is deleted when the owner wants that")
}

func TestReplyFromAnotherAddress(t *testing.T) {
	e := setupReplies(t, on(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	e.reply(invitation, "Mallory <mallory@example.net>", "Sorry, I can't come.")
	assert.Equal(t, "host@example.com", e.mails(1)[0].to, "a stranger gets no note")
	card := e.overview().Open[0]
	assert.Contains(t, card.Reasons, "sender")
	assert.False(t, card.Clear)
	assert.Equal(t, "mallory@example.net", card.Mails[0].Sender)
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "anna@example.com", e.mails(1)[0].to, "the guest hears of it, and nobody else")

	// A guessed address and one of another guest in the subject lead nowhere.
	e.mailbox.deliver("From: anna@example.com\r\nTo: party+aaaaaaaaaaaaaaaaaaaaaaaaaa@example.com\r\nSubject: Re: Dinosaur Dig " + invitation.replyTo + "\r\n\r\nNo")
	e.visit()
	assert.Empty(t, e.overview().Open)
	// The server that received it says that the sender is false.
	e.reply(invitation, "anna@example.com", "Yes, I'll be there", "Authentication-Results: mx.example.com; spf=fail; dmarc=fail")
	card = e.overview().Open[0]
	assert.Contains(t, card.Reasons, "spoofed")
	assert.Nil(t, card.Suggestion)
	assert.Equal(t, "host@example.com", e.mails(1)[0].to)
	e.noMoreMails()
}

func TestRobotsGetNoAnswer(t *testing.T) {
	e := setupReplies(t, on(), nil)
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
	for _, headers := range []string{"Subject: Automatische Antwort: Dinosaur Dig", "Subject: Re: x\r\nList-Id: <family.example.com>", "Subject: Fwd: x"} {
		e.sent++
		e.mailbox.deliver("From: anna@example.com\r\nTo: " + invitation.replyTo + "\r\nIn-Reply-To: " + invitation.id + "\r\nMessage-ID: <" + fmt.Sprint(e.sent) + "@r>\r\n" + headers + "\r\n\r\nNo")
		e.visit()
		assert.Equal(t, "nothing", e.suggested(), headers)
		assert.Equal(t, "host@example.com", e.mails(1)[0].to)
		require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	}
	e.noMoreMails()
}

func TestFloodIsBoundedAndSaid(t *testing.T) {
	e := setupReplies(t, on(), nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	for range 25 {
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
	assert.Equal(t, 1, toGuest)
	assert.Equal(t, 21, toHost)
	card := e.overview().Open[0]
	assert.Len(t, card.Mails, 21)
	assert.Contains(t, card.Reasons, "many")
	assert.Nil(t, card.Suggestion)
}

func TestHostsAnswerIsNotTheGuests(t *testing.T) {
	// A mailbox with one address, which is also where our emails come from.
	e := setupReplies(t, on(), func(cfg *config.Config) { cfg.Replies.Address = "party@example.com" })
	invitation := e.invite("Anna Berg", "anna@example.com")
	assert.Equal(t, "party@example.com", invitation.replyTo)
	assert.Contains(t, invitation.text, "[code ")

	e.reply(invitation, "anna@example.com", "Is there parking?")
	toHost := e.to("host@example.com", 2)[0]
	assert.NotContains(t, toHost.text, "[code ")
	toHost.replyTo = "party@example.com"
	e.reply(toHost, "host@example.com", "Yes")
	assert.Len(t, e.overview().Open[0].Mails, 1)
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)

	// The mail that is answered says whose answer it is.
	e.reply(invitation, "anna@example.com", "Yes, I'll be there")
	assert.Equal(t, "attending 1", e.suggested())
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	e.mails(2)
	// Without that, the code in the quoted text does.
	bob := e.invite("Bob", "bob@example.com")
	bob.id = ""
	e.reply(bob, "bob@example.com", "No, sorry")
	assert.Equal(t, "declined 1", e.suggested())
	e.mails(2)
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	// And a mail that has neither is not for us.
	e.mailbox.deliver("From: anna@example.com\r\nTo: party@example.com\r\nSubject: Dinosaur Dig\r\n\r\nNo")
	e.visit()
	assert.Empty(t, e.overview().Open)
	e.noMoreMails()

	// The secrets of a guest are not kept with the text.
	var stored int
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM guest_replies WHERE quoted LIKE '%[code%' OR body LIKE '%[code%'").Scan(&stored))
	assert.Zero(t, stored)
	assert.NotContains(t, e.call(t, http.MethodGet, "/api/v1/auth/me/export", nil), "[code ")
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
	rr := authedJSON(t, d.srv.http.Handler, d.session, http.MethodPut, "/api/v1/events/"+d.ev.ID, map[string]any{"emailReplies": true})
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	d.call(t, http.MethodPut, "/api/v1/events/"+d.ev.ID, map[string]any{"emailReplies": false, "title": "Dig"})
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

// The owner takes the mailbox away. What guests wrote before must neither vanish
// from the host nor stay for ever.
func TestStoredRepliesOutliveTheFeature(t *testing.T) {
	e := setupReplies(t, on(), nil)
	e.reply(e.invite("Bob", "bob@example.com"), "bob@example.com", "Yes, I'll be there!")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	e.mails(3)
	e.reply(e.invite("Anna Berg", "anna@example.com"), "anna@example.com", "Yes, but I am allergic to peanuts")
	e.mails(2)

	cfg := *e.srv.cfg
	cfg.Replies = config.RepliesConfig{KeepDays: 14}
	off := New(&cfg, e.db, zerolog.Nop())
	require.NoError(t, off.setupErr)
	e.srv, off = off, e.srv
	defer func() { e.srv = off }()
	view := e.overview()
	assert.False(t, view.Enabled)
	require.Len(t, view.Open, 1)
	assert.Contains(t, view.Open[0].Reasons, "health")
	assert.Contains(t, view.Open[0].Mails[0].Text, "allergic to peanuts")
	_, err := e.db.ExecContext(context.Background(), "UPDATE guest_replies SET decided_at = '2020-01-01T00:00:00Z' WHERE status = 'accepted'")
	require.NoError(t, err)
	require.NoError(t, e.srv.scheduler.RunNow(context.Background(), "cleanup"))
	var left int
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM guest_replies WHERE status = 'accepted' AND body <> ''").Scan(&left))
	assert.Zero(t, left)
	require.Equal(t, http.StatusOK, e.accept(0, func(form map[string]any) { form["rsvpStatus"], form["plusOnes"] = "attending", 0 }).Code)
	assert.Equal(t, "attending 1/0 Yes, but I am allergic to peanuts", e.rsvp("anna@example.com"))
}

func TestAcceptFollowsTheRulesOfTheForm(t *testing.T) {
	settings := on()
	settings["maxCapacity"] = 2
	e := setupReplies(t, settings, nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "There will be 3 of us")
	e.mails(2)
	rr := e.accept(0, nil)
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "capacity")
	assert.Len(t, e.overview().Open, 1, "it still waits")

	// The host can still enter an answer after the deadline.
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"maxCapacity": 0, "rsvpDeadline": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	assert.Contains(t, e.overview().Open[0].Reasons, "event")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	assert.Empty(t, e.mails(1)[0].replyTo, "after the deadline there is no address to answer to")

	// A guest who wants no email gets none, and the host sees that.
	e.call(t, http.MethodPut, "/api/v1/events/"+e.ev.ID, map[string]any{"rsvpDeadline": ""})
	_, err := e.db.ExecContext(context.Background(), "INSERT INTO email_suppressions (id, email, event_id, reason, created_at) VALUES ('s1', 'anna@example.com', NULL, 'unsubscribe', '2030-01-01T00:00:00Z')")
	require.NoError(t, err)
	e.reply(anna, "anna@example.com", "Sorry, I can't come")
	assert.Contains(t, e.overview().Open[0].Reasons, "no-mail")
}

func TestNobodyWhomTheGuestDescribedIsLost(t *testing.T) {
	settings := on()
	settings["namedGuestsEnabled"] = true
	e := setupReplies(t, settings, nil)
	invitation := e.invite("Anna Berg", "anna@example.com")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees").Scan(&token))
	e.call(t, http.MethodPatch, "/api/v1/rsvp/public/token/"+token, map[string]any{"rsvpStatus": "attending", "people": []partyMember{{}, {Name: "Ben", DietaryNotes: "no nuts"}, {}}})

	for _, text := range []string{"Sorry, I can't come", "I'll be there"} {
		e.reply(invitation, "anna@example.com", text)
		assert.Contains(t, e.overview().Open[0].Reasons, "less", text)
		require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	}
	assert.Equal(t, "attending 3/0", e.rsvp("anna@example.com"))
	e.reply(invitation, "anna@example.com", "Yes, there will be 4 of us")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Equal(t, "attending 4/0", e.rsvp("anna@example.com"))
	var diet string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT dietary_notes FROM party_people WHERE name = 'Ben'").Scan(&diet))
	assert.Equal(t, "no nuts", diet)
}

func TestTextOfRepliesGoesAway(t *testing.T) {
	e := setupReplies(t, on(), nil)
	const secretWord = "Xylophonprobe"
	anna := e.invite("Anna Berg", "anna@example.com")
	e.reply(anna, "anna@example.com", "Yes, I'll be there!")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	e.reply(anna, "mallory@example.net", secretWord+" "+secretWord)
	e.mails(4)
	bob := e.invite("Bob", "bob@example.com")
	e.reply(bob, "bob@example.com", secretWord+"! My insulin needs a fridge.")

	// In the export of the host, and nowhere that other people can read.
	export := e.call(t, http.MethodGet, "/api/v1/auth/me/export", nil)
	assert.Contains(t, export, "insulin needs a fridge")
	assert.Contains(t, export, "Yes, I'll be there!")
	assert.NotContains(t, export, strings.Split(strings.Split(anna.replyTo, "+")[1], "@")[0], "the secret address")
	assert.NotContains(t, e.log.String(), secretWord)
	assert.NotContains(t, e.log.String(), "insulin")
	var token string
	require.NoError(t, e.db.QueryRowContext(context.Background(), "SELECT rsvp_token FROM attendees WHERE email = 'bob@example.com'").Scan(&token))
	for _, page := range []string{"/api/v1/rsvp/public/" + e.ev.ShareToken, "/api/v1/rsvp/public/token/" + token, "/i/" + e.ev.ShareToken, "/r/" + token, "/api/v1/notifications/event/" + e.ev.ID} {
		rr := authedJSON(t, e.srv.http.Handler, e.session, http.MethodGet, page, nil)
		assert.NotContains(t, rr.Body.String(), secretWord, page)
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
	assert.Equal(t, 1, rows("status = 'accepted' AND body = '' AND subject = '' AND reading = '' AND entered = '' AND message_id = '' AND quoted = ''"))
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
	assert.Equal(t, map[string]int{"unchanged": 1}, e.scores(), "the counts stay")
}

func TestStrangeMailDoesNotStopTheMailbox(t *testing.T) {
	e := setupReplies(t, on(), nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	to := "To: " + anna.replyTo + "\r\nFrom: anna@example.com\r\n"
	for i, raw := range []string{
		"", "\r\n", "not a mail at all", ":\r\n\r\n", strings.Repeat("A: b\r\n", 40000) + "\r\nx",
		to + "Content-Type: multipart/mixed; boundary=\r\n\r\nx", to + "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n--b\r\n--b",
		to + "Subject: =?utf-8?B?////?=\r\nContent-Type: text/plain; charset=nonsense\r\nContent-Transfer-Encoding: base64\r\n\r\n!!!!",
		to + "Content-Type: message/rfc822\r\n\r\n" + to + "\r\nYes",
		to + "Content-Type: text/html\r\n\r\n" + strings.Repeat("<div>", 5000) + "hm",
		to + strings.Repeat("Content-Type: multipart/mixed; boundary=a\r\n\r\n--a\r\n", 30) + "\r\nhm",
		to + "\r\n\x00\x01\xff\xfe hm",
	} {
		if strings.HasPrefix(raw, "To:") {
			raw = fmt.Sprintf("Message-ID: <%d@strange>\r\n%s", i, raw)
		}
		e.mailbox.deliver(raw)
	}
	e.visit()
	assert.Equal(t, "pending 1/0", e.rsvp("anna@example.com"))
	assert.False(t, e.overview().Mailbox.Failing, e.log.String())
	assert.Len(t, e.overview().Open[0].Mails, 7, "each mail that is for the guest")
}

// A server that cannot give a mail at the moment must be asked again.
func TestAMailThatCannotBeLoadedComesLater(t *testing.T) {
	e := setupReplies(t, on(), nil)
	anna := e.invite("Anna Berg", "anna@example.com")
	e.mailbox.refuse.Store(2)
	e.reply(anna, "anna@example.com", "Yes, but I am allergic to peanuts")
	assert.Empty(t, e.overview().Open)
	assert.True(t, e.overview().Mailbox.Failing)
	assert.Contains(t, e.log.String(), "cannot read the mailbox")
	e.visit()
	e.visit()
	view := e.overview()
	require.Len(t, view.Open, 1)
	assert.Contains(t, view.Open[0].Mails[0].Text, "allergic to peanuts")
	assert.False(t, view.Mailbox.Failing)

	// One that never comes does not hold up the others, and the host hears of it.
	e.mailbox.refuseBody.Store(true)
	e.reply(anna, "anna@example.com", "Yes, 2 of us")
	for range 30 {
		e.visit()
	}
	e.mailbox.refuseBody.Store(false)
	card := e.overview().Open[0]
	assert.Len(t, card.Mails, 2)
	assert.Contains(t, card.Reasons, "unread")
	e.reply(anna, "anna@example.com", "Yes, 3 of us")
	assert.Len(t, e.overview().Open[0].Mails, 3)
}

func TestMailboxProblemsShow(t *testing.T) {
	e := setupReplies(t, on(), func(cfg *config.Config) { cfg.Replies.IMAPPassword = "wrong-pass" })
	e.visit()
	assert.True(t, e.overview().Mailbox.Failing)
	assert.Equal(t, 1, strings.Count(e.log.String(), "cannot read the mailbox"), "once, and not with every visit")
	assert.NotContains(t, e.log.String(), "wrong-pass")

	// A certificate that nobody vouches for is refused.
	e = setupReplies(t, on(), func(cfg *config.Config) { cfg.Replies.TLS = nil })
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
	e := setupReplies(t, on(), func(cfg *config.Config) {
		cfg.Replies.ModelProvider, cfg.Replies.ModelURL, cfg.Replies.ModelName = "openai", url, "small"
	})
	assert.Contains(t, e.call(t, http.MethodGet, "/api/v1/config", nil), `"replyModel":"local"`)
	anna := e.invite("Anna Berg", "anna@example.com")
	assert.Contains(t, anna.text, "An AI language model that runs on this site’s own server prepares it")

	e.reply(anna, "anna@example.com", "Yes! The two of us will come along happily.")
	assert.Equal(t, 1, asked)
	assert.Equal(t, "attending 2", e.suggested())
	assert.Equal(t, "local", e.overview().Open[0].Model)
	note := e.to("anna@example.com", 2)[0]
	assert.NotContains(t, note.text, "AI language model")

	// It says that there is no allergy. The rules know better.
	e.reply(anna, "anna@example.com", "Yes! The two of us will come along happily, Mia is allergic to nuts.")
	card := e.overview().Open[0]
	assert.Contains(t, card.Reasons, "health")
	require.Equal(t, http.StatusOK, e.accept(0, nil).Code)
	assert.Contains(t, e.rsvp("anna@example.com"), "Mia is allergic to nuts")

	// A message is not for the model, and neither is the answer of a guest who was
	// told about another one, or none.
	asked = 0
	e.reply(note, "anna@example.com", "Thank you!")
	require.Equal(t, http.StatusOK, e.dismiss(0).Code)
	_, err := e.db.ExecContext(context.Background(), "UPDATE reply_addresses SET told_model = 'llm.example.com'")
	require.NoError(t, err)
	e.reply(anna, "anna@example.com", "Yes, there will be 3 of us")
	assert.Zero(t, asked)
	assert.Equal(t, "attending 3", e.suggested())

	// Without a usable answer the built-in reader takes over, and after some
	// failures the model gets a rest.
	_, err = e.db.ExecContext(context.Background(), "UPDATE reply_addresses SET told_model = 'local'")
	require.NoError(t, err)
	form = ""
	for n := range 5 {
		e.reply(anna, "anna@example.com", fmt.Sprintf("Yes, there will be %d of us", 2+n))
		assert.Equal(t, fmt.Sprintf("attending %d", 2+n), e.suggested())
	}
	assert.Equal(t, 3, asked)
}
