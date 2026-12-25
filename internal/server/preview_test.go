package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/event"
)

// TestInvitationLinkPreview checks the wiring in New(). The details are tested
// in internal/preview. It mounts the routes itself, because the frontend is
// not always built when tests run.
func TestInvitationLinkPreview(t *testing.T) {
	srv, db := newTestServer(t)
	ctx := context.Background()
	org, err := auth.NewStore(db).CreateOrganizer(ctx, "host@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := event.NewStore(db).Create(ctx, &event.Event{
		ID: "ev-1", OrganizerID: org.ID, Title: "Garden Party", Status: "published", ShareToken: "abc12345",
		EventDate: time.Date(2027, 6, 5, 16, 0, 0, 0, time.UTC), Timezone: "UTC", ContactRequirement: "email", RetentionDays: 30,
	}); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	srv.mountPreviews(r, []byte("<html><head><title>App</title></head><body>app</body></html>"))
	rr := doJSON(r, http.MethodGet, "/i/abc12345", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `<meta property="og:title" content="Garden Party" />`) {
		t.Errorf("invite page: got %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `content="http://localhost:8080/i/abc12345/card.png?v=`) {
		t.Errorf("no absolute picture address in %s", rr.Body.String())
	}

	limited := 0
	for range 205 {
		rr = doJSON(r, http.MethodGet, "/i/abc12345/card.png", nil)
		switch rr.Code {
		case http.StatusOK:
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("picture: got %d", rr.Code)
		}
	}
	if limited == 0 {
		t.Error("one visitor can ask for pictures without a limit")
	}
}
