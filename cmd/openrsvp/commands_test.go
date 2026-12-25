package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
)

func run(t *testing.T, args ...string) (code int, out string) {
	t.Helper()
	var buf bytes.Buffer
	code = runCommand(args, &buf, &buf)
	return code, buf.String()
}

func TestCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"serve"}, {"test-email"}, {"test-email", "nobody"}, {"signin-link", "a@b", "c@d"}} {
		if code, out := run(t, args...); code != 2 || !strings.Contains(out, "Usage:") {
			t.Errorf("%v: code %d, %s", args, code, out)
		}
	}
	if code, _ := run(t, "help"); code != 0 {
		t.Errorf("help: code %d", code)
	}
}

func TestTestEmailCommandExplains(t *testing.T) {
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", "1") // nothing listens there
	t.Setenv("SMTP_USERNAME", "me")
	t.Setenv("SMTP_PASSWORD", "secret-pass")
	code, out := run(t, "test-email", "you@example.com")
	if code != 1 {
		t.Errorf("code %d", code)
	}
	for _, want := range []string{"127.0.0.1, port 1", "me, with a password", "not sent", "Set SMTP_HOST", "Technical detail"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret-pass") {
		t.Error("the password is in the output")
	}
}

func TestSignInLinkCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openrsvp.db")
	t.Setenv("ENV", "production")
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_DSN", path)
	t.Setenv("BASE_URL", "http://rsvp.example.com")

	// A wrong path must not leave an empty database behind.
	if code, out := run(t, "signin-link", "a@example.com"); code != 1 || !strings.Contains(out, "start the server first") {
		t.Fatalf("code %d, %s", code, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("database created: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	// The server keeps the database open meanwhile.
	db, err := database.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := database.RunMigrations(db); err != nil {
		t.Fatal(err)
	}
	code, out := run(t, "signin-link", "a@example.com")
	if code != 0 {
		t.Fatalf("code %d, %s", code, out)
	}
	for _, want := range []string{"opens a new one", "http://rsvp.example.com/auth/verify?token=", "within 15m.", "Warning"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if _, out := run(t, "signin-link", "a@example.com"); strings.Contains(out, "opens a new one") {
		t.Errorf("second link: %s", out)
	}
}
