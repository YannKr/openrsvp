package sealed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/errcode"
)

// Handler holds the HTTP handlers for sealed events.
type Handler struct {
	store          *Store
	authMiddleware func(http.Handler) http.Handler
	organizerFrom  func(ctx context.Context) (id string, ok bool)
	logger         zerolog.Logger
}

// NewHandler creates a new Handler.
func NewHandler(store *Store, authMiddleware func(http.Handler) http.Handler, organizerFrom func(ctx context.Context) (string, bool), logger zerolog.Logger) *Handler {
	return &Handler{store: store, authMiddleware: authMiddleware, organizerFrom: organizerFrom, logger: logger}
}

// Routes returns a chi.Router with all routes of sealed events.
func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	// No limit but the general one of the API. All guests at a school or in an
	// office share one address, and there is nothing to guess here: the IDs and
	// places are hashes of keys, and maxReplies bounds what somebody can store.
	r.Get("/public/{eventId}", h.handle(h.getPublic))
	r.Get("/public/{eventId}/replies/{slot}", h.handle(h.getCopy))
	r.Put("/public/{eventId}/replies/{slot}", h.handle(h.saveReply))
	r.Group(func(host chi.Router) {
		host.Use(h.authMiddleware)
		host.Get("/", h.handle(h.list))
		host.Post("/", h.handle(h.create))
		host.Get("/{eventId}", h.handle(h.get))
		host.Put("/{eventId}", h.handle(h.update))
		host.Put("/{eventId}/passphrase-lock", h.handle(h.setLock("passphrase_lock", passphraseLockFormat)))
		host.Put("/{eventId}/recovery-lock", h.handle(h.setLock("recovery_lock", recoveryLockFormat)))
		host.Delete("/{eventId}", h.handle(h.remove))
		host.Post("/{eventId}/delete-replies", h.handle(h.removeReplies))
	})
	return r
}

// handle writes what do returns, or its error.
func (h *Handler) handle(do func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		data, err := do(r)
		switch {
		case err == nil && data == nil:
			w.WriteHeader(http.StatusNoContent)
		case err == nil:
			writeJSON(w, http.StatusOK, map[string]any{"data": data})
		case errors.Is(err, errNotFound):
			writeError(w, http.StatusNotFound, "not_found", "This sealed event or answer does not exist. It may have been deleted.")
		case errors.Is(err, errChanged):
			writeError(w, http.StatusConflict, "conflict", "This was changed in another window meanwhile. Please load the page again.")
		case errors.Is(err, errClosed):
			writeError(w, http.StatusForbidden, "closed", "This event takes no more answers.")
		case errors.Is(err, errFull):
			writeError(w, http.StatusForbidden, "full", "This event has as many answers as a sealed event can have.")
		case errors.Is(err, errForbidden):
			writeError(w, http.StatusForbidden, "forbidden", "Only the guest who gave this answer can change it.")
		case errcode.IsValidation(err):
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		default:
			ref := errcode.Ref()
			h.logger.Error().Err(err).Str("error_ref", ref).Msg("sealed event request failed")
			writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred (ref: "+ref+")")
		}
	}
}

// decode reads a request. A field that is not known is refused: it could be
// something that the browser should have locked.
func decode(r *http.Request, into any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return errcode.Validationf("This request is not valid.")
	}
	return nil
}

func (h *Handler) organizer(r *http.Request) string {
	id, _ := h.organizerFrom(r.Context()) // authMiddleware has checked it
	return id
}

func (h *Handler) list(r *http.Request) (any, error) {
	return h.store.list(r.Context(), h.organizer(r))
}

func (h *Handler) create(r *http.Request) (any, error) {
	var req CreateRequest
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	id, err := h.store.create(r.Context(), h.organizer(r), &req)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (h *Handler) get(r *http.Request) (any, error) {
	e, err := h.store.find(r.Context(), h.organizer(r), chi.URLParam(r, "eventId"))
	if err != nil {
		return nil, err
	}
	replies, err := h.store.replies(r.Context(), e.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"event": e, "replies": replies}, nil
}

func (h *Handler) update(r *http.Request) (any, error) {
	var req UpdateRequest
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	return nil, h.store.update(r.Context(), h.organizer(r), chi.URLParam(r, "eventId"), &req)
}

func (h *Handler) setLock(column string, format *regexp.Regexp) func(r *http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		var req LockRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		if !format.MatchString(req.Lock) {
			return nil, errNotSealed
		}
		return nil, h.store.setLock(r.Context(), h.organizer(r), chi.URLParam(r, "eventId"), column, &req)
	}
}

func (h *Handler) remove(r *http.Request) (any, error) {
	return nil, h.store.remove(r.Context(), h.organizer(r), chi.URLParam(r, "eventId"))
}

func (h *Handler) removeReplies(r *http.Request) (any, error) {
	var req struct {
		Slots []string `json:"slots"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	e, err := h.store.find(r.Context(), h.organizer(r), chi.URLParam(r, "eventId"))
	if err != nil {
		return nil, err
	}
	return nil, h.store.removeReplies(r.Context(), e.ID, req.Slots)
}

func (h *Handler) getPublic(r *http.Request) (any, error) {
	e, err := h.store.findForGuest(r.Context(), chi.URLParam(r, "eventId"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"keys": e.Keys, "details": e.Details, "closed": e.Closed()}, nil
}

func (h *Handler) getCopy(r *http.Request) (any, error) {
	e, err := h.store.findForGuest(r.Context(), chi.URLParam(r, "eventId"))
	if err != nil {
		return nil, err
	}
	seq, box, err := h.store.guestCopy(r.Context(), e.ID, chi.URLParam(r, "slot"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"seq": seq, "copy": box}, nil
}

func (h *Handler) saveReply(r *http.Request) (any, error) {
	var req ReplyRequest
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	slot := chi.URLParam(r, "slot")
	if err := req.check(slot); err != nil {
		return nil, err
	}
	e, err := h.store.findForGuest(r.Context(), chi.URLParam(r, "eventId"))
	if err != nil {
		return nil, err
	}
	if e.Closed() {
		return nil, errClosed
	}
	return nil, h.store.saveReply(r.Context(), e.ID, slot, &req)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
