package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/email"
	"github.com/yannkr/openrsvp/internal/reply"
	"github.com/yannkr/openrsvp/internal/server"
)

const usage = `Usage:
  openrsvp                            start the server
  openrsvp test-email <address>       send one test email and say what went wrong
  openrsvp test-mailbox               sign in to the mailbox for answers by email
  openrsvp signin-link <address>      print a link that signs this person in

All commands read the same environment variables as the server. In Docker, run
them inside the container: docker exec openrsvp openrsvp test-email you@example.com
`

// runCommand runs one of the operator commands and returns the exit code.
func runCommand(args []string, out, errOut io.Writer) int {
	commands := map[string]func(*config.Config, string, io.Writer) error{
		"test-email":   testEmail,
		"test-mailbox": testMailbox,
		"signin-link":  signInLink,
	}
	run, ok := commands[args[0]]
	switch {
	case args[0] == "help" || args[0] == "-h" || args[0] == "--help":
		_, _ = fmt.Fprint(out, usage)
		return 0
	case !ok:
		_, _ = fmt.Fprintf(errOut, "unknown command %q\n\n%s", args[0], usage)
		return 2
	case args[0] == "test-mailbox" && len(args) == 1:
		args = append(args, "")
	case len(args) != 2 || !strings.Contains(args[1], "@"):
		_, _ = fmt.Fprintf(errOut, "%s needs one email address\n\n%s", args[0], usage)
		return 2
	}

	cfg, err := config.Load()
	if err == nil {
		err = run(cfg, args[1], out)
	}
	if err != nil {
		_, _ = fmt.Fprintln(errOut, "Error:", err)
		return 1
	}
	return 0
}

// testEmail sends one message through the configured provider.
func testEmail(cfg *config.Config, to string, out io.Writer) error {
	_, _ = fmt.Fprintf(out, "%s\nSending a test email to %s ...\n", email.Describe(cfg), to)

	provider, err := email.FromConfig(cfg)
	if err != nil {
		return err
	}
	text := "This is a test from OpenRSVP at " + cfg.BaseURL + ". If you can read it, sign-in links and invitations can be sent too."
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := provider.Send(ctx, &notification.Message{
		To:      to,
		Subject: "OpenRSVP test email",
		Body:    text,
		Plain:   text,
	}); err != nil {
		return fmt.Errorf("the email was not sent.\n\n%s\n\nTechnical detail: %w", email.Explain(cfg, err), err)
	}
	_, _ = fmt.Fprint(out, "\nThe mail server accepted the email. If it does not arrive within a few minutes, look in the spam folder,\n"+
		"and check that the sender above belongs to a domain that your mail server may send for.\n")
	return nil
}

// testMailbox signs in to the mailbox where the answers of guests arrive.
func testMailbox(cfg *config.Config, _ string, out io.Writer) error {
	c := cfg.Replies
	if c.Address == "" {
		return errors.New("answers by email are off: set REPLY_ADDRESS, IMAP_HOST, IMAP_USERNAME and IMAP_PASSWORD")
	}
	if _, err := reply.ParseAddress(c.Address); err != nil {
		return fmt.Errorf("invalid REPLY_ADDRESS: %w", err)
	}
	_, _ = fmt.Fprintf(out, "Guests answer to %s. Signing in to %s, port %d, as %s ...\n", c.Address, c.IMAPHost, c.IMAPPort, c.IMAPUsername)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := server.CheckMailbox(ctx, cfg); err != nil {
		return fmt.Errorf("the mailbox cannot be read. Check the IMAP settings. Gmail, iCloud and others need an app password.\n\nTechnical detail: %w", err)
	}
	_, _ = fmt.Fprintf(out, "\nThe folder %s can be read. To see whether answers arrive there, send a mail to %s\nand look for it in the mailbox.\n",
		c.IMAPFolder, strings.Replace(c.Address, "{token}", "test", 1))
	return nil
}

// signInLink prints a link that signs the person in. It needs access to the
// database, so whoever can run it could change any account anyway.
func signInLink(cfg *config.Config, address string, out io.Writer) error {
	// SQLite would create a missing file and leave an empty database behind.
	if cfg.DBDriver == "sqlite" && !strings.HasPrefix(cfg.DBDSN, "file:") {
		if _, err := os.Stat(cfg.DBDSN); err != nil {
			return fmt.Errorf("cannot read the database %s: start the server first, and run this command with the same settings, in Docker inside the container (%w)", cfg.DBDSN, err)
		}
	}
	db, err := database.New(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	link, created, err := auth.NewService(auth.NewStore(db), cfg, zerolog.Nop()).CreateSignInLink(ctx, address)
	if errors.Is(err, auth.ErrInvalidEmail) {
		return fmt.Errorf("%q is not a valid email address", address)
	}
	if err != nil {
		return err
	}

	if created {
		_, _ = fmt.Fprintf(out, "There was no account for %s, so this link opens a new one.\n", address)
	}
	_, _ = fmt.Fprintf(out, "Open this link in your browser. It works once, within %s. Anyone who has it can sign in, so do not share it.\n\n%s\n", strings.Replace(cfg.MagicLinkExpiry.String(), "m0s", "m", 1), link)
	if cfg.InsecureBaseURL() {
		_, _ = fmt.Fprint(out, "\nWarning: this link starts with http://, and with ENV=production browsers keep the sign-in only over https://.\n"+
			"Set BASE_URL to the https:// address of your site.\n")
	}
	return nil
}
