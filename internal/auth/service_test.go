package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/testutil"
)

func setupAuth(t *testing.T) (*Service, *Store) {
	t.Helper()
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	cfg := testutil.TestConfig()
	svc := NewService(store, cfg, zerolog.Nop())
	svc.SetEmailSender(func(context.Context, string, string, string, string) error { return nil })
	svc.SetEmailCheck(func(context.Context) error { return nil })
	return svc, store
}

// testHash replicates the private hashToken function for test setup.
func testHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func TestRequestMagicLink(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	err := svc.RequestMagicLink(ctx, "test@example.com")
	require.NoError(t, err)

	org, err := store.FindOrganizerByEmail(ctx, "test@example.com")
	require.NoError(t, err)
	require.NotNil(t, org)
	assert.Equal(t, "test@example.com", org.Email)
}

// A slow mail server is no failure: the email can still arrive.
func TestRequestMagicLinkSlowMailServer(t *testing.T) {
	svc, _ := setupAuth(t)
	svc.emailWait = 20 * time.Millisecond
	release, sent := make(chan struct{}), make(chan struct{})
	svc.SetEmailSender(func(context.Context, string, string, string, string) error {
		<-release
		close(sent)
		return nil
	})
	require.ErrorIs(t, svc.RequestMagicLink(context.Background(), "slow@example.com"), ErrEmailDelayed)
	close(release)
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Fatal("the email must still be sent")
	}
}

func TestRequestMagicLinkExistingUser(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "existing@example.com")
	require.NoError(t, err)

	err = svc.RequestMagicLink(ctx, "existing@example.com")
	require.NoError(t, err)

	// Should still be the same organizer (not duplicated).
	found, err := store.FindOrganizerByEmail(ctx, "existing@example.com")
	require.NoError(t, err)
	assert.Equal(t, org.ID, found.ID)
}

// ALLOW_SIGNUPS=false used to have no effect: any email got an organizer row.
func TestRequestMagicLinkSignupsDisabled(t *testing.T) {
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	cfg := testutil.TestConfig()
	cfg.AllowSignups = false
	cfg.AdminEmails = []string{"admin@example.com"}
	svc := NewService(store, cfg, zerolog.Nop())
	sentTo := make(chan string, 10)
	svc.SetEmailSender(func(ctx context.Context, to, subject, htmlBody, plainBody string) error {
		sentTo <- to
		return nil
	})
	svc.SetEmailCheck(func(context.Context) error { return nil })
	ctx := context.Background()

	// A new, non-admin email gets the generic success, but no row and no mail.
	err := svc.RequestMagicLink(ctx, "stranger@example.com")
	require.NoError(t, err)
	org, err := store.FindOrganizerByEmail(ctx, "stranger@example.com")
	require.NoError(t, err)
	assert.Nil(t, org)

	// An admin email can still sign up.
	err = svc.RequestMagicLink(ctx, "admin@example.com")
	require.NoError(t, err)
	org, err = store.FindOrganizerByEmail(ctx, "admin@example.com")
	require.NoError(t, err)
	assert.NotNil(t, org)
	assert.Equal(t, "admin@example.com", <-sentTo)

	// An existing organizer can still sign in.
	_, err = store.CreateOrganizer(ctx, "existing@example.com")
	require.NoError(t, err)
	err = svc.RequestMagicLink(ctx, "existing@example.com")
	require.NoError(t, err)
	assert.Equal(t, "existing@example.com", <-sentTo)
	assert.Empty(t, sentTo)
}

// A failed send used to look like a success, so people waited for an email
// that never came.
func TestRequestMagicLinkReportsFailedEmail(t *testing.T) {
	down := errors.New("connection refused")
	for _, tc := range []struct {
		name string
		send error
		want error
	}{
		{"works", nil, nil},
		{"mail server down", down, ErrEmailNotSent},
		{"address refused", &notification.PermanentError{Err: errors.New("no such user")}, ErrEmailRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := setupAuth(t)
			svc.SetEmailSender(func(context.Context, string, string, string, string) error { return tc.send })
			assert.Equal(t, tc.want, svc.RequestMagicLink(context.Background(), "a@example.com"))
		})
	}

	t.Run("no email provider", func(t *testing.T) {
		db := testutil.NewTestDB(t)
		svc := NewService(NewStore(db), testutil.TestConfig(), zerolog.Nop())
		assert.Equal(t, ErrEmailNotSent, svc.RequestMagicLink(context.Background(), "a@example.com"))
	})
}

