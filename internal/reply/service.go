// Package reply lets guests answer an email in their own words.
//
// A mail comes in through the mailbox (mailbox.go) and belongs to the guest whose
// secret address it was sent to. A reader (builtin.go or llm.go) suggests a
// filled-in RSVP form. The rules in this file decide whether the suggestion is
// entered or shown to the host, and no reader can change them.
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
	maxQuoted = 8_000  // and of the earlier mails below it

	// Limits for one guest in a day. They stop two programs that answer each
	// other, and somebody who floods the host.
	maxRepliesADay  = 20
	maxMailsADay    = 5 // to the guest
	maxHostMailsDay = 8 // to the host, about this guest

	// After some failures in a row the model gets a rest.
	modelFailures = 3
	modelRest     = 5 * time.Minute
)

// Service receives the replies of guests and deals with them.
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
	Address *Address
	Model   *Model // nil means the built-in reader alone
	BaseURL string
	KeepDays      int
	// HostEmail returns the address of the owner of an event, or "".
	HostEmail func(ctx context.Context, organizerID string) (string, error)
	// Suppressed reports whether an address wants no email.
	Suppressed func(ctx context.Context, email, eventID string) bool
}

// NewService creates a new Service.
func NewService(store *Store, events *event.Service, rsvps *rsvp.Service, questions *question.Service, notify *notification.Service, opts Options, logger zerolog.Logger) *Service {
	return &Service{
		store: store, events: events, rsvps: rsvps, questions: questions, notify: notify,
		address: opts.Address, model: opts.Model, opts: opts, logger: logger,
	}
}

// ModelLabel says where the language model runs, or "" without one.
func (s *Service) ModelLabel() string {
	if s.model == nil {
		return ""
	}
	return s.model.Label()
}

// KeepDays is how many days the text of a reply is kept after it was dealt with.
func (s *Service) KeepDays() int { return s.opts.KeepDays }

// AddressFor implements notification.ReplyAddressFunc.
func (s *Service) AddressFor(ctx context.Context, eventID, attendeeID string) (notification.ReplyAddress, error) {
	var none notification.ReplyAddress
	ev, err := s.events.GetByID(ctx, eventID)
	if err != nil {
		return none, err
	}
	if ev.EmailReplies == event.RepliesOff || !takesAnswers(ev) {
		return none, nil
	}
	token, err := s.store.tell(ctx, attendeeID, s.ModelLabel())
	if err != nil {
		return none, err
	}
	return notification.ReplyAddress{Address: s.address.For(token), Note: s.note(token)}, nil
}

// takesAnswers reports whether a guest can still answer.
func takesAnswers(ev *event.Event) bool {
	end := ev.EventDate
	if ev.EndDate != nil {
		end = *ev.EndDate
	}
	return ev.Status == "published" && time.Now().Before(end) && (ev.RSVPDeadline == nil || time.Now().Before(*ev.RSVPDeadline))
}

// Receive takes one mail. An error means that it could not be stored and has to
// come again. Everything that is not the reply of a guest is left alone.
//
// Nothing in here may write a part of a mail to the log.
func (s *Service) Receive(ctx context.Context, raw []byte, cutOff bool) (stored bool, err error) {
	m, err := parseMail(raw)
	if err != nil {
		s.logger.Warn().Err(err).Msg("replies: left a mail alone that cannot be read")
		return false, nil
	}
	// Our own emails say that a program sent them, so they never come back in.
	if m.Robot || m.From == "" {
		return false, nil
	}
	guest, ambiguous, err := s.guestOf(ctx, m, raw)
	if err != nil || guest == nil {
		return false, err
	}
	received, _, err := s.store.today(ctx, guest.ID)
	if err != nil {
		return false, err
	}
	if received >= maxRepliesADay {
		s.logger.Warn().Str("attendee_id", guest.ID).Msg("replies: too many mails from one guest today, left one alone")
		return false, nil
	}
	ev, err := s.events.GetByID(ctx, guest.EventID)
	if err != nil {
		return false, err
	}

	m.Text = strings.TrimSpace(codeInText.ReplaceAllString(m.Text, ""))
	r := &Reply{
		EventID: guest.EventID, AttendeeID: guest.ID, MessageID: m.MessageID, MessageKey: messageKey(m, raw),
		Body: m.Text, Quoted: m.Quoted, ReceivedAt: time.Now(),
	}
	// People also change the subject.
	if subject := m.PlainSubject(); subject != "" && !strings.Contains(fold(subject), fold(ev.Title)) {
		r.Body = strings.TrimSpace(subject + "\n" + r.Body)
	}
	if guest.Email == nil || !strings.EqualFold(m.From, *guest.Email) {
		r.Sender = truncate(m.From, 254)
		r.because(ReasonSender)
	}
	for reason, applies := range map[Reason]bool{
		ReasonSpoofed: m.Spoofed, ReasonList: m.List, ReasonRobot: m.MaybeRobot, ReasonForwarded: m.Forwarded,
		ReasonFiles: m.Attachments > 0, ReasonCut: cutOff && m.Attachments == 0 || len(r.Body) > maxBody || ambiguous,
		ReasonEmpty: r.Body == "",
	} {
		if applies {
			r.because(reason)
		}
	}
	slices.Sort(r.Reasons)
	r.Body, r.Quoted = truncate(r.Body, maxBody), truncate(r.Quoted, maxQuoted)
	return s.store.add(ctx, r)
}

