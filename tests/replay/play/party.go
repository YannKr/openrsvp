// Package play invents whole parties, plays them against an OpenRSVP server and
// writes down everything a person could notice. See tests/replay/README.md.
//
// It must also compile next to older versions of the server, so it imports
// nothing from OpenRSVP.
package play

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// A Party is the full story, decided before it is played, so that two versions
// of the server get exactly the same requests at the same moments.
type Party struct {
	Seed   int64     `json:"seed"`
	Start  time.Time `json:"start"`
	People []Person  `json:"people"`
	Texts  []string  `json:"texts"` // titles, places and the like, see Mask
	Steps  []Step    `json:"steps"`
	// Times at which a reminder may be due. During a long wait the server is awake
	// only then, see passTime.
	Awake []time.Time `json:"awake"`
	// OnlyRules is for a party that uses something the old version does not have.
	// It is played in the new version alone.
	OnlyRules bool `json:"onlyRules,omitempty"`
}

type Person struct{ Name, Email, Phone string }

// A Step is one request, or only the passing of time.
//
// {name} in Call, Body and Header stands for something the server gave out
// earlier: {A.id} is what Save kept as "A.id", {A:tom@x.org.token} is Tom's own
// link at party A, {A:tom@x.org.r} the same once he got it by email, and
// {tom@x.org:verify} is the last sign-in link in his mail. A step with an unknown
// name is skipped, so any part of a party can be left out.
type Step struct {
	At     time.Duration     `json:"at"` // since Start
	Who    string            `json:"who,omitempty"`
	Say    string            `json:"say"`
	Call   string            `json:"call,omitempty"` // "POST /api/v1/events"
	Body   any               `json:"body,omitempty"`
	File   *File             `json:"file,omitempty"`
	Header map[string]string `json:"header,omitempty"`
	Save   map[string]string `json:"save,omitempty"`
	Times  int               `json:"times,omitempty"` // repeat the request
	// Refused marks a person who has no business here: a 2xx answer is wrong.
	Refused bool `json:"refused,omitempty"`
	// Server is "restart", or how the mail server behaves from now on: "mail
	// down", "mail refuses" (for good) or "mail up".
	Server string `json:"server,omitempty"`
}

type File struct{ Field, Name, Content string } // Content is base64

var zones = []string{"America/New_York", "Europe/Berlin", "Asia/Kolkata", "Australia/Sydney", "Pacific/Auckland",
	"America/St_Johns", "Asia/Tokyo", "America/Sao_Paulo", "Europe/London", "Asia/Kathmandu", "America/Los_Angeles",
	"UTC", "Pacific/Kiritimati", "Europe/Lisbon", ""}

var titles = []string{"Summer party", "Tom & Jerry's \"Big\" Night", "Fête d'été, à Orléans", "生日派对", "🎉 Party time 🎂",
	"5 < 6; and 7 > 3, ok", "=SUM(A1) quiz", "Straße – “quoted” … ½ price", "Une très longue fête " + strings.Repeat("vraiment longue ", 8),
	"{{.EventTitle}} 100% %s %d", "Book club"}

var places = []string{"", "12 Garden Lane, back door; ring twice", "Café Zoë, 2. OG", "Room 7\nsecond floor", "https://meet.example/x?a=1&b=2"}

var guestNames = []string{"Tom Baker", "Zoë Müller", "O'Brien, Pat", "=cmd|'/c calc'!A0", "小明", "Mia-Sophie", "<b>Bob</b>",
	"Ada Lovelace", "Dr. Who", "Li Na", "José Peña", "Anna", "Max", "Ruth Q. Long", "Sam", "Yves", "Kim", "Noor", "Omar", "Ivy"}

var said = []string{"Can I bring a cake?", "Sorry, running late & bringing 2 friends", "Party moved to the garden.\n\nBring a coat.",
	"<script>alert(1)</script> hello", "你好 👋", "See you there, \"really\"!"}

const (
	minute = time.Minute
	day    = 24 * time.Hour
)

// A 1x1 PNG.
var dot, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

type host struct {
	Person
	signedIn time.Duration
}

type event struct {
	key, title string
	host       *host
	date       time.Time
	guests     []Person
	invited    map[string]bool // got their link by email
	questions  []question
	keptDays   int
	reminders  int
	named      bool // guests name the people they bring
}

type question struct {
	kind     string
	required bool
	options  []string
}

type writer struct {
	*Party
	r     *rand.Rand
	now   time.Duration
	hosts []*host
}

func (w *writer) chance(p float64) bool { return w.r.Float64() < p }
func pick[T any](w *writer, s []T) T    { return s[w.r.IntN(len(s))] }

