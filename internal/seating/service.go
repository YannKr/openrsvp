package seating

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
)

// ListGuestsFunc returns everybody on the guest list of an event, whatever they
// replied, and the questions that each of them was asked.
type ListGuestsFunc func(ctx context.Context, eventID string) ([]Guest, []Question, error)

// ErrChanged means that somebody else saved the plan in the meantime.
var ErrChanged = errors.New("the plan has changed")

// ErrBusy means that the planner works for others. It makes one plan at a time
// for each event.
var ErrBusy = errors.New("the planner is busy")

// Service keeps the seating plans of events and makes new ones.
type Service struct {
	db         database.DB
	listGuests ListGuestsFunc
	// planning lets few plans be made at the same time: each takes a processor
	// for a few seconds.
	planning chan struct{}
	// events has a channel for each event that a plan is being made for. It is
	// closed when the plan is done.
	mu     sync.Mutex
	events map[string]chan struct{}
	wait   time.Duration // for a place in planning
	limit  time.Duration // for making one plan
	much   *effort       // for tests; nil is as much as a plan needs
}

// NewService creates a new seating Service.
func NewService(db database.DB, listGuests ListGuestsFunc) *Service {
	return &Service{db: db, listGuests: listGuests, planning: make(chan struct{}, 2), events: map[string]chan struct{}{},
		wait: 3 * time.Second, limit: 10 * time.Second}
}

// State is a plan with everything the page needs to show it.
type State struct {
	Plan Plan `json:"plan"`
	// Version is 0 while the event has no plan.
	Version int     `json:"version"`
	Guests  []Guest `json:"guests"`
	// Questions has the labels for Guest.Answers.
	Questions []Question `json:"questions"`
	Issues    []Issue    `json:"issues"`
}

// Get returns the plan of an event as it is with the guests of now.
func (s *Service) Get(ctx context.Context, eventID string) (*State, error) {
	guests, questions, err := s.listGuests(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("list guests: %w", err)
	}
	state := &State{Guests: guests, Questions: questions}
	var raw string
	err = s.db.QueryRowContext(ctx, "SELECT plan, version FROM seating_plans WHERE event_id = ?", eventID).Scan(&raw, &state.Version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("find seating plan: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &state.Plan); err != nil {
			return nil, fmt.Errorf("parse seating plan: %w", err)
		}
	}
	state.Plan.tidy(guests)
	state.Issues = state.Plan.issues(guests)
	return state, nil
}

// Save stores a plan. version is the one the change was made to; when it is not
// the stored one any more, Save changes nothing and returns ErrChanged.
func (s *Service) Save(ctx context.Context, eventID string, plan Plan, version int) (*State, error) {
	state, err := s.prepare(ctx, eventID, plan)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(state.Plan)
	if err != nil {
		return nil, fmt.Errorf("marshal seating plan: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var result sql.Result
	if version == 0 {
		result, err = s.db.ExecContext(ctx,
			"INSERT INTO seating_plans (event_id, plan, version, updated_at) VALUES (?, ?, 1, ?) ON CONFLICT (event_id) DO NOTHING",
			eventID, string(raw), now)
	} else {
		result, err = s.db.ExecContext(ctx,
			"UPDATE seating_plans SET plan = ?, version = version + 1, updated_at = ? WHERE event_id = ? AND version = ?",
			string(raw), now, eventID, version)
	}
	if err != nil {
		return nil, fmt.Errorf("save seating plan: %w", err)
	}
	if saved, err := result.RowsAffected(); err != nil {
		return nil, fmt.Errorf("save seating plan: %w", err)
	} else if saved == 0 {
		return nil, ErrChanged
	}
	state.Version = version + 1
	return state, nil
}

func (s *Service) prepare(ctx context.Context, eventID string, plan Plan) (*State, error) {
	if err := plan.check(); err != nil {
		return nil, err
	}
	guests, questions, err := s.listGuests(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("list guests: %w", err)
	}
	plan.tidy(guests)
	return &State{Plan: plan, Guests: guests, Questions: questions, Issues: plan.issues(guests)}, nil
}

// Move is one person who gets another place.
type Move struct {
	Person string `json:"person"`
	From   string `json:"from,omitempty"` // empty for somebody without a place
	To     string `json:"to,omitempty"`
}

// Suggestion is a plan that the host can take or leave. Nothing is stored.
type Suggestion struct {
	Places map[string]Place `json:"places"`
	Moves  []Move           `json:"moves"`
	Issues []Issue          `json:"issues"`
}

// Suggest makes places for everybody. With repair, it changes as few places as
// it can. Otherwise only the fixed ones stay.
func (s *Service) Suggest(ctx context.Context, eventID string, plan Plan, repair bool) (*Suggestion, error) {
	release, err := s.take(ctx, eventID)
	if err != nil {
		return nil, err
	}
	defer release()
	state, err := s.prepare(ctx, eventID, plan)
	if err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeout(ctx, s.limit)
	defer cancel()
	suggestion, err := state.Plan.suggest(limited, state.Guests, repair, s.much)
	if ctx.Err() != nil {
		return nil, ctx.Err() // Nobody waits for it any more.
	}
	return suggestion, err
}

// take waits a little for a place in the planner, and returns how to give it
// back.
func (s *Service) take(ctx context.Context, eventID string) (release func(), err error) {
	patience := time.NewTimer(s.wait)
	defer patience.Stop()
	done := make(chan struct{})
	for {
		s.mu.Lock()
		other, busy := s.events[eventID]
		if !busy {
			s.events[eventID] = done
		}
		s.mu.Unlock()
		if !busy {
			break
		}
		select {
		case <-other:
		case <-patience.C:
			return nil, ErrBusy
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	leave := func() {
		s.mu.Lock()
		delete(s.events, eventID)
		s.mu.Unlock()
		close(done)
	}
	select {
	case s.planning <- struct{}{}:
		return func() { <-s.planning; leave() }, nil
	case <-patience.C:
		leave()
		return nil, ErrBusy
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

func (plan *Plan) suggest(ctx context.Context, guests []Guest, repair bool, much *effort) (*Suggestion, error) {
	p, people := plan.problem(guests)
	if len(people) > maxPlanPeople {
		return nil, errcode.Validationf("the planner works for up to %d people", maxPlanPeople)
	}
	if much == nil {
		enough := p.enough()
		much = &enough
	}
	var home []int
	if repair {
		home = p.at
	}
	at, _ := p.solve(ctx, home, *much)
	if repair && slices.Equal(at, p.at) {
		// Nobody has to move. So this is about wishes, which are worth some moves.
		p.wishesFirst = true
		at, _ = p.solve(ctx, home, *much)
	}

	suggested := *plan
	suggested.Places = make(map[string]Place, len(people))
	out := &Suggestion{Moves: []Move{}}
	for i, g := range people {
		move := Move{Person: g.ID}
		if p.at[i] != nowhere {
			move.From = plan.Tables[p.at[i]].ID
		}
		if at[i] != nowhere {
			move.To = plan.Tables[at[i]].ID
			suggested.Places[g.ID] = Place{Table: move.To, Fixed: p.people[i].fixed}
		}
		if move.From != move.To {
			out.Moves = append(out.Moves, move)
		}
	}
	out.Places = suggested.Places
	out.Issues = suggested.issues(guests)
	return out, nil
}
