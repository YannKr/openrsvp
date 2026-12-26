package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/security"
)

// unless applies a middleware to every request that skip does not name.
func unless(skip func(*http.Request) bool, mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		wrapped := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if skip(r) {
				next.ServeHTTP(w, r)
				return
			}
			wrapped.ServeHTTP(w, r)
		})
	}
}

// routes builds and returns the chi router with all middleware and routes.
func (s *Server) routes() *chi.Mux {
	r := chi.NewRouter()

	// --- Middleware ---
	// Set baseline security headers on every response.
	r.Use(security.SecurityHeadersMiddleware(s.cfg.RelaxedHost))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{s.cfg.BaseURL},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	// Go serves .js files as text/javascript.
	r.Use(middleware.Compress(5, "text/html", "text/css", "text/javascript", "application/javascript", "application/json", "image/svg+xml", "text/plain"))
	r.Use(zerologMiddleware(s.logger, r))
	r.Use(middleware.Recoverer)
	// Only trust X-Forwarded-For / X-Real-IP when TRUSTED_PROXIES is
	// configured.  The middleware also checks the peer address against
	// those prefixes, so a direct client cannot spoof its IP and bypass
	// rate limiting.  Operators behind a reverse proxy must set
	// TRUSTED_PROXIES to their proxy's address(es).
	if len(s.cfg.TrustedProxyPrefixes) > 0 {
		r.Use(security.RealIPMiddleware(s.cfg.TrustedProxyPrefixes))
	}
	r.Use(middleware.RequestID)
	r.Use(s.securityMw.CSRF)

	// --- Health checks ---
	r.Get("/health", s.handleHealth)
	r.Get("/health/ready", s.handleHealthReady)

	// --- API v1 ---
	r.Route("/api/v1", func(api chi.Router) {
		// General rate limiting applies to API routes only (not static SPA files).
		// Not for the setup code while there is one: behind a proxy all visitors
		// can share one address, and one of them must not stop the owner.
		entersSetupCode := func(r *http.Request) bool {
			return r.URL.Path == "/api/v1/auth/setup" && s.authService.WaitsForOwner()
		}
		api.Use(unless(entersSetupCode, security.RateLimitMiddleware(s.securityMw.GeneralRateLimiter)))
		// Limit request body size to 1 MB for API routes, 4 MB for multipart
		// uploads (the upload handlers set their own, smaller limits).
		api.Use(security.BodyLimitMiddleware(1<<20, 4<<20))
		// Accept only JSON and multipart bodies. Amazon SNS posts SES events
		// as text/plain, so the provider webhooks are exempt.
		api.Use(security.RequireJSONOrMultipart("/api/v1/notifications/webhooks/"))
		// Sanitize all incoming JSON request bodies.
		api.Use(s.securityMw.Sanitize)

		api.Get("/health", s.handleHealth)

		// Public app config (non-sensitive feature flags).
		api.Get("/config", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"smsEnabled": s.cfg.SMSEnabled(),
					// Answers by email, and the language model that reads them, if
					// any. Guests are told about both in each email.
					"emailReplies": s.replies.Receives(),
					"replyModel":   s.replies.ModelLabel(),
				},
			})
		})

		// Auth routes: the stricter rate limiter (10/min) is passed into
		// Routes() and applied only to magic-link and verify.  Session
		// management endpoints (/me, /logout) fall under the general API
		// rate limiter so SPA page-load calls to /auth/me don't exhaust
		// the auth rate budget.
		api.Mount("/auth", s.authHandler.Routes(
			security.RateLimitMiddleware(s.securityMw.AuthRateLimiter),
		))

		// Series routes must be mounted before event routes so that
		// /events/series is not captured by the event handler's /{eventId} pattern.
		api.Mount("/events/series", s.seriesHandler.Routes())
		api.Mount("/events", s.eventHandler.Routes())

		// Question routes nested under events (organizer-only).
		api.Route("/events/{eventId}/questions", func(qr chi.Router) {
			qr.Mount("/", s.questionHandler.Routes())
		})

		// RSVP routes with moderate rate limiting (30/min) and honeypot on public submissions.
		api.Route("/rsvp", func(rsvpR chi.Router) {
			rsvpR.Use(security.RateLimitMiddleware(s.securityMw.RSVPRateLimiter))
			rsvpR.Use(s.securityMw.Honeypot)
			rsvpR.Mount("/", s.rsvpHandler.Routes())
		})

		api.Mount("/invite", s.inviteHandler.Routes())
		api.Mount("/seating", s.seatingHandler.Routes())
		api.Mount("/signup-lists", s.signupHandler.Routes())

		// Serve uploaded files (public, for shared invite pages).
		uploadsPrefix := "/uploads/"
		api.Get(uploadsPrefix+"*", func(w http.ResponseWriter, r *http.Request) {
			// Strip prefix to get filename, then take only the base name
			// to prevent path traversal attacks (e.g. ../../etc/passwd).
			name := filepath.Base(strings.TrimPrefix(r.URL.Path, "/api/v1"+uploadsPrefix))

			// Security headers to prevent MIME-sniffing polyglot file attacks.
			// nosniff stops browsers from guessing a different Content-Type.
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// Strict CSP blocks any script execution even if the browser
			// renders the file as HTML.
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
			// Prevent the uploaded file from being embedded in a frame.
			w.Header().Set("X-Frame-Options", "DENY")

			// Serve regular files only. filepath.Base("") is ".", and
			// http.ServeFile lists a directory.
			path := filepath.Join(s.uploadsDir, name)
			if info, err := os.Stat(path); name == "." || name == "/" || err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			http.ServeFile(w, r, path)
		})
		api.Mount("/messages", s.messageHandler.Routes())
		api.Mount("/reminders", s.reminderHandler.Routes())
		api.Mount("/replies", s.replyHandler.Routes())
		api.Mount("/feedback", s.feedbackHandler.Routes())
		api.Mount("/comments", s.commentHandler.Routes())
		api.Mount("/webhooks", s.webhookHandler.Routes())
		api.Mount("/notifications", s.notifHandler.Routes())
		api.Mount("/admin", s.statsHandler.Routes())
		// Public, token-based email unsubscribe (no auth, CSRF-exempt).
		api.Mount("/unsubscribe", s.suppressionHandler.Routes())
		// Instance setup wizard: GET /setup/status is public; config read/write are admin.
		api.Mount("/setup", s.instanceConfigHandler.Routes())
	})

	// --- Static files / SPA fallback ---
	s.mountStaticFiles(r)

	return r
}