func (w *writer) add(s Step) {
	w.now += time.Duration(700+w.r.IntN(1000)) * time.Millisecond
	s.At = w.now
	w.Steps = append(w.Steps, s)
}

// wait lets time pass until t.
func (w *writer) wait(t time.Time, say string) {
	if d := t.Sub(w.Start); d > w.now {
		w.now = d
		w.add(Step{Say: say})
	}
}

func (w *writer) signIn(h *host) {
	w.add(Step{Who: h.Name, Say: "asks for a sign-in link", Call: "POST /api/v1/auth/magic-link", Body: m{"email": h.Email}})
	w.add(Step{Who: h.Name, Say: "opens the link", Call: "POST /api/v1/auth/verify", Body: m{"token": "{" + h.Email + ":verify}"}})
	w.add(Step{Who: h.Name, Say: "is signed in", Call: "GET /api/v1/auth/me"})
	h.signedIn = w.now
}

// as is add for a host, who signs in again first when the session ran out.
func (w *writer) as(h *host, say, call string, body any, save ...string) {
	if w.now-h.signedIn > 6*day {
		if w.chance(0.3) {
			w.add(Step{Who: h.Name, Say: "comes back after a week, maybe signed out", Call: "GET /api/v1/events"})
		}
		w.signIn(h)
	}
	s := Step{Who: h.Name, Say: say, Call: call, Body: body}
	for i := 0; i+1 < len(save); i += 2 {
		if s.Save == nil {
			s.Save = map[string]string{}
		}
		s.Save[save[i]] = save[i+1]
	}
	w.add(s)
}

type m = map[string]any

// New invents the party with this number.
func New(seed int64) *Party { return invent(seed, false) }

// NewWithSignups invents a party whose hosts keep sign-up lists. Once the release
// in changes.txt has them too, they can become a part of New.
func NewWithSignups(seed int64) *Party { return invent(seed, true) }

func invent(seed int64, signups bool) *Party {
	w := &writer{Party: &Party{Seed: seed, OnlyRules: signups}, r: rand.New(rand.NewPCG(uint64(seed), 1))}
	w.Start = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(w.r.IntN(700*24*60)) * minute)
	for i, name := range []string{"Ann Host", "Ben Cohost", "Cleo Other"} {
		h := &host{Person: Person{name, strings.ToLower(name[:strings.Index(name, " ")]) + "@hosts.example", fmt.Sprintf("+4930555%04d", i)}}
		w.People = append(w.People, h.Person)
		w.hosts = append(w.hosts, h)
		w.signIn(h)
	}
	ann, ben, cleo := w.hosts[0], w.hosts[1], w.hosts[2]
	for i, name := range guestNames[:5+w.r.IntN(len(guestNames)-5)] {
		p := Person{Name: name, Email: fmt.Sprintf("guest%02d@%s.example", i, pick(w, []string{"mail", "Post", "web"})), Phone: fmt.Sprintf("+1415555%04d", 100+i)}
		w.People = append(w.People, p)
	}
	w.Texts = slices.Concat(titles, places[1:], said, []string{"5  3, ok", "Bob", "Mallory", "Late Guest", "Typed In", "Again", "Renamed", "Every time", "Little Tim", "Aunt Jo", "no milk, please"})

	w.as(ann, "fills in her profile", "PATCH /api/v1/auth/me", m{"name": "Ann O'Host", "timezone": "Europe/Berlin"})
	a := w.create("A", ann)
	b := w.create("B", pick(w, []*host{cleo, cleo, ann}))
	w.fill(a, 0.75)
	w.fill(b, 0.4)
	if w.chance(0.6) {
		w.as(ann, "makes Ben a co-host", "POST /api/v1/events/{A.id}/cohosts", m{"email": ben.Email}, "A.cohost", "data.id")
	}
	if w.chance(0.25) {
		w.series(ann)
	}

	for n := 10 + w.r.IntN(25); n > 0; n-- {
		e := a
		if w.chance(0.3) {
			e = b
		}
		w.happening(e)
		if w.OnlyRules {
			w.signUps(e)
		}
	}
	w.look(a, true)
	w.look(b, false)
	w.finale(a, b)
	return w.Party
}

