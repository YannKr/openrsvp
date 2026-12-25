package server

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
)

// A first-time operator has no working mail server. The sign-in request must
// say that no email went out, and the log which setting to change.
func TestSignInWithoutMailServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()

	srv, _ := newTestServerWith(t, func(cfg *config.Config) {
		cfg.SMTPHost = "localhost"
		cfg.SMTPPort, _ = strconv.Atoi(port)
		cfg.SMTPFrom = "from@example.com"
		cfg.AllowSignups = true
	})
	rr := doJSON(srv.http.Handler, http.MethodPost, "/api/v1/auth/magic-link", []byte(`{"email":"a@example.com"}`))
	if rr.Code != http.StatusServiceUnavailable || !strings.Contains(rr.Body.String(), "email_not_sent") {
		t.Fatalf("got %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "localhost") {
		t.Fatalf("the answer shows the settings: %s", rr.Body.String())
	}

	// The startup check says the same in the log.
	var log bytes.Buffer
	srv.logger = zerolog.New(&log)
	srv.reportEmail(context.Background(), []time.Duration{time.Millisecond})
	for _, want := range []string{"SMTP_HOST", "openrsvp test-email", "openrsvp signin-link", `"level":"error"`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log does not contain %q: %s", want, log.String())
		}
	}
}

// In a compose stack the mail server may start last.
func TestStartupEmailCheckWaitsForMailServer(t *testing.T) {
	var log bytes.Buffer
	calls := 0
	srv := &Server{logger: zerolog.New(&log), checkEmail: func(context.Context) error {
		if calls++; calls == 1 {
			return errors.New("connection refused")
		}
		return nil
	}}
	srv.reportEmail(context.Background(), []time.Duration{time.Millisecond, time.Hour})
	if calls != 2 || strings.Contains(log.String(), `"level":"error"`) {
		t.Fatalf("calls = %d, log = %s", calls, log.String())
	}
}
