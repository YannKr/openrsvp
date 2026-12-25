package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/templates"
)

var (
	ErrInvalidEmail    = errors.New("invalid email address")
	ErrInvalidToken    = errors.New("invalid or expired token")
	ErrSessionNotFound = errors.New("session not found")
	// ErrEmailNotSent means that sending does not work at the moment.
	ErrEmailNotSent = errors.New("sign-in email not sent")
	// ErrEmailDelayed means that the mail server has not answered yet. The email
	// may still arrive.
	ErrEmailDelayed = errors.New("sign-in email delayed")
	// ErrEmailRefused means that the mail server refused this one email.
	ErrEmailRefused = errors.New("sign-in email refused")
)

const (
	// emailWait is how long a sign-in request waits for the mail server. The
	// HTTP server cuts off an answer after 30 seconds.
	emailWait = 20 * time.Second
	// emailCheckTTL is how long emailWorks trusts its last answer.
	emailCheckTTL = time.Minute
)

// withoutEmail tells the operator how to sign in while email does not work.
const withoutEmail = "To sign in without email, run: openrsvp signin-link you@example.com"

// EmailSender is a function that sends an email. The server supplies it, so the
// auth package does not depend on the choice of the email provider.
type EmailSender func(ctx context.Context, to, subject, htmlBody, plainBody string) error

// EventImages finds and deletes uploaded files. This avoids a dependency on the
// invite package.
type EventImages interface {
	// Images returns the files that only the given events use.
	Images(ctx context.Context, eventIDs []string) ([]string, error)
	RemoveImages(names []string) error
}

// Service implements the authentication business logic.
type Service struct {
	store     *Store
	cfg       *config.Config
	logger    zerolog.Logger
	sendEmail EmailSender
	images    EventImages
	// allowSignups is the signup setting in effect. It starts from the config
	// and the setup wizard changes it while the server runs.
	allowSignups atomic.Bool

	emailWait      time.Duration
	checkEmail     func(ctx context.Context) error
	emailMu        sync.Mutex // guards the last answer of checkEmail
	emailCheckedAt time.Time
	emailErr       error

	setup setupState
}

// NewService creates a new auth Service.
func NewService(store *Store, cfg *config.Config, logger zerolog.Logger) *Service {
	s := &Service{
		store:     store,
		cfg:       cfg,
		logger:    logger,
		emailWait: emailWait,
	}
	s.setup.out = os.Stderr
	s.allowSignups.Store(cfg.AllowSignups)
	return s
}

// AllowSignups reports whether a new email can create an organizer.
func (s *Service) AllowSignups() bool {
	return s.allowSignups.Load()
}

// SetAllowSignups changes the signup setting without a restart.
func (s *Service) SetAllowSignups(allow bool) {
	s.allowSignups.Store(allow)
}

// SetEmailSender sets the email sending function. Called after notification
// service is initialized to avoid circular dependencies.
func (s *Service) SetEmailSender(fn EmailSender) {
	s.sendEmail = fn
}

// SetEventImages sets where the uploaded files of an organizer are found when
// the account is deleted.
func (s *Service) SetEventImages(images EventImages) {
	s.images = images
}

// SetEmailCheck sets the function that reports whether email can be sent at
// all, without sending any.
func (s *Service) SetEmailCheck(fn func(ctx context.Context) error) {
	s.checkEmail = fn
}

// RequestMagicLink validates the email, finds or creates the organizer,
// generates a magic link token, stores its hash in the database and sends the
// link. In development mode the raw token is logged to the console.
//
// It returns ErrEmailNotSent or ErrEmailRefused if the link did not go out, and
// ErrEmailDelayed if that is not known yet.
// With signups closed, an unknown address gets no email, and the difference
// must not show. Then the answer comes from a check of the mail server that is
// the same for every address, and it does not wait for the email itself.
func (s *Service) RequestMagicLink(ctx context.Context, email string) error {
	// Validate email format.
	if _, err := mail.ParseAddress(email); err != nil {
		return ErrInvalidEmail
	}

	// Find or create organizer.
	organizer, err := s.store.FindOrganizerByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("find organizer: %w", err)
	}

	open := s.allowSignups.Load()
	if organizer == nil {
		// With signups closed, only admin emails can create an account.
		if !open && !s.cfg.IsAdminEmail(email) {
			return s.emailWorks(ctx)
		}
		organizer, err = s.store.CreateOrganizer(ctx, email)
		if err != nil {
			return fmt.Errorf("create organizer: %w", err)
		}
	}

	tokenHex, err := s.newMagicLink(ctx, organizer.ID)
	if err != nil {
		return err
	}

	// In development mode, always log the token for easy testing.
	if s.cfg.IsDevelopment() {
		s.logger.Info().
			Str("email", email).
			Str("token", tokenHex).
			Str("verify_url", s.verifyURL(tokenHex)).
			Msg("magic link generated (development mode)")
	}

	// The email goes out even if the person closes the page meanwhile.
	sent := make(chan error, 1)
	go func() { sent <- s.sendMagicLink(context.WithoutCancel(ctx), email, tokenHex) }()

	if !open {
		return s.emailWorks(ctx)
	}
	select {
	case err := <-sent:
		return err
	case <-time.After(s.emailWait):
		s.logger.Warn().Str("email", email).Dur("waited", s.emailWait).
			Msg("the mail server is slow: a sign-in email is still being sent. If it fails, the reason follows here")
		return ErrEmailDelayed
	}
}

