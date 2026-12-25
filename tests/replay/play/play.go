package play

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing/synctest"
	"time"
)

// A Site is a running server. Pause stops its background work and Start starts
// it again, so that weeks can pass without a million idle polls.
type Site struct {
	Handler      http.Handler
	Start, Pause func()
}

// A Note is something a person could notice. Two versions behave the same when
// they produce the same notes.
type Note struct {
	Step  int      `json:"step"`
	What  string   `json:"what"`
	Lines []string `json:"lines"`
}

type player struct {
	party   *Party
	site    Site
	boot    func() Site
	db      *sql.DB
	uploads string
	mail    *MailServer
	jars    map[string]map[string]string // cookies of each person
	memory  map[string]string            // what {names} stand for
	names   names
	step    int
	// Guests whose entry a host gave to somebody else, who sees it from then on.
	handedOver []string
	notes      []Note
}

// Run plays a party. It must run in a synctest bubble, where the clock stands
// still while anything is running and jumps ahead when everything waits. That is
// what makes a month pass at once and gives every run the same times.
func Run(party *Party, boot func() Site, db *sql.DB, uploads string, mail *MailServer) []Note {
	p := &player{party: party, boot: boot, db: db, uploads: uploads, mail: mail,
		jars: map[string]map[string]string{}, memory: map[string]string{}, names: names{}}
	p.site = boot()
	p.site.Start()
	for i, s := range party.Steps {
		p.step = i
		p.passTime(party.Start.Add(s.At))
		p.act(s)
		time.Sleep(600 * time.Millisecond) // The outbox sends within half a second.
		synctest.Wait()
		p.collectMail()
		p.learnGuests()
	}
	p.step = len(party.Steps)
	p.passTime(time.Now().Add(minute))
	p.noteDatabase()
	return p.notes
}

func (p *player) note(what string, lines []string) {
	p.notes = append(p.notes, Note{p.step, what, lines})
}

// passTime moves the clock to t. The server sleeps through a long wait, except
// for half a minute around each planned reminder and the last seconds. Its jobs
// run at every start, and the one for reminders every 30 seconds.
func (p *player) passTime(t time.Time) {
	if time.Until(t) < 4*minute {
		time.Sleep(time.Until(t))
		synctest.Wait()
		p.collectMail()
		return
	}
	before := p.snapshot()
	const early = 5 * time.Second
	stops := []time.Time{t}
	for _, r := range before["reminders"] {
		due, err := time.Parse(time.RFC3339, r["remind_at"])
		if due = due.Add(28 * time.Second); err == nil && r["status"] == "scheduled" && due.Before(t) && time.Until(due) > 0 {
			stops = append(stops, due)
		}
	}
	slices.SortFunc(stops, time.Time.Compare)
	for i, stop := range stops {
		wake := time.Until(stop) - early
		if i < len(stops)-1 {
			wake -= 28 * time.Second
		}
		if wake > 0 {
			p.site.Pause()
			time.Sleep(wake)
			p.site.Start()
		}
		time.Sleep(time.Until(stop))
		synctest.Wait()
		p.collectMail()
	}
	p.checkRetention(before)
}

var placeholder = regexp.MustCompile(`\{[A-Za-z][^{}"\s]*\}`)

// fill replaces the {names} in s. It reports false when one is unknown.
func (p *player) fill(s string) (string, bool) {
	ok := true
	s = placeholder.ReplaceAllStringFunc(s, func(name string) string {
		value, known := p.memory[strings.Trim(name, "{}")]
		ok = ok && known
		return value
	})
	return s, ok
}

func (p *player) act(s Step) {
	switch s.Server {
	case "restart":
		p.site.Pause()
		p.site = p.boot()
		p.site.Start()
	case "mail down", "mail refuses", "mail up":
		p.mail.SetMode(s.Server)
		if s.Server == "mail down" {
			p.names.unsure = append(p.names.unsure, time.Now())
		}
	}
	if s.Call == "" {
		return
	}
	n := max(1, s.Times)
	for range n {
		if !p.request(s, n > 1) {
			return
		}
	}
}

