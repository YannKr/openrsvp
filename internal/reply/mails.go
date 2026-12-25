package reply

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/templates"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// answerNote is the line in an invitation or a reminder that says how to answer
// it, and who reads the answer.
func (s *Service) answerNote(token string) string {
	text := "You can also just answer this email in your own words, such as “Yes, there will be 3 of us”.\n"
	switch label := s.ModelLabel(); label {
	case "":
		text += "The host reads your answer. A program on this site prepares it."
	case localModel:
		text += "The host reads your answer. An AI language model that runs on this site’s own server prepares it."
	default:
		text += "The host reads your answer. Before that, it is sent to an AI language model at " + label + ", which prepares it. If you do not want that, use the link above."
	}
	return text + s.codeNote(token)
}

// messageNote is the line in every other email.
func (s *Service) messageNote(token string) string {
	return "You can answer this email. The host gets your message. To change your RSVP, use the link above." + s.codeNote(token)
}

func (s *Service) codeNote(token string) string {
	if s.address.tagged {
		return ""
	}
	return "\nPlease leave this in your answer: " + codeFor(token)
}

// summary describes an RSVP in one line, such as "Attending, 3 people".
func summary(ev *event.Event, a *rsvp.Attendee) string {
	status := statusLabel(a.RSVPStatus)
	if a.RSVPStatus == "declined" {
		return status
	}
	return status + ", " + partyLabel(ev, a)
}

func statusLabel(status string) string {
	switch status {
	case "attending":
		return "Attending"
	case "maybe":
		return "Maybe"
	case "declined":
		return "Can't make it"
	case "waitlisted":
		return "On the waitlist"
	}
	return "No answer yet"
}

func partyLabel(ev *event.Event, a *rsvp.Attendee) string {
	if ev.ChildCountEnabled {
		return a.PartyLabel()
	}
	if a.PlusOnes == 0 {
		return "1 person"
	}
	return fmt.Sprintf("%d people", 1+a.PlusOnes)
}

