package reply

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/errcode"
)

// OrganizerFromCtx extracts the organizer ID from the request context.
type OrganizerFromCtx func(ctx context.Context) (id string, ok bool)

// EventOwnershipChecker verifies that the given organizer manages the event.
// Returns nil if so; a non-nil error otherwise.
type EventOwnershipChecker func(ctx context.Context, eventID, organizerID string) error

// Handler provides the HTTP endpoints for the replies of guests. All of them are
// for hosts.
type Handler struct {
	service         *Service
	mailbox         *Mailbox // nil when this server receives no replies
	authMiddleware  func(http.Handler) http.Handler
	organizerFrom   OrganizerFromCtx
	checkEventOwner EventOwnershipChecker
	logger          zerolog.Logger
}

// NewHandler creates a new Handler. The mailbox is nil when this server receives
// no replies.
func NewHandler(service *Service, mailbox *Mailbox, authMiddleware func(http.Handler) http.Handler, organizerFrom OrganizerFromCtx, checkEventOwner EventOwnershipChecker, logger zerolog.Logger) *Handler {
	return &Handler{service, mailbox, authMiddleware, organizerFrom, checkEventOwner, logger}
}

// Routes returns a chi.Router with all routes mounted.
func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(h.authMiddleware)
	r.Get("/event/{eventId}", h.handleList)
	r.Post("/event/{eventId}/{replyId}/accept", h.handleAccept)
	r.Post("/event/{eventId}/{replyId}/dismiss", h.handleDismiss)
	return r
}

// eventID returns the event of a request, or "" after it wrote an error.
func (h *Handler) eventID(w http.ResponseWriter, r *http.Request) string {
	organizerID, ok := h.organizerFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return ""
	}
	eventID := chi.URLParam(r, "eventId")
	if h.checkEventOwner(r.Context(), eventID, organizerID) != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found")
		return ""
	}
	return eventID
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	eventID := h.eventID(w, r)
	if eventID == "" {
		return
	}
	view, err := h.service.Overview(r.Context(), eventID)
	if err != nil {
		h.fail(w, err, eventID)
		return
	}
	if h.mailbox != nil {
		view.Mailbox = h.mailbox.State()
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": view})
}

// acceptRequest is the form as the host accepts it.
type acceptRequest struct {
	Form
	// AttendeeUpdatedAt is the version of the RSVP that the host saw.
	AttendeeUpdatedAt time.Time `json:"attendeeUpdatedAt"`
	seenMails
}

// seenMails names the mails that the host saw. One that came later must not be
// closed with them.
type seenMails struct {
	Mails []string `json:"mails"`
}

func (h *Handler) handleAccept(w http.ResponseWriter, r *http.Request) {
	eventID := h.eventID(w, r)
	if eventID == "" {
		return
	}
	var req acceptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	attendee, err := h.service.Accept(r.Context(), eventID, chi.URLParam(r, "replyId"), req.Mails, req.Form, req.AttendeeUpdatedAt)
	if err != nil {
		h.fail(w, err, eventID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": attendee})
}

func (h *Handler) handleDismiss(w http.ResponseWriter, r *http.Request) {
	eventID := h.eventID(w, r)
	if eventID == "" {
		return
	}
	var req seenMails
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if err := h.service.Dismiss(r.Context(), eventID, chi.URLParam(r, "replyId"), req.Mails); err != nil {
		h.fail(w, err, eventID)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]string{"message": "reply closed"}})
}

func (h *Handler) fail(w http.ResponseWriter, err error, eventID string) {
	switch {
	case errcode.IsValidation(err):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, "not_found", "reply not found")
	default:
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Str("event_id", eventID).Msg("replies: request failed")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