func (p *player) request(s Step, repeated bool) bool {
	call, ok := p.fill(s.Call)
	if !ok {
		return false
	}
	var body []byte
	kind := ""
	if s.Body != nil {
		// encoding/json would write < and > as \u003c, which hides nothing here.
		raw, err := json.Marshal(s.Body)
		if err != nil {
			panic(err)
		}
		text, ok := p.fill(string(raw))
		if !ok {
			return false
		}
		body, kind = []byte(text), "application/json"
	}
	if s.File != nil {
		body, kind = s.File.form()
	}
	method, path, _ := strings.Cut(call, " ")
	r := httptest.NewRequest(method, "http://localhost:8080"+strings.ReplaceAll(path, "\n", ""), bytes.NewReader(body))
	r.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1234", crc32.ChecksumIEEE([]byte(s.Who))>>8&255, crc32.ChecksumIEEE([]byte(s.Who))&255)
	r.Header.Set("Accept-Encoding", "gzip")
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	for k, v := range s.Header {
		if v, ok = p.fill(v); !ok {
			return false
		}
		r.Header.Set(k, v)
	}
	jar := p.jars[s.Who]
	for k, v := range jar {
		r.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	r.Header.Set("X-CSRF-Token", jar["csrf_token"])

	var before snapshot
	leaving := s.Call == "DELETE /api/v1/auth/me"
	if leaving {
		before = p.snapshot()
	}
	if email, ok := dig(s.Body, "email").(string); ok && method == "PATCH" {
		p.handedOver = append(p.handedOver, strings.ToLower(email))
		for _, a := range p.query("SELECT id, COALESCE(email, '') AS email FROM attendees") {
			if strings.Contains(call, a["id"]) {
				p.handedOver = append(p.handedOver, strings.ToLower(a["email"]))
			}
		}
	}
	heads := p.heads()
	w := httptest.NewRecorder()
	p.site.Handler.ServeHTTP(w, r)
	answer := w.Result()
	synctest.Wait()

	if jar == nil {
		jar = map[string]string{}
		p.jars[s.Who] = jar
	}
	for _, c := range answer.Cookies() {
		if jar[c.Name] = c.Value; c.MaxAge < 0 {
			delete(jar, c.Name)
		}
	}
	text := inOrder(unzip(answer, w.Body.Bytes()))
	p.learn(s, text)
	// The names are given to the ids by now, so the answer can be written down.
	lines := []string{fmt.Sprintf("status = %d", answer.StatusCode)}
	if !repeated {
		lines = append(lines, p.describe(answer, text, s)...)
	}
	p.note(s.Call, lines)
	p.checkAnswer(s, call, string(body), answer.StatusCode, text)
	if method != "GET" && !isHost(p.person(s.Who).Email) {
		p.checkCapacity(heads)
	}
	if leaving && answer.StatusCode < 300 {
		p.checkAccountGone(before, s.Who)
	}
	return true
}

func (f *File) form() ([]byte, string) {
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	_ = form.SetBoundary("replay")
	part, _ := form.CreateFormFile(f.Field, f.Name)
	content, _ := base64.StdEncoding.DecodeString(f.Content)
	_, _ = part.Write(content)
	_ = form.Close()
	return b.Bytes(), form.FormDataContentType()
}

func unzip(answer *http.Response, body []byte) string {
	if answer.Header.Get("Content-Encoding") == "gzip" {
		if z, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			if body, err = io.ReadAll(z); err != nil {
				return "broken gzip: " + err.Error()
			}
		}
	}
	return string(body)
}

// learn remembers what later steps refer to and names every new id.
func (p *player) learn(s Step, text string) {
	var data any
	if json.Unmarshal([]byte(text), &data) != nil {
		return
	}
	for _, name := range sortedKeys(s.Save) {
		if value, ok := dig(data, s.Save[name]).(string); ok && value != "" {
			p.memory[name] = value
			p.names.give(value, name)
		}
	}
	p.nameAll(data, fmt.Sprintf("step%d", p.step))
}

func (p *player) nameAll(data any, at string) {
	switch v := data.(type) {
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if s, ok := v[k].(string); ok && (isID.MatchString(s) || secretField.MatchString(k)) {
				p.names.give(s, at+"."+k)
				continue
			}
			p.nameAll(v[k], at+"."+k)
		}
	case []any:
		for i := range v {
			p.nameAll(v[i], fmt.Sprintf("%s.%d", at, i))
		}
	}
}

func dig(data any, path string) any {
	for _, k := range strings.Split(path, ".") {
		switch v := data.(type) {
		case map[string]any:
			data = v[k]
		case []any:
			var i int
			if _, err := fmt.Sscan(k, &i); err != nil || i >= len(v) {
				return nil
			}
			data = v[i]
		default:
			return nil
		}
	}
	return data
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// describe writes an answer as lines: the headers, then the content.
func (p *player) describe(answer *http.Response, text string, s Step) []string {
	var lines []string
	for _, k := range sortedKeys(answer.Header) {
		if k == "Set-Cookie" {
			for _, c := range answer.Header[k] {
				lines = append(lines, "header Set-Cookie = "+p.names.in(c))
			}
			continue
		}
		lines = append(lines, "header "+k+" = "+p.names.in(strings.Join(answer.Header[k], "; ")))
	}
	kind := answer.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(kind, "application/json"):
		lines = append(lines, jsonLines(p.names.in(text))...)
	case strings.HasPrefix(kind, "text/"):
		lines = append(lines, textLines("text", p.names.in(text))...)
	default:
		lines = append(lines, fmt.Sprintf("content = %d bytes, checksum %08x", len(text), crc32.ChecksumIEEE([]byte(text))))
	}
	return lines
}

