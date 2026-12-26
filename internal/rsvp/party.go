package rsvp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/event"
)

// Person is one of the people in a party. Everything about them is optional.
//
// The first person of a party is the guest who replied. An empty name there
// means the guest's own name; another name is somebody who comes instead, such
// as the child a parent replies for. The diet note and the answers of the first
// person are those of the RSVP itself, so that they are kept in one place only.
type Person struct {
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	Child        bool   `json:"child"`
	DietaryNotes string `json:"dietaryNotes"`
	// Answers to the questions that are asked for each person, by question ID.
	Answers map[string]string `json:"answers,omitempty"`
}

// CheckPersonAnswersFunc checks the answers of several people and returns them
// without those that do not belong to a question for each person. A nil map is
// a person whose answers were not sent. Stored has what is known of each of them,
// nil for somebody new, and required asks for the answers to required questions.
type CheckPersonAnswersFunc func(ctx context.Context, eventID string, people, stored []map[string]string, required bool) ([]map[string]string, error)

// SetCheckPersonAnswers registers the function that validates the answers of
// the other people in a party.
func (s *Service) SetCheckPersonAnswers(fn CheckPersonAnswersFunc) {
	s.checkPersonAnswers = fn
}

// described reports whether anything is known about the person besides whether
// it is a child.
func (p Person) described() bool {
	return p.Name != "" || p.DietaryNotes != "" || len(p.Answers) > 0
}

// settleParty makes the people agree with PlusOnes, which decides how many there
// are, and Children agree with the people. A party that grows gets people
// without a name. One that shrinks loses those first and then the last ones, but
// never the guest who replied.
//
// Everything that stores a party goes through this, so a client that knows only
// the numbers cannot make them differ from the people.
func (a *Attendee) settleParty() {
	if len(a.People) == 0 {
		a.Children = min(a.Children, 1+a.PlusOnes)
		return
	}
	people := slices.Clone(a.People)
	for len(people) > 1+a.PlusOnes {
		last := len(people) - 1
		for i := last; i > 0; i-- {
			if !people[i].described() {
				last = i
				break
			}
		}
		people = slices.Delete(people, last, last+1)
	}
	for len(people) < 1+a.PlusOnes {
		people = append(people, Person{})
	}
	a.People = people
	a.Children = countChildren(people)
}

// setChildren makes the given number of people children. When the people are
// known, it changes as few as possible, those without a name first, and the
// guest who replied only when nobody else is left.
func (a *Attendee) setChildren(children int) {
	a.Children = children
	if len(a.People) > 0 {
		a.People = withChildren(a.People, children)
	}
}

func withChildren(people []Person, children int) []Person {
	people = slices.Clone(people)
	change := func(i int) {
		missing := children - countChildren(people)
		if missing != 0 && people[i].Child == (missing < 0) {
			people[i].Child = !people[i].Child
		}
	}
	for _, described := range []bool{false, true} {
		for i := len(people) - 1; i > 0; i-- {
			if people[i].described() == described {
				change(i)
			}
		}
	}
	change(0)
	return people
}

func countChildren(people []Person) int {
	children := 0
	for _, p := range people {
		if p.Child {
			children++
		}
	}
	return children
}

// numberedID is the ID of somebody in a party of which only the number is known.
// It stays when the guest gives a name later, and so does the place at a table.
func numberedID(attendeeID string, position int) string {
	return fmt.Sprintf("%s:%d", attendeeID, position)
}

// Everyone returns each person of the party, 1 + PlusOnes in all, also when only
// the number is known. The first one has the name and the diet note that stand
// in the RSVP. A person without a name is "Guest of" the one who replied.
func (a *Attendee) Everyone() []Person {
	people := slices.Clone(a.People)
	if len(people) == 0 {
		people = withChildren(make([]Person, 1+a.PlusOnes), a.Children)
		for i := range people {
			people[i].ID = numberedID(a.ID, i)
		}
	}
	if people[0].Name == "" {
		people[0].Name = a.Name
	}
	people[0].DietaryNotes = a.DietaryNotes
	for i := range people {
		if people[i].Name == "" {
			people[i].Name = "Guest of " + a.Name
		}
	}
	return people
}

