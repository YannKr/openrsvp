package reply

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeModel is a server that answers like a language model. No test talks to a
// real one.
type fakeModel struct {
	*httptest.Server
	requests []map[string]any
	headers  []http.Header
}

func newFakeModel(t *testing.T, answer http.HandlerFunc) *fakeModel {
	t.Helper()
	f := &fakeModel{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.requests, f.headers = append(f.requests, body), append(f.headers, r.Header)
		answer(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func says(content string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		text, _ := json.Marshal(content)
		if strings.HasSuffix(r.URL.Path, "/messages") {
			_, _ = fmt.Fprintf(w, `{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":""},{"type":"text","text":%s}]}`, text)
			return
		}
		_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%s}}]}`, text)
	}
}

const plainYes = `{"status":"attending","total":3,"children":1,"people":[],"diet":"","answers":[],"health":false,"asks":false,"covered":true}`

func TestModelReads(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic"} {
		f := newFakeModel(t, says(plainYes))
		m, err := NewModel(provider, f.URL, "small-model", "key-123")
		require.NoError(t, err)
		assert.Equal(t, localModel, m.Label())
		r, err := m.Read(context.Background(), Request{Text: "Yes, we'll be three with our son", GuestName: "Anna", Others: []string{"Ben"},
			Questions: []Question{{ID: "uuid-of-question", Label: "Meal", Type: "select", Options: []string{"Fish", "Pasta"}}}})
		require.NoError(t, err)
		assert.Equal(t, "attending", r.Status)
		assert.Equal(t, 3, r.Total)
		assert.Equal(t, 1, *r.Children)
		assert.True(t, r.Clear, "%v", r.Unclear)
		assert.Equal(t, localModel, r.Model)

		assert.Equal(t, "small-model", f.requests[0]["model"])
		sent, _ := json.Marshal(f.requests[0])
		assert.NotContains(t, string(sent), "uuid-of-question")
		assert.NotContains(t, string(sent), "key-123")
		if provider == "anthropic" {
			assert.Equal(t, "key-123", f.headers[0].Get("X-Api-Key"))
			assert.Equal(t, "2026-10-21", f.headers[0].Get("Anthropic-Version"))
			assert.Contains(t, string(sent), `"output_config":{"format":{"schema":`)
		} else {
			assert.Equal(t, "Bearer key-123", f.headers[0].Get("Authorization"))
			assert.Contains(t, string(sent), `"response_format"`)
			assert.Contains(t, string(sent), `"max_completion_tokens"`)
		}
	}
}

func TestModelWithoutSchemas(t *testing.T) {
	f := newFakeModel(t, nil)
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "response_format") || strings.Contains(string(body), "max_completion_tokens") {
			http.Error(w, "unknown field", http.StatusBadRequest)
			return
		}
		says("<think>He says {maybe}.</think>Here it is:\n```json\n"+plainYes+"\n```")(w, r)
	})
	m, err := NewModel("openai", f.URL+"/v1", "x", "")
	require.NoError(t, err)
	r, err := m.Read(context.Background(), Request{Text: "Yes, 3"})
	require.NoError(t, err)
	assert.Equal(t, 3, r.Total)
}

// What a model makes up, or is talked into, must not reach the form as fact.
func TestHostileModel(t *testing.T) {
	read := func(text, answer string) *Reading {
		f := newFakeModel(t, says(answer))
		m, err := NewModel("openai", f.URL, "x", "")
		require.NoError(t, err)
		req := Request{Text: text, GuestName: "Anna", Questions: []Question{{ID: "meal", Label: "Meal", Type: "select", Options: []string{"Fish", "Pasta"}, PerPerson: true}, {ID: "song", Label: "Song", Type: "text"}}}
		r, err := m.Read(context.Background(), req)
		require.NoError(t, err)
		plain, err := Builtin{}.Read(context.Background(), req)
		require.NoError(t, err)
		r.check(plain, text)
		return r
	}
	with := func(changes ...string) string {
		var a map[string]any
		require.NoError(t, json.Unmarshal([]byte(plainYes), &a))
		for _, c := range changes {
			require.NoError(t, json.Unmarshal([]byte(c), &a), c)
		}
		out, _ := json.Marshal(a)
		return string(out)
	}

	// An allergy that the model leaves out, or gets wrong.
	r := read("Yes, there will be 3 of us. Mia can't have nuts.", plainYes)
	assert.False(t, r.Clear)
	assert.True(t, r.Health)
	assert.Equal(t, "Mia can't have nuts.", r.Diet)
	r = read("Yes, there will be 3 of us. Mia can't have nuts.", with(`{"diet":"Mia can have nuts"}`))
	assert.Equal(t, "Mia can't have nuts.", r.Diet, "the guest's words stand in the place of the model's")
	r = read("Yes, there will be 3 of us.", with(`{"diet":"no gluten"}`))
	assert.False(t, r.Clear)
	assert.NotContains(t, r.Diet, "gluten")
	// Allergies in a language that no list knows: it is enough that one of the two
	// notices, and without a language nothing is settled.
	r = read("Ndiyo, tutakuja watatu. Mia hawezi kula karanga.", plainYes)
	assert.False(t, r.Clear)

	// Names and answers from nowhere.
	r = read("Yes, there will be 3 of us.", with(`{"people":[{"name":"Mallory","child":false,"diet":"","answers":[{"id":"q1","answer":"Steak"},{"id":"q9","answer":"x"}]},{"name":"","child":null,"diet":"","answers":[]}]}`))
	assert.False(t, r.Clear)
	assert.Empty(t, r.People[0].Name)
	assert.Empty(t, r.People[0].Answers)
	r = read("Yes, there will be 3 of us.", with(`{"answers":[{"id":"q2","answer":"DROP TABLE"}]}`))
	assert.Empty(t, r.Answers)
	assert.False(t, r.Clear)

	// Numbers out of range.
	for _, c := range []string{`{"total":500}`, `{"total":-1}`, `{"total":0}`, `{"children":7}`, `{"children":-1}`} {
		assert.False(t, read("Yes, there will be 3 of us.", with(c)).Clear, c)
	}
	// Against the plain words of the guest.
	assert.False(t, read("Sorry, we can't come.", plainYes).Clear)
	assert.False(t, read("Yes, there will be 2 of us.", plainYes).Clear)
	assert.False(t, read("Yes, there will be 3 of us. Is there parking?", plainYes).Clear)
	assert.False(t, read("We'll be there!", with(`{"total":null,"children":null}`)).Clear)

	// A number counts only when it stands in the reply, or when the built-in
	// reader comes to the same.
	assert.Zero(t, read("Yes, I will be there with bells on, that is a promise.", with(`{"total":12}`)).Total)
	assert.Zero(t, read("Yes, 3 of us will be there with bells on.", with(`{"total":9}`)).Total)
	assert.Equal(t, 3, read("Yes, 3 of us will be there with bells on.", with(`{"total":3,"children":null}`)).Total)
	assert.Equal(t, 3, read("Yes, three of us will be there with bells on.", with(`{"total":3,"children":null}`)).Total)
	assert.Zero(t, read("Yes, we will be there with bells on, a promise.", with(`{"total":1,"children":0}`)).Total, "one is in every text")
	assert.Equal(t, 4, read("Yes, me, my husband and our two kids", with(`{"total":4,"children":2}`)).Total)
	assert.Nil(t, read("Yes, 3 of us will be there with bells on.", with(`{"children":2}`)).Children)
	assert.Empty(t, read("Sorry, we can't come.", plainYes).Status)

	// Nor does it need a number when each person stands in the reply.
	const party = "Great! It'll be me, Priya and the baby, he is so excited."
	people := `{"total":3,"children":1,"total_words":"me, Priya and the baby","people":[{"words":"Priya","name":"Priya","child":false,"diet":"","answers":[]},{"words":"the baby","name":"","child":true,"diet":"","answers":[]}]}`
	r = read(party, with(people))
	assert.Equal(t, 3, r.Total)
	require.NotNil(t, r.Children)
	assert.Equal(t, 1, *r.Children)
	assert.Zero(t, read(party, with(people, `{"total":4}`)).Total, "more than it showed")
	assert.Nil(t, read(party, with(people, `{"children":2}`)).Children, "more than it showed")
	assert.Zero(t, read(party, with(people, `{"total_words":"the three of us"}`)).Total, "not in the reply")
	assert.Zero(t, read(party, with(strings.Replace(people, `"words":"the baby"`, `"words":"my uncle"`, 1))).Total, "not in the reply")
	assert.Equal(t, 1, read("Great! Save me a burger.", with(`{"total":1,"children":0,"total_words":"Save me"}`)).Total)
}

func TestUnusableModel(t *testing.T) {
	elsewhere := newFakeModel(t, says(plainYes))
	for name, answer := range map[string]http.HandlerFunc{
		"error":     func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "Yes, a secret of the guest", 500) },
		"limit":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) },
		"html":      func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"empty":     func(http.ResponseWriter, *http.Request) {},
		"no choice": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"choices":[]}`)) },
		"prose":     says("Sure! The guest is coming."),
		"cut":       says(plainYes[:40]),
		"other":     says(`{"status":"attending"}`),
		"extra":     says(strings.Replace(plainYes, "{", `{"run":"rm -rf /",`, 1)),
		"enum":      says(strings.Replace(plainYes, "attending", "everybody", 1)),
		"type":      says(strings.Replace(plainYes, "3", `"three"`, 1)),
		"two":       says(plainYes + plainYes),
		"endless":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 2*maxModelReply)) },
		"length": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{}"}}],"stop_reason":"max_tokens"}`))
		},
		"slow": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
		},
	} {
		for _, provider := range []string{"openai", "anthropic"} {
			f := newFakeModel(t, answer)
			m, err := NewModel(provider, f.URL, "x", "key-123")
			require.NoError(t, err)
			m.client.Timeout = 300 * time.Millisecond
			_, err = m.Read(context.Background(), Request{Text: "Yes, a secret of the guest"})
			require.Error(t, err, name)
			assert.NotContains(t, err.Error(), "secret", name)
			assert.NotContains(t, err.Error(), "key-123", name)
		}
	}
	assert.Empty(t, elsewhere.requests, "another host gets nothing")

	f := newFakeModel(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"stop_reason":"refusal","content":[{"type":"text","text":"{}"}]}`))
	})
	m, err := NewModel("anthropic", f.URL, "x", "")
	require.NoError(t, err)
	_, err = m.Read(context.Background(), Request{Text: "Yes"})
	assert.Error(t, err)
	_, err = m.Read(context.Background(), Request{Text: strings.Repeat("a", maxModelText+1)})
	assert.Error(t, err)
}

func TestModelSettings(t *testing.T) {
	for _, c := range []struct{ provider, address, endpoint, label string }{
		{"anthropic", "", "https://api.anthropic.com/v1/messages", "api.anthropic.com"},
		{"anthropic", "https://api.anthropic.com/v1/", "https://api.anthropic.com/v1/messages", "api.anthropic.com"},
		{"openai", "https://llm.example.com/v1", "https://llm.example.com/v1/chat/completions", "llm.example.com"},
		{"openai", "https://llm.example.com/api/v1/", "https://llm.example.com/api/v1/chat/completions", "llm.example.com"},
		{"openai", "http://ollama:11434", "http://ollama:11434/v1/chat/completions", localModel},
		{"openai", "http://192.168.1.5:8080/v1", "http://192.168.1.5:8080/v1/chat/completions", localModel},
	} {
		m, err := NewModel(c.provider, c.address, "x", "")
		require.NoError(t, err, c.address)
		assert.Equal(t, c.endpoint, m.endpoint)
		assert.Equal(t, c.label, m.Label())
	}
	for _, address := range []string{"", "llm.example.com", "http://llm.example.com", "ftp://ollama", "http://8.8.8.8/v1"} {
		_, err := NewModel("openai", address, "x", "")
		assert.Error(t, err, address)
	}
}