// guestOf finds the guest that a mail belongs to, by the secret address that it
// was sent to or by the email that it answers. Who sent it and what the subject
// says does not count: anybody can write that.
func (s *Service) guestOf(ctx context.Context, m *Mail, raw []byte) (guest *rsvp.Attendee, ambiguous bool, err error) {
	var ids []string
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	byToken := func(token string) error {
		a, err := s.store.secretByToken(ctx, token)
		if err == nil && a != nil {
			add(a.AttendeeID)
		}
		return err
	}
	for _, to := range m.Recipients {
		if token := s.address.Token(to); token != "" {
			if err := byToken(token); err != nil {
				return nil, false, err
			}
		}
	}
	if len(ids) == 0 {
		for _, ref := range m.Refs[:min(len(m.Refs), 10)] {
			id, err := s.store.guestOfMail(ctx, ref)
			if err != nil {
				return nil, false, err
			}
			if add(id); id != "" {
				break
			}
		}
	}
	if len(ids) == 0 && !s.address.tagged {
		for _, code := range codeInText.FindAllStringSubmatch(m.Quoted+"\n"+m.Text, 5) {
			if err := byToken(code[1]); err != nil {
				return nil, false, err
			}
		}
	}
	// A mail to two guests at once: it belongs to the one who sent it.
	for i, id := range ids {
		a, err := s.rsvps.GetByID(ctx, id)
		if err != nil {
			return nil, false, err
		}
		if a == nil {
			continue
		}
		if guest == nil || a.Email != nil && strings.EqualFold(*a.Email, m.From) {
			guest = a
		}
		ambiguous = i > 0
	}
	return guest, ambiguous, nil
}

