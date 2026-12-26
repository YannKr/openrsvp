package play

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Rules that hold in every version, whatever another version does. A broken one
// is a note that starts with "RULE".

func (p *player) broken(rule, format string, args ...any) {
	line := "broken = " + p.names.in(fmt.Sprintf(format, args...))
	for i := len(p.notes) - 1; i >= 0 && p.notes[i].Step == p.step; i-- {
		if n := &p.notes[i]; n.What == "RULE "+rule {
			n.Lines = append(n.Lines, line)
			return
		}
	}
	p.note("RULE "+rule, []string{line})
}

// Signs of a mistake in a template or a missing value.
var garbled = regexp.MustCompile(`%!|<no value>|January 1, 1 |\[object `)

func (p *player) person(name string) *Person {
	i := slices.IndexFunc(p.party.People, func(q Person) bool { return q.Name == name })
	if i < 0 {
		return &Person{Name: name}
	}
	return &p.party.People[i]
}

func isHost(email string) bool { return strings.HasSuffix(email, "@hosts.example") }

// othersIn returns contact data or a personal link in text that is not reader's.
func (p *player) othersIn(text, reader, typed string) string {
	lower := strings.ToLower(text)
	typed = strings.ToLower(typed)
	for _, o := range p.party.People {
		if strings.EqualFold(o.Email, reader) || slices.Contains(p.handedOver, strings.ToLower(o.Email)) {
			continue
		}
		for _, secret := range []string{strings.ToLower(o.Email), o.Phone} {
			if strings.Contains(lower, secret) && !strings.Contains(typed, secret) {
				return secret + " of " + o.Name
			}
		}
	}
	for name, token := range p.memory {
		key, ok := strings.CutSuffix(name, ".token")
		_, owner, _ := strings.Cut(key, ":")
		if ok && owner != strings.ToLower(reader) && !slices.Contains(p.handedOver, owner) &&
			strings.Contains(text, token) && !strings.Contains(typed, strings.ToLower(token)) {
			return "the own link of " + key
		}
	}
	return ""
}

func (p *player) checkAnswer(s Step, r *http.Request, typed string, status int, text string) {
	// Without a mail server nobody gets a sign-in link, and the page has to say so.
	noLink := status == http.StatusServiceUnavailable && p.mailFails && r.URL.Path == "/api/v1/auth/magic-link"
	if status >= 500 && !noLink {
		p.broken("the server never fails", "answer %d", status)
	}
	if s.Refused && status < 300 {
		p.broken("strangers are refused", "%s: %s %s", s.Call, s.Who, s.Say)
	}
	if utf8.ValidString(text) && garbled.MatchString(text) {
		p.broken("texts are complete", "%q in the answer", garbled.FindString(text))
	}
	if who := p.person(s.Who); !isHost(who.Email) {
		if leak := p.othersIn(text, who.Email, typed); leak != "" {
			p.broken("guests never see contact data of others", "%s sees %s", s.Who, leak)
		}
	}
	if path := strings.Split(r.URL.Path, "/"); status == 200 && len(path) == 7 && path[3] == "rsvp" && path[6] == "stats" {
		p.checkHeads(path[5], text)
	}
}

// watchHandover notes when a host gives the entry of a guest to somebody else,
// who then rightly sees what is in it.
func (p *player) watchHandover(r *http.Request, s Step) {
	email, ok := dig(s.Body, "email").(string)
	if !ok || r.Method != "PATCH" {
		return
	}
	p.handedOver = append(p.handedOver, strings.ToLower(email))
	for _, a := range p.query("SELECT id, COALESCE(email, '') AS email FROM attendees") {
		if strings.HasSuffix(r.URL.Path, a["id"]) {
			p.handedOver = append(p.handedOver, strings.ToLower(a["email"]))
		}
	}
}

// checkHeads counts the guests again and compares with what the host is told.
func (p *player) checkHeads(id, text string) {
	want := map[string]int{}
	for _, a := range p.query("SELECT * FROM attendees") {
		if a["event_id"] == id {
			n, _ := strconv.Atoi(a["plus_ones"])
			want[a["rsvp_status"]]++
			children, _ := strconv.Atoi(a["children"]) // none before v1.10
			want[a["rsvp_status"]+"Headcount"] += 1 + n
			want[a["rsvp_status"]+"Adults"] += 1 + n - children
			want[a["rsvp_status"]+"Children"] += children
			want["total"]++
			if a["rsvp_status"] != "declined" && a["rsvp_status"] != "waitlisted" {
				want["totalHeadcount"] += 1 + n
				want["totalAdults"] += 1 + n - children
				want["totalChildren"] += children
			}
		}
	}
	for _, line := range jsonLines(text) {
		field, value, _ := strings.Cut(line, " = ")
		field, counted := strings.CutPrefix(field, "json.data.")
		if !counted {
			continue
		}
		if got, err := strconv.Atoi(value); err == nil && got != want[field] {
			p.broken("headcounts add up", "%s is %d, counted %d", field, got, want[field])
		}
	}
}

