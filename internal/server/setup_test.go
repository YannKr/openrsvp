package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/yannkr/openrsvp/internal/config"
)

const testSetupCode = "a3f01b2c99ee77d4c5e8"

// One visitor uses up every limit of an address that all visitors share.
func TestFullRateLimitsDoNotStopTheOwner(t *testing.T) {
	srv, _ := newTestServerWith(t, func(cfg *config.Config) { cfg.SetupCode = testSetupCode })
	blocked := 0
	for range 210 {
		if doJSON(srv.http.Handler, http.MethodPost, "/api/v1/auth/verify", []byte(`{"token":"x"}`)).Code == http.StatusTooManyRequests {
			blocked++
		}
	}
	if blocked != 200 {
		t.Fatalf("blocked %d of 210 sign-ins, want 200", blocked)
	}
	if rr := doJSON(srv.http.Handler, http.MethodGet, "/api/v1/config", nil); rr.Code != http.StatusTooManyRequests {
		t.Fatalf("the general limit is not used up: %d", rr.Code)
	}
	if rr := doJSON(srv.http.Handler, http.MethodGet, "/api/v1/auth/setup", nil); !strings.Contains(rr.Body.String(), `"needsCode":true`) {
		t.Fatalf("status: %d %s", rr.Code, rr.Body)
	}
	rr := doJSON(srv.http.Handler, http.MethodPost, "/api/v1/auth/setup", []byte(`{"code":"`+testSetupCode+`","email":"owner@example.com"}`))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"isAdmin":true`) {
		t.Fatalf("setup: %d %s", rr.Code, rr.Body)
	}
	// Afterwards the limits apply here too.
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if rr := doJSON(srv.http.Handler, method, "/api/v1/auth/setup", []byte(`{}`)); rr.Code != http.StatusTooManyRequests {
			t.Errorf("%s after the setup: %d", method, rr.Code)
		}
	}
}

func TestWeakSetupCodeStopsTheStart(t *testing.T) {
	srv, _ := newTestServerWith(t, func(cfg *config.Config) { cfg.SetupCode = "changemechangeme" })
	if err := srv.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "SETUP_CODE is too easy to guess") {
		t.Fatalf("got %v", err)
	}
}