func (w *writer) create(key string, h *host) *event {
	e := &event{key: key, host: h, title: pick(w, titles) + " " + key + fmt.Sprint(w.r.IntN(90)+10), invited: map[string]bool{}, keptDays: 30}
	e.date = w.Start.Add(time.Duration(2+w.r.IntN(30))*day + time.Duration(w.r.IntN(96))*15*minute).Truncate(15 * minute)
	w.expectReminders(e)
	zone := pick(w, zones)
	body := m{"title": e.title, "description": pick(w, said), "location": pick(w, places), "timezone": zone, "eventDate": e.date.Format(time.RFC3339)}
	maybe := func(p float64, field string, value any) {
		if w.chance(p) {
			body[field] = value
		}
	}
	maybe(0.4, "endDate", e.date.Add(time.Duration(1+w.r.IntN(20))*30*minute).Format(time.RFC3339))
	maybe(0.5, "showHeadcount", true)
	maybe(0.3, "showGuestList", true)
	maybe(0.5, "waitlistEnabled", true)
	maybe(0.6, "maxCapacity", 2+w.r.IntN(9))
	maybe(0.2, "commentsEnabled", false)
	maybe(0.25, "rsvpDeadline", e.date.Add(-time.Duration(1+w.r.IntN(48))*time.Hour).Format(time.RFC3339))
	maybe(0.3, "contactRequirement", pick(w, []string{"email_or_phone", "email_and_phone", "phone", "email"}))
	if w.chance(0.5) {
		e.keptDays = 1 + w.r.IntN(12)
		body["retentionDays"] = e.keptDays
	}
	if key == "B" && w.chance(0.25) {
		e.named, body["childCountEnabled"], body["namedGuestsEnabled"] = true, true, true
	}
	w.as(h, "plans party "+key, "POST /api/v1/events", body, key+".id", "data.id", key+".share", "data.shareToken")
	if w.chance(0.5) {
		w.design(e)
	}
	for i := range w.r.IntN(4) {
		q := question{kind: pick(w, []string{"text", "select", "checkbox"}), required: w.chance(0.4)}
		if q.kind != "text" {
			q.options = []string{"Fish", "Vegetables, mixed", "\"Nothing\""}[:2+w.r.IntN(2)]
		}
		e.questions = append(e.questions, q)
		w.as(h, "adds a question", "POST /api/v1/events/{"+key+".id}/questions",
			m{"label": fmt.Sprintf("What will you eat, %d?", i), "type": q.kind, "options": q.options, "required": q.required}, fmt.Sprintf("%s.q%d", key, i), "data.id")
	}
	w.add(Step{Say: "guesses the link of the draft", Call: "GET /api/v1/rsvp/public/{" + key + ".share}", Refused: true})
	w.add(Step{Say: "pastes the link of the draft into a chat", Call: "GET /i/{" + key + ".share}", Refused: true})
	w.publish(e)
	if w.OnlyRules {
		w.as(h, "makes a sign-up list", "POST /api/v1/signup-lists/event/{"+key+".id}", m{"title": "Helping hands", "items": []m{
			{"name": "Salad", "needed": 2}, {"name": "Set up", "needed": 3, "startsAt": "09:00", "endsAt": "10:00"}, {"name": "Tickets", "needed": 1, "startsAt": "09:30", "endsAt": "11:00"}}},
			key+".list", "data.0.id", key+".item0", "data.0.items.0.id", key+".item1", "data.0.items.1.id", key+".item2", "data.0.items.2.id")
	}
	return e
}

// signUps is what happens around the sign-up list of a party.
func (w *writer) signUps(e *event) {
	at := "/api/v1/signup-lists/event/{" + e.key + ".id}"
	for range 1 + w.r.IntN(5) {
		g, item := pick(w, e.guests), "{"+e.key+".item"+fmt.Sprint(w.r.IntN(3))+"}"
		own, entry := "/api/v1/signup-lists/public/"+e.token(g)+"/items/"+item, at+"/items/"+item+"/guests/"+e.guestID(g)
		body := m{"quantity": 1 + w.r.IntN(3), "note": pick(w, []string{"", "no milk, please"}), "change": w.chance(0.2)}
		switch n := w.r.IntN(20); {
		case n < 12:
			w.add(Step{Who: g.Name, Say: "signs up", Call: "PUT " + own, Body: body})
		case n < 14:
			w.add(Step{Who: g.Name, Say: "withdraws", Call: "DELETE " + own})
		case n < 16:
			w.as(e.host, "signs a guest up", "PUT "+entry, body)
		case n < 17:
			w.as(e.host, "takes a guest off", "DELETE "+entry, nil)
		case n < 18:
			w.as(e.host, "wants fewer", "PUT "+at+"/lists/{"+e.key+".list}", m{"title": "Helping hands", "version": 1 + w.r.IntN(3), "items": []m{
				{"id": "{" + e.key + ".item0}", "name": "Salad", "needed": 1}, {"id": "{" + e.key + ".item1}", "name": "Set up", "needed": 1 + w.r.IntN(3), "startsAt": "09:00"}, {"id": "{" + e.key + ".item2}", "name": "Tickets", "needed": 2}}})
		case n < 19:
			w.as(e.host, "downloads the list", "GET "+at+"/export", nil)
		default:
			// Ben may be a co-host of A.
			if stranger := w.hosts[2]; e.host != stranger {
				w.as(stranger, "looks at the list of others", "GET "+at, nil)
				w.Steps[len(w.Steps)-1].Refused = true
			}
		}
	}
	g := pick(w, e.guests)
	w.add(Step{Who: g.Name, Say: "looks at the list", Call: "GET /api/v1/rsvp/public/token/" + e.token(g)})
}