// threadID is a Message-ID that is safe to repeat in a header.
var threadID = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_{|}~@:-]{3,300}$`)

func (r *Reply) thread() string {
	if threadID.MatchString(r.MessageID) {
		return r.MessageID
	}
	return ""
}

// confirmation tells the guest what was entered, with the link to change it. It
// goes to the address on the guest list and never to the one that a mail came
// from.
func (s *Service) confirmation(ev *event.Event, a *rsvp.Attendee, r *Reply, missing []string) (*notification.Outgoing, error) {
	note := templates.ReplyNote{
		Title:  "Your answer for " + ev.Title,
		Intro:  "Thank you for your email. This is what the host entered for you:",
		Rows:   []templates.ReplyRow{{Label: "Your RSVP", Value: statusLabel(a.RSVPStatus)}},
		Button: "Change my RSVP",
		URL:    s.opts.BaseURL + "/r/" + a.RSVPToken,
	}
	if a.RSVPStatus != "declined" {
		note.Rows = append(note.Rows, templates.ReplyRow{Label: "Coming", Value: partyLabel(ev, a)})
		if others := a.OthersLabel(nil); others != "" {
			note.Rows = append(note.Rows, templates.ReplyRow{Label: "With you", Value: others})
		}
		if a.DietaryNotes != "" {
			note.Rows = append(note.Rows, templates.ReplyRow{Label: "Diet or allergies", Value: a.DietaryNotes})
		}
		if len(missing) > 0 {
			note.After = append(note.After, "The host also wants to know: "+strings.Join(missing, ", ")+". Please answer on the page of your RSVP.")
		}
	}
	note.After = append(note.After, "Is something wrong, or did you not write to us? Change your RSVP with the button below.")
	html, plain, err := templates.RenderReplyNote(note)
	if err != nil {
		return nil, err
	}
	return &notification.Outgoing{
		Key: "reply-entered:" + r.ID, Kind: notification.KindConfirmation,
		EventID: ev.ID, AttendeeID: a.ID, Channel: notification.ChannelEmail,
		Message: &notification.Message{To: *a.Email, Subject: "Re: Your answer for " + ev.Title, Body: html, Plain: plain, InReplyTo: r.thread(), Automatic: true},
	}, nil
}

// noteMail tells the guest, once, that the host has the message.
func (s *Service) noteMail(ev *event.Event, a *rsvp.Attendee, r *Reply) (*notification.Outgoing, error) {
	html, plain, err := templates.RenderReplyNote(templates.ReplyNote{
		Title:  "Your host has your message",
		Intro:  "Thank you for your email about " + ev.Title + ". The host reads it and enters your answer. You get a confirmation then.",
		After:  []string{"If you want to answer right now, use the button below."},
		Button: "Open my RSVP",
		URL:    s.opts.BaseURL + "/r/" + a.RSVPToken,
	})
	if err != nil {
		return nil, err
	}
	return &notification.Outgoing{
		// The key allows one for each guest, whatever happens.
		Key: "reply-noted:" + a.ID, Kind: notification.KindConfirmation,
		EventID: ev.ID, AttendeeID: a.ID, Channel: notification.ChannelEmail,
		Message: &notification.Message{To: *a.Email, Subject: "Re: Your message about " + ev.Title, Body: html, Plain: plain, InReplyTo: r.thread(), Automatic: true},
	}, nil
}

// hostMail tells the host about a reply that waits for them, with every word of
// the guest. It returns nil when the host has no address.
func (s *Service) hostMail(ctx context.Context, ev *event.Event, a *rsvp.Attendee, r *Reply) (*notification.Outgoing, error) {
	to, err := s.opts.HostEmail(ctx, ev.OrganizerID)
	if err != nil || to == "" {
		return nil, err
	}
	note := templates.ReplyNote{
		Title:  a.Name + " answered by email",
		Intro:  "The answer for " + ev.Title + " waits for you. Nothing is entered yet.",
		Quote:  strings.TrimSpace(r.Subject + "\n" + r.Body),
		Button: "Look at the answer",
		URL:    s.opts.BaseURL + "/events/" + ev.ID + "#replies",
	}
	if !r.IsAnswer {
		note.Title = a.Name + " wrote to you"
		note.Intro = "It is about " + ev.Title + ". It changes nothing about the RSVP."
		note.Button = "Look at the message"
	}
	for _, reason := range r.Reasons {
		switch reason {
		case ReasonHealth:
			note.After = append(note.After, "It may mention an allergy, an illness or a medicine. Please read it in full, also the text below the answer, which you see on the event page.")
		case ReasonSender:
			note.After = append(note.After, "It came from "+r.Sender+", which is not the address on your guest list.")
		case ReasonCut:
			note.After = append(note.After, "A part of the email is missing here. The whole email is in the mailbox of this site.")
		case ReasonFiles:
			note.After = append(note.After, "The email has pictures or files. They were not opened. You find them in the mailbox of this site.")
		case ReasonUnread:
			note.After = append(note.After, "The email has no text that we could read. Look for it in the mailbox of this site.")
		case ReasonMany:
			note.After = append(note.After, "This guest sent more than 20 emails today. The others are only in the mailbox of this site.")
		}
	}
	html, plain, err := templates.RenderReplyNote(note)
	if err != nil {
		return nil, err
	}
	return &notification.Outgoing{
		Key: "reply-waits:" + r.ID, Kind: notification.KindOrganizer,
		EventID: ev.ID, AttendeeID: a.ID, Channel: notification.ChannelEmail,
		Message: &notification.Message{
			To:      to,
			Subject: note.Title + " — " + ev.Title + " (" + templates.FormatEventDate(ev.EventDate, ev.Timezone, "Jan 2") + ")",
			Body:    html, Plain: plain, Automatic: true,
		},
	}, nil
}
