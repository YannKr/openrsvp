package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/yannkr/openrsvp/internal/errcode"
)

// contextKey is an unexported type for context keys in this package.
type contextKey string

const organizerContextKey contextKey = "organizer"

// RequireAuth returns middleware that validates the session token from the
// request cookie or Authorization header. If valid, it stores the organizer
// in the request context. If invalid, it responds with 401 Unauthorized.
func RequireAuth(service *Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractToken(r)
			if token == "" {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}

			organizer, err := service.ValidateSession(r.Context(), token)
			if err != nil && !errors.Is(err, ErrSessionNotFound) {
				// The session may be fine, so do not tell the person that they
				// are signed out.
				ref := errcode.Ref()
				service.logger.Error().Err(err).Str("error_code", ref).Msg("failed to check the session")
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
				return
			}
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}

			ctx := ContextWithOrganizer(r.Context(), organizer)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ContextWithOrganizer returns a new context with the given organizer stored.
func ContextWithOrganizer(ctx context.Context, organizer *Organizer) context.Context {
	return context.WithValue(ctx, organizerContextKey, organizer)
}

// OrganizerFromContext extracts the organizer from the context.
// Returns nil if no organizer is stored.
func OrganizerFromContext(ctx context.Context) *Organizer {
	organizer, _ := ctx.Value(organizerContextKey).(*Organizer)
	return organizer
}

// RequireAdmin returns middleware that checks the organizer in context is an
// instance admin. Must be chained after RequireAuth.
func RequireAdmin() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			organizer := OrganizerFromContext(r.Context())
			if organizer == nil || !organizer.IsAdmin {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
