// Package reply lets guests answer an email in their own words.
//
// A mail comes in through the mailbox (mailbox.go) and belongs to the guest whose
// secret address it was sent to. A reader (builtin.go or llm.go) suggests a
// filled-in RSVP form (form.go). The host sees the suggestion next to the guest's
// own words, and only the host enters an answer: accepts it, corrects it, or
// closes it.
package reply

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/question"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

const (
	maxBody   = 20_000 // letters kept of what the guest wrote
	maxQuoted = 20_000 // and of the earlier mails below it

	// maxRepliesADay is how many mails of one guest are stored in a day. It stops
	// somebody who floods the host. One more row says that there are others.
	maxRepliesADay = 20

	// readFor bounds the time for reading replies in one visit. The rest waits for
	// the next one.
	readFor = 2 * time.Minute

	// After some failures in a row the model gets a rest.
	modelFailures = 3
	modelRest     = 5 * time.Minute
)

// Service receives the replies of guests and shows them to the host.
type Service struct {
	store     *Store
	events    *event.Service
	rsvps     *rsvp.Service
	questions *question.Service
	notify    *notification.Service
	address   *Address
	model     *Model // nil without one
	opts      Options
	logger    zerolog.Logger

	mu        sync.Mutex
	failures  int       // of the model, in a row
	restUntil time.Time // of the model
}

// Options are the settings and connections of a Service.
type Options struct {
	// Address is nil when this server receives no replies. The ones that are
	// stored can still be seen, dealt with and erased.
	Address  *Address
	Model    *Model // nil means the built-in reader alone
	BaseURL  string
	KeepDays int
	// HostEmail returns the address of the owner of an event, or "".
	HostEmail func(ctx context.Context, organizerID string) (string, error)
	// Suppressed reports whether an address wants no email.
	Suppressed func(ctx context.Context, email, eventID string) bool
}

// NewService creates a new Service.
func NewService(store *Store, events *event.Service, rsvps *rsvp.Service, questions *question.Service, notify *notification.Service, opts Options, logger zerolog.Logger) *Service {
	if opts.Address != nil {
		opts.Address.links = linksTo(opts.BaseURL)
	}
	return &Service{
		store: store, events: events, rsvps: rsvps, questions: questions, notify: notify,
		address: opts.Address, model: opts.Model, opts: opts, logger: logger,
	}
}

// Receives reports whether this server receives replies.
func (s *Service) Receives() bool { return s.address != nil }

// ModelLabel says where the language model runs, or "" without one.
func (s *Service) ModelLabel() string {
	if s.model == nil {
		return ""
	}
	return s.model.Label()
}

// asksForAnswer reports whether an email asks the guest to say whether they come.
// "No, thanks" means something else as the answer to any other.
func asksForAnswer(kind string) bool {
	return kind == string(notification.KindInvitation) || kind == string(notification.KindReminder)
}

// AddressFor implements notification.ReplyAddressFunc.
func (s *Service) AddressFor(ctx context.Context, kind notification.Kind, eventID, attendeeID string) (notification.ReplyAddress, error) {
	var none notification.ReplyAddress
	ev, err := s.events.GetByID(ctx, eventID)
	if err != nil {
		return none, err
	}
	if !ev.EmailReplies || !takesAnswers(ev) {
		return none, nil
	}
	a, err := s.store.addresses(ctx, attendeeID)
	if err != nil {
		return none, err
	}
	if !asksForAnswer(string(kind)) {
		return notification.ReplyAddress{Address: s.address.For(a.MessageToken), Note: s.messageNote(a.MessageToken)}, nil
	}
	if err := s.store.told(ctx, attendeeID, s.ModelLabel()); err != nil {
		return none, err
	}
	return notification.ReplyAddress{Address: s.address.For(a.AnswerToken), Note: s.answerNote(a.AnswerToken)}, nil
}