// expectReminders adds the times of the reminders that every party gets.
func (w *writer) expectReminders(e *event) {
	w.Awake = append(w.Awake, e.date.Add(-7*day), e.date.Add(-3*day))
}

func (w *writer) publish(e *event) {
	w.as(e.host, "publishes party "+e.key, e.url("POST", "/publish"), m{})
}

func (e *event) url(method, rest string) string {
	return method + " /api/v1/events/{" + e.key + ".id}" + rest
}

func (w *writer) design(e *event) {
	custom := "{}"
	if w.chance(0.4) {
		w.as(e.host, "uploads a picture", "POST /api/v1/invite/event/{"+e.key+".id}/image", nil, e.key+".image", "data.url")
		w.Steps[len(w.Steps)-1].File = &File{"image", "dot.png", base64.StdEncoding.EncodeToString(dot)}
		custom = `{"backgroundImage":"{` + e.key + `.image}"}`
	}
	w.as(e.host, "designs the card", "PUT /api/v1/invite/event/{"+e.key+".id}", m{
		"templateId": pick(w, []string{"confetti", "elegant-affair", "chalkboard", "tropical-vibes"}), "heading": "Come, it's time!", "body": pick(w, said),
		"footer": "RSVP, please", "primaryColor": "#aa3355", "secondaryColor": "#ffeecc", "font": "Georgia", "customData": custom})
}

// fill invites people and lets others answer the public link.
func (w *writer) fill(e *event, share float64) {
	people := w.People[3:]
	if e.key == "B" && w.chance(0.04) { // A crowd, all invited at once.
		share, people = 1, slices.Clone(people)
		for i := range 130 {
			people = append(people, Person{fmt.Sprintf("Crowd %d", i), fmt.Sprintf("crowd%d@mail.example", i), ""})
		}
	}
	var rows []m
	var file bytes.Buffer
	file.WriteString("Name,Email,Phone,Dietary Notes,Plus Ones\n")
	for _, g := range people {
		if !w.chance(share) {
			continue
		}
		if w.chance(0.45) || g.Phone == "" {
			row := m{"name": g.Name, "email": g.Email, "phone": "", "dietaryNotes": "", "plusOnes": w.r.IntN(3)}
			if w.chance(0.1) {
				row["email"], row["phone"] = "", g.Phone
			}
			rows = append(rows, row)
			fmt.Fprintf(&file, "%q,%v,%v,,%v\n", g.Name, row["email"], row["phone"], row["plusOnes"])
			e.guests, e.invited[g.Email] = append(e.guests, g), true
		} else {
			w.answer(e, g)
		}
	}
	if len(rows) == 0 {
		return
	}
	if w.chance(0.15) { // The same people twice, spelled differently.
		again := m{"name": "Again", "email": strings.ToUpper(rows[0]["email"].(string)), "phone": "", "dietaryNotes": "", "plusOnes": 0}
		rows = append(rows, again)
		fmt.Fprintf(&file, "Again,%v,,,0\nNobody,not an address,,,x\n", again["email"])
	}
	at := "/api/v1/rsvp/event/{" + e.key + ".id}/import"
	w.as(e.host, "checks a guest file", "POST "+at+"/preview", nil)
	w.Steps[len(w.Steps)-1].File = &File{"file", "guests.csv", base64.StdEncoding.EncodeToString(file.Bytes())}
	w.as(e.host, "adds the guests in the file", "POST "+at, m{"rows": rows, "sendInvitations": w.chance(0.85)})
	if w.chance(0.4) {
		w.as(e.host, "types in one more guest", "POST "+at, m{"source": "manual", "sendInvitations": true,
			"rows": []m{{"name": "Typed In", "email": pick(w, []string{"typed@mail.example", "typed@mail.example", "typed@mail.example", ""}), "phone": pick(w, []string{"", "", "", "+4930123456", "0123"}), "plusOnes": 1}}})
	}
}

func (w *writer) answers(e *event) m {
	out := m{}
	wrong := w.r.IntN(12) // At most one, because the server names any one of them.
	for i, q := range e.questions {
		if w.chance(0.25) {
			continue
		}
		answer := "+ a lot, \"please\""
		switch q.kind {
		case "select":
			if answer = pick(w, q.options); i == wrong {
				answer = "Not offered"
			}
		case "checkbox":
			answer = `["Fish"]`
		}
		out[fmt.Sprintf("{%s.q%d}", e.key, i)] = answer
	}
	return out
}

