package rsvp

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/calendar"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
)

// OrganizerFromCtx extracts the organizer ID from the request context.
type OrganizerFromCtx func(ctx context.Context) (id string, ok bool)

// EventOwnershipChecker verifies that the given organizer owns the event.
// Returns nil if ownership is confirmed; a non-nil error otherwise.
type EventOwnershipChecker func(ctx context.Context, eventID, organizerID string) error

// Handler holds HTTP handlers for RSVP endpoints.
type Handler struct {
	service         *Service
	authMiddleware  func(http.Handler) http.Handler
	organizerFrom   OrganizerFromCtx
	checkEventOwner EventOwnershipChecker
	logger          zerolog.Logger
}

// NewHandler creates a new RSVP Handler.
func NewHandler(service *Service, authMiddleware func(http.Handler) http.Handler, organizerFrom OrganizerFromCtx, checkEventOwner EventOwnershipChecker, logger zerolog.Logger) *Handler {
	return &Handler{
		service:         service,
		authMiddleware:  authMiddleware,
		organizerFrom:   organizerFrom,
		checkEventOwner: checkEventOwner,
		logger:          logger,
	}
}

// Routes returns a chi.Router with all RSVP routes mounted.
func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()

	// Public routes (no authentication required).
	r.Get("/public/{shareToken}", h.handleGetPublicInvite)
	r.Post("/public/{shareToken}", h.handleSubmitRSVP)
	r.Post("/public/{shareToken}/lookup", h.handleLookupRSVP)
	r.Get("/public/{shareToken}/calendar.ics", h.handleCalendarDownload)
	r.Get("/public/token/{rsvpToken}", h.handleGetByToken)
	r.Put("/public/token/{rsvpToken}", h.handleUpdateByToken)
	r.Patch("/public/token/{rsvpToken}", h.handleUpdateByToken)

	// Authenticated routes.
	r.Group(func(auth chi.Router) {
		auth.Use(h.authMiddleware)
		auth.Get("/event/{eventId}", h.handleListByEvent)
		auth.Get("/event/{eventId}/stats", h.handleStats)
		auth.Get("/event/{eventId}/export", h.handleExportCSV)
		auth.Patch("/event/{eventId}/{attendeeId}", h.handleUpdateAttendee)
		auth.Post("/event/{eventId}/{attendeeId}/promote", h.handlePromoteAttendee)
		auth.Delete("/event/{eventId}/{attendeeId}", h.handleRemoveAttendee)
		auth.Get("/import/template", h.handleImportTemplate)
		auth.Post("/event/{eventId}/import/preview", h.handleImportPreview)
		auth.Post("/event/{eventId}/import", h.handleImportExecute)
	})

	return r
}