// Receive takes one mail that arrived at the given time. An error means that it
// could not be stored and has to come again. Everything that is not the reply of
// a guest is left alone. whole reports that the mail was stored with nothing left
// out, so that nobody needs the one in the mailbox.
//
// Nothing in here may write a part of a mail to the log.
func (s *Service) Receive(ctx context.Context, raw []byte, arrived time.Time, cutOff bool) (whole bool, err error) {
	header, _, err := readHeader(raw)
	if err != nil {
		s.logger.Warn().Err(err).Msg("replies: left a mail alone that has no headers")
		return false, nil
	}
	// Our own emails say that a program sent them, so they never come back in.
	head := &Mail{}
	head.readHeaders(header)
	if head.Robot || head.From == "" {
		return false, nil
	}
	// Anybody can send mail here. The text of one that belongs to no guest is not
	// worth the work of reading it.
	var to *addressee
	if s.address.tagged {
		if to, err = s.guestOf(ctx, head); err != nil || to == nil {
			return false, err
		}
	}
	m, broken := s.parse(raw)
	if broken {
		m = head
	}
	if to == nil {
		if to, err = s.guestOf(ctx, m); err != nil || to == nil {
			return false, err
		}
	}
	guest := to.guest
	ev, err := s.events.GetByID(ctx, guest.EventID)
	if err != nil {
		return false, err
	}
	received, err := s.store.today(ctx, guest.ID)
	if err != nil {
		return false, err
	}
	if received >= maxRepliesADay {
		s.logger.Warn().Str("attendee_id", guest.ID).Msg("replies: too many mails from one guest today, stored only that there are more")
		_, err := s.store.add(ctx, &Reply{EventID: guest.EventID, AttendeeID: guest.ID, MessageKey: "many " + time.Now().UTC().Format("2006-01-02"),
			SentAt: arrived, Reasons: []Reason{ReasonMany}})
		return false, err
	}

	r := &Reply{
		EventID: guest.EventID, AttendeeID: guest.ID, IsAnswer: to.answer, MessageID: m.MessageID, MessageKey: messageKey(m),
		Body: strings.TrimSpace(s.address.hide(m.Text, guest.RSVPToken)), Quoted: strings.TrimSpace(s.address.hide(m.Quoted, guest.RSVPToken)), SentAt: sentAt(arrived, m.Date),
	}
	if r.Subject, err = s.changedSubject(ctx, guest.ID, s.address.hide(m.PlainSubject(), guest.RSVPToken)); err != nil {
		return false, err
	}
	if guest.Email == nil || !strings.EqualFold(m.From, *guest.Email) {
		r.Sender = truncate(m.From, 254)
	}
	// What is cut below is looked through before.
	health, err := s.health(ctx, ev, r)
	if err != nil {
		return false, err
	}
	for _, c := range []struct {
		reason  Reason
		applies bool
	}{
		{ReasonHealth, health},
		{ReasonMessage, !to.answer},
		{ReasonSender, r.Sender != ""},
		{ReasonSpoofed, m.Spoofed},
		{ReasonList, m.List},
		{ReasonRobot, m.MaybeRobot},
		{ReasonForwarded, m.Forwarded},
		{ReasonFiles, m.Attachments > 0},
		{ReasonCut, cutOff || m.Cut || len(r.Body) > maxBody || len(r.Subject) > maxSubject},
		{ReasonShared, to.shared},
		{ReasonUnread, broken || r.Body == ""},
	} {
		if c.applies {
			r.because(c.reason)
		}
	}
	r.Body, r.Subject = truncate(r.Body, maxBody), truncate(r.Subject, maxSubject)
	if len(r.Quoted) > maxQuoted {
		r.Quoted = truncate(r.Quoted, maxQuoted) + "\n[The rest of the earlier text is only in the mailbox.]"
	}
	if _, err := s.store.add(ctx, r); err != nil {
		return false, err
	}
	return !slices.ContainsFunc(r.Reasons, func(reason Reason) bool {
		return reason == ReasonFiles || reason == ReasonCut || reason == ReasonUnread
	}), nil
}

const maxSubject = 500

// parse reads a mail. One that makes the parser panic is broken, and the host
// hears that there is a mail.
func (s *Service) parse(raw []byte) (m *Mail, broken bool) {
	defer func() {
		if p := recover(); p != nil {
			s.logger.Error().Str("type", fmt.Sprintf("%T", p)).Msg("replies: a mail broke the parser")
			m, broken = &Mail{}, true
		}
	}()
	m, err := parseMail(raw)
	if err != nil {
		return &Mail{}, true
	}
	return m, false
}

