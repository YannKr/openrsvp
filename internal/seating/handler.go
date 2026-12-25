package seating

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// OrganizerFromCtx extracts the organizer ID from the request context.
type OrganizerFromCtx func(ctx context.Context) (id string, ok bool)

// EventOwnershipChecker verifies that the given organizer can manage the event.
type EventOwnershipChecker func(ctx context.Context, eventID, organizerID string) error

// Handler holds the HTTP handlers for seating plans. All of them are for the
// hosts of the event.
type Handler struct {
	service         *Service
	authMiddleware  func(http.Handler) http.Handler
	organizerFrom   OrganizerFromCtx
	checkEventOwner EventOwnershipChecker
	logger          zerolog.Logger
}

// NewHandler creates a new seating Handler.
func NewHandler(service *Service, authMiddleware func(http.Handler) http.Handler, organizerFrom OrganizerFromCtx, checkEventOwner EventOwnershipChecker, logger zerolog.Logger) *Handler {
	return &Handler{service: service, authMiddleware: authMiddleware, organizerFrom: organizerFrom, checkEventOwner: checkEventOwner, logger: logger}
}

// Routes returns a chi.Router with all seating routes mounted.
func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(h.authMiddleware)
	r.Get("/event/{eventId}", h.handle(h.get))
	r.Put("/event/{eventId}", h.handle(h.save))
	r.Post("/event/{eventId}/suggest", h.handle(h.suggest))
	r.Get("/event/{eventId}/export", h.handle(h.export))
	return r
}

// handle checks that the caller is a host of the event and turns errors into
// answers.
func (h *Handler) handle(do func(w http.ResponseWriter, r *http.Request, eventID string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		organizerID, ok := h.organizerFrom(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		eventID := chi.URLParam(r, "eventId")
		if err := h.checkEventOwner(r.Context(), eventID, organizerID); err != nil {
			writeError(w, http.StatusNotFound, "not_found", "event not found")
			return
		}
		err := do(w, r, eventID)
		switch {
		case err == nil:
		case errors.Is(err, ErrChanged):
			writeError(w, http.StatusConflict, "conflict", "Somebody else changed the seating plan.")
		case errors.Is(err, ErrBusy):
			w.Header().Set("Retry-After", "10")
			writeError(w, http.StatusServiceUnavailable, "busy", "The planner is busy. Please try again in a moment.")
		case r.Context().Err() != nil:
			// The client is gone, so nobody reads an answer.
		case errcode.IsValidation(err):
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		default:
			ref := errcode.Ref()
			h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Msg("seating plan request failed")
			writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		}
	}
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request, eventID string) error {
	state, err := h.service.Get(r.Context(), eventID)
	if err != nil {
		return err
	}
	writeData(w, state)
	return nil
}

func (h *Handler) save(w http.ResponseWriter, r *http.Request, eventID string) error {
	var req struct {
		Plan    Plan `json:"plan"`
		Version int  `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errcode.Validationf("invalid JSON body")
	}
	state, err := h.service.Save(r.Context(), eventID, req.Plan, req.Version)
	if err != nil {
		return err
	}
	// The page has the rest already, and a phone saves after each change.
	writeData(w, map[string]any{"version": state.Version, "issues": state.Issues})
	return nil
}

func (h *Handler) suggest(w http.ResponseWriter, r *http.Request, eventID string) error {
	var req struct {
		Plan   Plan `json:"plan"`
		Repair bool `json:"repair"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errcode.Validationf("invalid JSON body")
	}
	suggestion, err := h.service.Suggest(r.Context(), eventID, req.Plan, req.Repair)
	if err != nil {
		return err
	}
	writeData(w, suggestion)
	return nil
}

// export writes one row for each person, table by table. Who has no place comes
// last.
func (h *Handler) export(w http.ResponseWriter, r *http.Request, eventID string) error {
	state, err := h.service.Get(r.Context(), eventID)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="seating-plan.csv"`)
	// UTF-8 BOM for Excel compatibility.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	out := csv.NewWriter(w)
	defer out.Flush()

	header := []string{"Table", "Name", "Party", "Adult or Child", "Dietary Notes"}
	for _, q := range state.Questions {
		label := q.Label
		if !q.PerPerson {
			label += " (for the party)"
		}
		header = append(header, rsvp.DefangCSVCell(label))
	}
	_ = out.Write(header)

	order := map[string]int{"": len(state.Plan.Tables)}
	names := map[string]string{"": "No place yet"}
	for i, t := range state.Plan.Tables {
		order[t.ID], names[t.ID] = i, t.Name
	}
	guests := slices.DeleteFunc(slices.Clone(state.Guests), func(g Guest) bool { return !state.Plan.coming(g) })
	table := func(g Guest) string { return state.Plan.Places[g.ID].Table }
	slices.SortStableFunc(guests, func(a, b Guest) int {
		return cmp.Or(cmp.Compare(order[table(a)], order[table(b)]), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	for _, g := range guests {
		kind := "Adult"
		if g.Child {
			kind = "Child"
		}
		row := []string{rsvp.DefangCSVCell(names[table(g)]), rsvp.DefangCSVCell(g.Name), rsvp.DefangCSVCell(g.PartyName), kind, rsvp.DefangCSVCell(g.DietaryNotes)}
		for _, q := range state.Questions {
			row = append(row, rsvp.DefangCSVCell(g.Answers[q.ID]))
		}
		_ = out.Write(row)
	}
	return nil
}

func writeData(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": message})
}