func (h *Handler) handleGetPublicInvite(w http.ResponseWriter, r *http.Request) {
	shareToken := chi.URLParam(r, "shareToken")

	data, err := h.service.GetPublicInvite(r.Context(), shareToken)
	if err != nil {
		if err.Error() == "event not found" {
			writeError(w, http.StatusNotFound, "not_found", "event not found")
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("share_token", shareToken).Msg("failed to get public invite")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (h *Handler) handleSubmitRSVP(w http.ResponseWriter, r *http.Request) {
	shareToken := chi.URLParam(r, "shareToken")

	var req RSVPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}

	attendee, err := h.service.SubmitRSVP(r.Context(), shareToken, req)
	if err != nil {
		if err.Error() == "event not found" || err.Error() == "event is not accepting RSVPs" {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		if isRSVPValidationError(err) {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("share_token", shareToken).Msg("failed to submit RSVP")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"data": attendee})
}

func (h *Handler) handleGetByToken(w http.ResponseWriter, r *http.Request) {
	rsvpToken := chi.URLParam(r, "rsvpToken")

	data, err := h.service.GetByTokenWithEvent(r.Context(), rsvpToken)
	if err != nil {
		msg := err.Error()
		if msg == "rsvp not found" || msg == "event not found" {
			writeError(w, http.StatusNotFound, "not_found", msg)
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Msg("failed to get RSVP by token")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (h *Handler) handleUpdateByToken(w http.ResponseWriter, r *http.Request) {
	rsvpToken := chi.URLParam(r, "rsvpToken")

	var req UpdateRSVPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}

	attendee, err := h.service.UpdateByToken(r.Context(), rsvpToken, req)
	if err != nil {
		msg := err.Error()
		if msg == "rsvp not found" || msg == "event not found" {
			writeError(w, http.StatusNotFound, "not_found", msg)
			return
		}
		if isRSVPValidationError(err) {
			writeError(w, http.StatusBadRequest, "bad_request", msg)
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Msg("failed to update RSVP by token")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": attendee})
}

func (h *Handler) handleLookupRSVP(w http.ResponseWriter, r *http.Request) {
	shareToken := chi.URLParam(r, "shareToken")

	var req LookupRSVPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "email is required")
		return
	}

	err := h.service.SendRSVPLookupEmail(r.Context(), shareToken, req.Email)
	if err != nil {
		if err.Error() == "event not found" {
			writeError(w, http.StatusNotFound, "not_found", "event not found")
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("share_token", shareToken).Msg("failed to send RSVP lookup email")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]string{
			"message": "If you have an RSVP, you'll receive an email shortly with a link to manage it.",
		},
	})
}

func (h *Handler) handleCalendarDownload(w http.ResponseWriter, r *http.Request) {
	shareToken := chi.URLParam(r, "shareToken")

	data, err := h.service.GetEventForCalendar(r.Context(), shareToken)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	icsContent := calendar.GenerateICS(*data)

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s.ics"`, slugify(data.Title)))
	_, _ = w.Write([]byte(icsContent))
}

func (h *Handler) handleExportCSV(w http.ResponseWriter, r *http.Request) {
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

	status := r.URL.Query().Get("status")
	if status == "" {
		status = "all"
	}
	if status != "all" && !isValidRSVPStatus(status) {
		writeError(w, http.StatusBadRequest, "bad_request",
			"invalid status filter: must be all, attending, maybe, declined, pending, or waitlisted")
		return
	}

	// One row for each RSVP, or with rows=people one for each person.
	perPerson := r.URL.Query().Get("rows") == "people"

	attendees, err := h.service.ListByEvent(r.Context(), eventID)
	if err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Msg("failed to list attendees for export")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	// Filter by status.
	if status != "all" {
		filtered := make([]*Attendee, 0, len(attendees))
		for _, a := range attendees {
			if a.RSVPStatus == status {
				filtered = append(filtered, a)
			}
		}
		attendees = filtered
	}

	// Fetch event title for the filename.
	ev, err := h.service.GetEventByID(r.Context(), eventID)
	if err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Msg("failed to get event for export")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	filename := fmt.Sprintf("%s-guests-%s.csv", slugify(ev.Title), status)
	if perPerson {
		filename = fmt.Sprintf("%s-people-%s.csv", slugify(ev.Title), status)
	}

	// Fetch question data for CSV export.
	exportData, err := h.service.GetExportQuestions(r.Context(), eventID)
	if err != nil {
		h.logger.Error().Err(err).Str("event_id", eventID).Msg("failed to get questions for export")
		// Non-fatal: continue without question columns.
		exportData = nil
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s"`, filename))

	// UTF-8 BOM for Excel compatibility.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})

	writer := csv.NewWriter(w)
	defer writer.Flush()
	if perPerson {
		writePeopleCSV(writer, ev, attendees, exportData)
		return
	}

	// Build header with optional question columns.
	header := []string{"Name", "Email", "Phone", "RSVP Status", "Dietary Notes", "Plus Ones", "RSVP Date"}
	if ev.ChildCountEnabled {
		header = append(header, "Adults", "Children")
	}
	// The diet notes and the answers of the others would otherwise be missing without a hint.
	othersColumn := ev.NamedGuestsEnabled || slices.ContainsFunc(attendees, func(a *Attendee) bool { return a.OthersLabel(nil) != "" })
	if othersColumn {
		header = append(header, "Others in Party")
	}
	if exportData != nil {
		// Question labels are user input, so defang them like data cells.
		for _, label := range exportData.Labels {
			header = append(header, DefangCSVCell(label))
		}
	}
	_ = writer.Write(header)

	for _, a := range attendees {
		email := ""
		if a.Email != nil {
			email = *a.Email
		}
		phone := ""
		if a.Phone != nil {
			phone = *a.Phone
		}
		// Defang formula-prefix characters on every cell so that opening
		// the exported CSV in a spreadsheet cannot execute attacker-supplied
		// formulas (e.g. a guest named "=cmd|'/c calc'!A0" or a phone of
		// "+cmd|...").
		row := []string{
			DefangCSVCell(a.Name),
			DefangCSVCell(email),
			DefangCSVCell(phone),
			DefangCSVCell(a.RSVPStatus),
			DefangCSVCell(a.DietaryNotes),
			strconv.Itoa(a.PlusOnes),
			a.CreatedAt.Format("2006-01-02 15:04:05"),
		}
		if ev.ChildCountEnabled {
			adults := 1 + a.PlusOnes - a.Children
			if a.RSVPStatus == "declined" {
				adults = 0
			}
			row = append(row, strconv.Itoa(adults), strconv.Itoa(a.Children))
		}
		if othersColumn {
			row = append(row, DefangCSVCell(a.OthersLabel(exportData)))
		}

		// Append question answer columns.
		if exportData != nil {
			attendeeAnswers := exportData.AnswersByAttendee[a.ID]
			for _, qID := range exportData.QuestionIDs {
				answer := ""
				if attendeeAnswers != nil {
					answer = attendeeAnswers[qID]
				}
				row = append(row, DefangCSVCell(answer))
			}
		}

		_ = writer.Write(row)
	}
}

// writePeopleCSV writes one row for each person: 1 + PlusOnes for each party, so
// the rows of the attending parties add up to the headcount. The contact details
// stand only in the row of the guest who replied, so that a mailing from this
// file reaches each of them once.
func writePeopleCSV(writer *csv.Writer, ev *event.Event, attendees []*Attendee, questions *ExportQuestionsData) {
	header := []string{"Name", "Party", "RSVP Status", "Dietary Notes", "Email", "Phone", "RSVP Date"}
	if ev.ChildCountEnabled {
		header = append(header, "Adult or Child")
	}
	if questions != nil {
		for _, label := range questions.Labels {
			header = append(header, DefangCSVCell(label))
		}
	}
	_ = writer.Write(header)

	for _, a := range attendees {
		for i, p := range a.Everyone() {
			email, phone, answers := "", "", p.Answers
			if i == 0 {
				if a.Email != nil {
					email = *a.Email
				}
				if a.Phone != nil {
					phone = *a.Phone
				}
				if questions != nil {
					answers = questions.AnswersByAttendee[a.ID]
				}
			}
			row := []string{
				DefangCSVCell(p.Name),
				DefangCSVCell(a.Name),
				DefangCSVCell(a.RSVPStatus),
				DefangCSVCell(p.DietaryNotes),
				DefangCSVCell(email),
				DefangCSVCell(phone),
				a.CreatedAt.Format("2006-01-02 15:04:05"),
			}
			if ev.ChildCountEnabled {
				kind := "Adult"
				if p.Child {
					kind = "Child"
				}
				row = append(row, kind)
			}
			if questions != nil {
				for _, id := range questions.QuestionIDs {
					row = append(row, DefangCSVCell(answers[id]))
				}
			}
			_ = writer.Write(row)
		}
	}
}

func (h *Handler) handleUpdateAttendee(w http.ResponseWriter, r *http.Request) {
	organizerID, ok := h.organizerFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	eventID := chi.URLParam(r, "eventId")
	attendeeID := chi.URLParam(r, "attendeeId")

	if err := h.checkEventOwner(r.Context(), eventID, organizerID); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found")
		return
	}

	var req OrganizerUpdateAttendeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}

	attendee, err := h.service.UpdateAttendeeAsOrganizer(r.Context(), eventID, attendeeID, req)
	if err != nil {
		msg := err.Error()
		if msg == "attendee not found" || msg == "attendee does not belong to this event" {
			writeError(w, http.StatusNotFound, "not_found", msg)
			return
		}
		if isRSVPValidationError(err) {
			writeError(w, http.StatusBadRequest, "bad_request", msg)
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Str("attendee_id", attendeeID).Msg("failed to update attendee")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": attendee})
}

func (h *Handler) handleListByEvent(w http.ResponseWriter, r *http.Request) {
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

	attendees, _, err := h.service.ListWithAnswers(r.Context(), eventID)
	if err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Msg("failed to list attendees by event")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": attendees})
}

func (h *Handler) handleStats(w http.ResponseWriter, r *http.Request) {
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

	stats, err := h.service.GetStats(r.Context(), eventID)
	if err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Msg("failed to get RSVP stats")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": stats})
}

func (h *Handler) handleRemoveAttendee(w http.ResponseWriter, r *http.Request) {
	organizerID, ok := h.organizerFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	eventID := chi.URLParam(r, "eventId")
	attendeeID := chi.URLParam(r, "attendeeId")

	if err := h.checkEventOwner(r.Context(), eventID, organizerID); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found")
		return
	}

	err := h.service.RemoveAttendee(r.Context(), eventID, attendeeID)
	if err != nil {
		if err.Error() == "attendee not found" || err.Error() == "attendee does not belong to this event" {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Str("attendee_id", attendeeID).Msg("failed to remove attendee")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]string{"message": "attendee removed"}})
}

func (h *Handler) handlePromoteAttendee(w http.ResponseWriter, r *http.Request) {
	organizerID, ok := h.organizerFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	eventID := chi.URLParam(r, "eventId")
	attendeeID := chi.URLParam(r, "attendeeId")

	if err := h.checkEventOwner(r.Context(), eventID, organizerID); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found")
		return
	}

	attendee, err := h.service.PromoteAttendee(r.Context(), eventID, attendeeID)
	if err != nil {
		if err.Error() == "attendee not found" || err.Error() == "attendee does not belong to this event" {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		if isRSVPValidationError(err) {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_ref", ref).Str("event_id", eventID).Str("attendee_id", attendeeID).Msg("failed to promote attendee")
		writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": attendee})
}

// slugify converts a string to a URL-safe slug for filenames.
// Replaces non-alphanumeric characters with hyphens, lowercases,
// trims leading/trailing hyphens, collapses consecutive hyphens.
// Returns "event" as a fallback if the result would be empty.
func slugify(s string) string {
	slug := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "event"
	}
	return slug
}

// isRSVPValidationError returns true if the error is a client input problem
// whose message is safe to return verbatim.
//
// This used to be an allowlist of message prefixes, which failed open to HTTP
// 500 for every message not on the list — real guests were blocked from RSVPing
// by an unactionable "an internal error occurred (ref: ...)". The service now
// tags these with ErrValidation instead, so new validation messages are covered
// automatically.
func isRSVPValidationError(err error) bool {
	return errcode.IsValidation(err)
}

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes a JSON error response.
func writeError(w http.ResponseWriter, status int, errCode, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":   errCode,
		"message": message,
	})
}