// handleHealth returns a simple 200 OK with status information.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
	})
}

// handleHealthReady returns 200 if the database is reachable, 503 otherwise.
func (s *Server) handleHealthReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	var result int
	err := s.db.QueryRowContext(ctx, "SELECT 1").Scan(&result)

	w.Header().Set("Content-Type", "application/json")

	if err != nil {
		s.logger.Error().Err(err).Msg("health check: database unreachable")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "unavailable",
			"database": "unreachable",
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":   "ok",
		"database": "connected",
	})
}

// mountStaticFiles serves embedded frontend assets with SPA fallback.
func (s *Server) mountStaticFiles(r *chi.Mux) {
	staticFS := getFrontendFS()

	if staticFS != nil {
		fileServer := http.FileServer(http.FS(staticFS))

		// Pre-read the SPA fallback page (200.html) for client-side routing.
		// This is separate from index.html so that prerendered pages
		// (like the landing page) aren't overwritten by the SPA shell.
		fallbackHTML, _ := fs.ReadFile(staticFS, "200.html")

		// Invitation links get the event's name and card in that page's <head>.
		s.mountPreviews(r, fallbackHTML)

		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			// Try to serve the actual file first.
			path := r.URL.Path[1:] // strip leading /
			if path == "" {
				path = "index.html"
			}
			f, err := staticFS.Open(path)
			if err == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					// Vite-hashed assets are safe to cache forever, and so
					// are drawings asked for with the app's version.
					if strings.HasPrefix(r.URL.Path, "/_app/immutable/") ||
						strings.HasPrefix(r.URL.Path, "/designs/") && r.URL.Query().Get("v") != "" {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					} else {
						w.Header().Set("Cache-Control", "no-cache")
					}
					fileServer.ServeHTTP(w, r)
					return
				}
			}
			// SPA fallback: serve index.html directly for client-side routing.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(fallbackHTML)
		})
	} else {
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "not found",
			})
		})
	}
}

// logPath returns the path of a request for the log, without the key of an
// invitation or RSVP link: whoever has it can open the link. The routes know
// which part that is. It asks them itself, because a refused request never
// reaches its route.
func logPath(routes chi.Routes, path string) string {
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
		found := chi.NewRouteContext()
		if !routes.Match(found, method, path) {
			continue
		}
		for i, name := range found.URLParams.Keys {
			if key := found.URLParams.Values[i]; strings.HasSuffix(name, "Token") && key != "" {
				path = strings.ReplaceAll(path, "/"+key, "/[key]")
			}
		}
		break
	}
	return path
}

// zerologMiddleware returns a chi middleware that logs requests using zerolog.
func zerologMiddleware(logger zerolog.Logger, routes chi.Routes) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			defer func() {
				logger.Info().
					Str("method", r.Method).
					Str("path", logPath(routes, r.URL.Path)).
					Int("status", ww.Status()).
					Int("bytes", ww.BytesWritten()).
					Dur("duration", time.Since(start)).
					Str("remote", r.RemoteAddr).
					Str("request_id", middleware.GetReqID(r.Context())).
					Msg("request")
			}()

			next.ServeHTTP(ww, r)
		})
	}
}
