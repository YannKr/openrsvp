package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadNotificationProviderEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("ENV", "development")
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_DSN", "openrsvp.db")
	t.Setenv("NOTIFICATION_EMAIL_PROVIDER", "sendgrid")
	t.Setenv("SENDGRID_API_KEY", "SG.test")
	t.Setenv("SENDGRID_FROM", "sendgrid@example.com")
	t.Setenv("NOTIFICATION_SMS_PROVIDER", "twilio")
	t.Setenv("TWILIO_ACCOUNT_SID", "AC123")
	t.Setenv("TWILIO_AUTH_TOKEN", "token")
	t.Setenv("TWILIO_FROM_NUMBER", "+15551234567")

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, "sendgrid", cfg.NotificationEmailProvider)
	assert.Equal(t, "SG.test", cfg.SendGridAPIKey)
	assert.Equal(t, "sendgrid@example.com", cfg.SendGridFrom)
	assert.Equal(t, "twilio", cfg.NotificationSMSProvider)
	assert.Equal(t, "AC123", cfg.TwilioAccountSID)
	assert.Equal(t, "token", cfg.TwilioAuthToken)
	assert.Equal(t, "+15551234567", cfg.TwilioFromNumber)
}

func TestLoadSESEnv(t *testing.T) {
	t.Setenv("PORT", "8080")
	t.Setenv("ENV", "production")
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_DSN", "openrsvp.db")
	t.Setenv("NOTIFICATION_EMAIL_PROVIDER", "ses")
	t.Setenv("SES_REGION", "us-east-1")
	t.Setenv("SES_USERNAME", "ses-user")
	t.Setenv("SES_PASSWORD", "ses-pass")
	t.Setenv("SES_FROM", "ses@example.com")

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, "ses", cfg.NotificationEmailProvider)
	assert.Equal(t, "us-east-1", cfg.SESRegion)
	assert.Equal(t, "ses-user", cfg.SESUsername)
	assert.Equal(t, "ses-pass", cfg.SESPassword)
	assert.Equal(t, "ses@example.com", cfg.SESFrom)
}

// baseEnv sets the values Load needs so a test can vary one setting.
func baseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PORT", "8080")
	t.Setenv("ENV", "production")
	t.Setenv("DB_DRIVER", "sqlite")
	t.Setenv("DB_DSN", "openrsvp.db")
}

func TestLoadRejectsShortWebhookSecret(t *testing.T) {
	baseEnv(t)
	t.Setenv("WEBHOOK_SECRET", "tooshort")

	_, err := Load()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "WEBHOOK_SECRET")
}

func TestLoadAcceptsWebhookSecretAtMinimumLength(t *testing.T) {
	baseEnv(t)
	secret := strings.Repeat("a", 32)
	t.Setenv("WEBHOOK_SECRET", secret)

	cfg, err := Load()

	require.NoError(t, err)
	assert.Equal(t, secret, cfg.WebhookSecret)
}

func TestLoadAllowsEmptyWebhookSecret(t *testing.T) {
	baseEnv(t)
	t.Setenv("WEBHOOK_SECRET", "")

	cfg, err := Load()

	require.NoError(t, err)
	assert.Empty(t, cfg.WebhookSecret)
}

func TestLoadRejectsMalformedTrustedProxies(t *testing.T) {
	tests := []string{
		"10.0.0.0/8,not-an-address",
		"10.0.0.0/99",
		"banana",
	}

	for _, raw := range tests {
		t.Run(raw, func(t *testing.T) {
			baseEnv(t)
			t.Setenv("TRUSTED_PROXIES", raw)

			_, err := Load()

			require.Error(t, err)
			assert.Contains(t, err.Error(), "TRUSTED_PROXIES")
		})
	}
}

func TestLoadParsesTrustedProxies(t *testing.T) {
	baseEnv(t)
	// A bare address must become a single-address range.
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8, 192.168.1.5 ,2001:db8::/32")

	cfg, err := Load()

	require.NoError(t, err)
	require.Len(t, cfg.TrustedProxyPrefixes, 3)
	assert.Equal(t, "10.0.0.0/8", cfg.TrustedProxyPrefixes[0].String())
	assert.Equal(t, "192.168.1.5/32", cfg.TrustedProxyPrefixes[1].String())
	assert.Equal(t, "2001:db8::/32", cfg.TrustedProxyPrefixes[2].String())
}

func TestInsecureBaseURL(t *testing.T) {
	for _, tc := range []struct {
		env, url string
		want     bool
	}{
		{"production", "http://rsvp.example.com", true},
		{"production", "HTTP://192.168.1.5:8080", true},
		{"production", "https://rsvp.example.com", false},
		{"production", "http://localhost:8080", false},
		{"production", "http://127.0.0.1:8080", false},
		{"production", "http://[::1]:8080", false},
		{"production", "http://localhost.example.com", true},
		{"development", "http://rsvp.example.com", false},
	} {
		assert.Equal(t, tc.want, (&Config{Env: tc.env, BaseURL: tc.url}).InsecureBaseURL(), "%s %s", tc.env, tc.url)
	}
}

func TestBaseURL(t *testing.T) {
	baseEnv(t)
	for raw, want := range map[string]struct {
		url   string
		valid bool
	}{
		"https://rsvp.example.com/":  {"https://rsvp.example.com", true},
		"http://192.168.1.5:8080":    {"http://192.168.1.5:8080", true},
		"rsvp.example.com":           {"rsvp.example.com", false},
		"rsvp.example.com:8080":      {"rsvp.example.com:8080", false},
		"https://example.com/party/": {"https://example.com/party", true},
	} {
		t.Setenv("BASE_URL", raw)
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, want.url, cfg.BaseURL)
		assert.Equal(t, want.valid, cfg.ValidBaseURL(), raw)
	}
}

func TestLoadReplies(t *testing.T) {
	t.Setenv("IMAP_HOST", "imap.example.com")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Empty(t, cfg.Replies.IMAPHost, "off without REPLY_ADDRESS")

	t.Setenv("REPLY_ADDRESS", "party+{token}@example.com")
	_, err = Load()
	require.ErrorContains(t, err, "IMAP_USERNAME", "a mailbox that nobody can read would lose answers")

	t.Setenv("IMAP_USERNAME", "party")
	t.Setenv("IMAP_PASSWORD", "secret")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, RepliesConfig{Address: "party+{token}@example.com", IMAPHost: "imap.example.com", IMAPPort: 993,
		IMAPUsername: "party", IMAPPassword: "secret", IMAPFolder: "INBOX", CheckEvery: time.Minute, KeepDays: 14}, cfg.Replies)

	for name, value := range map[string]string{"IMAP_PORT": "imap", "REPLY_CHECK_EVERY": "1s", "REPLY_KEEP_DAYS": "0"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			_, err := Load()
			assert.ErrorContains(t, err, name)
		})
	}
}
