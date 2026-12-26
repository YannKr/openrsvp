package reply

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// The tests in this file stand for what an independent review found.

// Anybody can send a large mail. None may keep the mailbox busy for long.
func TestLongTextsTakeLittleTime(t *testing.T) {
	words := strings.Repeat("ja wir kommen gerne with the kids and nothing else to say about that ", 14000/lessForRace)
	lines := strings.Repeat("something else on this line\n", 200) + strings.Repeat("a b c d e f g\nh i j k l m n o\n", 30000/lessForRace)
	nested := testHead + strings.Repeat("Content-Type: multipart/alternative; boundary=q\r\n\r\n--q\r\n", 7) +
		"Content-Type: text/plain\r\n\r\n" + words[:len(words)/2] + "\r\n--q\r\nContent-Type: text/html\r\n\r\n<p>" + words[:len(words)/2] + "</p>\r\n--q--"
	var different strings.Builder
	for i := range 90000 / lessForRace {
		different.WriteString(strings.Repeat("x", i%7+1) + " " + strings.Repeat("y", i%11) + " " + string(rune('a'+i%26)) + "\n")
	}
	for name, work := range map[string]func(){
		"words":     func() { _, _ = parseMail([]byte(testHead + "\r\n" + words)) },
		"health":    func() { mentionsHealth(words) },
		"nested":    func() { _, _ = parseMail([]byte(nested)) },
		"lines":     func() { without(lines, " "+words+" ") },
		"different": func() { without(different.String(), " "+words+" ") },
	} {
		start := time.Now()
		work()
		t.Log(name, time.Since(start).Round(time.Millisecond))
		assert.Less(t, time.Since(start), 15*time.Second, name)
	}
}

// The "Yes" to the invitation is not the answer to another question.
func TestYesIsNoAnswerToAQuestion(t *testing.T) {
	questions := []Question{
		{ID: "allergy", Label: "Do you have any allergies?", Type: "select", Options: []string{"Yes", "No"}},
		{ID: "hotel", Label: "Do you need a hotel room?", Type: "select", Options: []string{"Ja", "Nein"}},
		{ID: "meal", Label: "Meal", Type: "select", Options: []string{"Rice", "Pasta"}},
	}
	r, err := Builtin{}.Read(context.Background(), Request{Text: "Yes, I'll be there! Ja!", GuestName: "Anna", Questions: questions})
	require.NoError(t, err)
	assert.Empty(t, r.Answers)
	r = &Reading{Total: 1}
	r.pickOptions(Request{Text: "Yes, just me! Pasta.", Questions: questions})
	assert.Equal(t, map[string]string{"meal": "Pasta"}, r.Answers)
}

func TestCopiedHeadersInAnyLanguage(t *testing.T) {
	for _, head := range []string{
		"Od: Party <party@example.com>\nOdesláno: pátek 5. ledna 2035 9:12\nKomu: Anna Berg\nPředmět: You're Invited",
		"Lähettäjä: Party <party@example.com>\nLähetetty: perjantai 5. tammikuuta 2035\nVastaanottaja: Anna Berg\nAihe: You're Invited",
	} {
		own, quoted := splitQuote("Yes, I'll be there!\n\n" + head + "\n\nEvent: secret")
		assert.Equal(t, "Yes, I'll be there!", own)
		assert.Contains(t, quoted, "secret")
	}
	for _, text := range []string{
		"Yes, I'll be there!\nEmail: anna@example.com\nAdults: 2\nKids: 1\nSong: ABBA",
		"I'll be there!\n\nMail: a@example.com\nTel: 123\nWeb: example.com\nFax: 124\n\nPS: Tom comes too, so 2 of us",
	} {
		own, _ := splitQuote(text)
		assert.Equal(t, text, own)
	}
}