// answer sends the form of the public invitation page.
func (w *writer) answer(e *event, g Person) {
	body := m{"name": g.Name, "email": g.Email, "rsvpStatus": pick(w, []string{"attending", "attending", "attending", "maybe", "declined"}),
		"plusOnes": max(0, w.r.IntN(6)-2), "dietaryNotes": pick(w, []string{"", "", "vegan, no nuts"}), "answers": w.answers(e)}
	if w.chance(0.5) {
		body["phone"] = g.Phone
	}
	if e.named {
		body["people"] = w.party(body["plusOnes"].(int))
	}
	w.add(Step{Who: g.Name, Say: "answers the public invitation " + e.key, Call: "POST /api/v1/rsvp/public/{" + e.key + ".share}", Body: body})
	e.guests = append(e.guests, g)
}

// party names the people a guest brings, who may be children.
func (w *writer) party(plusOnes int) []m {
	people := []m{{"name": "", "child": false}}
	for range plusOnes {
		people = append(people, m{"name": pick(w, []string{"", "Little Tim", "=Aunt Jo"}), "child": w.chance(0.5), "dietaryNotes": pick(w, []string{"", "no milk, please"})})
	}
	return people
}

// token is the name of a guest's own link, from where that guest has it.
func (e *event) token(g Person) string {
	if e.invited[g.Email] {
		return "{" + e.key + ":" + strings.ToLower(g.Email) + ".r}"
	}
	return "{" + e.key + ":" + strings.ToLower(g.Email) + ".token}"
}

func (e *event) guestID(g Person) string {
	return "{" + e.key + ":" + strings.ToLower(g.Email) + ".id}"
}