// jsonLines turns JSON into "path = value" lines, in the order of the document.
func jsonLines(text string) []string {
	var lines []string
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var value func(path string) error
	value = func(path string) error {
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'):
			if !d.More() {
				lines = append(lines, path+" = {}")
			}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				if err := value(path + "." + fmt.Sprint(k)); err != nil {
					return err
				}
			}
			_, err = d.Token()
		case json.Delim('['):
			if !d.More() {
				lines = append(lines, path+" = []")
			}
			for d.More() {
				if err := value(path + "[]"); err != nil {
					return err
				}
			}
			_, err = d.Token()
		default:
			v, _ := json.Marshal(t)
			lines = append(lines, path+" = "+string(v))
		}
		return err
	}
	if err := value("json"); err != nil {
		return append(textLines("text", text), "json is broken = "+err.Error())
	}
	// The same content in other bytes is a difference too, if a small one.
	return append(lines, fmt.Sprintf("json bytes = %08x", crc32.ChecksumIEEE([]byte(text))))
}

func textLines(prefix, text string) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i := range lines {
		lines[i] = prefix + " | " + strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// learnGuests remembers the own link of every guest, which people find in their
// mail or on the page after answering.
func (p *player) learnGuests() {
	for _, a := range p.query("SELECT a.id, a.rsvp_token AS token, a.event_id AS event, COALESCE(a.email, '') AS email FROM attendees a ORDER BY a.created_at DESC, a.id DESC") {
		key := p.partyKey(a["event"]) + ":" + strings.ToLower(a["email"])
		p.memory[key+".id"], p.memory[key+".token"] = a["id"], a["token"]
	}
}

// partyKey turns the id of an event into the "A" of {A.id}.
func (p *player) partyKey(id string) string {
	for name, value := range p.memory {
		if value == id && strings.HasSuffix(name, ".id") && !strings.Contains(name, ":") {
			return strings.TrimSuffix(name, ".id")
		}
	}
	return id
}

func (p *player) query(q string) []map[string]string {
	rows, err := p.db.Query(q)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", q, err))
	}
	defer func() { _ = rows.Close() }()
	columns, _ := rows.Columns()
	var out []map[string]string
	for rows.Next() {
		values, into := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			into[i] = &values[i]
		}
		if err := rows.Scan(into...); err != nil {
			panic(err)
		}
		row := map[string]string{}
		for i, c := range columns {
			switch v := values[i].(type) {
			case nil:
			case []byte:
				row[c] = string(v)
			case time.Time:
				row[c] = v.UTC().Format(time.RFC3339)
			case bool: // SQLite keeps these as 0 and 1.
				row[c] = map[bool]string{true: "1", false: "0"}[v]
			default:
				row[c] = fmt.Sprint(v)
			}
		}
		out = append(out, row)
	}
	return out
}

// Columns that only the sender of the outbox looks at, and that depend on its
// random waits.
var inner = map[string]bool{"notification_outbox.next_attempt_at": true, "notification_outbox.claimed_by": true, "notification_outbox.attempts": true}

// noteDatabase writes down what is left at the end: every row and every file.
func (p *player) noteDatabase() {
	tables := p.snapshot()
	for _, table := range sortedKeys(tables) {
		rows := tables[table]
		// The database promises no order. Sort by what is known, then name the
		// ids that no answer or email has shown.
		slices.SortFunc(rows, func(a, b map[string]string) int { return strings.Compare(p.rowText(table, a), p.rowText(table, b)) })
		for i, row := range rows {
			p.names.give(row["id"], fmt.Sprintf("%s#%d", table, i))
		}
	}
	for _, table := range sortedKeys(tables) {
		var lines []string
		for _, row := range tables[table] {
			lines = append(lines, strings.Split(p.rowText(table, row), "\x00")...)
		}
		p.note("rows of "+table, lines)
	}
	files := []string{}
	found, _ := filepath.Glob(filepath.Join(p.uploads, "*"))
	for _, f := range found {
		files = append(files, "file = "+p.names.in(filepath.Base(f)))
	}
	sort.Strings(files)
	p.note("uploaded files", files)
}

func (p *player) rowText(table string, row map[string]string) string {
	var cells []string
	for _, c := range sortedKeys(row) {
		if inner[table+"."+c] {
			continue
		}
		text := p.names.in(row[c])
		if secretField.MatchString(c) && text == row[c] {
			text = "‹id›" // never shown to anyone
		}
		cells = append(cells, c+" = "+text)
	}
	return strings.Join(cells, "\x00")
}

// WriteNotes saves the result for the program that compares.
func WriteNotes(file string, notes []Note) error {
	b, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o644)
}
