package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/security"
)

// Handler provides HTTP handlers for authentication endpoints.
type Handler struct {
	service *Service
	cfg     *config.Config
	logger  zerolog.Logger
}

// NewHandler creates a new auth Handler.
func NewHandler(service *Service, cfg *config.Config, logger zerolog.Logger) *Handler {
	return &Handler{
		service: service,
		cfg:     cfg,
		logger:  logger,
	}
}

// Routes returns a chi.Router with all auth routes mounted.
// An optional loginRateLimit middleware is applied only to the login
// endpoints (magic-link, verify) to prevent brute-force attacks without
// penalising session management calls (/me, /logout) that the SPA
// issues on every page load. The setup code has its own brake, because a limit
// per address would let one visitor keep the owner out where all visitors
// share the address of a proxy.
func (h *Handler) Routes(loginRateLimit ...func(http.Handler) http.Handler) chi.Router {
	r := chi.NewRouter()

	if len(loginRateLimit) > 0 && loginRateLimit[0] != nil {
		r.Group(func(rl chi.Router) {
			rl.Use(loginRateLimit[0])
			rl.Post("/magic-link", h.handleMagicLink)
			rl.Post("/verify", h.handleVerify)
		})
	} else {
		r.Post("/magic-link", h.handleMagicLink)
		r.Post("/verify", h.handleVerify)
	}

	r.Get("/setup", h.handleSetupStatus)
	r.Post("/setup", h.handleSetup)

	r.Post("/logout", h.handleLogout)
	r.With(RequireAuth(h.service)).Get("/me", h.handleMe)
	r.With(RequireAuth(h.service)).Patch("/me", h.handleUpdateMe)
	r.With(RequireAuth(h.service)).Get("/me/export", h.handleExportMe)
	r.With(RequireAuth(h.service)).Delete("/me", h.handleDeleteMe)

	return r
}

// handleMagicLink handles POST /api/v1/auth/magic-link.
func (h *Handler) handleMagicLink(w http.ResponseWriter, r *http.Request) {
	var req MagicLinkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	req.Email = strings.TrimSpace(strings.ToLower(req.Email))

	if req.Email == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "email is required"})
		return
	}

	// None of these answers says whether the address has an account: with
	// signups open every address gets an email, and with signups closed the
	// service gives the same answer for every address.
	switch err := h.service.RequestMagicLink(r.Context(), req.Email); {
	case err == nil:
	case errors.Is(err, ErrInvalidEmail):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid email address"})
		return
	case errors.Is(err, ErrEmailDelayed):
		writeJSON(w, http.StatusOK, MagicLinkResponse{
			Message: "Your sign-in link is on its way, but the mail server is slow today. Give it a few minutes before you ask for another one.",
		})
		return
	case errors.Is(err, ErrEmailNotSent):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error":   "email_not_sent",
			"message": "We could not send the sign-in email. The problem is on this site, not with your address. Please tell the person who runs it.",
		})
		return
	case errors.Is(err, ErrEmailRefused):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error":   "email_refused",
			"message": "The mail server refused to send to this address. Check it for a typo. If it is right, please tell the person who runs this site.",
		})
		return
	default:
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Str("email", req.Email).Msg("failed to request magic link")
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error":   "internal_error",
			"message": "Something went wrong on this site, and no sign-in email was sent (ref: " + ref + ").",
		})
		return
	}

	message := "We sent you a sign-in link. Click the link in the email to sign in."
	if !h.service.AllowSignups() {
		message = "If an account exists for this email, we sent it a sign-in link. If nothing arrives, ask the person who runs this site whether you have an account."
	}
	writeJSON(w, http.StatusOK, MagicLinkResponse{Message: message})
}