// CreateSignInLink returns a sign-in link without sending it, for the operator
// on the command line. It creates the organizer if there is none, whatever the
// signup setting says, and reports that in created.
func (s *Service) CreateSignInLink(ctx context.Context, email string) (link string, created bool, err error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil {
		return "", false, ErrInvalidEmail
	}
	email = strings.ToLower(addr.Address)

	organizer, err := s.store.FindOrganizerByEmail(ctx, email)
	if err != nil {
		return "", false, fmt.Errorf("find organizer: %w", err)
	}
	if organizer == nil {
		if organizer, err = s.store.CreateOrganizer(ctx, email); err != nil {
			return "", false, fmt.Errorf("create organizer: %w", err)
		}
		created = true
	}
	tokenHex, err := s.newMagicLink(ctx, organizer.ID)
	if err != nil {
		return "", created, err
	}
	return s.verifyURL(tokenHex), created, nil
}

// newMagicLink stores a new sign-in token for the organizer and returns it.
func (s *Service) newMagicLink(ctx context.Context, organizerID string) (string, error) {
	// Generate 32-byte random token.
	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}

	// SHA-256 hash the token for storage.
	tokenHex := hex.EncodeToString(rawToken)
	expiresAt := time.Now().UTC().Add(s.cfg.MagicLinkExpiry)
	if err := s.store.CreateMagicLink(ctx, hashToken(tokenHex), organizerID, expiresAt); err != nil {
		return "", fmt.Errorf("store magic link: %w", err)
	}
	return tokenHex, nil
}

func (s *Service) verifyURL(tokenHex string) string {
	return fmt.Sprintf("%s/auth/verify?token=%s", s.cfg.BaseURL, tokenHex)
}

// sendMagicLink sends the link and logs a failure. The log never gets the link:
// whoever reads the log could sign in with it.
func (s *Service) sendMagicLink(ctx context.Context, email, tokenHex string) error {
	if s.sendEmail == nil {
		s.logger.Error().Str("email", email).Msg("sign-in email not sent: no email provider")
		return ErrEmailNotSent
	}
	expiryMinutes := int(s.cfg.MagicLinkExpiry.Minutes())
	htmlBody, plainBody, err := templates.RenderMagicLink(s.cfg.BaseURL, tokenHex, expiryMinutes)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to render magic link email template")
		return ErrEmailNotSent
	}
	if err := s.sendEmail(ctx, email, "Sign in to OpenRSVP", htmlBody, plainBody); err != nil {
		// Never put the address into the command: anyone can type one that the
		// operator's shell would run.
		s.logger.Error().Err(err).Str("email", email).Msg("sign-in email not sent. " + withoutEmail)
		if notification.IsPermanent(err) {
			return ErrEmailRefused
		}
		return ErrEmailNotSent
	}
	return nil
}

// emailWorks returns ErrEmailNotSent if the mail server does not take our
// messages at the moment. It keeps the answer for a minute, because anyone can
// ask and mail servers block clients that sign in too often.
func (s *Service) emailWorks(ctx context.Context) error {
	s.emailMu.Lock()
	defer s.emailMu.Unlock()
	if s.emailCheckedAt.IsZero() || time.Since(s.emailCheckedAt) > emailCheckTTL {
		s.emailErr = ErrEmailNotSent
		if s.checkEmail != nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emailWait)
			defer cancel()
			if s.emailErr = s.checkEmail(ctx); s.emailErr != nil {
				s.logger.Error().Err(s.emailErr).Msg("sign-in emails cannot be sent. " + withoutEmail)
				s.emailErr = ErrEmailNotSent
			}
		}
		s.emailCheckedAt = time.Now()
	}
	return s.emailErr
}

