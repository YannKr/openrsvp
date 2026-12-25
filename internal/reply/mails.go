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

// note is the line in each email that says how to answer it, and who reads the
// answer.
func (s *Service) note(token string) string {
	text := "You can also just answer this email in your own words, such as “Yes, there will be 3 of us”.\n"
	switch label := s.ModelLabel(); label {
	case "":
		text += "A program on this site reads your answer, and the host can read it too."
	case localModel:
		text += "An AI language model that runs on this site’s own server reads your answer, and the host can read it too."
	default:
		text += "Your answer is sent to an AI language model at " + label + ", which reads it, and the host can read it too. If you do not want that, use the link above."
	}
	if !s.address.tagged {
		text += "\nPlease leave this in your answer: " + codeFor(token)
	}
	return text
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
func (s *Service) confirmation(ev *event.Event, a *rsvp.Attendee, r *Reply, missing []string, byHost bool) (*notification.Outgoing, error) {
	note := templates.ReplyNote{
		Title:  "Your answer for " + ev.Title,
		Intro:  "Thank you for your email. This is what we understood and entered:",
		Rows:   []templates.ReplyRow{{Label: "Your RSVP", Value: statusLabel(a.RSVPStatus)}},
		Button: "Change my RSVP",
		URL:    s.opts.BaseURL + "/r/" + a.RSVPToken,
	}
	if byHost {
		note.Intro = "Thank you for your email. This is what the host entered for you:"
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

// The questions to a guest, in the languages of the built-in reader. An answer in
// a language that is not known gets English alone.
var asks = map[Ask]map[string]string{
	AskComing: {
		"en": "Are you coming? Please answer with yes, no or maybe.",
		"de": "Kommen Sie? Bitte antworten Sie mit ja, nein oder vielleicht.",
		"fr": "Venez-vous ? Merci de répondre par oui, non ou peut-être.",
		"es": "¿Viene? Responda con sí, no o quizás, por favor.",
		"it": "Viene? Risponda con sì, no o forse, per favore.",
		"pt": "Vem? Responda com sim, não ou talvez, por favor.",
		"nl": "Komt u? Antwoord alstublieft met ja, nee of misschien.",
		"pl": "Czy możemy się Państwa spodziewać? Prosimy o odpowiedź: tak, nie lub może.",
		"sv": "Kommer du? Svara gärna med ja, nej eller kanske.",
		"tr": "Geliyor musunuz? Lütfen evet, hayır veya belki diye yanıtlayın.",
	},
	AskCount: {
		"en": "How many people are coming in all, you included? A number is enough.",
		"de": "Wie viele Personen kommen insgesamt, Sie eingeschlossen? Eine Zahl genügt.",
		"fr": "Combien de personnes viendront en tout, vous compris ? Un chiffre suffit.",
		"es": "¿Cuántas personas vienen en total, usted incluido? Basta con un número.",
		"it": "Quante persone vengono in tutto, Lei compreso? Basta un numero.",
		"pt": "Quantas pessoas vêm no total, incluindo você? Basta um número.",
		"nl": "Met hoeveel personen komt u in totaal, uzelf meegerekend? Een getal is genoeg.",
		"pl": "Ile osób przyjdzie łącznie z Panią/Panem? Wystarczy liczba.",
		"sv": "Hur många kommer ni totalt, du inräknad? En siffra räcker.",
		"tr": "Siz dahil toplam kaç kişi geliyorsunuz? Bir sayı yeterli.",
	},
}

func (s *Service) questionMail(ev *event.Event, a *rsvp.Attendee, r *Reply, question Ask) (*notification.Outgoing, error) {
	text := asks[question]["en"]
	if question == AskCount && ev.ChildCountEnabled {
		text = "How many adults and how many children are coming in all, you included? For example: 2 adults and 1 child."
	} else if own := asks[question][r.Reading.Language]; own != "" && r.Reading.Language != "en" {
		text = own + "\n\n" + text
	}
	html, plain, err := templates.RenderReplyNote(templates.ReplyNote{
		Title:  "One question about " + ev.Title,
		Intro:  "Thank you for your email. One thing was not clear to us:",
		Quote:  text,
		After:  []string{"You can also use the button below."},
		Button: "Fill in my RSVP",
		URL:    s.opts.BaseURL + "/r/" + a.RSVPToken,
	})
	if err != nil {
		return nil, err
	}
	return &notification.Outgoing{
		// The key allows one for each guest, whatever happens.
		Key: "reply-question:" + a.ID, Kind: notification.KindQuestion,
		EventID: ev.ID, AttendeeID: a.ID, Channel: notification.ChannelEmail, Deadline: ev.EventDate,
		Message: &notification.Message{To: *a.Email, Subject: "Re: One question about " + ev.Title, Body: html, Plain: plain, InReplyTo: r.thread(), Automatic: true},
	}, nil
}

// hostMail tells the host about a reply that waits for them, with every word of
// the guest. It returns nil when the host has no address.
func (s *Service) hostMail(ctx context.Context, ev *event.Event, a *rsvp.Attendee, r *Reply, asked Ask) (*notification.Outgoing, error) {
	to, err := s.opts.HostEmail(ctx, ev.OrganizerID)
	if err != nil || to == "" {
		return nil, err
	}
	note := templates.ReplyNote{
		Title:  a.Name + " answered by email",
		Intro:  "The answer for " + ev.Title + " waits for you. Nothing is entered yet.",
		Quote:  r.Body,
		Button: "Look at the answer",
		URL:    s.opts.BaseURL + "/events/" + ev.ID + "#replies",
	}
	if r.Reading != nil && r.Reading.Health {
		note.After = append(note.After, "It may mention an allergy, an illness or a medicine. Please read it in full.")
		if r.Quoted != "" && !mentionsHealth(r.Body) {
			note.After = append(note.After, "The mention can stand in the text below the answer, which you see on the event page.")
		}
	}
	if r.Sender != "" {
		note.After = append(note.After, "It came from "+r.Sender+", which is not the address on your guest list.")
	}
	if r.Body == "" {
		note.After = append(note.After, "The email has no text that we could read. Look for it in the mailbox of this site.")
	}
	if asked != AskNothing {
		note.After = append(note.After, "We asked the guest: “"+asks[asked]["en"]+"”")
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
			Subject: a.Name + " answered by email — " + ev.Title + " (" + templates.FormatEventDate(ev.EventDate, ev.Timezone, "Jan 2") + ")",
			Body:    html, Plain: plain, Automatic: true,
		},
	}, nil
}