// Two versions of a mail that say different things: the host sees both.
func TestBothVersionsOfAMail(t *testing.T) {
	read := func(plain, html string) string {
		m, err := parseMail([]byte(testHead + "Content-Type: multipart/alternative; boundary=q\r\n\r\n--q\r\nContent-Type: text/plain\r\n\r\n" + plain +
			"\r\n--q\r\nContent-Type: text/html\r\n\r\n" + html + "\r\n--q--"))
		require.NoError(t, err)
		return m.Text
	}
	text := read("Yes, I'll be there!", "<p>Sorry, we can't come after all.</p>")
	assert.Contains(t, text, "Yes, I'll be there!")
	assert.Contains(t, text, "Sorry, we can't come after all.")
	assert.Contains(t, read("Your mail program cannot show HTML.", "<p>Sorry, we can't come.</p>"), "Sorry, we can't come.")
	assert.Equal(t, "Yes, there will be 3 of us!\n\nAnna Berg",
		read("Yes, there will be 3 of us!\r\n\r\nAnna Berg", `<p>Yes, there will be 3 of us!</p><p>Anna Berg</p><img alt="Logo of a company"><img alt="Find us on Facebook">`), "once")
	assert.Equal(t, "Yes, I'll be there with Tom!", read("Yes, I'll be there with Tom!", "<p>Yes, <b>I'll</b> be there with Tom!</p>"))
}

// readAs returns what the service makes of a reply when a model answers this.
func readAs(t *testing.T, text string, questions []Question, answer map[string]any) *Reading {
	t.Helper()
	full := map[string]any{"status": "attending", "total": nil, "total_words": "", "children": nil, "people": []any{}, "diet": "", "answers": []any{}, "health": false, "asks": false, "covered": true}
	for k, v := range answer {
		full[k] = v
	}
	content, err := json.Marshal(full)
	require.NoError(t, err)
	f := newFakeModel(t, says(string(content)))
	m, err := NewModel("openai", f.URL, "x", "")
	require.NoError(t, err)
	req := Request{Text: text, GuestName: "Anna", Questions: questions}
	r, err := m.Read(context.Background(), req)
	require.NoError(t, err)
	plain, err := Builtin{}.Read(context.Background(), req)
	require.NoError(t, err)
	r.check(plain, text)
	return r
}

func person(words, name, diet string) map[string]any {
	return map[string]any{"words": words, "name": name, "child": nil, "diet": diet, "answers": []any{}}
}

func notes(r *Reading) string {
	out := r.Diet
	for _, p := range r.People {
		out += "|" + p.Diet
	}
	return out
}

func TestNoAllergyIsLeftOutByAModel(t *testing.T) {
	r := readAs(t, "Let's see. My son Leo cannot eat peanuts.", nil, map[string]any{"status": "unclear", "people": []any{person("My son Leo", "Leo", "cannot eat peanuts")}})
	assert.Contains(t, r.Diet, "My son Leo cannot eat peanuts.")

	r = readAs(t, "Yes, 3 of us: Leo and Mia and I. Leo cannot eat peanuts. Mia is allergic to milk.", nil,
		map[string]any{"total": 3, "total_words": "3 of us", "people": []any{person("Leo", "Leo", "cannot eat peanuts"), person("Mia", "Mia", "")}})
	assert.Contains(t, notes(r), "Leo cannot eat peanuts.")
	assert.Contains(t, notes(r), "Mia is allergic to milk.")

	r = readAs(t, "Yes, two of us. Leo is not allergic to nuts any more.", nil, map[string]any{"total": 2, "total_words": "two of us", "people": []any{person("Leo", "Leo", "allergic to nuts")}})
	assert.Contains(t, notes(r), "Leo is not allergic to nuts any more.")
	assert.NotContains(t, strings.ReplaceAll(notes(r), "not allergic to nuts", ""), "allergic to nuts")
}

// Two sentences can say the same words about different people.
func TestADietGoesToTheRightPerson(t *testing.T) {
	r := readAs(t, "Two of us. Leo has no allergies. Mia has allergies.", nil, map[string]any{"total": 2, "total_words": "Two of us", "people": []any{person("Mia", "Mia", "allergies")}})
	assert.Equal(t, "Mia has allergies.", r.People[0].Diet)
	r = readAs(t, "Two of us. One is vegetarian. The other is vegetarian too.", nil, map[string]any{"total": 2, "total_words": "Two of us", "people": []any{person("Two of us", "", "vegetarian")}})
	assert.Empty(t, r.People[0].Diet)
	assert.Contains(t, r.Diet, "One is vegetarian. The other is vegetarian too.")
}

