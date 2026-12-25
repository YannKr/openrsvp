package reply

import (
	"slices"
	"strings"

	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// Form is the RSVP form of a guest, filled in from a reply. The host can change
// it before accepting it.
type Form struct {
	RSVPStatus   string            `json:"rsvpStatus"`
	PlusOnes     int               `json:"plusOnes"`
	Children     int               `json:"children"`
	People       []rsvp.Person     `json:"people,omitempty"` // instead of the two numbers
	DietaryNotes string            `json:"dietaryNotes"`
	Answers      map[string]string `json:"answers,omitempty"`
}

// combine adds what an earlier reply said to a later one. The later one wins, but
// a word about food or health is never lost.
func combine(earlier, later *Reading) *Reading {
	if earlier == nil {
		return later
	}
	r := *later
	r.Unclear = slices.Clone(later.Unclear)
	known := func(reason Reason) {
		r.Unclear = slices.DeleteFunc(r.Unclear, func(have Reason) bool { return have == reason })
	}
	if r.Status == "" && earlier.Status != "" {
		r.Status = earlier.Status
		known(ReasonStatus)
	}
	if r.Status != "declined" {
		if r.Total == 0 && earlier.Total > 0 {
			r.Total, r.Children = earlier.Total, earlier.Children
			known(ReasonCount)
		}
		if len(r.People) == 0 && r.Total == earlier.Total {
			r.People = earlier.People
		}
		if r.Total == 0 && slices.Contains(earlier.Unclear, ReasonCount) && !slices.Contains(r.Unclear, ReasonCount) {
			r.We = earlier.We
			r.Unclear = append(r.Unclear, ReasonCount)
		}
	}
	r.Diet = joinNotes(earlier.Diet, r.Diet)
	r.Health = r.Health || earlier.Health
	if r.Answers == nil {
		r.Answers = earlier.Answers
	}
	r.Clear = len(r.Unclear) == 0
	return &r
}

// joinNotes puts two notes together, without repeating one.
func joinNotes(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "" || strings.Contains(b, a):
		return b
	case b == "" || strings.Contains(a, b):
		return a
	}
	return a + " / " + b
}

// describes reports whether something is known about one of the people besides
// the first.
func describes(p rsvp.Person) bool {
	return p.Name != "" || p.DietaryNotes != "" || len(p.Answers) > 0
}

// fill returns the form of a guest as it is now, changed by what a reply says.
func fill(ev *event.Event, a *rsvp.Attendee, r *Reading) *Form {
	f := &Form{RSVPStatus: a.RSVPStatus, DietaryNotes: a.DietaryNotes, Answers: r.Answers}
	if f.RSVPStatus == "pending" || f.RSVPStatus == "waitlisted" {
		f.RSVPStatus = ""
	}
	if r.Status != "" {
		f.RSVPStatus = r.Status
	}
	if f.RSVPStatus == "declined" {
		f.Answers = nil
		return f
	}
	f.DietaryNotes = joinNotes(a.DietaryNotes, r.Diet)

	people := slices.Clone(a.People)
	if len(people) == 0 {
		people = make([]rsvp.Person, 1+a.PlusOnes)
		for i := range people {
			people[i].Child = i >= len(people)-a.Children
		}
	}
	for _, named := range r.People {
		i := slices.IndexFunc(people, func(p rsvp.Person) bool { return p.Name != "" && samePerson(p.Name, named.Name) })
		if i < 0 {
			// Somebody whose name was not known so far, or one more.
			if i = 1 + slices.IndexFunc(people[1:], func(p rsvp.Person) bool { return !describes(p) }); i == 0 {
				people = append(people, rsvp.Person{})
				i = len(people) - 1
			}
		}
		p := &people[i]
		if p.Name == "" {
			p.Name = named.Name
		}
		if ev.ChildCountEnabled {
			p.Child = p.Child || named.Child
		}
		if i == 0 {
			f.DietaryNotes = joinNotes(f.DietaryNotes, named.Diet)
			continue
		}
		p.DietaryNotes = joinNotes(p.DietaryNotes, named.Diet)
		if len(named.Answers) > 0 {
			p.Answers = named.Answers
		}
	}
	if r.Total > 0 {
		for len(people) < r.Total {
			people = append(people, rsvp.Person{})
		}
		// Nobody whom the guest described goes without the host.
		for i := len(people) - 1; i > 0 && len(people) > r.Total; i-- {
			if !describes(people[i]) {
				people = slices.Delete(people, i, i+1)
			}
		}
	}
	children := 0
	for _, p := range people {
		if p.Child {
			children++
		}
	}
	if r.Children != nil && ev.ChildCountEnabled {
		for i := len(people) - 1; i > 0 && children != *r.Children; i-- {
			if grow := children < *r.Children; people[i].Child != grow && !describes(people[i]) {
				people[i].Child = grow
				if grow {
					children++
				} else {
					children--
				}
			}
		}
	}
	f.PlusOnes, f.Children = len(people)-1, children
	if ev.NamedGuestsEnabled || slices.ContainsFunc(people, describes) {
		f.People = people
	}
	return f
}

// samePerson reports whether two names mean the same person of one party: "Tom"
// is "Tom Berg".
func samePerson(a, b string) bool {
	wa, wb := wordsOf(a), wordsOf(b)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	return wa[0] == wb[0] && (len(wa) == 1 || len(wb) == 1 || slices.Equal(wa, wb))
}

// request turns the form into the update that the RSVP page would send.
func (f *Form) request(ev *event.Event) rsvp.UpdateRSVPRequest {
	req := rsvp.UpdateRSVPRequest{RSVPStatus: &f.RSVPStatus, DietaryNotes: &f.DietaryNotes}
	if len(f.People) > 0 {
		req.People = f.People
	} else {
		req.PlusOnes = &f.PlusOnes
		if ev.ChildCountEnabled {
			req.Children = &f.Children
		}
	}
	if len(f.Answers) > 0 {
		req.Answers = f.Answers
	}
	return req
}