// ReceiveHeader stores that there is a mail from a guest, when only its headers
// could be loaded.
func (s *Service) ReceiveHeader(ctx context.Context, head []byte, arrived time.Time) error {
	_, err := s.Receive(ctx, append(slices.Clone(head), "\r\n\r\n"...), arrived, true)
	return err
}

// sentAt returns when a mail was sent: when it arrived, or earlier if it was
// under way for some days. The sender can write any date, and an old one only
// makes the host look closer.
func sentAt(arrived, date time.Time) time.Time {
	now := time.Now()
	if arrived.IsZero() || arrived.After(now) {
		arrived = now
	}
	if date.Before(arrived) && date.After(arrived.AddDate(0, 0, -60)) {
		return date
	}
	return arrived
}

// changedSubject returns a subject that is not one of ours, because people write
// there too.
func (s *Service) changedSubject(ctx context.Context, attendeeID, subject string) (string, error) {
	words := strings.Join(wordsOf(subject), " ")
	if words == "" {
		return "", nil
	}
	ours, err := s.store.subjects(ctx, attendeeID)
	if err != nil {
		return "", err
	}
	for _, own := range ours {
		if strings.Join(wordsOf((&Mail{Subject: own}).PlainSubject()), " ") == words {
			return "", nil
		}
	}
	return subject, nil
}

// health reports whether a reply mentions an allergy or an illness, also in the
// subject or between the lines of the earlier mail. The lines that the host wrote
// do not count.
func (s *Service) health(ctx context.Context, ev *event.Event, r *Reply) (bool, error) {
	if mentionsHealth(r.Body) {
		return true, nil
	}
	if r.Quoted == "" && r.Subject == "" {
		return false, nil
	}
	if !mentionsHealth(r.Subject + "\n" + r.Quoted) {
		return false, nil
	}
	texts, err := s.store.hostTexts(ctx, ev.ID)
	if err != nil {
		return false, err
	}
	texts = append(texts, ev.Title, ev.Description, ev.Location)
	for i := range texts {
		texts[i] = strings.Join(wordsOf(texts[i]), " ")
	}
	known := " " + strings.Join(texts, " \n ") + " "
	subject := strings.Replace(fold(r.Subject), fold(ev.Title), " ", 1)
	rest, all := without(r.Quoted, known)
	return mentionsHealth(subject) || !all || mentionsHealth(rest), nil
}

// maxOtherLines is how many different lines of a quoted mail are compared with
// what the host wrote. Both can be long.
const maxOtherLines = 1000

// without returns the lines of a quoted mail that do not stand in known. It
// reports false when there are too many to look at all of them.
func without(quoted, known string) (rest string, all bool) {
	var b strings.Builder
	seen := map[string]bool{}
	for line := range strings.Lines(quoted) {
		words := strings.Join(wordsOf(line), " ")
		if words == "" || seen[words] {
			continue
		}
		if len(seen) == maxOtherLines {
			return b.String(), false
		}
		seen[words] = true
		if !strings.Contains(known, " "+words+" ") {
			b.WriteString(line)
		}
	}
	return b.String(), true
}

// addressee is the guest that a mail belongs to.
type addressee struct {
	guest  *rsvp.Attendee
	answer bool // it answers an invitation or a reminder
	shared bool // it went to other guests too
}