func messageKey(m *Mail, raw []byte) string {
	h := sha256.New()
	if m.MessageID != "" {
		h.Write([]byte("id\n" + m.MessageID))
	} else {
		h.Write([]byte("text\n" + m.From + "\n" + m.Subject + "\n" + m.Text + "\n" + m.Quoted))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// Process deals with the replies that were stored and not read yet.
func (s *Service) Process(ctx context.Context) error {
	replies, err := s.store.unread(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, r := range replies {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.processOne(ctx, r); err != nil && !errors.Is(err, errDecided) {
			failed = errors.Join(failed, fmt.Errorf("reply %s: %w", r.ID, err))
		}
	}
	return failed
}

// processOne reads a reply and enters it, asks the guest back, or leaves it to
// the host.
func (s *Service) processOne(ctx context.Context, r *Reply) (err error) {
	defer func() {
		if p := recover(); p != nil {
			// The host can still read it.
			s.logger.Error().Str("reply_id", r.ID).Str("type", fmt.Sprintf("%T", p)).Msg("replies: recovered from panic")
			r.because(ReasonUnread)
			err = database.InTx(ctx, s.store.db, decide(StatusNew, StatusOpen, false, "", r))
		}
	}()

	guest, err := s.rsvps.GetByID(ctx, r.AttendeeID)
	if err != nil || guest == nil {
		return err
	}
	ev, err := s.events.GetByID(ctx, r.EventID)
	if err != nil {
		return err
	}
	address, err := s.store.secretOf(ctx, guest.ID)
	if err != nil {
		return err
	}
	open, err := s.store.openOf(ctx, guest.ID)
	if err != nil {
		return err
	}

	// Earlier replies that only wait for the answer to our question belong to this
	// one. Any other keeps it from being entered.
	var before *Reading
	asked := AskNothing
	for _, o := range open {
		if !o.waitsForGuest() {
			r.because(ReasonEarlier)
			continue
		}
		before = combine(before, o.Reading)
		if address != nil {
			asked = address.Asked
		}
	}
	if r.Reading, err = s.read(ctx, r, guest, ev, address, asked); err != nil {
		return err
	}
	r.Reading = combine(before, r.Reading)
	if err := s.judge(ctx, r, guest, ev); err != nil {
		return err
	}

	if len(r.Reasons) == 0 {
		err := s.settle(ctx, r, guest, ev, open)
		if err == nil || !errcode.IsValidation(err) {
			return err
		}
		r.Problem = err.Error()
		r.because(ReasonRefused)
	}
	return s.leaveToHost(ctx, r, guest, ev, address)
}

// waitsForGuest reports whether a reply is open only because the guest was asked
// back.
func (r *Reply) waitsForGuest() bool {
	return r.Status == StatusOpen && r.MailedAt != nil && r.Reading != nil && onlyMissing(r.Reasons)
}

// onlyMissing reports whether nothing is wrong but that something is missing that
// the guest can tell.
func onlyMissing(reasons []Reason) bool {
	missing := false
	for _, reason := range reasons {
		switch reason {
		case ReasonStatus, ReasonCount:
			missing = true
		case ReasonMode:
		default:
			return false
		}
	}
	return missing
}

// read asks the model, if there is one that the guest was told about, and else
// the built-in reader.
func (s *Service) read(ctx context.Context, r *Reply, guest *rsvp.Attendee, ev *event.Event, address *secret, asked Ask) (*Reading, error) {
	req := Request{Text: r.Body, GuestName: guest.Name, Asked: asked}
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
	// Without words there is nothing to ask a model about.
	if s.model == nil || address == nil || address.ToldModel != s.model.Label() || strings.TrimSpace(r.Body) == "" || s.modelRests() {
		return plain, nil
	}
	reading, err := s.model.Read(ctx, req)
	if ctx.Err() != nil {
		return nil, ctx.Err() // the server stops; the reply is read after the next start
	}
	s.modelDid(err)
	if err != nil {
		s.logger.Warn().Err(err).Str("reply_id", r.ID).Msg("replies: the language model gave no usable answer, used the built-in reader")
		return plain, nil
	}
	reading.check(plain)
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

// judge collects every reason to show a reply to the host. A reply without one is
// entered.
func (s *Service) judge(ctx context.Context, r *Reply, guest *rsvp.Attendee, ev *event.Event) error {
	reading := r.Reading
	size := 1 + guest.PlusOnes
	// "We" are as many as the host or the guest said before.
	if reading.We && reading.Total == 0 && size > 1 {
		reading.Unclear = slices.DeleteFunc(reading.Unclear, func(have Reason) bool { return have == ReasonCount })
		reading.Clear = len(reading.Unclear) == 0
	}
	r.because(reading.Unclear...)
	comes := reading.Status == "attending" || reading.Status == "maybe"
	if reading.Status == "" {
		r.because(ReasonStatus)
	}
	if comes && reading.Total == 0 && !reading.We && size > 1 && guest.RSVPStatus == "pending" {
		r.because(ReasonCount) // two are invited and one says yes
	}
	if comes && ev.ChildCountEnabled && reading.Total > 1 && reading.Total != size && reading.Children == nil {
		r.because(ReasonCount)
	}

	if mentionsHealth(r.Body) {
		reading.Health = true
	}
	// An answer can stand between the lines of the earlier mail. The lines that
	// the host wrote do not count.
	if r.Quoted != "" && !reading.Health {
		known, err := s.hostTexts(ctx, ev)
		if err != nil {
			return err
		}
		if mentionsHealth(without(r.Quoted, known)) {
			reading.Health = true
		}
	}
	if reading.Health {
		r.because(ReasonHealth)
	}

	if comes || reading.Status == "declined" {
		described := 0
		for _, p := range guest.People[min(1, len(guest.People)):] {
			if describes(p) {
				described++
			}
		}
		if described > 0 && (reading.Status == "declined" || reading.Total > 0 && reading.Total < size) {
			r.because(ReasonLess)
		}
	}
	// Only the status and the numbers are entered without the host.
	if len(reading.People) > 0 {
		r.because(ReasonNames)
	}
	if reading.Diet != "" || len(reading.Answers) > 0 {
		r.because(ReasonMore)
	}
	if ev.EmailReplies != event.RepliesAuto {
		r.because(ReasonMode)
	}
	if ev.Status != "published" || !takesAnswers(ev) {
		r.because(ReasonEvent)
	}
	if guest.Email == nil || s.opts.Suppressed(ctx, *guest.Email, ev.ID) {
		r.because(ReasonNoMail)
	}
	_, mailed, err := s.store.today(ctx, guest.ID)
	if err != nil {
		return err
	}
	if mailed >= maxMailsADay {
		r.because(ReasonMany)
	}
	return nil
}

// settle enters a reply without the host. The confirmation to the guest is
// stored in the same transaction, so there is never one without the other.
func (s *Service) settle(ctx context.Context, r *Reply, guest *rsvp.Attendee, ev *event.Event, open []*Reply) error {
	req := rsvp.UpdateRSVPRequest{RSVPStatus: &r.Reading.Status}
	if r.Reading.Status != "declined" && r.Reading.Total > 0 && r.Reading.Total != 1+guest.PlusOnes {
		plusOnes := r.Reading.Total - 1
		req.PlusOnes = &plusOnes
	}
	if ev.ChildCountEnabled && r.Reading.Children != nil {
		req.Children = r.Reading.Children
	}
	missing, err := s.unanswered(ctx, guest, ev)
	if err != nil {
		return err
	}
	_, err = s.rsvps.UpdateByTokenWith(ctx, guest.RSVPToken, req, rsvp.UpdateOptions{Also: func(a *rsvp.Attendee) (database.TxFunc, error) {
		mail, err := s.confirmation(ev, a, r, missing, false)
		if err != nil {
			return nil, err
		}
		entered := summary(ev, a)
		return func(ctx context.Context, tx database.Tx) error {
			if err := decide(StatusNew, StatusSettled, true, entered, r)(ctx, tx); err != nil {
				return err
			}
			if err := decide(StatusOpen, StatusSettled, false, entered, open...)(ctx, tx); err != nil {
				return err
			}
			return s.notify.EnqueueTx(ctx, tx, mail)
		}, nil
	}})
	return err
}

// leaveToHost puts a reply on the host's list. If only one thing is missing and
// the host allows it, the guest is asked, once.
func (s *Service) leaveToHost(ctx context.Context, r *Reply, guest *rsvp.Attendee, ev *event.Event, address *secret) error {
	question := AskNothing
	if ev.ReplyQuestion && address != nil && address.AskedAt == nil && onlyMissing(r.Reasons) {
		question = AskCount
		if slices.Contains(r.Reasons, ReasonStatus) {
			question = AskComing
		}
	}
	received, _, err := s.store.today(ctx, guest.ID)
	if err != nil {
		return err
	}
	var mails []*notification.Outgoing
	if question != AskNothing {
		mail, err := s.questionMail(ev, guest, r, question)
		if err != nil {
			return err
		}
		mails = append(mails, mail)
	}
	if received <= maxHostMailsDay {
		mail, err := s.hostMail(ctx, ev, guest, r, question)
		if err != nil {
			return err
		}
		if mail != nil {
			mails = append(mails, mail)
		}
	}
	work := []database.TxFunc{decide(StatusNew, StatusOpen, question != AskNothing, "", r)}
	if question != AskNothing {
		work = append(work, ask(guest.ID, question))
	}
	return database.InTx(ctx, s.store.db, append(work, s.notify.Queued(mails...))...)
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

// hostTexts returns what the host wrote to the guests, folded.
func (s *Service) hostTexts(ctx context.Context, ev *event.Event) (string, error) {
	texts := []string{ev.Title, ev.Description, ev.Location}
	for _, query := range []string{
		`SELECT subject || ' ' || body FROM messages WHERE event_id = ? AND sender_type = 'organizer'`,
		`SELECT message FROM reminders WHERE event_id = ?`,
	} {
		rows, err := s.store.db.QueryContext(ctx, query, ev.ID)
		if err != nil {
			return "", fmt.Errorf("read the texts of the host: %w", err)
		}
		for rows.Next() {
			var text string
			if err := rows.Scan(&text); err != nil {
				_ = rows.Close()
				return "", err
			}
			texts = append(texts, text)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return "", err
		}
	}
	for i := range texts {
		texts[i] = strings.Join(wordsOf(texts[i]), " ")
	}
	return " " + strings.Join(texts, " \n ") + " ", nil
}

// without returns the lines of a quoted mail that do not stand in known.
func without(quoted, known string) string {
	var rest []string
	for line := range strings.Lines(quoted) {
		if words := strings.Join(wordsOf(line), " "); words != "" && !strings.Contains(known, " "+words+" ") {
			rest = append(rest, line)
		}
	}
	return strings.Join(rest, "")
}

// Accept enters the form that the host accepted, for the open replies of a guest
// up to the given one.
func (s *Service) Accept(ctx context.Context, eventID, replyID string, form Form, seen time.Time) error {
	open, guest, ev, err := s.openUpTo(ctx, eventID, replyID)
	if err != nil {
		return err
	}
	if !seen.IsZero() && !guest.UpdatedAt.Equal(seen) {
		return errcode.Validationf("this RSVP was changed in the meantime: look at it again before you accept")
	}
	if form.RSVPStatus == "" {
		return errcode.Validationf("choose whether the guest is coming")
	}
	missing, err := s.unanswered(ctx, guest, ev)
	if err != nil {
		return err
	}
	last := open[len(open)-1]
	_, err = s.rsvps.UpdateByTokenWith(ctx, guest.RSVPToken, form.request(ev), rsvp.UpdateOptions{ByHost: true, Also: func(a *rsvp.Attendee) (database.TxFunc, error) {
		var mails []*notification.Outgoing
		if a.Email != nil && *a.Email != "" {
			if len(form.Answers) > 0 {
				missing = nil
			}
			mail, err := s.confirmation(ev, a, last, missing, true)
			if err != nil {
				return nil, err
			}
			mails = append(mails, mail)
		}
		done := decide(StatusOpen, StatusAccepted, false, summary(ev, a), open...)
		queued := s.notify.Queued(mails...)
		return func(ctx context.Context, tx database.Tx) error {
			if err := done(ctx, tx); err != nil || queued == nil {
				return err
			}
			return queued(ctx, tx)
		}, nil
	}})
	return hostError(err)
}

// Dismiss closes the open replies of a guest up to the given one and changes
// nothing else.
func (s *Service) Dismiss(ctx context.Context, eventID, replyID string) error {
	open, _, _, err := s.openUpTo(ctx, eventID, replyID)
	if err != nil {
		return err
	}
	return hostError(database.InTx(ctx, s.store.db, decide(StatusOpen, StatusDismissed, false, "", open...)))
}

func hostError(err error) error {
	if errors.Is(err, errDecided) {
		return errcode.Validationf("this reply was dealt with already: reload the page")
	}
	return err
}

// openUpTo returns the open replies of the guest who wrote a reply. The reply
// must be the last one, so that the host has seen all of them.
func (s *Service) openUpTo(ctx context.Context, eventID, replyID string) ([]*Reply, *rsvp.Attendee, *event.Event, error) {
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
	if len(open) == 0 || open[len(open)-1].ID != replyID {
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

// EraseOld empties the replies that were dealt with some days ago.
func (s *Service) EraseOld(ctx context.Context) error {
	n, err := s.store.Erase(ctx, time.Now().AddDate(0, 0, -s.opts.KeepDays))
	if n > 0 {
		s.logger.Info().Int64("count", n).Msg("erased the text of old replies")
	}
	return err
}

