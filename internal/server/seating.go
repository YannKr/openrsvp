package server

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/yannkr/openrsvp/internal/rsvp"
	"github.com/yannkr/openrsvp/internal/seating"
)

// seatingGuests lists the people of an event for its seating plan: each person
// of each party with their answers. What a party answered as a whole is with the
// guest who replied.
func seatingGuests(ctx context.Context, rsvps *rsvp.Service, eventID string) ([]seating.Guest, []seating.Question, error) {
	attendees, data, err := rsvps.ListWithAnswers(ctx, eventID)
	if err != nil {
		return nil, nil, err
	}
	ev, err := rsvps.GetEventByID(ctx, eventID)
	if err != nil {
		return nil, nil, err
	}
	questions := []seating.Question{}
	if data != nil {
		for i, id := range data.QuestionIDs {
			// Unless the event asks for names, the guest who replies answers once
			// for all, apart from parties whose people the host named.
			perPerson := data.PerPerson[i] && (ev.NamedGuestsEnabled || slices.ContainsFunc(attendees, func(a *rsvp.Attendee) bool {
				return slices.ContainsFunc(a.People, func(p rsvp.Person) bool { return p.Answers[id] != "" })
			}))
			questions = append(questions, seating.Question{ID: id, Label: data.Labels[i], PerPerson: perPerson})
		}
	}
	guests := []seating.Guest{}
	for _, a := range attendees {
		for i, p := range a.Everyone() {
			answers := p.Answers
			if i == 0 {
				answers = a.Answers
			}
			g := seating.Guest{
				ID: p.ID, Name: p.Name, Party: a.ID, PartyName: a.Name, Replied: i == 0, Child: p.Child,
				DietaryNotes: p.DietaryNotes, Status: a.RSVPStatus,
			}
			for _, q := range questions {
				if text := answerText(answers[q.ID]); text != "" {
					if g.Answers == nil {
						g.Answers = map[string]string{}
					}
					g.Answers[q.ID] = text
				}
			}
			guests = append(guests, g)
		}
	}
	return guests, questions, nil
}

// answerText returns an answer for people to read. Several ticked options are
// stored as a JSON list.
func answerText(answer string) string {
	var ticked []string
	if strings.HasPrefix(answer, "[") && json.Unmarshal([]byte(answer), &ticked) == nil {
		return strings.Join(ticked, ", ")
	}
	return answer
}