// guestOf finds the guest that a mail belongs to, by the secret address that it
// was sent to or by the email that it answers. Who sent it and what the subject
// says does not count: anybody can write that.
func (s *Service) guestOf(ctx context.Context, m *Mail) (*addressee, error) {
	answer := map[string]bool{} // by guest, whether the address is the one of an invitation
	var ids []string
	add := func(id string, asked bool) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
			answer[id] = asked
		}
	}
	byToken := func(token string) error {
		a, err := s.store.secretByToken(ctx, token)
		if err == nil && a != nil {
			add(a.AttendeeID, a.AnswerToken == token)
		}
		return err
	}
	for _, to := range m.Recipients {
		if token := s.address.Token(to); token != "" {
			if err := byToken(token); err != nil {
				return nil, err
			}
		}
	}
	if !s.address.tagged {
		if code := codeInText.FindStringSubmatch(m.Quoted + "\n" + m.Text); code != nil {
			if err := byToken(code[1]); err != nil {
				return nil, err
			}
		}
	}
	bySecret := len(ids) > 0

	// The mail that this one answers says more than the address, which people pick
	// from their address book.
	kind, of := "", ""
	if m.InReplyTo != "" {
		var err error
		if of, kind, err = s.store.guestOfMail(ctx, m.InReplyTo); err != nil {
			return nil, err
		}
	}
	if !bySecret {
		add(of, false)
		for _, ref := range m.Refs[:min(len(m.Refs), 10)] {
			if len(ids) > 0 {
				break
			}
			id, _, err := s.store.guestOfMail(ctx, ref)
			if err != nil {
				return nil, err
			}
			add(id, false)
		}
	}
	// A mail to two guests at once belongs to the one who sent it.
	var to *addressee
	for _, id := range ids {
		guest, err := s.rsvps.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if guest == nil {
			continue
		}
		if to == nil || guest.Email != nil && strings.EqualFold(*guest.Email, m.From) {
			to = &addressee{guest: guest, answer: answer[id] && (m.InReplyTo != "" || !s.address.tagged)}
			if of == id {
				to.answer = asksForAnswer(kind)
			}
		}
	}
	if to != nil {
		to.shared = len(ids) > 1
	}
	return to, nil
}

func messageKey(m *Mail) string {
	h := sha256.New()
	if m.MessageID != "" {
		h.Write([]byte("id\n" + m.MessageID))
	} else {
		h.Write([]byte("text\n" + m.From + "\n" + m.Date.String() + "\n" + m.Subject + "\n" + m.Text + "\n" + m.Quoted))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// Process reads the replies that were stored and not read yet.
func (s *Service) Process(ctx context.Context) error {
	replies, err := s.store.unread(ctx)
	if err != nil {
		return err
	}
	var failed error
	start := time.Now()
	for _, r := range replies {
		if ctx.Err() != nil || time.Since(start) > readFor {
			break
		}
		if err := s.processOne(ctx, r); err != nil && !errors.Is(err, errDecided) {
			failed = errors.Join(failed, fmt.Errorf("reply %s: %w", r.ID, err))
		}
	}
	return errors.Join(failed, ctx.Err())
}

// processOne reads a reply, puts it on the list of the host and tells both sides.
func (s *Service) processOne(ctx context.Context, r *Reply) error {
	guest, err := s.rsvps.GetByID(ctx, r.AttendeeID)
	if err != nil || guest == nil {
		return err
	}
	ev, err := s.events.GetByID(ctx, r.EventID)
	if err != nil {
		return err
	}
	if r.IsAnswer && strings.TrimSpace(r.Subject+r.Body) != "" {
		if r.Reading, err = s.read(ctx, r, guest, ev); err != nil {
			return err
		}
	}

	work := []database.TxFunc{
		// The new emails refer to the guest, and whoever removes the guest takes
		// this lock first too.
		func(ctx context.Context, tx database.Tx) error {
			return database.LockEvent(ctx, s.store.db, tx, r.EventID)
		},
		decide(StatusNew, StatusOpen, "", r),
	}
	if mail, err := s.hostMail(ctx, ev, guest, r); err != nil {
		return err
	} else if mail != nil {
		work = append(work, s.notify.Queued(mail))
	}
	if s.mayNote(ctx, ev, guest, r) {
		mail, err := s.noteMail(ev, guest, r)
		if err != nil {
			return err
		}
		work = append(work, noted(guest.ID, s.notify.Queued(mail)))
	}
	return database.InTx(ctx, s.store.db, work...)
}

// mayNote reports whether the guest can be told that the host has the message. A
// program or a stranger must not get an answer.
func (s *Service) mayNote(ctx context.Context, ev *event.Event, guest *rsvp.Attendee, r *Reply) bool {
	for _, reason := range r.Reasons {
		switch reason {
		case ReasonSender, ReasonSpoofed, ReasonList, ReasonRobot, ReasonForwarded, ReasonShared, ReasonMany, ReasonUnread:
			return false
		}
	}
	return ev.EmailReplies && takesAnswers(ev) && !s.noMail(ctx, guest)
}

// noMail reports whether no email can go to a guest.
func (s *Service) noMail(ctx context.Context, guest *rsvp.Attendee) bool {
	return guest.Email == nil || *guest.Email == "" || s.opts.Suppressed(ctx, *guest.Email, guest.EventID)
}

// read asks the model, if there is one that the guest was told about, and else
// the built-in reader. Whatever a reader does, the host still gets the reply.
func (s *Service) read(ctx context.Context, r *Reply, guest *rsvp.Attendee, ev *event.Event) (reading *Reading, err error) {
	defer func() {
		if p := recover(); p != nil {
			s.logger.Error().Str("reply_id", r.ID).Str("type", fmt.Sprintf("%T", p)).Msg("replies: a reader panicked")
			reading, err = nil, nil
		}
	}()
	req := Request{Text: strings.TrimSpace(r.Subject + "\n" + r.Body), GuestName: guest.Name}
	for _, p := range guest.People {
		if p.Name != "" {
			req.Others = append(req.Others, p.Name)
		}
	}
	questions, err := s.questions.ListByEvent(ctx, ev.ID)
	if err != nil {
		return nil, err
	}
	for _, q := range questions {
		req.Questions = append(req.Questions, Question{ID: q.ID, Label: q.Label, Type: q.Type, Options: q.Options, PerPerson: q.PerPerson && ev.NamedGuestsEnabled})
	}
	plain, err := Builtin{}.Read(ctx, req)
	if err != nil {
		return nil, err
	}
	// What nobody will see as a suggestion, or somebody else may have written, is
	// nothing for a model. Nor is a text that it would refuse.
	if s.model == nil || !ev.EmailReplies || r.silent() || slices.Contains(r.Reasons, ReasonSender) || len(req.Text) > maxModelText || s.modelRests() {
		return plain, nil
	}
	address, err := s.store.secretOf(ctx, guest.ID)
	if err != nil {
		return nil, err
	}
	if address == nil || address.ToldModel != s.model.Label() {
		return plain, nil
	}
	reading, err = s.model.Read(ctx, req)
	if ctx.Err() != nil {
		return nil, ctx.Err() // the server stops; the reply is read after the next start
	}
	s.modelDid(err)
	if err != nil {
		s.logger.Warn().Err(err).Str("reply_id", r.ID).Msg("replies: the language model gave no usable answer, used the built-in reader")
		return plain, nil
	}
	reading.check(plain, req.Text)
	return reading, nil
}

func (s *Service) modelRests() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.restUntil)
}

