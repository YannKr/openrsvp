package reply

import (
	"context"
	"slices"
	"time"

	"github.com/yannkr/openrsvp/internal/rsvp"
)

// maxDone is how many of the replies that were dealt with the host sees.
const maxDone = 100

// Overview is what the host sees of the replies to an event.
type Overview struct {
	Enabled  bool         `json:"enabled"`  // this server receives answers by email
	Model    string       `json:"model"`    // where a language model reads them, or ""
	KeepDays int          `json:"keepDays"` // how long the text stays after it was dealt with
	Mailbox  MailboxState `json:"mailbox"`
	Open     []*OpenCard  `json:"open"`
	Done     []*DoneItem  `json:"done"`
}

// MailboxState says whether the mailbox can be read.
type MailboxState struct {
	CheckedAt *time.Time `json:"checkedAt,omitempty"` // when it was read last
	Failing   bool       `json:"failing"`
}

// OpenCard has the open replies of one guest and the form that they suggest.
type OpenCard struct {
	ID         string         `json:"id"` // of the last reply
	Attendee   *rsvp.Attendee `json:"attendee"`
	Mails      []MailText     `json:"mails"` // oldest first
	Reasons    []Reason       `json:"reasons"`
	Problem    string         `json:"problem,omitempty"`
	Asked      Ask            `json:"asked,omitempty"` // what we asked the guest back
	Health     bool           `json:"health"`
	Status     string         `json:"status"` // as understood; empty when not clear
	Model      string         `json:"model,omitempty"`
	Suggestion *Form          `json:"suggestion"`
}

// MailText is what a guest wrote.
type MailText struct {
	Text       string    `json:"text"`
	Quoted     string    `json:"quoted,omitempty"`
	Sender     string    `json:"sender,omitempty"` // only when it is another address
	ReceivedAt time.Time `json:"receivedAt"`
}

// DoneItem is a reply that was dealt with.
type DoneItem struct {
	ID         string     `json:"id"`
	AttendeeID string     `json:"attendeeId"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	Entered    string     `json:"entered,omitempty"`
	Text       string     `json:"text,omitempty"`
	Quoted     string     `json:"quoted,omitempty"`
	Model      string     `json:"model,omitempty"`
	ReceivedAt time.Time  `json:"receivedAt"`
	DecidedAt  *time.Time `json:"decidedAt,omitempty"`
}

// Overview returns the replies to an event, for the host.
func (s *Service) Overview(ctx context.Context, eventID string) (*Overview, error) {
	ev, err := s.events.GetByID(ctx, eventID)
	if err != nil {
		return nil, err
	}
	replies, err := s.store.byEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	guests, err := s.rsvps.ListByEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*rsvp.Attendee, len(guests))
	for _, g := range guests {
		byID[g.ID] = g
	}

	view := &Overview{Enabled: true, Model: s.ModelLabel(), KeepDays: s.opts.KeepDays, Open: []*OpenCard{}, Done: []*DoneItem{}}
	cards := map[string]*OpenCard{}
	readings := map[string]*Reading{}
	for _, r := range replies {
		guest := byID[r.AttendeeID]
		if guest == nil {
			continue // removed a moment ago
		}
		if r.Status != StatusOpen {
			if r.ErasedAt != nil {
				continue
			}
			item := &DoneItem{ID: r.ID, AttendeeID: r.AttendeeID, Name: guest.Name, Status: r.Status, Entered: r.Entered,
				Text: r.Body, Quoted: r.Quoted, ReceivedAt: r.ReceivedAt, DecidedAt: r.DecidedAt}
			if r.Reading != nil {
				item.Model = r.Reading.Model
			}
			view.Done = append(view.Done, item)
			continue
		}
		card := cards[guest.ID]
		if card == nil {
			card = &OpenCard{Attendee: guest, Reasons: []Reason{}}
			cards[guest.ID] = card
			view.Open = append(view.Open, card)
		}
		card.ID = r.ID
		card.Mails = append(card.Mails, MailText{Text: r.Body, Quoted: r.Quoted, Sender: r.Sender, ReceivedAt: r.ReceivedAt})
		for _, reason := range r.Reasons {
			if !slices.Contains(card.Reasons, reason) {
				card.Reasons = append(card.Reasons, reason)
			}
		}
		card.Problem = r.Problem
		if r.waitsForGuest() {
			card.Asked = AskCount
			if slices.Contains(r.Reasons, ReasonStatus) {
				card.Asked = AskComing
			}
		} else {
			card.Asked = AskNothing
		}
		if r.Reading != nil {
			readings[guest.ID] = combine(readings[guest.ID], r.Reading)
			if r.Reading.Model != "" {
				card.Model = r.Reading.Model
			}
		}
	}
	for id, card := range cards {
		reading := readings[id]
		if reading == nil {
			reading = &Reading{}
		}
		card.Health = reading.Health
		card.Status = reading.Status
		card.Suggestion = fill(ev, card.Attendee, reading)
	}
	// What waits longest comes first, and what was done last.
	slices.Reverse(view.Done)
	view.Done = view.Done[:min(len(view.Done), maxDone)]
	return view, nil
}
