package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
)

// The setup code signs in the owner of a new instance before email works. It is
// written to the log, which only people who run the server can read, and works
// until somebody has signed in for the first time. Knowing that a server is
// new is therefore not enough to take it over from the internet. An instance
// that has accounts when it first sees this code never gets one.

var (
	// ErrSetupClosed means that the instance already has an owner.
	ErrSetupClosed = errors.New("setup is closed")
	// ErrWrongSetupCode means that the code is wrong or no longer valid.
	ErrWrongSetupCode = errors.New("wrong setup code")
)

const (
	setupCodeTTL = time.Hour
	// minSetupCodeLen is the shortest SETUP_CODE that is accepted. It never
	// expires, so it must be too long to guess.
	minSetupCodeLen = 12
	// setupAlphabet has 32 characters and leaves out I, L, O and U, which are
	// easy to misread. normalizeCode reads them as what they look like.
	setupAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	// Keys in instance_config.
	keySetup   = "setup" // "open" until the first sign-in, then "done"
	keyOwnerID = "owner_id"
)

type setupState struct {
	mu      sync.Mutex // guards all fields
	open    bool
	code    string
	expires time.Time // zero for SETUP_CODE
	ownerID string    // the organizer who used the setup code
	out     io.Writer
}

// LoadSetup reads whether this instance still waits for its owner, and returns
// it. An instance is new when it has neither accounts nor settings.
func (s *Service) LoadSetup(ctx context.Context) (open bool, err error) {
	open, ownerID, err := s.store.loadSetup(ctx)
	if err != nil {
		return false, err
	}
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	s.setup.open, s.setup.ownerID = open, ownerID
	if open && s.cfg.SetupCode != "" && len(normalizeCode(s.cfg.SetupCode)) < minSetupCodeLen {
		s.logger.Error().Msgf("SETUP_CODE is ignored: it needs %d letters or digits. A random code follows", minSetupCodeLen)
	}
	return open, nil
}

// SetupOpen reports whether the instance waits for its owner. If so, the log
// holds a code that works.
func (s *Service) SetupOpen() bool {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if !s.setup.open {
		return false
	}
	if err := s.refreshCode(); err != nil {
		s.logger.Error().Err(err).Msg("failed to create a setup code")
	}
	return true
}

// refreshCode replaces a missing or expired code and shows the new one in the
// log. The caller holds the lock.
func (s *Service) refreshCode() error {
	st := &s.setup
	if st.code != "" && (st.expires.IsZero() || time.Now().Before(st.expires)) {
		return nil
	}
	if fixed := normalizeCode(s.cfg.SetupCode); len(fixed) >= minSetupCodeLen {
		st.code = fixed
		s.logger.Info().Msg("nobody has signed in yet: open OpenRSVP in your browser and enter the code from SETUP_CODE")
		return nil
	}
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	for i, b := range raw {
		raw[i] = setupAlphabet[b%32]
	}
	st.code, st.expires = string(raw), time.Now().Add(setupCodeTTL)
	// Plain text and not a log entry, because people look for it by eye.
	_, _ = fmt.Fprintf(st.out, "\n"+
		"============================================================\n"+
		"  Welcome to OpenRSVP. Your setup code:  %s-%s\n"+
		"\n"+
		"  Open OpenRSVP in your browser and enter it to sign in.\n"+
		"  It works once, for an hour. Do not share it.\n"+
		"============================================================\n\n",
		st.code[:5], st.code[5:])
	return nil
}

// ClaimSetup signs in the first person, who becomes the instance admin unless
// ADMIN_EMAILS names others.
func (s *Service) ClaimSetup(ctx context.Context, code, email string) (*AuthResponse, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil {
		return nil, ErrInvalidEmail
	}

	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if !s.setup.open {
		return nil, ErrSetupClosed
	}
	if err := s.refreshCode(); err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(s.setup.code)) != 1 {
		return nil, ErrWrongSetupCode
	}

	token, hash, err := newSessionToken()
	if err != nil {
		return nil, err
	}
	organizer, err := s.store.claimSetup(ctx, strings.ToLower(addr.Address), hash, time.Now().UTC().Add(s.cfg.SessionExpiry))
	if errors.Is(err, ErrSetupClosed) {
		s.setup.open = false // another process was faster
	}
	if err != nil {
		return nil, err
	}
	s.setup.open, s.setup.code, s.setup.ownerID = false, "", organizer.ID
	s.logger.Info().Msg("the setup code was used and no longer works")

	organizer.IsAdmin = s.adminByRule(organizer, organizer.ID)
	if err := s.store.SetAdminStatus(ctx, organizer.ID, organizer.IsAdmin); err != nil {
		// The next page load tries again.
		s.logger.Error().Err(err).Str("organizer_id", organizer.ID).Msg("failed to sync admin status")
	}
	return &AuthResponse{Token: token, Organizer: organizer}, nil
}