// happening is one thing that people do in the weeks before a party.
func (w *writer) happening(e *event) {
	h, id := e.host, "{"+e.key+".id}"
	helper := h // Ben helps out at party A. Without the invitation he is refused.
	if e.key == "A" && w.chance(0.25) {
		helper = w.hosts[1]
	}
	stranger := w.hosts[2]
	if e.host == stranger {
		stranger = w.hosts[1]
	}
	if len(e.guests) == 0 {
		w.answer(e, w.People[3])
	}
	g, other := pick(w, e.guests), pick(w, e.guests)
	tok := e.token(g)
	status := pick(w, []string{"attending", "attending", "maybe", "declined", "declined"})

	switch n := w.r.IntN(100); {
	case n < 22:
		body := m{"rsvpStatus": status}
		if w.chance(0.5) {
			n := w.r.IntN(5)
			if body["plusOnes"] = n; e.named {
				body["people"] = w.party(n)
			}
		}
		if w.chance(0.3) {
			body["answers"] = w.answers(e)
		}
		w.add(Step{Who: g.Name, Say: "opens the own link", Call: "GET /api/v1/rsvp/public/token/" + tok})
		w.add(Step{Who: g.Name, Say: "says " + status, Call: "PUT /api/v1/rsvp/public/token/" + tok, Body: body})
	case n < 28:
		w.look(e, false)
	case n < 32: // Somebody types an address that is on the list already.
		email := g.Email
		if w.chance(0.25) {
			email = strings.ToUpper(email[:1]) + email[1:]
		}
		w.add(Step{Who: "Mallory", Say: "answers with an address on the list", Call: "POST /api/v1/rsvp/public/{" + e.key + ".share}",
			Body: m{"name": "Mallory", "email": email, "rsvpStatus": "attending", "answers": w.answers(e)}})
	case n < 34:
		w.add(Step{Who: g.Name, Say: "lost the link", Call: "POST /api/v1/rsvp/public/{" + e.key + ".share}/lookup", Body: m{"email": strings.ToLower(g.Email)}})
	case n < 40:
		body := pick(w, []m{{"rsvpStatus": status}, {"plusOnes": w.r.IntN(4), "name": "Renamed"}, {"phone": "+1 (415) 555-0199", "dietaryNotes": "none"}, {"email": other.Email}})
		w.as(helper, "changes a guest", "PATCH /api/v1/rsvp/event/"+id+"/"+e.guestID(g), body)
	case n < 43:
		w.as(helper, "takes a guest off the waitlist", "POST /api/v1/rsvp/event/"+id+"/"+e.guestID(g)+"/promote", m{})
	case n < 47:
		w.as(helper, "removes a guest", "DELETE /api/v1/rsvp/event/"+id+"/"+e.guestID(g), nil)
	case n < 53:
		w.as(helper, "writes to guests", "POST /api/v1/messages/event/"+id, m{"recipientType": "group",
			"recipientId": pick(w, []string{"all", "attending", "maybe", "declined"}), "subject": "News, " + pick(w, []string{"part 1", "¡hola!"}), "body": pick(w, said)})
	case n < 57:
		w.add(Step{Who: g.Name, Say: "writes to the host", Call: "POST /api/v1/messages/attendee/" + tok, Body: m{"subject": "Question", "body": pick(w, said)}})
		if w.chance(0.3) {
			w.add(Step{Who: g.Name, Say: "writes again at once", Call: "POST /api/v1/messages/attendee/" + tok, Body: m{"subject": "And", "body": "?"}})
		}
		w.add(Step{Who: other.Name, Say: "reads messages", Call: "GET /api/v1/messages/attendee/" + e.token(other)})
	case n < 63:
		at := "/api/v1/comments/public/{" + e.key + ".share}"
		w.add(Step{Who: g.Name, Say: "comments", Call: "POST " + at, Body: m{"body": pick(w, said)}, Header: m2{"X-RSVP-Token": tok}, Save: m2{e.key + ".comment": "data.id"}})
		w.add(Step{Who: other.Name, Say: "tries to delete a comment", Call: "DELETE /api/v1/comments/public/{" + e.key + ".comment}", Header: m2{"X-RSVP-Token": e.token(other)}})
		if w.chance(0.3) {
			foreign := map[string]string{"A": "B", "B": "A"}[e.key]
			w.add(Step{Who: g.Name, Say: "comments with the link of party " + e.key + " at party " + foreign, Call: "POST /api/v1/comments/public/{" + foreign + ".share}",
				Body: m{"body": "wrong party"}, Header: m2{"X-RSVP-Token": tok}, Refused: true})
		}
	case n < 68:
		e.reminders++
		rem := fmt.Sprintf("%s.rem%d", e.key, e.reminders)
		when := e.date.Add(-time.Duration(w.r.IntN(60)) * time.Hour)
		w.Awake = append(w.Awake, when)
		w.as(helper, "plans a reminder", "POST /api/v1/reminders/event/"+id, m{"remindAt": when.Format(time.RFC3339),
			"targetGroup": pick(w, []string{"all", "attending", "maybe", "pending"}), "message": pick(w, append(said, ""))}, rem, "data.id")
		w.as(stranger, "tries to change that reminder", "PUT /api/v1/reminders/{"+rem+"}", m{"message": "Party is off"})
		w.Steps[len(w.Steps)-1].Refused = true
		if w.chance(0.4) {
			w.as(h, "changes the reminder", "PUT /api/v1/reminders/{"+rem+"}", m{"message": "Changed", "targetGroup": "attending"})
		} else if w.chance(0.2) {
			w.as(h, "drops the reminder", "DELETE /api/v1/reminders/{"+rem+"}", nil)
		}
	case n < 73:
		snoop := pick(w, []Step{{Call: "GET /api/v1/rsvp/event/" + id}, {Call: "GET /api/v1/rsvp/event/" + id + "/export"}, {Call: e.url("GET", "")}, {Call: e.url("DELETE", "")},
			{Call: "GET /api/v1/messages/event/" + id}, {Call: e.url("POST", "/duplicate"), Body: m{}}, {Call: "GET /api/v1/notifications/event/" + id}, {Call: "GET /api/v1/admin/stats"},
			{Call: e.url("PUT", ""), Body: m{"title": "Mine"}}, {Call: "DELETE /api/v1/rsvp/event/" + id + "/" + e.guestID(g)}, {Call: "PUT /api/v1/invite/event/" + id, Body: m{"heading": "Mine"}},
			{Call: e.url("POST", "/cohosts"), Body: m{"email": stranger.Email}}, {Call: "GET /api/v1/comments/event/" + id}, {Call: e.url("PUT", "/questions/{"+e.key+".q0}"), Body: m{"label": "Mine"}}})
		who := stranger
		if e.key == "A" && w.chance(0.3) {
			who = w.hosts[1] // May be a co-host, so this one is only compared.
		}
		w.as(who, "looks where there is nothing for a stranger", snoop.Call, snoop.Body)
		w.Steps[len(w.Steps)-1].Refused = who == stranger && w.hosts[1] != stranger
	case n < 76:
		w.add(Step{Who: g.Name, Say: "opens the unsubscribe page", Call: "GET /api/v1/unsubscribe?token={" + g.Email + ":unsubscribe}"})
		w.add(Step{Who: g.Name, Say: "unsubscribes", Call: "POST /api/v1/unsubscribe", Body: m{"token": "{" + g.Email + ":unsubscribe}"}})
	case n < 80:
		body := pick(w, []m{{"maxCapacity": w.r.IntN(12)}, {"title": e.title + " (new)"}, {"location": "Elsewhere, 5th floor"}, {"showGuestList": w.chance(0.5)}, {"endDate": ""},
			{"waitlistEnabled": true, "maxCapacity": 3}})
		w.as(helper, "edits the party", e.url("PUT", ""), body)
	case n < 85:
		e.date = e.date.Add(time.Duration(w.r.IntN(14)-4)*day + 30*minute)
		if earliest := w.Start.Add(w.now + day); e.date.Before(earliest) {
			e.date = earliest.Truncate(time.Hour)
		}
		w.expectReminders(e)
		w.as(h, "moves the party", e.url("PUT", ""), m{"eventDate": e.date.Format(time.RFC3339)})
	case n < 89:
		w.as(h, "cancels the party", e.url("POST", "/cancel"), m{"notifyAttendees": w.chance(0.7)})
		w.add(Step{Who: g.Name, Say: "opens the link of a cancelled party", Call: "GET /r/" + tok})
		if w.chance(0.8) {
			w.as(h, "reopens it", e.url("POST", "/reopen"), m{})
			w.publish(e)
		}
	case n < 91:
		w.as(h, "copies the party", e.url("POST", "/duplicate"), m{}, "copy.id", "data.id")
		w.as(h, "looks at the copy", "GET /api/v1/events/{copy.id}", nil)
		w.as(h, "looks at the card of the copy", "GET /api/v1/invite/event/{copy.id}/preview", nil)
	case n < 94:
		w.as(h, "adds a webhook", "POST /api/v1/webhooks/event/"+id, m{"url": "http://127.0.0.1:9/hook", "eventTypes": []string{"rsvp.created", "event.cancelled", "event.published"}},
			e.key+".hook", "data.id")
		w.answer(e, Person{"Late Guest", fmt.Sprintf("late%d@mail.example", w.now), ""})
		w.now += minute
		w.as(h, "reads what was sent to it", "GET /api/v1/webhooks/{"+e.key+".hook}/deliveries", nil)
	case n < 96:
		w.add(Step{Say: "the mail server fails", Server: pick(w, []string{"mail down", "mail down", "mail refuses"})})
		w.as(h, "writes while mail is down", "POST /api/v1/messages/event/"+id, m{"recipientType": "group", "recipientId": "all", "subject": "Hello?", "body": pick(w, said)})
		if w.chance(0.3) {
			w.add(Step{Say: "the server restarts meanwhile", Server: "restart"})
		}
		w.now += 3 * minute // Between two retries, whose waits are partly random.
		w.add(Step{Say: "the mail server works again", Server: "mail up"})
		w.now += 10 * minute
		w.as(h, "checks what was sent", "GET /api/v1/notifications/event/"+id+"/stats", nil)
	case n < 97:
		w.add(Step{Say: "the server restarts", Server: "restart"})
		w.add(Step{Who: h.Name, Say: "asks for a sign-in link, and forgets it", Call: "POST /api/v1/auth/magic-link", Body: m{"email": h.Email}})
		w.now += 16 * minute
		w.add(Step{Who: "Latecomer", Say: "opens a link that is 16 minutes old", Call: "POST /api/v1/auth/verify", Body: m{"token": "{" + h.Email + ":verify}"}, Refused: true})
	case n < 98:
		w.as(h, "tries the webhook", "POST /api/v1/webhooks/{"+e.key+".hook}/test", m{})
		w.as(h, "removes the co-host", "DELETE /api/v1/events/{A.id}/cohosts/{A.cohost}", nil)
		w.as(w.hosts[1], "still wants to help", "GET /api/v1/rsvp/event/{A.id}", nil)
	default:
		w.add(Step{Who: "Flood", Say: "floods the site", Call: "POST /api/v1/rsvp/public/{" + e.key + ".share}/lookup", Body: m{"email": "x@y.example"}, Times: 40})
		w.add(Step{Who: "Flood", Say: "wants many sign-in links", Call: "POST /api/v1/auth/magic-link", Body: m{"email": "not an address"}, Times: 12})
	}
	if w.chance(0.12) {
		w.now += time.Duration(w.r.IntN(36)) * time.Hour
	}
}

