package reply

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// Form is the RSVP form of a guest, filled in from a reply. What the guest does
// not plainly say stays empty, and the host fills it in before accepting.
type Form struct {
	RSVPStatus string `json:"rsvpStatus"` // empty when it is not said
	PlusOnes   *int   `json:"plusOnes"`   // nil when it is not said
	Children   *int   `json:"children"`   // nil when it is not said and the event asks for it
	// People is the whole party, instead of the two numbers.
	People       []rsvp.Person     `json:"people,omitempty"`
	DietaryNotes string            `json:"dietaryNotes"`
	Answers      map[string]string `json:"answers,omitempty"`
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

// fill returns the form that a reading suggests for a guest.
func fill(ev *event.Event, a *rsvp.Attendee, r *Reading) *Form {
	f := &Form{RSVPStatus: r.Status, DietaryNotes: a.DietaryNotes}
	if f.RSVPStatus == "declined" {
		none := 0
		f.PlusOnes, f.Children = &none, &none
		return f
	}
	f.Answers = maps.Clone(r.Answers)
	f.DietaryNotes = joinNotes(a.DietaryNotes, r.Diet)

	if r.Total == 0 {
		// Without a number there is no list of people to put a name into. What was
		// said about them is kept with the guest, and nobody who was described
		// before is left out.
		for _, named := range r.People {
			f.DietaryNotes = joinNotes(f.DietaryNotes, named.Diet)
		}
		if slices.ContainsFunc(a.People, describes) {
			f.People = slices.Clone(a.People)
			f.count()
		}
		return f
	}

	people := slices.Clone(a.People)
	if !slices.ContainsFunc(people, describes) {
		people = make([]rsvp.Person, 1)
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
		p.Child = p.Child || ev.ChildCountEnabled && named.Child
		if i == 0 {
			f.DietaryNotes = joinNotes(f.DietaryNotes, named.Diet)
			continue
		}
		p.DietaryNotes = joinNotes(p.DietaryNotes, named.Diet)
		if len(named.Answers) > 0 {
			// The questions that this reply does not answer keep their answers.
			p.Answers = maps.Clone(p.Answers)
			if p.Answers == nil {
				p.Answers = map[string]string{}
			}
			maps.Copy(p.Answers, named.Answers)
		}
	}
	for len(people) < r.Total {
		people = append(people, rsvp.Person{})
	}
	// Nobody whom the guest described goes without the host.
	for i := len(people) - 1; i > 0 && len(people) > r.Total; i-- {
		if !describes(people[i]) {
			people = slices.Delete(people, i, i+1)
		}
	}
	children := 0
	for _, p := range people {
		if p.Child {
			children++
		}
	}
	if r.Children != nil && ev.ChildCountEnabled {
		for i := len(people) - 1; i > 0 && children < *r.Children; i-- {
			if !people[i].Child && !describes(people[i]) {
				people[i].Child = true
				children++
			}
		}
	}
	f.People = people
	f.count()
	if !slices.ContainsFunc(people, describes) && !ev.NamedGuestsEnabled {
		f.People = nil
	}
	if ev.ChildCountEnabled && r.Children == nil && r.Total > 1 && children == 0 {
		f.Children = nil
	}
	return f
}

// count sets the numbers of a form from its people.
func (f *Form) count() {
	plusOnes, children := len(f.People)-1, 0
	for _, p := range f.People {
		if p.Child {
			children++
		}
	}
	f.PlusOnes, f.Children = &plusOnes, &children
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

// request turns the form into the update that the RSVP page would send. The host
// must have filled in what the suggestion left empty.
func (f *Form) request(ev *event.Event) (rsvp.UpdateRSVPRequest, error) {
	req := rsvp.UpdateRSVPRequest{RSVPStatus: &f.RSVPStatus, DietaryNotes: &f.DietaryNotes}
	switch {
	case f.RSVPStatus == "":
		return req, errcode.Validationf("choose whether the guest is coming")
	case f.RSVPStatus == "declined":
		return req, nil
	case len(f.People) > 0:
		req.People = f.People
	case f.PlusOnes == nil:
		return req, errcode.Validationf("choose how many people are coming")
	case ev.ChildCountEnabled && f.Children == nil:
		return req, errcode.Validationf("choose how many of them are children")
	default:
		req.PlusOnes = f.PlusOnes
		if ev.ChildCountEnabled {
			req.Children = f.Children
		}
	}
	if len(f.Answers) > 0 {
		req.Answers = f.Answers
	}
	return req, nil
}

// What hosts do with a suggestion.
const (
	scoreUnchanged = "unchanged"
	scoreCompleted = "completed" // only filled in what was empty
	scoreCorrected = "corrected"
	scoreDismissed = "dismissed"
	scoreEmpty     = "empty" // there was none, and the host entered an answer
)

// compare says what the host did with a suggestion.
func (f *Form) compare(accepted *Form) string {
	if f == nil || f.RSVPStatus == "" {
		return scoreEmpty
	}
	if f.RSVPStatus != accepted.RSVPStatus {
		return scoreCorrected
	}
	if f.RSVPStatus == "declined" {
		return scoreUnchanged
	}
	result := scoreUnchanged
	see := func(empty, same bool) {
		switch {
		case same:
		case empty && result == scoreUnchanged:
			result = scoreCompleted
		case !empty:
			result = scoreCorrected
		}
	}
	size := func(f *Form) int {
		if len(f.People) > 0 {
			return len(f.People)
		}
		if f.PlusOnes == nil {
			return 0
		}
		return 1 + *f.PlusOnes
	}
	see(size(f) == 0, size(f) == size(accepted))
	see(f.Children == nil, f.Children == nil && accepted.Children == nil || f.Children != nil && accepted.Children != nil && *f.Children == *accepted.Children)
	see(f.DietaryNotes == "", strings.TrimSpace(f.DietaryNotes) == strings.TrimSpace(accepted.DietaryNotes))
	for id, answer := range accepted.Answers {
		see(f.Answers[id] == "", f.Answers[id] == answer)
	}
	for id := range f.Answers {
		see(false, accepted.Answers[id] != "")
	}
	for i, p := range f.People {
		if i < len(accepted.People) {
			q := accepted.People[i]
			see(p.Name == "", p.Name == q.Name)
			see(p.DietaryNotes == "", p.DietaryNotes == q.DietaryNotes)
			see(false, p.Child == q.Child)
		}
	}
	return result
}

// view is what the open replies of a guest come to, as things are now.
type view struct {
	reading *Reading // of the last reply; empty when it suggests nothing
	form    *Form    // nil when nothing is suggested
	reasons []Reason
	clear   bool // the suggestion is whole, and nothing asks for a closer look
}

// look works out the suggestion for the open replies of a guest, oldest first.
// Only the last one counts, because a guest who writes again may take back what
// came before. What any of them says about health is never left out.
func look(ev *event.Event, guest *rsvp.Attendee, open []*Reply, noMail bool) *view {
	last := open[len(open)-1]
	v := &view{reading: &Reading{}}
	add := func(reasons ...Reason) {
		for _, reason := range reasons {
			if !slices.Contains(v.reasons, reason) {
				v.reasons = append(v.reasons, reason)
			}
		}
	}
	silent := !last.IsAnswer || last.Reading == nil || last.silent()
	if guest.RSVPStatus != "pending" && guest.UpdatedAt.After(last.SentAt) {
		add(ReasonStale)
		silent = true
	}
	diet, health := "", false
	for _, r := range open {
		add(r.Reasons...)
		health = health || slices.Contains(r.Reasons, ReasonHealth)
		if r.Reading != nil {
			diet = joinNotes(diet, r.Reading.Diet)
			health = health || r.Reading.Health
		}
	}
	if len(open) > 1 {
		add(ReasonEarlier)
	}
	if !silent {
		reading := *last.Reading
		v.reading = &reading
		add(reading.Unclear...)
	} else {
		// These are about a suggestion, and there is none.
		v.reasons = slices.DeleteFunc(v.reasons, func(r Reason) bool {
			return r == ReasonStatus || r == ReasonCount || r == ReasonNames || r == ReasonMore
		})
	}
	v.reading.Diet, v.reading.Health = diet, health
	if health {
		add(ReasonHealth)
	}
	if !takesAnswers(ev) {
		add(ReasonEvent)
	}
	if noMail {
		add(ReasonNoMail)
	}
	if silent {
		return v
	}

	// Only a free place lets this guest in, so a yes could not be entered.
	if guest.RSVPStatus == "waitlisted" && v.reading.Status == "attending" {
		add(ReasonWaitlist)
		return v
	}
	v.form = fill(ev, guest, v.reading)
	comes := v.form.RSVPStatus == "attending" || v.form.RSVPStatus == "maybe"
	if len(guest.People) > 1 && slices.ContainsFunc(guest.People[1:], describes) &&
		(v.form.RSVPStatus == "declined" || comes && v.reading.Total > 0 && v.reading.Total < len(guest.People)) {
		add(ReasonLess)
	}
	if comes && (v.form.PlusOnes == nil || v.form.Children == nil && ev.ChildCountEnabled) {
		add(ReasonCount)
	}
	answered := guest.RSVPStatus != "pending"
	changes := answered && (guest.RSVPStatus != v.form.RSVPStatus || v.form.PlusOnes != nil && *v.form.PlusOnes != guest.PlusOnes ||
		ev.ChildCountEnabled && v.form.Children != nil && *v.form.Children != guest.Children ||
		len(v.reading.Answers) > 0 || slices.ContainsFunc(v.reading.People, func(p Named) bool { return len(p.Answers) > 0 }))
	v.clear = v.reading.Clear && len(v.reasons) == 0 && v.form.RSVPStatus != "" && !changes
	return v
}

// silent reports whether nothing is suggested for a reply, because of how it came.
func (r *Reply) silent() bool {
	return slices.ContainsFunc(r.Reasons, func(reason Reason) bool {
		switch reason {
		case ReasonSpoofed, ReasonList, ReasonRobot, ReasonForwarded, ReasonUnread, ReasonMany, ReasonShared:
			return true
		}
		return false
	})
}

// takesAnswers reports whether a guest can still answer.
func takesAnswers(ev *event.Event) bool {
	end := ev.EventDate
	if ev.EndDate != nil {
		end = *ev.EndDate
	}
	return ev.Status == "published" && time.Now().Before(end) && (ev.RSVPDeadline == nil || time.Now().Before(*ev.RSVPDeadline))
}