func (s *Service) modelDid(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.failures = 0
		return
	}
	if s.failures++; s.failures >= modelFailures {
		s.failures = 0
		s.restUntil = time.Now().Add(modelRest)
	}
}

// unanswered returns the labels of the required questions that the guest has not
// answered.
func (s *Service) unanswered(ctx context.Context, guest *rsvp.Attendee, ev *event.Event) ([]string, error) {
	questions, err := s.questions.ListByEvent(ctx, ev.ID)
	if err != nil {
		return nil, err
	}
	answers, err := s.questions.GetAnswersForAttendee(ctx, guest.ID)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, q := range questions {
		if q.Required && !slices.ContainsFunc(answers, func(a *question.Answer) bool { return a.QuestionID == q.ID && a.Answer != "" && a.Answer != "[]" }) {
			missing = append(missing, q.Label)
		}
	}
	return missing, nil
}

var errChanged = errcode.Validationf("this RSVP was changed in the meantime: reload the page and look at it again")

// Accept enters the form that the host accepted, for the open replies of a guest
// up to the given one. mails are the ones that the host saw, and seen is the
// version of the RSVP. It returns the RSVP as it is now.
func (s *Service) Accept(ctx context.Context, eventID, replyID string, mails []string, form Form, seen time.Time) (*rsvp.Attendee, error) {
	open, guest, ev, err := s.openUpTo(ctx, eventID, replyID, mails)
	if err != nil {
		return nil, err
	}
	if !guest.UpdatedAt.Equal(seen) {
		return nil, errChanged
	}
	req, err := form.request(ev)
	if err != nil {
		return nil, err
	}
	missing, err := s.unanswered(ctx, guest, ev)
	if err != nil {
		return nil, err
	}
	last := open[len(open)-1]
	suggested := look(ev, guest, open, false)
	a, err := s.rsvps.UpdateByTokenWith(ctx, guest.RSVPToken, req, rsvp.UpdateOptions{ByHost: true, Only: guest, Also: func(a *rsvp.Attendee) (database.TxFunc, error) {
		work := []database.TxFunc{decide(StatusOpen, StatusAccepted, summary(ev, a), open...)}
		if last.IsAnswer {
			work = append(work, score(suggested.reading.scoredAs(), suggested.form.compare(&form)))
		}
		if a.Email != nil && *a.Email != "" {
			if len(form.Answers) > 0 {
				missing = nil
			}
			mail, err := s.confirmation(ev, a, last, missing)
			if err != nil {
				return nil, err
			}
			work = append(work, s.notify.Queued(mail))
		}
		return inOrder(work), nil
	}})
	return a, hostError(err)
}