func TestOnlyOurOwnLinksAreHidden(t *testing.T) {
	a, err := ParseAddress("party+{token}@example.com")
	require.NoError(t, err)
	a.links = linksTo("https://rsvp.example.com:8443/party")
	for _, text := range []string{"https://www.reddit.com/r/recipes/1", "https://i.imgur.com/i/abc", "https://shop.example/gifts/i/toaster-42"} {
		assert.Equal(t, "Look: "+text+", nice", a.hide("Look: "+text+", nice", "secret"))
	}
	for _, link := range []string{"https://rsvp.example.com:8443/party/r/SECRET", "http://rsvp.example.com/i/SECRET", "https://rsvp.example.com/unsubscribe?token=SECRET",
		"https://safe.example/?url=https%3A%2F%2Frsvp.example.com%3A8443%2Fparty%2Fr%2FSECRET&data=1", "https://safe.example/x/https://rsvp.example.com/r/SECRET"} {
		assert.Equal(t, "Look: [link], nice", a.hide("Look: "+link+", nice", ""), link)
	}
	assert.NotContains(t, a.hide("r/secret", "secret"), "secret")
}

func TestANumberNeedsWordsThatShowIt(t *testing.T) {
	for text, words := range map[string]string{
		"We'll be there!":                   "We'll",
		"Yes, we are coming, promise!":      "Yes",
		"Wir kommen sehr gerne vorbei!":     "Wir kommen",
		"Venimos con mucho gusto":           "Venimos",
		"Yes, I'm coming with my family!":   "I'm coming",
		"Super, ich komme mit den Kindern!": "ich komme",
	} {
		r := readAs(t, text, nil, map[string]any{"total": 1, "total_words": words, "children": 0})
		assert.Zero(t, r.Total, text)
		assert.False(t, r.Clear, text)
	}
	assert.Equal(t, 1, readAs(t, "Ugh, fine. I'll be the one in the corner.", nil, map[string]any{"total": 1, "total_words": "I'll"}).Total)
	kids := person("with the kids", "", "")
	assert.Zero(t, readAs(t, "Lovely! I'm coming with the kids, hooray.", nil, map[string]any{"total": 4, "total_words": "I'm coming", "people": []any{kids, kids, kids}}).Total)
	three := person("my three kids", "", "")
	assert.Equal(t, 4, readAs(t, "Lovely! It's me and my three kids, hooray.", nil, map[string]any{"total": 4, "total_words": "me", "people": []any{three, three, three}}).Total)
}

func TestAnOptionWithoutItsWordsIsNotClear(t *testing.T) {
	questions := []Question{{ID: "meal", Type: "select", Options: []string{"Vegetarian", "Fish"}}, {ID: "allergy", Type: "select", Options: []string{"Yes", "No"}}}
	for _, answers := range [][]any{
		{map[string]any{"id": "q1", "answer": "Vegetarian"}},
		{map[string]any{"id": "q2", "answer": "Yes"}},
	} {
		r := readAs(t, "Yes, I'll be there!", questions, map[string]any{"total": 1, "total_words": "I'll", "children": 0, "answers": answers})
		assert.False(t, r.Clear)
		assert.Contains(t, r.Unclear, ReasonMore)
	}
	assert.True(t, readAs(t, "Yes, I'll be there!", questions, map[string]any{"total": 1, "total_words": "I'll", "children": 0}).Clear)
}

func TestOtherAnswersOfAPersonStay(t *testing.T) {
	ev := &event.Event{NamedGuestsEnabled: true}
	stored := map[string]string{"meal": "Fish", "bus": "Back"}
	guest := &rsvp.Attendee{RSVPStatus: "attending", PlusOnes: 1, People: []rsvp.Person{{Name: "Anna"}, {Name: "Ben", Answers: stored}}}
	f := fill(ev, guest, &Reading{Status: "attending", Total: 2, People: []Named{{Name: "Ben", Answers: map[string]string{"meal": "Pasta"}}}})
	assert.Equal(t, map[string]string{"meal": "Pasta", "bus": "Back"}, f.People[1].Answers)
	assert.Equal(t, "Fish", stored["meal"], "the RSVP itself is not touched")
}
