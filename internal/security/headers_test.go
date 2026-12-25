package security

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSecurityHeadersMiddleware_BaselineSet(t *testing.T) {
	h := SecurityHeadersMiddleware(func(host string) bool { return host == "umbrel.local:4825" })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
	assert.Equal(t, "strict-origin-when-cross-origin", rec.Header().Get("Referrer-Policy"))
	assert.Equal(t, "same-origin", rec.Header().Get("Cross-Origin-Opener-Policy"))
}

func TestSecurityHeadersMiddleware_HSTSOnlyOverHTTPS(t *testing.T) {
	h := SecurityHeadersMiddleware(func(host string) bool { return host == "umbrel.local:4825" })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	plainReq := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
	plainRec := httptest.NewRecorder()
	h.ServeHTTP(plainRec, plainReq)
	assert.Empty(t, plainRec.Header().Get("Strict-Transport-Security"), "HSTS must not be set on plain HTTP")

	tlsReq := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
	tlsReq.Header.Set("X-Forwarded-Proto", "https")
	tlsRec := httptest.NewRecorder()
	h.ServeHTTP(tlsRec, tlsReq)
	assert.Contains(t, tlsRec.Header().Get("Strict-Transport-Security"), "max-age=", "HSTS must be set behind HTTPS proxy")

	tlsReq.Host = "umbrel.local:4825"
	homeRec := httptest.NewRecorder()
	h.ServeHTTP(homeRec, tlsReq)
	assert.Empty(t, homeRec.Header().Get("Strict-Transport-Security"), "HSTS must not be set where http is allowed")
}