// heads counts who comes to each party.
func (p *player) heads() map[string]int {
	heads := map[string]int{}
	for _, a := range p.query("SELECT event_id, SUM(1 + plus_ones) AS heads FROM attendees WHERE rsvp_status = 'attending' GROUP BY event_id") {
		heads[a["event_id"]], _ = strconv.Atoi(a["heads"])
	}
	return heads
}

// checkCapacity finds a party that a guest could overfill. A host may.
func (p *player) checkCapacity(before map[string]int) {
	heads := p.heads()
	for _, e := range p.query("SELECT id, max_capacity FROM events WHERE max_capacity IS NOT NULL") {
		id := e["id"]
		if places, _ := strconv.Atoi(e["max_capacity"]); heads[id] > places && heads[id] > before[id] {
			p.broken("a full party takes nobody", "%d heads, %d places", heads[id], places)
		}
	}
}

// checkSignups looks at every sign-up list after every request. The answer to it
// is text.
func (p *player) checkSignups(r *http.Request, text string) {
	for _, i := range p.query("SELECT i.name, i.needed, SUM(s.quantity) AS taken FROM signup_items i JOIN signups s ON s.item_id = i.id GROUP BY i.id, i.name, i.needed HAVING SUM(s.quantity) > i.needed") {
		p.broken("never more sign-ups than places", "%s: %s of %s", i["name"], i["taken"], i["needed"])
	}
	for _, a := range p.query("SELECT a.rsvp_status FROM signups s JOIN attendees a ON a.id = s.attendee_id WHERE a.rsvp_status <> 'attending'") {
		p.broken("only who is coming is on a sign-up list", "somebody %s is", a["rsvp_status"])
	}
	if !strings.Contains(text, `"others":[`) {
		return
	}
	for _, a := range p.query("SELECT a.rsvp_token, e.show_guest_list FROM attendees a JOIN events e ON e.id = a.event_id") {
		if strings.Contains(r.URL.Path, "/"+a["rsvp_token"]) && a["show_guest_list"] != "1" {
			p.broken("names on a sign-up list need the guest list", "%s shows them", r.URL.Path)
		}
	}
}

var mailDate = regexp.MustCompile(`(?:January|February|March|April|May|June|July|August|September|October|November|December) \d{1,2}, \d{4} at \d{1,2}:\d\d [AP]M`)

func (p *player) checkMail(mails []*email) {
	seen := map[string]int{}
	for _, m := range mails {
		// The unsubscribe link differs in every copy.
		key := m.to + m.subject + link.ReplaceAllString(m.plain, "")
		allowed := 0 // one for each party of this name
		for _, e := range p.query("SELECT title FROM events") {
			if strings.HasSuffix(m.subject, e["title"]) {
				allowed++
			}
		}
		if seen[key]++; seen[key] > max(1, allowed) {
			p.broken("nobody gets a message twice", "%d of %q to %s", seen[key], m.subject, m.to)
		}
		if garbled.MatchString(m.plain + m.html + m.subject) {
			p.broken("texts are complete", "%q in an email", garbled.FindString(m.plain+m.html+m.subject))
		}
		if strings.Count(m.html, "Unsubscribe from these emails") > 1 {
			p.broken("one footer for each email", "%q to %s", m.subject, m.to)
		}
		if !isHost(m.to) {
			if leak := p.othersIn(m.html+m.plain, m.to, strings.Join(p.party.Texts, " ")); leak != "" {
				p.broken("guests never see contact data of others", "%q to %s shows %s", m.subject, m.to, leak)
			}
		}
		p.checkMailDate(m)
	}
}

