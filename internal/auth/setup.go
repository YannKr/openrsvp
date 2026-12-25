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
	// ErrManyWrongCodes means that the code is wrong, like many others now.
	ErrManyWrongCodes = errors.New("many wrong setup codes")
	// ErrAccountExists means that the address belongs to an account that the
	// person is not signed in to.
	ErrAccountExists = errors.New("account exists")
)

const (
	setupCodeTTL = time.Hour
	// After freeTries wrong codes in a minute, from everybody together, the
	// answer to a wrong one takes longer, up to maxSetupWait, and only
	// maxSetupWaiting of them wait at a time. The rest is refused at once. The
	// right code never waits and is never refused, whatever others send. That
	// leaves guessing at full speed, so the code itself must be long enough.
	freeTries       = 10
	maxSetupWait    = 2 * time.Second
	maxSetupWaiting = 4
	// setupRecheck is how long SetupOpen trusts what it read. Another process
	// on the same database may have closed the setup.
	setupRecheck = time.Second
	// setupAlphabet has 32 characters and leaves out I, L, O and U, which are
	// easy to misread. normalizeCode reads them as what they look like.
	setupAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	// Keys in instance_config.
	keySetup   = "setup" // "open" since updated_at, or "done" for good
	keyOwnerID = "owner_id"
	// newAccountPrefix and an organizer ID make the key of a row for each
	// account that was opened during the setup. An account without one was
	// there before or comes from a backup. The rows go when the setup closes.
	newAccountPrefix = "newaccount:"
)

type setupState struct {
	mu      sync.Mutex // guards all fields
	open    bool       // once false, it stays false
	inUse   bool       // somebody has signed in without the code
	checked time.Time  // when open and inUse were read
	code    string
	expires time.Time // zero for SETUP_CODE
	ownerID string    // the organizer who used the code, once it was read
	wrong   int       // wrong codes since wrongAt
	wrongAt time.Time // start of the current minute
	waiting int       // answers to wrong codes that are held back
	out     io.Writer
}

// LoadSetup finds out whether this instance waits for its owner, and returns
// it. The server must not start after an error.
func (s *Service) LoadSetup(ctx context.Context) (open bool, err error) {
	why, err := s.store.initSetup(ctx)
	if err != nil {
		return false, err
	}
	s.logSetupClosed(why)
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

// WaitsForOwner is SetupOpen without a look into the database.
func (s *Service) WaitsForOwner() bool {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	return s.setup.open
}

// recheckSetup reads the stored state. The caller holds the lock.
func (s *Service) recheckSetup(ctx context.Context) error {
	status, err := s.store.setupStatus(ctx)
	if err != nil {
		return err
	}
	s.setup.inUse, s.setup.checked = status.inUse, time.Now()
	if !status.open {
		s.setup.open, s.setup.code = false, ""
		s.logSetupClosed(status.why)
	}
	return nil
}

// Reasons for a closed setup.
const (
	closedByData     = "the instance had accounts, events or settings before"
	closedByAccounts = "there are accounts that were not opened here, for example from a backup"
	closedBySettings = "there are saved settings, for example from a backup"
)

// logSetupClosed says why there is no setup code any more. Without a reason, the
// code was used or an admin signed in, and that is in the log already.
func (s *Service) logSetupClosed(why string) {
	if why == "" {
		return
	}
	s.logger.Info().Str("reason", why).Msg("there is no setup code for this instance. To make somebody the admin, put their address into ADMIN_EMAILS")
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

// CheckSetupCode returns nil for the right code. The answer to a wrong one can
// take a while.
func (s *Service) CheckSetupCode(ctx context.Context, code string) error {
	s.setup.mu.Lock()
	err := s.compareCode(code)
	if !errors.Is(err, ErrWrongSetupCode) {
		s.setup.mu.Unlock()
		return err
	}
	st := &s.setup
	if time.Since(st.wrongAt) > time.Minute {
		st.wrong, st.wrongAt = 0, time.Now()
	}
	wait := setupWait(st.wrong)
	st.wrong++
	if wait > 0 && st.waiting >= maxSetupWaiting {
		st.mu.Unlock()
		return ErrManyWrongCodes
	}
	st.waiting++
	st.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-time.After(wait):
	}
	st.mu.Lock()
	st.waiting--
	st.mu.Unlock()
	return ErrWrongSetupCode
}

// compareCode checks a code at once. The caller holds the lock.
func (s *Service) compareCode(code string) error {
	if !s.setup.open {
		return ErrSetupClosed
	}
	if err := s.refreshCode(); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(s.setup.code)) != 1 {
		return ErrWrongSetupCode
	}
	return nil
}

func setupWait(wrong int) time.Duration {
	return min(max(0, time.Duration(wrong-freeTries+1)*50*time.Millisecond), maxSetupWait)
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

	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if err := s.compareCode(code); err != nil {
		return nil, err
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

// setupClosed notes that a sign-in has closed the setup.
func (s *Service) setupClosed() {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if s.setup.open {
		s.logger.Info().Msg("an admin from ADMIN_EMAILS has signed in, so the setup code no longer works")
	}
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