type m2 = map[string]string

func (w *writer) series(h *host) {
	from := w.Start.Add(time.Duration(1+w.r.IntN(40)) * day)
	rule := pick(w, []string{"weekly", "biweekly", "monthly", "monthly"})
	if rule == "monthly" && w.chance(0.4) { // Not every month has a day 31.
		for from.Day() != 31 {
			from = from.Add(day)
		}
	}
	body := m{"title": "Every time S1", "location": "Here", "timezone": pick(w, zones), "startDate": from.Format("2006-01-02"), "eventTime": "18:30",
		"recurrenceRule": rule, "durationMinutes": 90}
	if w.chance(0.5) {
		body["maxOccurrences"] = 3 + w.r.IntN(4)
	}
	if w.chance(0.4) {
		body["maxCapacity"] = 2
	}
	w.as(h, "starts a series", "POST /api/v1/events/series", body, "S.id", "data.id")
	w.as(h, "looks at the series", "GET /api/v1/events/series/{S.id}", nil, "S1.id", "data.occurrences.0.id", "S1.share", "data.occurrences.0.shareToken")
	first := &event{key: "S1", host: h, invited: map[string]bool{}}
	w.answer(first, w.People[3])
	w.answer(first, w.People[4])
	if w.chance(0.5) {
		w.as(h, "changes the series", "PUT /api/v1/events/series/{S.id}", m{"title": "Every time S1, still", "location": "There"})
	}
	if w.chance(0.5) {
		w.as(h, "stops the series", "POST /api/v1/events/series/{S.id}/stop", m{})
	}
}

