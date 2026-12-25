package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"sync"
	"time"
)

// The setup code makes one person the owner, and so the admin, of a new
// instance. It is written to the log, which only people who run the server can
// read. Knowing that a server is new is not enough to take it over.
//
// The setup stays open until somebody uses the code or an admin from
// ADMIN_EMAILS signs in. Anybody else who signs in changes nothing: with open
// signups, a stranger could otherwise keep the owner out. So there can be
// accounts of strangers when the owner arrives, and the code never signs in to
// an account that somebody else may use.
//
// An instance that has accounts, events or settings when it first starts with
// this code never gets a setup.

var (
	// ErrSetupClosed means that the instance already has an owner.
	ErrSetupClosed = errors.New("setup is closed")
	// ErrWrongSetupCode means that the code is wrong or no longer valid.
	ErrWrongSetupCode = errors.New("wrong setup code")
	// ErrAccountExists means that the address belongs to an account that the
	// person is not signed in to.
	ErrAccountExists = errors.New("account exists")
)

const (
	setupCodeTTL = time.Hour
	// freeTries wrong codes per minute, from everybody together, cost nothing.
	// After that every try waits, right or wrong, up to maxSetupWait. Nobody is
	// refused: behind a proxy all visitors can share one address, and the owner
	// must get in while somebody else tries codes. Codes are too long to guess
	// anyway, this only makes it slower still.
	freeTries    = 10
	maxSetupWait = 2 * time.Second
	// setupRecheck is how long SetupOpen trusts what it read. Another process
	// on the same database may have closed the setup.
	setupRecheck = time.Second
	// setupAlphabet has 32 characters and leaves out I, L, O and U, which are
	// easy to misread. normalizeCode reads them as what they look like.
	setupAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	// Keys in instance_config.
	keySetup   = "setup" // "open" since updated_at, or "done" for good
	keyOwnerID = "owner_id"
)

type setupState struct {
	mu      sync.Mutex // guards all fields
	open    bool       // once false, it stays false
	inUse   bool       // somebody has signed in without the code
	checked time.Time  // when open and inUse were read
	code    string
	expires time.Time // zero for SETUP_CODE
	ownerID string    // the organizer who used the code, once it was read
	wrong   []time.Time
	out     io.Writer
}

// LoadSetup finds out whether this instance waits for its owner, and returns
// it. The server must not start after an error.
func (s *Service) LoadSetup(ctx context.Context) (open bool, err error) {
	if err := s.store.initSetup(ctx); err != nil {
		return false, err
	}
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	s.setup.open = true
	if err := s.recheckSetup(ctx); err != nil {
		return false, err
	}
	if s.setup.open && s.cfg.SetupCode != "" {
		if reason := weakSetupCode(s.cfg.SetupCode); reason != "" {
			return false, fmt.Errorf("SETUP_CODE is too easy to guess: %s. Use a long random one, for example from `openssl rand -hex 16`, or remove the setting to get a random code in the log", reason)
		}
	}
	return s.setup.open, nil
}

// SetupOpen reports whether the instance waits for its owner. If so, the log
// holds a code that works. inUse reports that people already use the instance.
func (s *Service) SetupOpen(ctx context.Context) (open, inUse bool) {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if s.setup.open && time.Since(s.setup.checked) > setupRecheck {
		if err := s.recheckSetup(ctx); err != nil {
			s.logger.Error().Err(err).Msg("failed to read the setup state")
		}
	}
	if !s.setup.open {
		return false, false
	}
	if err := s.refreshCode(); err != nil {
		s.logger.Error().Err(err).Msg("failed to create a setup code")
	}
	return true, s.setup.inUse
}

// recheckSetup reads the stored state. The caller holds the lock.
func (s *Service) recheckSetup(ctx context.Context) error {
	open, inUse, err := s.store.setupStatus(ctx)
	if err != nil {
		return err
	}
	s.setup.inUse, s.setup.checked = inUse, time.Now()
	if !open {
		s.setup.open, s.setup.code = false, ""
	}
	return nil
}

// refreshCode replaces a missing or expired code and shows the new one in the
// log. The caller holds the lock.
func (s *Service) refreshCode() error {
	st := &s.setup
	if st.code != "" && (st.expires.IsZero() || time.Now().Before(st.expires)) {
		return nil
	}
	if s.cfg.SetupCode != "" { // LoadSetup has checked it
		st.code = normalizeCode(s.cfg.SetupCode)
		s.logger.Info().Msg("this instance has no owner yet: open OpenRSVP in your browser and enter the code from SETUP_CODE")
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
		"  Open OpenRSVP in your browser and enter it on the sign-in page.\n"+
		"  Whoever enters it runs this site.\n"+
		"  It works once, for an hour. Do not share it.\n"+
		"============================================================\n\n",
		st.code[:5], st.code[5:])
	return nil
}

