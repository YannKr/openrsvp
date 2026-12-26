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

// OpenCard has the open replies of one guest and what they suggest.
type OpenCard struct {
	ID       string         `json:"id"` // of the last reply
	Attendee *rsvp.Attendee `json:"attendee"`
	Mails    []MailText     `json:"mails"` // oldest first
	Reasons  []Reason       `json:"reasons"`
	// Clear means that the suggestion is whole and nothing asks for a closer look.
	Clear bool   `json:"clear"`
	Model string `json:"model,omitempty"`
	// Suggestion is nil for a message that answers something else than an
	// invitation, or whose suggestion would not fit any more.
	Suggestion *Form `json:"suggestion"`
}

// MailText is what a guest wrote.
type MailText struct {
	ID      string    `json:"id"`
	Subject string    `json:"subject,omitempty"` // only when the guest changed it
	Text    string    `json:"text"`
	Quoted  string    `json:"quoted,omitempty"`
	Sender  string    `json:"sender,omitempty"` // only when it is another address
	SentAt  time.Time `json:"sentAt"`
}

// DoneItem is a reply that was dealt with.
type DoneItem struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Status  string    `json:"status"`
	Entered string    `json:"entered,omitempty"`
	Mail    MailText  `json:"mail"`
	DoneAt  time.Time `json:"doneAt"`
}

func (r *Reply) mailText() MailText {
	return MailText{ID: r.ID, Subject: r.Subject, Text: r.Body, Quoted: r.Quoted, Sender: r.Sender, SentAt: r.SentAt}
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

	view := &Overview{Enabled: s.Receives(), KeepDays: s.opts.KeepDays, Open: []*OpenCard{}, Done: []*DoneItem{}}
	open := map[string][]*Reply{}
	var order []string
	for _, r := range replies {
		guest := byID[r.AttendeeID]
		switch {
		case guest == nil: // removed a moment ago
		case r.Status == StatusOpen:
			if open[guest.ID] == nil {
				order = append(order, guest.ID)
			}
			open[guest.ID] = append(open[guest.ID], r)
		case r.ErasedAt == nil:
			item := &DoneItem{ID: r.ID, Name: guest.Name, Status: r.Status, Entered: r.Entered, Mail: r.mailText()}
			if r.DecidedAt != nil {
				item.DoneAt = *r.DecidedAt
			}
			view.Done = append(view.Done, item)
		}
	}
	for _, id := range order {
		mails, guest := open[id], byID[id]
		v := look(ev, guest, mails, s.noMail(ctx, guest))
		card := &OpenCard{ID: mails[len(mails)-1].ID, Attendee: guest, Reasons: v.reasons, Clear: v.clear, Model: v.reading.Model, Suggestion: v.form}
		if card.Reasons == nil {
			card.Reasons = []Reason{}
		}
		for _, r := range mails {
			card.Mails = append(card.Mails, r.mailText())
		}
		view.Open = append(view.Open, card)
	}
	// What was done last comes first.
	slices.SortStableFunc(view.Done, func(a, b *DoneItem) int { return b.DoneAt.Compare(a.DoneAt) })
	view.Done = view.Done[:min(len(view.Done), maxDone)]
	return view, nil
}
