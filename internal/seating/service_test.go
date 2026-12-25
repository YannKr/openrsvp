package seating

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// room returns a service for events with the same guests, and a plan for them
// that nobody can finish quickly.
func room() (*Service, Plan) {
	var guests []Guest
	var tables []Table
	for i := range 60 {
		id := string(rune('A' + i))
		guests = append(guests, party(id, id+"1", id+"2", id+"3")...)
		if i%2 == 0 {
			tables = append(tables, table(id, 6))
		}
	}
	plan := Plan{Tables: tables, Rules: []Rule{{ID: "x", Kind: RuleTogether, People: []string{"A1", "B1", "C1"}}}}
	return NewService(nil, func(context.Context, string) ([]Guest, []Question, error) { return guests, nil, nil }), plan
}

func TestPlannerSaysWhenItIsBusy(t *testing.T) {
	s, plan := room()
	s.wait = 20 * time.Millisecond
	ctx := context.Background()

	// Two hosts of one event: one plan at a time.
	release, err := s.take(ctx, "e1")
	require.NoError(t, err)
	_, err = s.Suggest(ctx, "e1", plan, false)
	require.ErrorIs(t, err, ErrBusy)

	// Every slot is taken by other events.
	var others []func()
	for _, id := range []string{"e2", "e3", "e4", "e5"}[:cap(s.planning)-1] {
		other, err := s.take(ctx, id)
		require.NoError(t, err)
		others = append(others, other)
	}
	_, err = s.Suggest(ctx, "e9", plan, false)
	require.ErrorIs(t, err, ErrBusy)

	release()
	again, err := s.take(ctx, "e1")
	require.NoError(t, err, "a place is free again, also for the same event")
	again()
	for _, other := range others {
		other()
	}
	assert.Empty(t, s.planning)
	assert.Empty(t, s.events)
}

func TestPlannerStopsWhenNobodyWaits(t *testing.T) {
	s, plan := room()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := s.Suggest(ctx, "e1", plan, false)
	require.ErrorIs(t, err, context.Canceled)

	// The same over the network. Only the client's leaving ends this effort.
	s.much = &effort{rounds: 1 << 40, steps: 1 << 40}
	s.limit = time.Hour
	s.wait = 200 * time.Millisecond
	handler := NewHandler(s, func(next http.Handler) http.Handler { return next }, func(context.Context) (string, bool) { return "o", true },
		func(context.Context, string, string) error { return nil }, zerolog.Nop())
	server := httptest.NewServer(handler.Routes())
	defer server.Close()
	body, err := json.Marshal(map[string]any{"plan": plan})
	require.NoError(t, err)
	post := func(ctx context.Context) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/event/e1/suggest", bytes.NewReader(body))
		require.NoError(t, err)
		return http.DefaultClient.Do(req)
	}
	ctx, cancel = context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := post(ctx) //nolint:bodyclose // There is no answer.
		done <- err
	}()
	require.Eventually(t, func() bool { return len(s.planning) == 1 }, time.Minute, time.Millisecond)

	// Meanwhile a second host of the event is told to come back.
	busy, err := post(context.Background())
	require.NoError(t, err)
	defer func() { _ = busy.Body.Close() }()
	assert.Equal(t, http.StatusServiceUnavailable, busy.StatusCode)
	assert.NotEmpty(t, busy.Header.Get("Retry-After"))

	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Eventually(t, func() bool { return len(s.planning) == 0 }, time.Minute, time.Millisecond, "it plans on for nobody")

	// Its own limit is no error: the best plan until then is the answer.
	s, plan = room()
	s.limit = time.Nanosecond
	suggestion, err := s.Suggest(context.Background(), "e1", plan, false)
	require.NoError(t, err)
	assert.Len(t, suggestion.Places, 180)
}

func BenchmarkIssuesOfTheLargestPlan(b *testing.B) {
	guests, plan := largest()
	for b.Loop() {
		plan.issues(guests)
	}
}

// largest returns as many wishes as a plan can have.
func largest() ([]Guest, *Plan) {
	var guests []Guest
	plan := &Plan{Places: map[string]Place{}}
	name := func(i int) string {
		return "g" + string(rune('0'+i/1000)) + string(rune('0'+i/100%10)) + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
	}
	for i := range maxPlanPeople {
		guests = append(guests, Guest{ID: name(i), Name: name(i), Party: name(i / 3), Status: "attending"})
		plan.Places[name(i)] = Place{Table: name(i % maxTables)}
	}
	for i := range maxTables {
		plan.Tables = append(plan.Tables, table(name(i), 7))
	}
	for i := range maxAllRules / maxRulePeople {
		rule := Rule{ID: name(i), Kind: []string{RuleApart, RuleTogether}[i%2]}
		for j := range maxRulePeople {
			rule.People = append(rule.People, name((i*37+j*13)%maxPlanPeople))
		}
		plan.Rules = append(plan.Rules, rule)
	}
	return guests, plan
}