// ClaimSetup makes the person with the code the owner, who is the instance admin
// unless ADMIN_EMAILS names others. It opens a new account for the address. If
// there is one already, current must be it: the organizer whose session the
// request carries, or nil.
func (s *Service) ClaimSetup(ctx context.Context, current *Organizer, code, email string) (*AuthResponse, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil {
		return nil, ErrInvalidEmail
	}
	if err := s.waitForTry(ctx); err != nil {
		return nil, err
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
		s.setup.wrong = append(s.setup.wrong, time.Now())
		return nil, ErrWrongSetupCode
	}

	token, hash, err := newSessionToken()
	if err != nil {
		return nil, err
	}
	currentID := ""
	if current != nil {
		currentID = current.ID
	}
	email = strings.ToLower(addr.Address)
	// ADMIN_EMAILS decides alone, as in syncAdmin.
	admin := len(s.cfg.AdminEmails) == 0 || s.cfg.IsAdminEmail(email)
	organizer, err := s.store.claimSetup(ctx, claim{
		email: email, currentID: currentID, admin: admin,
		sessionHash: hash, expiresAt: time.Now().UTC().Add(s.cfg.SessionExpiry),
	})
	if errors.Is(err, ErrSetupClosed) {
		s.setup.open, s.setup.code = false, "" // another process was faster
	}
	if err != nil {
		return nil, err
	}
	s.setup.open, s.setup.code, s.setup.ownerID = false, "", organizer.ID
	s.logger.Info().Str("organizer_id", organizer.ID).Msg("the setup code was used and no longer works")
	return &AuthResponse{Token: token, Organizer: organizer}, nil
}

// waitForTry slows down tries of codes after many wrong ones.
func (s *Service) waitForTry(ctx context.Context) error {
	s.setup.mu.Lock()
	recent := s.setup.wrong[:0]
	for _, t := range s.setup.wrong {
		if time.Since(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	// More of them would not make the wait longer.
	if limit := 1000; len(recent) > limit {
		recent = recent[len(recent)-limit:]
	}
	s.setup.wrong = recent
	wait := setupWait(len(recent))
	s.setup.mu.Unlock()

	if wait == 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

func setupWait(wrong int) time.Duration {
	return min(max(0, time.Duration(wrong-freeTries+1)*50*time.Millisecond), maxSetupWait)
}

// setupClosed notes that a sign-in has closed the setup.
func (s *Service) setupClosed() {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	s.setup.open, s.setup.code = false, ""
}

// syncAdmin sets whether the organizer is an instance admin, and stores a
// change. ADMIN_EMAILS decides alone. Without it, the owner is the admin.
func (s *Service) syncAdmin(ctx context.Context, organizer *Organizer) error {
	admin := s.cfg.IsAdminEmail(organizer.Email)
	if len(s.cfg.AdminEmails) == 0 {
		ownerID, err := s.owner(ctx)
		if err != nil {
			return err
		}
		if ownerID == "" {
			// Nobody is the admin. Leave the stored flag alone, because a
			// missing value may come from elsewhere than a decision.
			organizer.IsAdmin = false
			return nil
		}
		admin = organizer.ID == ownerID
	}
	if organizer.IsAdmin == admin {
		return nil
	}
	organizer.IsAdmin = admin
	if err := s.store.SetAdminStatus(ctx, organizer.ID, admin); err != nil {
		s.logger.Error().Err(err).Str("organizer_id", organizer.ID).Msg("failed to sync admin status")
	}
	return nil
}

// owner returns the ID of the organizer who used the setup code, or "". It never
// changes once there is one, but another process may have stored it just now.
func (s *Service) owner(ctx context.Context) (string, error) {
	s.setup.mu.Lock()
	ownerID := s.setup.ownerID
	s.setup.mu.Unlock()
	if ownerID != "" {
		return ownerID, nil
	}
	ownerID, err := s.store.ownerID(ctx)
	if err != nil {
		return "", err
	}
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if s.setup.ownerID == "" {
		s.setup.ownerID = ownerID
	}
	return s.setup.ownerID, nil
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