// closeSetup ends the setup after a sign-in with a link.
func (s *Service) closeSetup(ctx context.Context) {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if !s.setup.open {
		return
	}
	s.setup.open, s.setup.code = false, ""
	if err := s.store.closeSetup(ctx); err != nil && !errors.Is(err, ErrSetupClosed) {
		s.logger.Error().Err(err).Msg("failed to store that setup is done")
	}
}

// isAdmin reports whether the organizer is an instance admin.
func (s *Service) isAdmin(organizer *Organizer) bool {
	s.setup.mu.Lock()
	ownerID := s.setup.ownerID
	s.setup.mu.Unlock()
	return s.adminByRule(organizer, ownerID)
}

// adminByRule: ADMIN_EMAILS decides alone. Without it, the person who used the
// setup code is the admin.
func (s *Service) adminByRule(organizer *Organizer, ownerID string) bool {
	if len(s.cfg.AdminEmails) > 0 {
		return s.cfg.IsAdminEmail(organizer.Email)
	}
	return ownerID != "" && organizer.ID == ownerID
}

// normalizeCode accepts a code however it was typed.
func normalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == 'O':
			return '0'
		case r == 'I' || r == 'L':
			return '1'
		case r >= '0' && r <= '9' || r >= 'A' && r <= 'Z':
			return r
		}
		return -1
	}, strings.ToUpper(code))
}

// loadSetup marks a new instance as open and returns the stored state.
func (s *Store) loadSetup(ctx context.Context) (open bool, ownerID string, err error) {
	values := map[string]string{}
	for _, key := range []string{keySetup, keyOwnerID} {
		var value string
		err := s.db.QueryRowContext(ctx, "SELECT value FROM instance_config WHERE key = ?", key).Scan(&value)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, "", fmt.Errorf("read setup state: %w", err)
		}
		values[key] = value
	}
	if values[keySetup] != "" {
		return values[keySetup] == "open", values[keyOwnerID], nil
	}

	var used int
	if err := s.db.QueryRowContext(ctx,
		"SELECT (SELECT COUNT(*) FROM organizers) + (SELECT COUNT(*) FROM instance_config)").Scan(&used); err != nil {
		return false, "", fmt.Errorf("look for accounts: %w", err)
	}
	if used > 0 {
		return false, "", nil
	}
	// Remember it: a sign-in attempt creates an account even if no email goes
	// out, and the setup must stay open after that.
	if _, err := s.db.ExecContext(ctx,
		"INSERT INTO instance_config (key, value, updated_at) VALUES (?, 'open', ?) ON CONFLICT (key) DO NOTHING",
		keySetup, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return false, "", fmt.Errorf("store setup state: %w", err)
	}
	return true, "", nil
}

func (s *Store) closeSetup(ctx context.Context) error {
	return database.InTx(ctx, s.db, closeSetupTx)
}

// closeSetupTx returns ErrSetupClosed if somebody else closed the setup first.
func closeSetupTx(ctx context.Context, tx database.Tx) error {
	result, err := tx.ExecContext(ctx,
		"UPDATE instance_config SET value = 'done', updated_at = ? WHERE key = ? AND value = 'open'",
		time.Now().UTC().Format(time.RFC3339), keySetup)
	if err != nil {
		return fmt.Errorf("close setup: %w", err)
	}
	if rows, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("close setup: %w", err)
	} else if rows == 0 {
		return ErrSetupClosed
	}
	return nil
}

// claimSetup closes the setup and signs the owner in, all or nothing.
func (s *Store) claimSetup(ctx context.Context, email, sessionHash string, expiresAt time.Time) (*Organizer, error) {
	var organizer *Organizer
	err := database.InTx(ctx, s.db, closeSetupTx, func(ctx context.Context, tx database.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		// The account exists if the owner tried to sign in by email before.
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO organizers (id, email, name, created_at, updated_at) VALUES (?, ?, '', ?, ?) ON CONFLICT (email) DO NOTHING",
			uuid.Must(uuid.NewV7()).String(), email, now, now); err != nil {
			return fmt.Errorf("create organizer: %w", err)
		}
		var err error
		if organizer, err = scanOrganizer(tx.QueryRowContext(ctx,
			"SELECT id, email, name, timezone, is_admin, created_at, updated_at FROM organizers WHERE email = ?", email)); err != nil {
			return err
		}
		if _, err := s.CreateSessionTx(ctx, tx, sessionHash, organizer.ID, expiresAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO instance_config (key, value, updated_at) VALUES (?, ?, ?)", keyOwnerID, organizer.ID, now); err != nil {
			return fmt.Errorf("store owner: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return organizer, nil
}