// handleVerify handles POST /api/v1/auth/verify.
func (h *Handler) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req VerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	if h.refuseInsecure(w, r, "Your link is still good: open it again with https:// at the start. ") {
		return
	}

	req.Token = strings.TrimSpace(req.Token)

	if req.Token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token is required"})
		return
	}

	resp, err := h.service.VerifyMagicLink(r.Context(), req.Token)
	if err != nil {
		if err == ErrInvalidToken {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired token"})
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to verify magic link")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
		return
	}

	h.startSession(w, r, resp)
}

// refuseInsecure answers a sign-in from a page where the browser would drop the
// Secure session cookie. It says so before the link or code is used up, instead
// of a sign-in that does not last. The browser fills in Origin, so this holds
// behind any proxy.
func (h *Handler) refuseInsecure(w http.ResponseWriter, r *http.Request, advice string) bool {
	origin := r.Header.Get("Origin")
	if !h.secureCookies(r) || !config.IsPlainHTTP(origin) {
		return false
	}
	h.logger.Error().Str("page", origin).Str("base_url", h.cfg.BaseURL).
		Msg("sign-in refused: the page was opened over http://, and with ENV=production browsers keep the sign-in only over https://. " +
			"Open the site at its https:// address and set BASE_URL to that. " +
			"On your own network, ALLOW_HTTP=true lets people sign in without TLS")
	writeJSON(w, http.StatusBadRequest, map[string]string{
		"error": "insecure_connection",
		"message": "This page was opened over http://, but signing in to this site only works over https://. " + advice +
			"If that does not work, the person who runs this site finds the reason in the server log.",
	})
	return true
}

// secureCookies reports whether the cookies of this answer carry the Secure flag.
// A request over https:// always gets it, whatever page it comes from.
func (h *Handler) secureCookies(r *http.Request) bool {
	return h.cfg.SecureCookies(r.Header.Get("Origin")) || (!h.cfg.IsDevelopment() && security.IsSecureRequest(r))
}

// startSession sends the session cookie of a new sign-in.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, resp *AuthResponse) {
	// Set the session cookie. MaxAge mirrors the server-side session
	// lifetime so the browser-side cookie does not outlive the database
	// record (otherwise the cookie sits around looking valid while every
	// authenticated request 401s).
	secure := h.secureCookies(r)
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    resp.Token,
		Path:     "/",
		MaxAge:   int(h.cfg.SessionExpiry / time.Second),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})

	// Clear the pre-login CSRF token so the CSRF middleware issues a fresh
	// session-bound token on the next GET request.
	http.SetCookie(w, &http.Cookie{
		Name:     "csrf_token",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})

	writeJSON(w, http.StatusOK, resp)
}

// handleSetupStatus handles GET /api/v1/auth/setup. It is public, so that the
// sign-in page of a new instance can ask for the setup code.
func (h *Handler) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	open, inUse := h.service.SetupOpen(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]bool{"needsCode": open, "inUse": inUse}})
}

// handleSetup handles POST /api/v1/auth/setup.
func (h *Handler) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req SetupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if h.refuseInsecure(w, r, "Open this page again with https:// at the start. ") {
		return
	}

	// Look at the session only with the right code, so that nobody can make the
	// database work without one.
	if open, _ := h.service.SetupOpen(r.Context()); !open {
		h.answerSetup(w, r, nil, ErrSetupClosed)
		return
	}
	if err := h.service.CheckSetupCode(r.Context(), req.Code); err != nil {
		h.answerSetup(w, r, nil, err)
		return
	}

	// Somebody who is signed in can make that account the owner.
	var current *Organizer
	if token := extractToken(r); token != "" {
		var err error
		if current, err = h.service.ValidateSession(r.Context(), token); err != nil && !errors.Is(err, ErrSessionNotFound) {
			h.answerSetup(w, r, nil, err)
			return
		}
	}

	resp, err := h.service.ClaimSetup(r.Context(), current, req.Code, req.Email)
	h.answerSetup(w, r, resp, err)
}