// With signups closed, the answer must not tell an address with an account from
// one without, whatever is wrong with the email.
func TestRequestMagicLinkSignupsClosedHidesAccounts(t *testing.T) {
	down := errors.New("connection refused")
	for _, tc := range []struct {
		name        string
		check, send error
		want        error
	}{
		{"works", nil, nil, nil},
		{"mail server down", down, down, ErrEmailNotSent},
		{"address refused", nil, &notification.PermanentError{Err: errors.New("no such user")}, nil},
		{"fails after the check", nil, down, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store := setupAuth(t)
			svc.SetAllowSignups(false)
			ctx := context.Background()
			_, err := store.CreateOrganizer(ctx, "known@example.com")
			require.NoError(t, err)

			checks := 0
			svc.SetEmailCheck(func(context.Context) error { checks++; return tc.check })
			release, sent := make(chan struct{}), make(chan struct{})
			svc.SetEmailSender(func(context.Context, string, string, string, string) error {
				<-release // the answer must not wait for the email
				defer close(sent)
				return tc.send
			})

			assert.Equal(t, tc.want, svc.RequestMagicLink(ctx, "known@example.com"))
			assert.Equal(t, tc.want, svc.RequestMagicLink(ctx, "stranger@example.com"))
			assert.Equal(t, 1, checks, "the mail server is asked once a minute at most")
			close(release)
			<-sent
		})
	}
}

// The log must say what failed, but whoever reads a production log must not be
// able to sign in with it, and must not paste a stranger's text into a shell.
func TestFailedEmailLogHasNoLink(t *testing.T) {
	db := testutil.NewTestDB(t)
	cfg := testutil.TestConfig()
	cfg.Env = "production"
	var log bytes.Buffer
	svc := NewService(NewStore(db), cfg, zerolog.New(&log))
	var token string
	svc.SetEmailSender(func(_ context.Context, _, _, _, plain string) error {
		_, token, _ = strings.Cut(plain, "token=")
		token = token[:64]
		return errors.New("connection refused")
	})
	require.Equal(t, ErrEmailNotSent, svc.RequestMagicLink(context.Background(), "`id`@example.com"))
	require.Len(t, token, 64)
	assert.Contains(t, log.String(), "connection refused")
	assert.Contains(t, log.String(), "openrsvp signin-link you@example.com")
	assert.NotContains(t, log.String(), token)
}

// The operator can sign in without email, also when signups are closed.
func TestCreateSignInLink(t *testing.T) {
	svc, _ := setupAuth(t)
	svc.SetAllowSignups(false)
	ctx := context.Background()

	link, created, err := svc.CreateSignInLink(ctx, " Admin@Example.com ")
	require.NoError(t, err)
	assert.True(t, created)
	token, ok := strings.CutPrefix(link, "http://localhost:8080/auth/verify?token=")
	require.True(t, ok, link)

	resp, err := svc.VerifyMagicLink(ctx, token)
	require.NoError(t, err)
	assert.Equal(t, "admin@example.com", resp.Organizer.Email)
	_, err = svc.VerifyMagicLink(ctx, token)
	assert.ErrorIs(t, err, ErrInvalidToken)

	_, created, err = svc.CreateSignInLink(ctx, "admin@example.com")
	require.NoError(t, err)
	assert.False(t, created)

	_, _, err = svc.CreateSignInLink(ctx, "not-an-email")
	assert.ErrorIs(t, err, ErrInvalidEmail)
}

// The setup wizard changes the signup setting while the server runs, so the
// value must apply without a restart.
func TestRequestMagicLinkSignupsLiveToggle(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()
	assert.True(t, svc.AllowSignups())

	svc.SetAllowSignups(false)
	assert.False(t, svc.AllowSignups())
	require.NoError(t, svc.RequestMagicLink(ctx, "late@example.com"))
	org, err := store.FindOrganizerByEmail(ctx, "late@example.com")
	require.NoError(t, err)
	assert.Nil(t, org)

	svc.SetAllowSignups(true)
	require.NoError(t, svc.RequestMagicLink(ctx, "late@example.com"))
	org, err = store.FindOrganizerByEmail(ctx, "late@example.com")
	require.NoError(t, err)
	assert.NotNil(t, org)
}

func TestRequestMagicLinkInvalidEmail(t *testing.T) {
	svc, _ := setupAuth(t)
	ctx := context.Background()

	err := svc.RequestMagicLink(ctx, "not-an-email")
	assert.ErrorIs(t, err, ErrInvalidEmail)
}

func TestVerifyMagicLink(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "verify@example.com")
	require.NoError(t, err)

	rawToken := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	resp, err := svc.VerifyMagicLink(ctx, rawToken)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.Token)
	assert.Equal(t, org.ID, resp.Organizer.ID)
	assert.Equal(t, "verify@example.com", resp.Organizer.Email)
}

func TestVerifyExpiredLink(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "expired@example.com")
	require.NoError(t, err)

	rawToken := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(-1 * time.Hour)
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	resp, err := svc.VerifyMagicLink(ctx, rawToken)
	assert.ErrorIs(t, err, ErrInvalidToken)
	assert.Nil(t, resp)
}

func TestVerifyUsedLink(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "used@example.com")
	require.NoError(t, err)

	rawToken := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	// First verify succeeds.
	_, err = svc.VerifyMagicLink(ctx, rawToken)
	require.NoError(t, err)

	// Second verify fails (token already used).
	resp, err := svc.VerifyMagicLink(ctx, rawToken)
	assert.ErrorIs(t, err, ErrInvalidToken)
	assert.Nil(t, resp)
}