// inOrder makes one piece of work of several.
func inOrder(work []database.TxFunc) database.TxFunc {
	return func(ctx context.Context, tx database.Tx) error {
		for _, fn := range work {
			if err := fn(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	}
}

// scoredAs names the reader in the counts. Which model it was does not matter
// there.
func (r *Reading) scoredAs() string {
	if r.Model != "" {
		return "model"
	}
	return "built-in"
}

// Dismiss closes the open replies of a guest up to the given one and changes
// nothing else.
func (s *Service) Dismiss(ctx context.Context, eventID, replyID string, mails []string) error {
	open, guest, ev, err := s.openUpTo(ctx, eventID, replyID, mails)
	if err != nil {
		return err
	}
	work := []database.TxFunc{decide(StatusOpen, StatusDismissed, "", open...)}
	if v := look(ev, guest, open, false); v.form != nil && v.form.RSVPStatus != "" {
		work = append(work, score(v.reading.scoredAs(), scoreDismissed))
	}
	return hostError(database.InTx(ctx, s.store.db, work...))
}

func hostError(err error) error {
	if errors.Is(err, errDecided) {
		return errcode.Validationf("this answer was dealt with already: reload the page")
	}
	if errors.Is(err, rsvp.ErrChanged) {
		return errChanged
	}
	return err
}

// openUpTo returns the open replies of the guest who wrote a reply. The reply
// must be the last one, and the host must have seen all of them. The time of a
// mail is no proof of that: its sender can write any date.
func (s *Service) openUpTo(ctx context.Context, eventID, replyID string, seen []string) ([]*Reply, *rsvp.Attendee, *event.Event, error) {
	found, err := s.store.list(ctx, `id = ? AND event_id = ?`, replyID, eventID)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(found) == 0 {
		return nil, nil, nil, errNotFound
	}
	if found[0].Status != StatusOpen {
		return nil, nil, nil, hostError(errDecided)
	}
	open, err := s.store.openOf(ctx, found[0].AttendeeID)
	if err != nil {
		return nil, nil, nil, err
	}
	unseen := func(r *Reply) bool { return !slices.Contains(seen, r.ID) }
	if len(open) == 0 || open[len(open)-1].ID != replyID || slices.ContainsFunc(open, unseen) {
		return nil, nil, nil, errcode.Validationf("the guest wrote again in the meantime: reload the page")
	}
	guest, err := s.rsvps.GetByID(ctx, found[0].AttendeeID)
	if err != nil {
		return nil, nil, nil, err
	}
	if guest == nil {
		return nil, nil, nil, errNotFound
	}
	ev, err := s.events.GetByID(ctx, eventID)
	return open, guest, ev, err
}

var errNotFound = errors.New("reply not found")

// EraseOld empties the replies that were dealt with some days ago. It runs also
// while this server receives no replies.
func (s *Service) EraseOld(ctx context.Context) error {
	n, err := s.store.Erase(ctx, time.Now().AddDate(0, 0, -s.opts.KeepDays))
	if n > 0 {
		s.logger.Info().Int64("count", n).Msg("erased the text of old replies")
	}
	return err
}