// OthersLabel describes the people besides the first as text, for example
// "Ben (vegan, Meal: Pasta), Tom (child, no nuts)". It is empty when nobody is
// described. It leaves out the answers when questions is nil.
func (a *Attendee) OthersLabel(questions *ExportQuestionsData) string {
	if !slices.ContainsFunc(a.People, Person.described) {
		return ""
	}
	var labels []string
	for _, p := range a.People[1:] {
		label := p.Name
		if label == "" {
			label = "unnamed"
		}
		var details []string
		if p.Child {
			details = append(details, "child")
		}
		if p.DietaryNotes != "" {
			details = append(details, strings.Join(strings.Fields(p.DietaryNotes), " "))
		}
		if questions != nil {
			for i, id := range questions.QuestionIDs {
				answer := p.Answers[id]
				if questions.Checkboxes[id] {
					var selected []string
					if json.Unmarshal([]byte(answer), &selected) == nil {
						answer = strings.Join(selected, " and ")
					}
				}
				if answer = strings.Join(strings.Fields(answer), " "); answer == "" {
					continue
				}
				question := strings.TrimSpace(questions.Labels[i])
				if !strings.HasSuffix(question, "?") && !strings.HasSuffix(question, ":") {
					question += ":"
				}
				details = append(details, question+" "+answer)
			}
		}
		if len(details) > 0 {
			label += " (" + strings.Join(details, ", ") + ")"
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, ", ")
}

// changeParty applies a change to the party of a: the people in it, or only
// their number and the number of children. Nil means that it was not sent, and
// people decide over the numbers. byHost lets required questions stay open. It
// changes nothing when it returns an error.
func (s *Service) changeParty(ctx context.Context, ev *event.Event, a *Attendee, plusOnes, children *int, people []Person, byHost bool) error {
	changed := *a
	if len(people) > 0 {
		var err error
		if changed.People, err = s.checkPeople(ctx, ev, a, people, byHost); err != nil {
			return err
		}
		changed.PlusOnes = len(people) - 1
		// A party that nobody described is stored as numbers, as ever, unless
		// Everyone would then take somebody else for the child.
		children := countChildren(changed.People)
		if len(a.People) == 0 && !slices.ContainsFunc(changed.People, Person.described) &&
			changed.People[0].Child == (children == len(people)) {
			changed.Children = children
			changed.People = nil
		}
	} else if plusOnes != nil {
		if *plusOnes < 0 {
			return validationErrorf("plusOnes must not be negative")
		}
		if *plusOnes > maxPlusOnes {
			return validationErrorf("plusOnes must be %d or less", maxPlusOnes)
		}
		changed.PlusOnes = *plusOnes
	}
	// Keeps the stored number of children when none is sent, but never more than
	// the new party size, so that the number of adults cannot be negative.
	changed.settleParty()
	if len(people) == 0 && children != nil && ev.ChildCountEnabled {
		if err := validateChildren(*children, changed.PlusOnes); err != nil {
			return err
		}
		changed.setChildren(*children)
	}
	*a = changed
	return nil
}

// checkPeople cleans up the people sent for the party of a, and carries over
// what a client cannot see or did not send.
func (s *Service) checkPeople(ctx context.Context, ev *event.Event, a *Attendee, people []Person, byHost bool) ([]Person, error) {
	if len(people) > 1+maxPlusOnes {
		return nil, validationErrorf("a party can have at most %d people", 1+maxPlusOnes)
	}
	stored := make(map[string]Person, len(a.People))
	for _, p := range a.People {
		if p.ID != "" { // settleParty adds people without one.
			stored[p.ID] = p
		}
	}

	// In a party that is only a number, the people differ in who is a child.
	var numbered []Person
	if len(a.People) == 0 {
		numbered = a.Everyone()
	}
	// The first reply to an invitation answers everything, also for the people
	// whom the host entered.
	replied := a.RSVPStatus != "" && a.RSVPStatus != "pending"

	checked := make([]Person, len(people))
	answers := make([]map[string]string, len(people))
	storedAnswers := make([]map[string]string, len(people))
	for i, p := range people {
		p.Name = strings.Join(strings.Fields(stripControl(p.Name)), " ")
		p.DietaryNotes = strings.TrimSpace(stripControl(p.DietaryNotes))
		if len(p.Name) > maxNameLen {
			return nil, validationErrorf("name must be %d characters or less", maxNameLen)
		}
		if len(p.DietaryNotes) > maxDietaryNotesLen {
			return nil, validationErrorf("dietaryNotes must be %d characters or less", maxDietaryNotesLen)
		}
		if i == 0 {
			// See Person. Dropping any of this without a word could cost somebody
			// an allergy note.
			if p.DietaryNotes != "" || len(p.Answers) > 0 {
				return nil, validationErrorf("the diet note and the answers of the first person belong in dietaryNotes and answers of the RSVP")
			}
			if len(a.People) > 0 {
				first := a.People[0].ID
				if _, other := stored[p.ID]; other && p.ID != first {
					return nil, validationErrorf("the first person of the party cannot be removed, but can have another name")
				}
				p.ID = first
			}
			p.Answers = nil
		}

		// An ID that is not in this party, or twice, is a new person.
		before, known := stored[p.ID]
		delete(stored, p.ID)
		if !known {
			p.ID = ""
			if i < len(numbered) {
				before.Child, known = numbered[i].Child, true
			}
		}
		if known && replied {
			storedAnswers[i] = map[string]string{}
			maps.Copy(storedAnswers[i], before.Answers)
		}
		if !ev.ChildCountEnabled {
			p.Child = before.Child
		}
		answers[i] = p.Answers
		if p.Answers == nil {
			p.Answers = before.Answers
		}
		checked[i] = p
	}

	if s.checkPersonAnswers != nil {
		var err error
		if answers, err = s.checkPersonAnswers(ctx, ev.ID, answers, storedAnswers, ev.NamedGuestsEnabled && !byHost); err != nil {
			return nil, err
		}
	}
	for i := range checked {
		if answers[i] != nil {
			checked[i].Answers = answers[i]
		}
	}
	return checked, nil
}

// loadPeople adds the people to the parties that where selects.
func (s *Store) loadPeople(ctx context.Context, attendees []*Attendee, where string, arg any) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, attendee_id, name, is_child, dietary_notes, answers FROM party_people WHERE `+where+` ORDER BY position, id`, arg)
	if err != nil {
		return fmt.Errorf("find people: %w", err)
	}
	defer func() { _ = rows.Close() }()

	parties := make(map[string]*Attendee, len(attendees))
	for _, a := range attendees {
		parties[a.ID] = a
	}
	for rows.Next() {
		var p Person
		var attendeeID, answers string
		var child int
		if err := rows.Scan(&p.ID, &attendeeID, &p.Name, &child, &p.DietaryNotes, &answers); err != nil {
			return fmt.Errorf("scan person: %w", err)
		}
		p.Child = child != 0
		if err := json.Unmarshal([]byte(answers), &p.Answers); err != nil {
			return fmt.Errorf("parse answers of person %s: %w", p.ID, err)
		}
		// The guest can have arrived between the two queries.
		if a := parties[attendeeID]; a != nil {
			a.People = append(a.People, p)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate people: %w", err)
	}
	for _, a := range attendees {
		a.settleParty()
	}
	return nil
}

// savePeople makes the stored people of a party equal to a.People. A person who
// stays keeps the ID. It must run after the attendee was written in the same
// transaction: that makes two changes to one party wait for each other.
func savePeople(ctx context.Context, tx database.Tx, a *Attendee, now string) error {
	gone := "DELETE FROM party_people WHERE attendee_id = ?"
	args := []any{a.ID}
	// The first rows of a party keep the IDs that Everyone gave its people.
	known := slices.ContainsFunc(a.People, func(p Person) bool { return p.ID != "" })
	for i := range a.People {
		p := &a.People[i]
		if p.ID == "" && known {
			p.ID = uuid.Must(uuid.NewV7()).String()
		} else if p.ID == "" {
			p.ID = numberedID(a.ID, i)
		}
		args = append(args, p.ID)
	}
	if len(a.People) > 0 {
		gone += " AND id NOT IN (?" + strings.Repeat(", ?", len(a.People)-1) + ")"
	}
	if _, err := tx.ExecContext(ctx, gone, args...); err != nil {
		return fmt.Errorf("delete people: %w", err)
	}

	for i, p := range a.People {
		answers := []byte("{}")
		if len(p.Answers) > 0 {
			var err error
			if answers, err = json.Marshal(p.Answers); err != nil {
				return fmt.Errorf("marshal answers: %w", err)
			}
		}
		child := 0
		if p.Child {
			child = 1
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO party_people (id, attendee_id, position, name, is_child, dietary_notes, answers, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (id) DO UPDATE SET position = excluded.position, name = excluded.name, is_child = excluded.is_child,
				dietary_notes = excluded.dietary_notes, answers = excluded.answers, updated_at = excluded.updated_at`,
			p.ID, a.ID, i, p.Name, child, p.DietaryNotes, string(answers), now, now,
		)
		if err != nil {
			return fmt.Errorf("save person: %w", err)
		}
	}
	return nil
}
