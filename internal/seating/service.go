package seating

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
)

// ListGuestsFunc returns everybody on the guest list of an event, whatever they
// replied, and the questions that each of them was asked.
type ListGuestsFunc func(ctx context.Context, eventID string) ([]Guest, []Question, error)

// ErrChanged means that somebody else saved the plan in the meantime.
var ErrChanged = errors.New("the plan has changed")

// Service keeps the seating plans of events and makes new ones.
type Service struct {
	db         database.DB
	listGuests ListGuestsFunc
	// planning lets few plans be made at the same time: each takes a processor
	// for a few seconds.
	planning chan struct{}
}

// NewService creates a new seating Service.
func NewService(db database.DB, listGuests ListGuestsFunc) *Service {
	return &Service{db: db, listGuests: listGuests, planning: make(chan struct{}, 2)}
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

// Delete removes the plan of an event.
func (s *Service) Delete(ctx context.Context, eventID string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM seating_plans WHERE event_id = ?", eventID); err != nil {
		return fmt.Errorf("delete seating plan: %w", err)
	}
	return nil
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
	state, err := s.prepare(ctx, eventID, plan)
	if err != nil {
		return nil, err
	}
	select {
	case s.planning <- struct{}{}:
		defer func() { <-s.planning }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return state.Plan.suggest(ctx, state.Guests, repair, nil)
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
