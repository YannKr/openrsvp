package server

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
)

// The guest's page of a sealed event has the invitation link's secret in its
// address and private words on the screen. It gets the same app page as others,
// without a link preview, and headers that let it load and call nothing but this
// server.
func mountSealedPage(r chi.Router, page []byte) {
	policy := sealedPolicy(page)
	r.Get("/s/{eventId}", func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("Content-Security-Policy", policy)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		_, _ = w.Write(page)
	})
}

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// sealedPolicy allows the scripts that the build wrote into the page by their
// hash, and no other inline script.
func sealedPolicy(page []byte) string {
	scripts := []string{"script-src 'self'"}
	for _, match := range inlineScript.FindAllSubmatch(page, -1) {
		sum := sha256.Sum256(match[1])
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return strings.Join([]string{
		"default-src 'none'", strings.Join(scripts, " "), "style-src 'self' 'unsafe-inline'", "font-src 'self'",
		"img-src 'self' data:", "connect-src 'self'", "base-uri 'none'", "form-action 'none'", "frame-ancestors 'none'",
	}, "; ")
}