func (h *Handler) answerSetup(w http.ResponseWriter, r *http.Request, resp *AuthResponse, err error) {
	switch {
	case err == nil:
		h.startSession(w, r, resp)
	case errors.Is(err, ErrInvalidEmail):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_email", "message": "Please enter a valid email address."})
	case errors.Is(err, ErrWrongSetupCode):
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error":   "wrong_code",
			"message": "This is not the current setup code. A code from the log works for an hour, so look for the newest one there.",
		})
	case errors.Is(err, ErrManyWrongCodes):
		w.Header().Set("Retry-After", "2")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error":   "wrong_code",
			"message": "This is not the current setup code. Somebody is trying many wrong codes at the moment. The right one still works.",
		})
	case errors.Is(err, ErrSetupClosed):
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":   "setup_closed",
			"message": "This site has an owner already, so the setup code no longer works. Sign in with your email address.",
		})
	case errors.Is(err, ErrAccountExists):
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":   "account_exists",
			"message": "Somebody has signed in with this address before. If that was you, sign in with a link first, then come back here and enter the code. Or use a different address.",
		})
	default:
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to set up the first account")
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error":   "internal_error",
			"message": "Something went wrong on this site (ref: " + ref + ").",
		})
	}
}

// handleLogout handles POST /api/v1/auth/logout.
func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := extractToken(r)
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	if err := h.service.Logout(r.Context(), token); err != nil {
		if err == ErrSessionNotFound {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to logout")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
		return
	}

	// Clear the session cookie.
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.secureCookies(r),
		SameSite: http.SameSiteLaxMode,
	})

	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// handleMe handles GET /api/v1/auth/me.
func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	organizer := OrganizerFromContext(r.Context())
	if organizer == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	writeJSON(w, http.StatusOK, organizer)
}

// handleUpdateMe handles PATCH /api/v1/auth/me.
func (h *Handler) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	organizer := OrganizerFromContext(r.Context())
	if organizer == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var req UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	if req.Name != nil {
		organizer.Name = *req.Name
	}
	if req.Timezone != nil {
		organizer.Timezone = *req.Timezone
	}

	if err := h.service.UpdateProfile(r.Context(), organizer); err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to update profile")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
		return
	}

	writeJSON(w, http.StatusOK, organizer)
}

// handleExportMe handles GET /api/v1/auth/me/export. It returns a JSON
// document containing the authenticated organizer's profile and all of the
// data they own (events and their children). The response is scoped strictly
// to the requesting organizer.
func (h *Handler) handleExportMe(w http.ResponseWriter, r *http.Request) {
	organizer := OrganizerFromContext(r.Context())
	if organizer == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	doc, err := h.service.ExportData(r.Context(), organizer.ID)
	if err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to export organizer data")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="openrsvp-export.json"`)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(doc)
}

// handleDeleteMe handles DELETE /api/v1/auth/me. It permanently deletes the
// authenticated organizer's account and every record they own, then clears
// the session cookie.
func (h *Handler) handleDeleteMe(w http.ResponseWriter, r *http.Request) {
	organizer := OrganizerFromContext(r.Context())
	if organizer == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	if err := h.service.DeleteAccount(r.Context(), organizer.ID); err != nil {
		ref := errcode.Ref()
		h.logger.Error().Err(err).Str("error_code", ref).Msg("failed to delete account")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "an internal error occurred (ref: " + ref + ")"})
		return
	}

	// Clear the session cookie, mirroring handleLogout.
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.secureCookies(r),
		SameSite: http.SameSiteLaxMode,
	})

	w.WriteHeader(http.StatusNoContent)
}

// extractToken reads the session token from the cookie or Authorization header.
func extractToken(r *http.Request) string {
	// Try cookie first.
	if cookie, err := r.Cookie("session"); err == nil && cookie.Value != "" {
		return cookie.Value
	}

	// Fall back to Authorization header.
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}

	return ""
}

// writeJSON encodes data as JSON and writes it to the response.
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
