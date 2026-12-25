package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/notification/templates"
)

var (
	ErrInvalidEmail    = errors.New("invalid email address")
	ErrInvalidToken    = errors.New("invalid or expired token")
	ErrSessionNotFound = errors.New("session not found")
)

// EmailSender is a function that sends an email. This avoids a direct
// dependency on the notification package from the auth package.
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
}

// NewService creates a new auth Service.
func NewService(store *Store, cfg *config.Config, logger zerolog.Logger) *Service {
	s := &Service{
		store:  store,
		cfg:    cfg,
		logger: logger,
	}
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

// RequestMagicLink validates the email, finds or creates the organizer,
// generates a magic link token, and stores its hash in the database.
// In development mode the raw token is logged to the console.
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

	if organizer == nil {
		// With signups closed, only admin emails can create an account.
		// Return the same success so the caller cannot tell the cases apart.
		if !s.allowSignups.Load() && !s.cfg.IsAdminEmail(email) {
			return nil
		}
		organizer, err = s.store.CreateOrganizer(ctx, email)
		if err != nil {
			return fmt.Errorf("create organizer: %w", err)
		}
	}

	// Generate 32-byte random token.
	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return fmt.Errorf("generate token: %w", err)
	}

	// SHA-256 hash the token for storage.
	tokenHex := hex.EncodeToString(rawToken)
	tokenHash := hashToken(tokenHex)

	expiresAt := time.Now().UTC().Add(s.cfg.MagicLinkExpiry)

	if err := s.store.CreateMagicLink(ctx, tokenHash, organizer.ID, expiresAt); err != nil {
		return fmt.Errorf("store magic link: %w", err)
	}

	verifyURL := fmt.Sprintf("%s/auth/verify?token=%s", s.cfg.BaseURL, tokenHex)

	// In development mode, always log the token for easy testing.
	if s.cfg.IsDevelopment() {
		s.logger.Info().
			Str("email", email).
			Str("token", tokenHex).
			Str("verify_url", verifyURL).
			Msg("magic link generated (development mode)")
	}

	// Send the magic link email if an email sender is configured.
	if s.sendEmail != nil {
		expiryMinutes := int(s.cfg.MagicLinkExpiry.Minutes())
		htmlBody, plainBody, err := templates.RenderMagicLink(s.cfg.BaseURL, tokenHex, expiryMinutes)
		if err != nil {
			s.logger.Error().Err(err).Msg("failed to render magic link email template")
			return nil
		}

		if err := s.sendEmail(ctx, email, "Sign in to OpenRSVP", htmlBody, plainBody); err != nil {
			s.logger.Error().Err(err).Str("email", email).Msg("failed to send magic link email")
			// Don't return error to caller — we don't want to leak whether the email was valid
		}
	}

	return nil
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

	// Generate a new session token.
	sessionTokenBytes := make([]byte, 32)
	if _, err := rand.Read(sessionTokenBytes); err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}

	sessionTokenHex := hex.EncodeToString(sessionTokenBytes)
	sessionHash := hashToken(sessionTokenHex)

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

	// Sync admin status from ADMIN_EMAILS env var on every login.
	shouldBeAdmin := s.cfg.IsAdminEmail(organizer.Email)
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
	if shouldBeAdmin := s.cfg.IsAdminEmail(organizer.Email); organizer.IsAdmin != shouldBeAdmin {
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
