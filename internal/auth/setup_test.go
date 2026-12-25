package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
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
	svc.SetupOpen(context.Background())
	return svc, log
}

func isOpen(svc *Service) bool {
	open, _ := svc.SetupOpen(context.Background())
	return open
}

// signIn opens a sign-in link, like somebody who got one by email.
func signIn(t *testing.T, svc *Service, email string) *AuthResponse {
	t.Helper()
	link, _, err := svc.CreateSignInLink(context.Background(), email)
	require.NoError(t, err)
	resp, err := svc.VerifyMagicLink(context.Background(), link[strings.Index(link, "token=")+6:])
	require.NoError(t, err)
	return resp
}

// makeOlder moves a row to before the setup was opened, like one that was
// restored from a backup.
func makeOlder(t *testing.T, db database.DB, table, id string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), "UPDATE "+table+" SET created_at = '2020-01-01T00:00:00Z' WHERE id = ?", id)
	require.NoError(t, err)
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

	_, err := svc.ClaimSetup(ctx, nil, "00000-00000", "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	_, err = svc.ClaimSetup(ctx, nil, "", "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	_, err = svc.ClaimSetup(ctx, nil, code, "not an address")
	require.ErrorIs(t, err, ErrInvalidEmail)

	resp, err := svc.ClaimSetup(ctx, nil, " "+strings.ToLower(code)+" ", "Owner@Example.com")
	require.NoError(t, err)
	assert.Equal(t, "owner@example.com", resp.Organizer.Email)
	assert.True(t, resp.Organizer.IsAdmin)

	_, err = svc.ClaimSetup(ctx, nil, code, "thief@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)

	// After a restart there is no new code, and the owner is still the admin.
	svc, log = start(t, store, nil)
	assert.False(t, isOpen(svc))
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
	assert.False(t, isOpen(svc))
	assert.Empty(t, log.String())
}

func TestSetupStaysClosedOnExistingInstances(t *testing.T) {
	ctx := context.Background()
	t.Run("with an account", func(t *testing.T) {
		db := testutil.NewTestDB(t)
		store := NewStore(db)
		org, err := store.CreateOrganizer(ctx, "old@example.com")
		require.NoError(t, err)
		svc, log := start(t, store, nil)
		assert.False(t, isOpen(svc))
		assert.Empty(t, log.String())
		_, err = svc.ClaimSetup(ctx, nil, "", "thief@example.com")
		require.ErrorIs(t, err, ErrSetupClosed)

		// It stays closed when the last account is deleted.
		require.NoError(t, svc.DeleteAccount(ctx, org.ID))
		svc, _ = start(t, store, nil)
		assert.False(t, isOpen(svc))
	})
	t.Run("with settings", func(t *testing.T) {
		db := testutil.NewTestDB(t)
		_, err := db.ExecContext(ctx, "INSERT INTO instance_config (key, value, updated_at) VALUES ('configured', 'true', '2026-01-01T00:00:00Z')")
		require.NoError(t, err)
		svc, _ := start(t, NewStore(db), nil)
		assert.False(t, isOpen(svc))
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
	require.True(t, isOpen(svc))
	_, err := svc.ClaimSetup(ctx, nil, old, "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode, "a restart makes the old code useless")
	resp, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	assert.True(t, resp.Organizer.IsAdmin)
}

// With open signups, strangers can sign in to a new instance and use it.
func TestStrangersCannotKeepTheOwnerOut(t *testing.T) {
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	ctx := context.Background()
	svc, _ := start(t, store, nil)
	stranger := signIn(t, svc, "stranger@evil.example")
	assert.False(t, stranger.Organizer.IsAdmin)
	addEvent(t, db, stranger.Organizer.ID)

	svc, log := start(t, store, nil)
	open, inUse := svc.SetupOpen(ctx)
	assert.True(t, open)
	assert.True(t, inUse)

	// The code does not sign in to the account of the stranger, signed in as
	// somebody else or not at all.
	other := signIn(t, svc, "other@example.com")
	for _, current := range []*Organizer{nil, other.Organizer} {
		_, err := svc.ClaimSetup(ctx, current, codeIn(t, log), "stranger@evil.example")
		require.ErrorIs(t, err, ErrAccountExists)
	}
	require.True(t, isOpen(svc), "a refusal must not use up the code")

	owner, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	assert.True(t, owner.Organizer.IsAdmin)
	got, err := svc.ValidateSession(ctx, stranger.Token)
	require.NoError(t, err)
	assert.False(t, got.IsAdmin)
	events, err := store.organizerEventIDs(ctx, stranger.Organizer.ID)
	require.NoError(t, err)
	assert.Len(t, events, 1, "the stranger keeps their data")
}

// The owner may have signed in by email before. The code then promotes that
// account, but only for the person who is signed in to it.
func TestSetupPromotesTheSignedInAccount(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	svc, log := start(t, store, nil)
	first := signIn(t, svc, "owner@example.com")
	require.NoError(t, svc.Logout(ctx, first.Token))
	_, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "owner@example.com")
	require.ErrorIs(t, err, ErrAccountExists, "somebody has used this account, even if nobody is signed in now")

	first = signIn(t, svc, "owner@example.com")
	resp, err := svc.ClaimSetup(ctx, first.Organizer, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	assert.Equal(t, first.Organizer.ID, resp.Organizer.ID)
	got, err := svc.ValidateSession(ctx, first.Token)
	require.NoError(t, err)
	assert.True(t, got.IsAdmin)
}

// Anybody can type the address of the owner into the email form. The link that
// this makes must not lead to the account of the owner.
func TestSetupReplacesAnAccountThatNobodyUsed(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	svc, log := start(t, store, nil)
	link, _, err := svc.CreateSignInLink(ctx, "owner@example.com")
	require.NoError(t, err)
	old, err := store.FindOrganizerByEmail(ctx, "owner@example.com")
	require.NoError(t, err)

	resp, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	assert.NotEqual(t, old.ID, resp.Organizer.ID)
	_, err = svc.VerifyMagicLink(ctx, link[strings.Index(link, "token=")+6:])
	require.ErrorIs(t, err, ErrInvalidToken)
}

func TestAdminFromEnvClosesSetup(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	env := func(cfg *config.Config) { cfg.AdminEmails = []string{"boss@example.com"} }
	svc, log := start(t, store, env)
	signIn(t, svc, "stranger@evil.example")
	require.True(t, isOpen(svc))
	assert.True(t, signIn(t, svc, "boss@example.com").Organizer.IsAdmin)
	_, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "late@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)
	svc, _ = start(t, store, env)
	assert.False(t, isOpen(svc))
}

// Data that is restored into a new instance must not fall to whoever has the
// code of that instance.
func TestRestoredDataClosesSetup(t *testing.T) {
	ctx := context.Background()
	for name, restore := range map[string]func(*testing.T, database.DB, *Store){
		"settings": func(t *testing.T, db database.DB, _ *Store) {
			_, err := db.ExecContext(ctx, "INSERT INTO instance_config (key, value, updated_at) VALUES ('configured', 'true', '2026-01-01T00:00:00Z')")
			require.NoError(t, err)
		},
		"account": func(t *testing.T, db database.DB, store *Store) {
			org, err := store.CreateOrganizer(ctx, "old@example.com")
			require.NoError(t, err)
			makeOlder(t, db, "organizers", org.ID)
		},
		"event": func(t *testing.T, db database.DB, store *Store) {
			org, err := store.CreateOrganizer(ctx, "old@example.com")
			require.NoError(t, err)
			makeOlder(t, db, "events", addEvent(t, db, org.ID))
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := testutil.NewTestDB(t)
			store := NewStore(db)
			svc, log := start(t, store, nil)
			restore(t, db, store)
			// While the server runs.
			_, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "old@example.com")
			require.ErrorIs(t, err, ErrSetupClosed)
			assert.False(t, isOpen(svc))
			// And after a restart.
			svc, log = start(t, store, nil)
			assert.False(t, isOpen(svc))
			assert.Empty(t, log.String())
		})
	}
}

// addEvent stores an event and returns its ID.
func addEvent(t *testing.T, db database.DB, organizerID string) string {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	id := uuid.NewString()
	_, err := db.ExecContext(context.Background(),
		"INSERT INTO events (id, organizer_id, title, event_date, share_token, created_at, updated_at) VALUES (?, ?, 'Party', ?, ?, ?, ?)",
		id, organizerID, now, id, now, now)
	require.NoError(t, err)
	return id
}

func TestSetupCodeExpires(t *testing.T) {
	svc, log := start(t, NewStore(testutil.NewTestDB(t)), nil)
	old := codeIn(t, log)
	svc.setup.expires = time.Now().Add(-time.Second)
	_, err := svc.ClaimSetup(context.Background(), nil, old, "owner@example.com")
	require.ErrorIs(t, err, ErrWrongSetupCode)
	require.NotEqual(t, old, codeIn(t, log), "the log must show a new code")
	_, err = svc.ClaimSetup(context.Background(), nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
}

// Two servers on one database, for example during a rolling deploy, print two
// codes. One can be used, and both servers know the owner afterwards.
func TestSetupWithTwoServers(t *testing.T) {
	store := NewStore(testutil.NewTestDB(t))
	ctx := context.Background()
	a, logA := start(t, store, nil)
	b, logB := start(t, store, nil)
	resp, err := a.ClaimSetup(ctx, nil, codeIn(t, logA), "a@example.com")
	require.NoError(t, err)

	owner, err := b.ValidateSession(ctx, resp.Token)
	require.NoError(t, err)
	assert.True(t, owner.IsAdmin)
	b.setup.checked = time.Time{} // a second later
	assert.False(t, isOpen(b))
	b.setup.open, b.setup.code = true, strings.ReplaceAll(codeIn(t, logB), "-", "") // or at once
	_, err = b.ClaimSetup(ctx, nil, codeIn(t, logB), "b@example.com")
	require.ErrorIs(t, err, ErrSetupClosed)
	org, err := store.FindOrganizerByEmail(ctx, "b@example.com")
	require.NoError(t, err)
	assert.Nil(t, org)
	owner, err = a.ValidateSession(ctx, resp.Token)
	require.NoError(t, err)
	assert.True(t, owner.IsAdmin)
}

func TestSetupHasOneWinner(t *testing.T) {
	svc, log := start(t, NewStore(testutil.NewTestDB(t)), nil)
	code := codeIn(t, log)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if _, err := svc.ClaimSetup(context.Background(), nil, code, fmt.Sprintf("x%d@example.com", i)); err == nil {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 1, winners.Load())
}

// Without knowing the owner, the server must not run, and must not take the
// role away from anybody.
func TestSetupStateCannotBeRead(t *testing.T) {
	db := testutil.NewTestDB(t)
	store := NewStore(db)
	ctx := context.Background()
	svc, log := start(t, store, nil)
	resp, err := svc.ClaimSetup(ctx, nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	isAdmin := func() (admin bool) {
		require.NoError(t, db.QueryRowContext(ctx, "SELECT is_admin FROM organizers").Scan(&admin))
		return admin
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	fresh := NewService(store, testutil.TestConfig(), zerolog.Nop())
	_, err = fresh.LoadSetup(canceled)
	require.Error(t, err)

	_, err = db.ExecContext(ctx, "DELETE FROM instance_config WHERE key = 'owner_id'")
	require.NoError(t, err)
	got, err := fresh.ValidateSession(ctx, resp.Token)
	require.NoError(t, err)
	assert.False(t, got.IsAdmin)
	assert.True(t, isAdmin(), "a missing value must not change the account")

	_, err = db.ExecContext(ctx, "ALTER TABLE instance_config RENAME TO gone")
	require.NoError(t, err)
	_, err = fresh.ValidateSession(ctx, resp.Token)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrSessionNotFound)
	assert.True(t, isAdmin())
}

// Wrong codes make every try slower, but the right one always gets through.
func TestWrongCodesDoNotKeepTheOwnerOut(t *testing.T) {
	assert.Zero(t, setupWait(freeTries-1))
	assert.Positive(t, setupWait(freeTries))
	assert.Equal(t, maxSetupWait, setupWait(1_000_000))

	svc, log := start(t, NewStore(testutil.NewTestDB(t)), nil)
	h := NewHandler(svc, svc.cfg, zerolog.Nop()).Routes(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	})
	try := func(code string) int {
		body, _ := json.Marshal(SetupRequest{Code: code, Email: "owner@example.com"})
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/setup", bytes.NewReader(body)))
		return rr.Code
	}
	for range freeTries + 2 {
		require.Equal(t, http.StatusUnauthorized, try("WRONG-CODE1"))
	}
	began := time.Now()
	require.Equal(t, http.StatusOK, try(codeIn(t, log)))
	assert.GreaterOrEqual(t, time.Since(began), setupWait(freeTries+2))
}

func TestSetupCodeFromTheAppStore(t *testing.T) {
	svc, log := start(t, NewStore(testutil.NewTestDB(t)), func(cfg *config.Config) { cfg.SetupCode = "a3f0-1b2c-99ee-77" })
	assert.Empty(t, log.String(), "the log must not show a code that is shown elsewhere")
	_, err := svc.ClaimSetup(context.Background(), nil, "A3F01B2C99EE77", "owner@example.com")
	require.NoError(t, err)

	// A weak code stops the start, but only while it would work.
	store := NewStore(testutil.NewTestDB(t))
	weak := func() error {
		cfg := testutil.TestConfig()
		cfg.SetupCode = "123456789012"
		_, err := NewService(store, cfg, zerolog.Nop()).LoadSetup(context.Background())
		return err
	}
	require.ErrorContains(t, weak(), "SETUP_CODE is too easy to guess")
	svc, log = start(t, store, nil)
	_, err = svc.ClaimSetup(context.Background(), nil, codeIn(t, log), "owner@example.com")
	require.NoError(t, err)
	require.NoError(t, weak())
}

func TestWeakSetupCodes(t *testing.T) {
	for _, code := range []string{
		"", "party", "aaaaaaaaaaaa", "123456789012", "abcdefghijklmn", "987654321098", "changemechangeme",
		"password1234", "OpenRSVP-Setup-2026", "abc123abc123", "a1b2a1b2a1b2", "qwertyuiop12", "112233112233", "adminadmin123456",
	} {
		assert.NotEmpty(t, weakSetupCode(code), code)
	}
	for _, code := range []string{
		"9f8e7d6c5b4a39281706", "a3f0-1b2c-99ee-77", "K7QMX-2RT9V-PC", "correct horse battery staple",
		"3b1e6c0f5d7a49829b1e6c0f5d7a4982", "tr0ub4dor&3xyzzy",
	} {
		assert.Empty(t, weakSetupCode(code), code)
	}
}

// Home servers are opened over http://. ALLOW_HTTP makes sign-in work there and
// keeps the Secure flag for pages opened over https://.
func TestSignInOverHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, origin string
		allow        bool
		baseURL      string
		viaTLS       bool
		status       int
		secure       bool
	}{
		{"http is refused by default", "http://umbrel.local:4825", false, "", false, http.StatusBadRequest, false},
		{"http when allowed", "http://umbrel.local:4825", true, "", false, http.StatusOK, false},
		{"https when http is allowed", "https://rsvp.example.com", true, "", true, http.StatusOK, true},
		{"no origin", "", true, "", false, http.StatusOK, true},
		{"http beside an https site", "http://192.168.1.10:8825", true, "https://rsvp.example.com", false, http.StatusOK, false},
		{"http on the https site", "http://RSVP.example.com", true, "https://rsvp.example.com", false, http.StatusBadRequest, false},
		{"another port of the https site", "http://rsvp.example.com:8825", true, "https://rsvp.example.com", false, http.StatusBadRequest, false},
		{"https request from an http page", "http://192.168.1.10:8825", true, "", true, http.StatusBadRequest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, log := start(t, NewStore(testutil.NewTestDB(t)), func(cfg *config.Config) {
				cfg.Env, cfg.AllowHTTP = "production", tc.allow
				if tc.baseURL != "" {
					cfg.BaseURL = tc.baseURL
				}
			})
			body, _ := json.Marshal(SetupRequest{Code: codeIn(t, log), Email: "owner@example.com"})
			req := httptest.NewRequest(http.MethodPost, "/setup", bytes.NewReader(body))
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.viaTLS {
				req.Header.Set("X-Forwarded-Proto", "https")
			}
			rr := httptest.NewRecorder()
			NewHandler(svc, svc.cfg, zerolog.Nop()).Routes().ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusOK {
				assert.Equal(t, tc.secure, rr.Result().Cookies()[0].Secure)
			}
			assert.Equal(t, tc.status != http.StatusOK, isOpen(svc), "a refusal must not use up the code")
		})
	}
}
