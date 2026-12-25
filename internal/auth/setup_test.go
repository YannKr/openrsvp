package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/testutil"
)

var printedCode = regexp.MustCompile(`setup code:  ([0-9A-Z]{5}-[0-9A-Z]{5})`)

// start loads the setup like a server start on the same database.
func start(t *testing.T, store *Store, configure func(*config.Config)) (*Service, *bytes.Buffer) {
	t.Helper()
	cfg := testutil.TestConfig()
	if configure != nil {
		configure(cfg)
	}
	svc := NewService(store, cfg, zerolog.Nop())
	log := &bytes.Buffer{}
	svc.setup.out = log
	_, err := svc.LoadSetup(context.Background())
	require.NoError(t, err)
	svc.SetupOpen()
	return svc, log
}

func codeIn(t *testing.T, log *bytes.Buffer) string {
	t.Helper()
	all := printedCode.FindAllStringSubmatch(log.String(), -1)
	require.NotEmpty(t, all, "no setup code in the log: %q", log.String())
	return all[len(all)-1][1]
}

func TestSetupCodeSignsInTheOwnerOnce(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	svc, log := start(t, store, nil)
	code := codeIn(t, log)

	_, err := svc.ClaimSetup(ctx, "00000-00000", "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	_, err = svc.ClaimSetup(ctx, "", "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	_, err = svc.ClaimSetup(ctx, code, "not an address")
	require.ErrorIs(t, err, ErrInvalidEmail)

	resp, err := svc.ClaimSetup(ctx, " "+strings.ToLower(code)+" ", "Owner@Example.com")
	require.NoError(t, err)
	assert.Equal(t, "owner@example.com", resp.Organizer.Email)
	assert.True(t, resp.Organizer.IsAdmin)

	_, err = svc.ClaimSetup(ctx, code, "thief@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)

	// After a restart there is no new code, and the owner is still the admin.
	svc, log = start(t, store, nil)
	assert.False(t, svc.SetupOpen())
	assert.Empty(t, log.String())
	owner, err := svc.ValidateSession(ctx, resp.Token)
	require.NoError(t, err)
	assert.True(t, owner.IsAdmin)

	// ADMIN_EMAILS decides alone.
	svc, _ = start(t, store, func(cfg *config.Config) { cfg.AdminEmails = []string{"other@example.com"} })
	owner, err = svc.ValidateSession(ctx, resp.Token)
	require.NoError(t, err)
	assert.False(t, owner.IsAdmin)

	// Deleting the account does not open the setup again.
	require.NoError(t, svc.DeleteAccount(ctx, owner.ID))
	svc, log = start(t, store, nil)
	assert.False(t, svc.SetupOpen())
	assert.Empty(t, log.String())
}

func TestSetupStaysClosedOnExistingInstances(t *testing.T) {
	ctx := context.Background()
	t.Run("with an account", func(t *testing.T) {
		db := testutil.NewTestDB(t)
		store := NewStore(db)
		_, err := store.CreateOrganizer(ctx, "old@example.com")
		require.NoError(t, err)
		svc, log := start(t, store, nil)
		assert.False(t, svc.SetupOpen())
		assert.Empty(t, log.String())
		_, err = svc.ClaimSetup(ctx, "", "thief@example.com")
		require.ErrorIs(t, err, ErrSetupClosed)
		var n int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM instance_config").Scan(&n))
		assert.Zero(t, n, "an existing instance must not change")
	})
	t.Run("with settings", func(t *testing.T) {
		db := testutil.NewTestDB(t)
		_, err := db.ExecContext(ctx, "INSERT INTO instance_config (key, value, updated_at) VALUES ('configured', 'true', '2026-01-01T00:00:00Z')")
		require.NoError(t, err)
		svc, _ := start(t, NewStore(db), nil)
		assert.False(t, svc.SetupOpen())
	})
}

// The owner may try the email form first, and that creates an account.
func TestSetupStaysOpenUntilSomebodySignsIn(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	svc, log := start(t, store, nil)
	old := codeIn(t, log)
	require.ErrorIs(t, svc.RequestMagicLink(ctx, "owner@example.com"), ErrEmailNotSent)

	svc, log = start(t, store, nil)
	require.True(t, svc.SetupOpen())
	_, err := svc.ClaimSetup(ctx, old, "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode, "a restart makes the old code useless")
	resp, err := svc.ClaimSetup(ctx, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	assert.True(t, resp.Organizer.IsAdmin)
}

func TestSignInWithLinkClosesSetup(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	svc, log := start(t, store, nil)
	link, _, err := svc.CreateSignInLink(ctx, "first@example.com")
	require.NoError(t, err)
	resp, err := svc.VerifyMagicLink(ctx, link[strings.Index(link, "token=")+6:])
	require.NoError(t, err)
	assert.False(t, resp.Organizer.IsAdmin)

	_, err = svc.ClaimSetup(ctx, codeIn(t, log), "late@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)
	svc, _ = start(t, store, nil)
	assert.False(t, svc.SetupOpen())
}

func TestSetupCodeExpires(t *testing.T) {
	svc, log := start(t, NewStore(testutil.NewTestDB(t)), nil)
	old := codeIn(t, log)
	svc.setup.expires = time.Now().Add(-time.Second)
	_, err := svc.ClaimSetup(context.Background(), old, "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	require.NotEqual(t, old, codeIn(t, log), "the log must show a new code")
	_, err = svc.ClaimSetup(context.Background(), codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
}

// Two servers on one database print two codes. Only one can be used.
func TestSetupHasOneWinner(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	a, logA := start(t, store, nil)
	b, logB := start(t, store, nil)
	_, err := a.ClaimSetup(context.Background(), codeIn(t, logA), "a@example.com")
	require.NoError(t, err)
	_, err = b.ClaimSetup(context.Background(), codeIn(t, logB), "b@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)
	org, err := store.FindOrganizerByEmail(context.Background(), "b@example.com")
	require.NoError(t, err)
	assert.Nil(t, org)
}

func TestSetupCodeFromTheAppStore(t *testing.T) {
	svc, log := start(t, NewStore(testutil.NewTestDB(t)), func(cfg *config.Config) { cfg.SetupCode = "a3f0-1b2c-99ee-77" })
	assert.Empty(t, log.String(), "the log must not show a code that is shown elsewhere")
	_, err := svc.ClaimSetup(context.Background(), "A3F01B2C99EE77", "owner@example.com")
	require.NoError(t, err)

	svc, log = start(t, NewStore(testutil.NewTestDB(t)), func(cfg *config.Config) { cfg.SetupCode = "party" })
	_, err = svc.ClaimSetup(context.Background(), "party", "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode, "a short code can be guessed")
	codeIn(t, log)
}

// Home servers are opened over http://. ALLOW_HTTP makes sign-in work there and
// keeps the Secure flag for pages opened over https://.
func TestSignInOverHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, origin string
		allow        bool
		status       int
		secure       bool
	}{
		{"http is refused by default", "http://umbrel.local:4825", false, http.StatusBadRequest, false},
		{"http when allowed", "http://umbrel.local:4825", true, http.StatusOK, false},
		{"https when http is allowed", "https://rsvp.example.com", true, http.StatusOK, true},
		{"no origin", "", true, http.StatusOK, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, log := start(t, NewStore(testutil.NewTestDB(t)), func(cfg *config.Config) {
				cfg.Env, cfg.AllowHTTP = "production", tc.allow
			})
			body, _ := json.Marshal(SetupRequest{Code: codeIn(t, log), Email: "owner@example.com"})
			req := httptest.NewRequest(http.MethodPost, "/setup", bytes.NewReader(body))
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rr := httptest.NewRecorder()
			NewHandler(svc, svc.cfg, zerolog.Nop()).Routes().ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusOK {
				assert.Equal(t, tc.secure, rr.Result().Cookies()[0].Secure)
			}
			assert.Equal(t, tc.status != http.StatusOK, svc.SetupOpen(), "a refusal must not use up the code")
		})
	}
}
