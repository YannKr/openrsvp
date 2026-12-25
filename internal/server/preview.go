package server

import (
	"github.com/go-chi/chi/v5"

	"github.com/yannkr/openrsvp/internal/security"
)

// mountPreviews serves the two invitation pages with a link preview for
// messaging apps. page is the SPA fallback page.
func (s *Server) mountPreviews(r chi.Router, page []byte) {
	s.previewHandler.Mount(r, page, security.RateLimitMiddleware(s.securityMw.GeneralRateLimiter))
}