// Two concurrent verifies can both read used_at as NULL. The mark-used update
// must succeed for only one of them.
func TestMarkMagicLinkUsedOnlyOnce(t *testing.T) {
	_, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "once@example.com")
	require.NoError(t, err)
	tokenHash := testHash("3333333333333333333333333333333333333333333333333333333333333333")
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, time.Now().UTC().Add(15*time.Minute))
	require.NoError(t, err)
	ml, err := store.FindMagicLinkByHash(ctx, tokenHash)
	require.NoError(t, err)

	require.NoError(t, store.MarkMagicLinkUsed(ctx, ml.ID))
	assert.ErrorIs(t, store.MarkMagicLinkUsed(ctx, ml.ID), ErrInvalidToken)
}

func TestValidateSession(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "session@example.com")
	require.NoError(t, err)

	rawToken := "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(168 * time.Hour)
	_, err = store.CreateSession(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	organizer, err := svc.ValidateSession(ctx, rawToken)
	require.NoError(t, err)
	require.NotNil(t, organizer)
	assert.Equal(t, org.ID, organizer.ID)
}

func TestValidateExpiredSession(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "expired-session@example.com")
	require.NoError(t, err)

	rawToken := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(-1 * time.Hour)
	_, err = store.CreateSession(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	organizer, err := svc.ValidateSession(ctx, rawToken)
	assert.ErrorIs(t, err, ErrSessionNotFound)
	assert.Nil(t, organizer)
}

func TestLogout(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "logout@example.com")
	require.NoError(t, err)

	rawToken := "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(168 * time.Hour)
	_, err = store.CreateSession(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	err = svc.Logout(ctx, rawToken)
	require.NoError(t, err)

	// Session should be gone.
	organizer, err := svc.ValidateSession(ctx, rawToken)
	assert.ErrorIs(t, err, ErrSessionNotFound)
	assert.Nil(t, organizer)
}

func TestVerifyMagicLinkSyncsAdminStatus(t *testing.T) {
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	cfg := testutil.TestConfig()
	cfg.AdminEmails = []string{"admin@example.com"}
	svc := NewService(store, cfg, zerolog.Nop())
	ctx := context.Background()

	// Create organizer with admin email.
	org, err := store.CreateOrganizer(ctx, "admin@example.com")
	require.NoError(t, err)
	assert.False(t, org.IsAdmin) // not admin yet

	// Create magic link and verify.
	rawToken := "1111111111111111111111111111111111111111111111111111111111111111"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	resp, err := svc.VerifyMagicLink(ctx, rawToken)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.True(t, resp.Organizer.IsAdmin, "admin status should be synced on login")

	// Verify in DB.
	updated, err := store.FindOrganizerByID(ctx, org.ID)
	require.NoError(t, err)
	assert.True(t, updated.IsAdmin)
}

func TestVerifyMagicLinkRevokesAdmin(t *testing.T) {
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	cfg := testutil.TestConfig()
	cfg.AdminEmails = []string{} // no admins
	svc := NewService(store, cfg, zerolog.Nop())
	ctx := context.Background()

	// Create organizer and manually set admin.
	org, err := store.CreateOrganizer(ctx, "former-admin@example.com")
	require.NoError(t, err)
	err = store.SetAdminStatus(ctx, org.ID, true)
	require.NoError(t, err)

	// Create magic link and verify.
	rawToken := "2222222222222222222222222222222222222222222222222222222222222222"
	tokenHash := testHash(rawToken)
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	err = store.CreateMagicLink(ctx, tokenHash, org.ID, expiresAt)
	require.NoError(t, err)

	resp, err := svc.VerifyMagicLink(ctx, rawToken)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.False(t, resp.Organizer.IsAdmin, "admin status should be revoked when email removed from ADMIN_EMAILS")
}

func TestRequireAdminMiddleware(t *testing.T) {
	// Non-admin gets 403.
	org := &Organizer{ID: "test-id", Email: "user@test.com", IsAdmin: false}
	ctx := ContextWithOrganizer(context.Background(), org)

	handler := RequireAdmin()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/admin/stats", nil)
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusForbidden, rr.Code)

	// Admin gets 200.
	adminOrg := &Organizer{ID: "admin-id", Email: "admin@test.com", IsAdmin: true}
	ctx = ContextWithOrganizer(context.Background(), adminOrg)
	req = httptest.NewRequest("GET", "/admin/stats", nil)
	req = req.WithContext(ctx)
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestUpdateProfile(t *testing.T) {
	svc, store := setupAuth(t)
	ctx := context.Background()

	org, err := store.CreateOrganizer(ctx, "profile@example.com")
	require.NoError(t, err)

	org.Name = "Test User"
	org.Timezone = "America/Chicago"
	err = svc.UpdateProfile(ctx, org)
	require.NoError(t, err)

	updated, err := store.FindOrganizerByID(ctx, org.ID)
	require.NoError(t, err)
	assert.Equal(t, "Test User", updated.Name)
	assert.Equal(t, "America/Chicago", updated.Timezone)
}