// VerifyMagicLink verifies a raw magic link token, marks it as used, creates a
// session, and returns the session token along with the organizer.
func (s *Service) VerifyMagicLink(ctx context.Context, rawToken string) (*AuthResponse, error) {
	tokenHash := hashToken(rawToken)

	ml, err := s.store.FindMagicLinkByHash(ctx, tokenHash)
	if err != nil {
		return nil, fmt.Errorf("find magic link: %w", err)
	}

	if ml == nil {
		return nil, ErrInvalidToken
	}

	// Check if already used.
	if ml.UsedAt != nil {
		return nil, ErrInvalidToken
	}

	// Check if expired.
	if time.Now().UTC().After(ml.ExpiresAt) {
		return nil, ErrInvalidToken
	}

	sessionTokenHex, sessionHash, err := newSessionToken()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().UTC().Add(s.cfg.SessionExpiry)

	// Wrap the critical operations in a transaction so that marking the magic
	// link as used, creating the session, and fetching the organizer are atomic.
	tx, err := s.store.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.store.MarkMagicLinkUsedTx(ctx, tx, ml.ID); err != nil {
		if errors.Is(err, ErrInvalidToken) {
			return nil, ErrInvalidToken
		}
		return nil, fmt.Errorf("mark magic link used: %w", err)
	}

	_, err = s.store.CreateSessionTx(ctx, tx, sessionHash, ml.OrganizerID, expiresAt)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	organizer, err := s.store.FindOrganizerByIDTx(ctx, tx, ml.OrganizerID)
	if err != nil {
		return nil, fmt.Errorf("find organizer: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}

	// Somebody can sign in, so the setup code has done its job.
	s.closeSetup(ctx)

	// Sync admin status from ADMIN_EMAILS env var on every login.
	shouldBeAdmin := s.isAdmin(organizer)
	if organizer.IsAdmin != shouldBeAdmin {
		if err := s.store.SetAdminStatus(ctx, organizer.ID, shouldBeAdmin); err != nil {
			s.logger.Error().Err(err).Str("organizer_id", organizer.ID).Msg("failed to sync admin status")
		} else {
			organizer.IsAdmin = shouldBeAdmin
		}
	}

	return &AuthResponse{
		Token:     sessionTokenHex,
		Organizer: organizer,
	}, nil
}

// newSessionToken returns a random session token and the hash to store.
func newSessionToken() (token, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate session token: %w", err)
	}
	token = hex.EncodeToString(raw)
	return token, hashToken(token), nil
}

// ValidateSession validates a raw session token and returns the associated
// organizer if the session is valid and not expired.
func (s *Service) ValidateSession(ctx context.Context, rawToken string) (*Organizer, error) {
	tokenHash := hashToken(rawToken)

	session, err := s.store.FindSessionByHash(ctx, tokenHash)
	if err != nil {
		return nil, fmt.Errorf("find session: %w", err)
	}

	if session == nil {
		return nil, ErrSessionNotFound
	}

	if time.Now().UTC().After(session.ExpiresAt) {
		// Clean up the expired session.
		_ = s.store.DeleteSession(ctx, session.ID)
		return nil, ErrSessionNotFound
	}

	organizer, err := s.store.FindOrganizerByID(ctx, session.OrganizerID)
	if err != nil {
		return nil, fmt.Errorf("find organizer: %w", err)
	}

	// Sync admin status on every session validation so that changes to
	// ADMIN_EMAILS take effect without requiring re-login.
	if shouldBeAdmin := s.isAdmin(organizer); organizer.IsAdmin != shouldBeAdmin {
		if err := s.store.SetAdminStatus(ctx, organizer.ID, shouldBeAdmin); err != nil {
			s.logger.Error().Err(err).Str("organizer_id", organizer.ID).Msg("failed to sync admin status")
		} else {
			organizer.IsAdmin = shouldBeAdmin
		}
	}

	return organizer, nil
}

// Logout invalidates the session associated with the given raw token.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	tokenHash := hashToken(rawToken)

	session, err := s.store.FindSessionByHash(ctx, tokenHash)
	if err != nil {
		return fmt.Errorf("find session: %w", err)
	}

	if session == nil {
		return ErrSessionNotFound
	}

	if err := s.store.DeleteSession(ctx, session.ID); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}

	return nil
}

// UpdateProfile updates an organizer's profile fields.
func (s *Service) UpdateProfile(ctx context.Context, organizer *Organizer) error {
	return s.store.UpdateOrganizer(ctx, organizer)
}

// ExportData returns a full data export for the given organizer.
func (s *Service) ExportData(ctx context.Context, organizerID string) (*ExportDocument, error) {
	return s.store.ExportOrganizerData(ctx, organizerID)
}

// DeleteAccount permanently deletes the organizer and all of their data,
// including the uploaded files.
func (s *Service) DeleteAccount(ctx context.Context, organizerID string) error {
	var images []string
	if s.images != nil {
		// The database knows which files these are, so ask before the deletion.
		eventIDs, err := s.store.organizerEventIDs(ctx, organizerID)
		if err != nil {
			return fmt.Errorf("list events: %w", err)
		}
		if images, err = s.images.Images(ctx, eventIDs); err != nil {
			return fmt.Errorf("find uploaded images: %w", err)
		}
	}
	if err := s.store.DeleteOrganizerCascade(ctx, organizerID); err != nil {
		return err
	}
	if len(images) > 0 {
		// The account is gone, so this can only be told to the operator.
		if err := s.images.RemoveImages(images); err != nil {
			s.logger.Error().Err(err).Msg("failed to remove uploaded images of a deleted account: delete these files by hand")
		}
	}
	return nil
}

// DeleteExpired removes the sessions and magic links that have expired.
func (s *Service) DeleteExpired(ctx context.Context) error {
	return errors.Join(s.store.DeleteExpiredSessions(ctx), s.store.DeleteExpiredMagicLinks(ctx))
}

// hashToken returns the hex-encoded SHA-256 hash of the given token string.
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