// checkMailDate works out the local time of the party again. An email tells the
// time to someone who may live far away, so a wrong zone means a missed party.
func (p *player) checkMailDate(m *email) {
	shown := mailDate.FindString(m.plain)
	if shown == "" {
		return
	}
	title := ""
	var want string
	for _, e := range p.query("SELECT title, event_date, timezone FROM events") {
		if len(e["title"]) <= len(title) || !strings.Contains(m.plain, e["title"]) {
			continue
		}
		date, err := time.Parse(time.RFC3339, e["event_date"])
		zone, err2 := time.LoadLocation(e["timezone"])
		if err == nil && err2 == nil {
			title, want = e["title"], date.In(zone).Format("January 2, 2006 at 3:04 PM")
		}
	}
	// A series has the same title on many dates.
	if want != "" && want != shown && !strings.HasPrefix(title, "Every time") {
		p.broken("emails show the local time of the party", "%s, but it starts %s", shown, want)
	}
}

// A snapshot holds every row of every table.
type snapshot map[string][]map[string]string

func (p *player) snapshot() snapshot {
	list := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"
	if p.postgres() {
		list = "SELECT table_name AS name FROM information_schema.tables WHERE table_schema = current_schema()"
	}
	s := snapshot{}
	for _, t := range p.query(list) {
		if t["name"] != "schema_migrations" {
			s[t["name"]] = p.query("SELECT * FROM " + t["name"])
		}
	}
	return s
}

func (p *player) postgres() bool { return strings.Contains(fmt.Sprintf("%T", p.db.Driver()), "pq.") }

// from returns the ids of everything that belongs to roots: the guests of a
// party, the answers of those guests, and so on.
func (s snapshot) from(roots map[string]bool) map[string]bool {
	all := map[string]bool{}
	for id := range roots {
		all[id] = true
	}
	for grown := true; grown; {
		grown = false
		for _, table := range []string{"events", "attendees", "webhooks", "event_questions", "signup_lists", "signup_items"} {
			for _, row := range s[table] {
				if all[row["organizer_id"]] || all[row["event_id"]] || all[row["list_id"]] {
					if !all[row["id"]] {
						all[row["id"]], grown = true, true
					}
				}
			}
		}
	}
	return all
}

// checkGone compares the database before and after something was deleted: all of
// it has to go, and nothing else.
func (p *player) checkGone(rule string, before snapshot, roots map[string]bool) {
	gone := before.from(roots)
	after := p.snapshot()
	for _, table := range sortedKeys(after) {
		for _, row := range after[table] {
			for _, c := range sortedKeys(row) {
				if gone[row[c]] && c != "sender_id" && c != "recipient_id" {
					p.broken(rule, "%s still has a row of it", table)
				}
			}
		}
	}
	for _, table := range []string{"events", "attendees", "messages", "event_comments", "event_questions", "attendee_answers", "reminders", "invite_cards", "webhooks", "event_series", "party_people", "signup_lists"} {
		left := map[string]bool{}
		for _, row := range after[table] {
			left[row["id"]] = true
		}
		for _, row := range before[table] {
			if !left[row["id"]] && !gone[row["id"]] && !gone[row["event_id"]] && !gone[row["attendee_id"]] && !gone[row["organizer_id"]] {
				p.broken("deleting leaves everything else", "a row of %s that did not belong to it is gone", table)
			}
		}
	}
}

func (p *player) checkAccountGone(before snapshot, who string) {
	roots := map[string]bool{}
	for _, o := range before["organizers"] {
		if o["email"] == p.person(who).Email {
			roots[o["id"]] = true
		}
	}
	p.checkGone("nothing survives the deletion of an account", before, roots)
}

// checkRetention follows a long wait: a party whose time is up has gone with all
// its data, and every other party is still there.
func (p *player) checkRetention(before snapshot) {
	left := map[string]bool{}
	for _, e := range p.query("SELECT id FROM events") {
		left[e["id"]] = true
	}
	due := map[string]bool{}
	for _, e := range before["events"] {
		date, err := time.Parse(time.RFC3339, e["event_date"])
		days, _ := strconv.Atoi(e["retention_days"])
		if err != nil {
			continue
		}
		over := time.Since(date.AddDate(0, 0, days))
		gone := !left[e["id"]]
		if gone && over < 0 && e["status"] != "archived" { // An archived one was deleted by the host.
			p.broken("data is kept until its time is up", "a party is gone too early")
		}
		due[e["id"]] = gone || over > time.Hour
	}
	maps.DeleteFunc(due, func(_ string, is bool) bool { return !is })
	p.checkGone("nothing survives the retention time", before, due)
}
