package signup

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// OrganizerFromCtx extracts the organizer ID from the request context.
type OrganizerFromCtx func(ctx context.Context) (id string, ok bool)

// EventOwnershipChecker verifies that the given organizer can manage the event.
type EventOwnershipChecker func(ctx context.Context, eventID, organizerID string) error

// Handler holds the HTTP handlers for sign-up lists.
type Handler struct {
	service         *Service
	authMiddleware  func(http.Handler) http.Handler
	organizerFrom   OrganizerFromCtx
	checkEventOwner EventOwnershipChecker
	logger          zerolog.Logger
}

// NewHandler creates a new sign-up Handler.
func NewHandler(service *Service, authMiddleware func(http.Handler) http.Handler, organizerFrom OrganizerFromCtx, checkEventOwner EventOwnershipChecker, logger zerolog.Logger) *Handler {
	return &Handler{service: service, authMiddleware: authMiddleware, organizerFrom: organizerFrom, checkEventOwner: checkEventOwner, logger: logger}
}

// Routes returns a chi.Router with all sign-up routes mounted. Guests get the
// lists together with their RSVP, see rsvp.RsvpWithEvent.
func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()

	// For guests, with their personal link.
	r.Put("/public/{rsvpToken}/items/{itemId}", h.guest(h.guestSignUp))
	r.Delete("/public/{rsvpToken}/items/{itemId}", h.guest(h.guestWithdraw))

	// For the hosts of the event. Each change answers with all lists.
	r.Group(func(auth chi.Router) {
		auth.Use(h.authMiddleware)
		auth.Get("/event/{eventId}", h.host(nil))
		auth.Post("/event/{eventId}", h.host(h.create))
		auth.Put("/event/{eventId}/order", h.host(h.reorder))
		auth.Put("/event/{eventId}/lists/{listId}", h.host(h.save))
		auth.Delete("/event/{eventId}/lists/{listId}", h.host(h.delete))
		auth.Put("/event/{eventId}/items/{itemId}/guests/{attendeeId}", h.host(h.signUp))
		auth.Delete("/event/{eventId}/items/{itemId}/guests/{attendeeId}", h.host(h.withdraw))
		auth.Get("/event/{eventId}/export", h.export)
	})
	return r
}

// authorized returns the event in the URL when the caller is a host of it.
// Otherwise it answers, and returns "".
func (h *Handler) authorized(w http.ResponseWriter, r *http.Request) string {
	organizerID, ok := h.organizerFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return ""
	}
	eventID := chi.URLParam(r, "eventId")
	if err := h.checkEventOwner(r.Context(), eventID, organizerID); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found")
		return ""
	}
	return eventID
}

// host makes a handler that does something for a host, if do is not nil, and
// answers with the lists.
func (h *Handler) host(do func(r *http.Request, eventID string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eventID := h.authorized(w, r)
		if eventID == "" {
			return
		}
		if do != nil {
			if err := do(r, eventID); err != nil {
				h.fail(w, r, err)
				return
			}
		}
		lists, err := h.service.Lists(r.Context(), eventID)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		writeData(w, lists)
	}
}

func (h *Handler) guest(do func(r *http.Request, rsvpToken, itemID string) ([]*GuestList, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lists, err := do(r, chi.URLParam(r, "rsvpToken"), chi.URLParam(r, "itemId"))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		writeData(w, lists)
	}
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var conflict Conflict
	switch {
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, "conflict", conflict.Error())
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "This is no longer on the list.")
	case errcode.IsValidation(err):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	default:
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", chi.URLParam(r, "eventId")).Msg("sign-up request failed")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
	}
}

type signUpRequest struct {
	Quantity int    `json:"quantity"`
	Note     string `json:"note"`
}

func (h *Handler) guestSignUp(r *http.Request, rsvpToken, itemID string) ([]*GuestList, error) {
	var req signUpRequest
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	return h.service.SignUpAsGuest(r.Context(), rsvpToken, itemID, req.Quantity, req.Note)
}

func (h *Handler) guestWithdraw(r *http.Request, rsvpToken, itemID string) ([]*GuestList, error) {
	return h.service.WithdrawAsGuest(r.Context(), rsvpToken, itemID)
}

func (h *Handler) create(r *http.Request, eventID string) error {
	var req SaveRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	return h.service.Create(r.Context(), eventID, req)
}

func (h *Handler) save(r *http.Request, eventID string) error {
	var req SaveRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	return h.service.Save(r.Context(), eventID, chi.URLParam(r, "listId"), req)
}

func (h *Handler) reorder(r *http.Request, eventID string) error {
	var req struct {
		Lists []string `json:"lists"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	return h.service.Reorder(r.Context(), eventID, req.Lists)
}

func (h *Handler) delete(r *http.Request, eventID string) error {
	return h.service.Delete(r.Context(), eventID, chi.URLParam(r, "listId"))
}

func (h *Handler) signUp(r *http.Request, eventID string) error {
	var req signUpRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	return h.service.SignUp(r.Context(), eventID, chi.URLParam(r, "itemId"), chi.URLParam(r, "attendeeId"), req.Quantity, req.Note)
}

func (h *Handler) withdraw(r *http.Request, eventID string) error {
	return h.service.Withdraw(r.Context(), eventID, chi.URLParam(r, "itemId"), chi.URLParam(r, "attendeeId"))
}

// export writes one row for each sign-up, and one for each item that still needs
// somebody.
func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	eventID := h.authorized(w, r)
	if eventID == "" {
		return
	}
	lists, err := h.service.Lists(r.Context(), eventID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="sign-up-lists.csv"`)
	// UTF-8 BOM for Excel compatibility.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	out := csv.NewWriter(w)
	defer out.Flush()
	_ = out.Write([]string{"List", "Item", "Details", "Time", "Name", "Quantity", "Note"})
	for _, l := range lists {
		for _, i := range l.Items {
			row := func(name string, quantity int, note string) {
				_ = out.Write([]string{rsvp.DefangCSVCell(l.Title), rsvp.DefangCSVCell(i.Name), rsvp.DefangCSVCell(i.Note), i.Time, name, strconv.Itoa(quantity), rsvp.DefangCSVCell(note)})
			}
			for _, by := range i.SignUps {
				row(rsvp.DefangCSVCell(by.Name), by.Quantity, by.Note)
			}
			if left := i.Needed - i.Taken; left > 0 {
				row("(still open)", left, "")
			}
		}
	}
}

func decode(r *http.Request, into any) error {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return errcode.Validationf("invalid JSON body")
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