// look visits every page a host, a guest and a stranger would see.
func (w *writer) look(e *event, all bool) {
	id := "{" + e.key + ".id}"
	for _, call := range []string{"/rsvp/event/" + id, "/rsvp/event/" + id + "/stats", "/rsvp/event/" + id + "/export", "/reminders/event/" + id, "/notifications/event/" + id,
		"/events", "/events/" + id, "/messages/event/" + id, "/comments/event/" + id, "/events/" + id + "/questions", "/events/" + id + "/cohosts", "/invite/event/" + id,
		"/notifications/event/" + id + "/stats", "/rsvp/event/" + id + "/export?status=attending", "/rsvp/event/" + id + "/export?rows=people", "/events/series/{S.id}", "/admin/stats"}[:pick(w, []int{5, 17})] {
		w.as(e.host, "looks around", "GET /api/v1"+call, nil)
	}
	share := "{" + e.key + ".share}"
	for _, call := range []string{"/api/v1/rsvp/public/" + share, "/api/v1/rsvp/public/" + share + "/calendar.ics", "/i/" + share, "/api/v1/comments/public/" + share + "?limit=2"} {
		w.add(Step{Who: "Visitor", Say: "looks around", Call: "GET " + call})
	}
	if all {
		if w.chance(0.2) { // Drawing takes longer than all other steps together.
			w.add(Step{Who: "Visitor", Say: "sees the card", Call: "GET /i/" + share + "/card.png"})
		}
		for _, g := range e.guests {
			w.add(Step{Who: g.Name, Say: "looks at the own answer", Call: "GET /api/v1/rsvp/public/token/" + e.token(g)})
		}
	}
	if len(e.guests) > 0 {
		g := pick(w, e.guests)
		w.add(Step{Who: g.Name, Say: "shares the own link", Call: "GET /r/" + e.token(g)})
		w.add(Step{Who: g.Name, Say: "reads messages", Call: "GET /api/v1/messages/attendee/" + e.token(g)})
	}
}

// finale lets the days before the party pass and ends the story.
func (w *writer) finale(a, b *event) {
	ann := w.hosts[0]
	if w.chance(0.1) {
		w.as(ann, "deletes party A early", a.url("DELETE", ""), nil)
	}
	for _, before := range []time.Duration{7 * day, 3 * day, 2 * time.Hour} {
		w.wait(a.date.Add(-before), "time passes, "+before.String()+" to go")
		if w.chance(0.3) {
			w.happening(a)
		}
	}
	if w.chance(0.3) {
		w.as(ann, "deletes party A", a.url("DELETE", ""), nil)
	}
	w.wait(a.date.Add(time.Hour), "the party is on")
	w.look(a, false)
	if w.chance(0.5) {
		w.as(ann, "downloads her data", "GET /api/v1/auth/me/export", nil)
	}
	if w.chance(0.3) {
		w.as(ann, "deletes her account", "DELETE /api/v1/auth/me", nil)
		w.add(Step{Who: ann.Name, Say: "is not signed in any more", Call: "GET /api/v1/auth/me", Refused: true})
	} else {
		w.wait(a.date.Add(time.Duration(a.keptDays)*day-6*day), "a warning is due before the data of A goes")
		w.wait(a.date.Add(time.Duration(a.keptDays)*day-3*time.Hour), "the data of A is still there")
		w.look(a, false)
		w.wait(a.date.Add(time.Duration(a.keptDays)*day+2*time.Hour), "the data of A is gone")
	}
	if w.chance(0.5) {
		w.wait(b.date.Add(time.Duration(b.keptDays)*day+2*time.Hour), "the data of B is gone")
	}
	w.as(w.hosts[2], "looks at what is left", "GET /api/v1/events", nil)
}
