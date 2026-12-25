package server

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"testing/synctest"
	"time"
	_ "time/tzdata"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/tests/replay/play"
)

// TestReplay plays one party for tests/replay, which builds this file into both
// versions it compares. The clock is the fake one of testing/synctest, so moving
// time needs nothing in the server itself.
func TestReplay(t *testing.T) {
	file := os.Getenv("REPLAY_PARTY")
	if file == "" {
		t.Skip("run by tests/replay")
	}
	mail, err := play.NewMailServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SMTP_PORT", mail.Port)

	synctest.Test(t, func(t *testing.T) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var party play.Party
		if err := json.Unmarshal(raw, &party); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Until(party.Start))

		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		db, err := database.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.RunMigrations(db); err != nil {
			t.Fatal(err)
		}
		boot := func() play.Site {
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			s := New(cfg, db, zerolog.New(os.Stderr))
			return play.Site{
				Handler: s.http.Handler,
				Start: func() {
					// With odd starting times, no two things ever happen in the
					// same instant, where their order would be left to chance.
					time.Sleep(123 * time.Millisecond)
					s.notifService.Start() // v1.8.6 and later
					time.Sleep(50 * time.Millisecond)
					s.scheduler.Start(context.Background())
				},
				Pause: func() {
					s.scheduler.Stop()
					s.notifService.Stop(time.Minute) // v1.8.6 and later
				},
			}
		}
		notes := play.Run(&party, boot, db.Underlying(), cfg.UploadsDir, mail)
		if err := play.WriteNotes(os.Getenv("REPLAY_NOTES"), notes); err != nil {
			t.Fatal(err)
		}
		// The server has timers that never end, and the bubble waits for them.
		os.Exit(0)
	})
}
