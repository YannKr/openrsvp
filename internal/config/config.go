package config

import (
	"crypto/tls"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	// Server
	Port string
	Env  string

	// Database
	DBDriver string
	DBDSN    string

	// Auth
	MagicLinkExpiry time.Duration
	SessionExpiry   time.Duration
	BaseURL         string
	// AllowHTTP lets people sign in on a page opened over plain http://, for a
	// server on a home network. See RelaxedHost.
	AllowHTTP bool
	// SetupCode replaces the random code that signs in the owner of a new
	// instance. App stores that show a generated password set it.
	SetupCode string

	// Notifications
	NotificationEmailProvider string
	NotificationSMSProvider   string
	SMTPHost                  string
	SMTPPort                  int
	SMTPUsername              string
	SMTPPassword              string
	SMTPFrom                  string
	SendGridAPIKey            string
	SendGridFrom              string
	SESRegion                 string
	SESUsername               string
	SESPassword               string
	SESFrom                   string
	TwilioAccountSID          string
	TwilioAuthToken           string
	TwilioFromNumber          string
	VonageAPIKey              string
	VonageAPISecret           string
	VonageFrom                string
	SNSRegion                 string
	SNSAccessKeyID            string
	SNSSecretAccessKey        string

	// Feedback
	FeedbackGitHubToken string
	FeedbackGitHubRepo  string
	FeedbackEmail       string

	// Uploads
	UploadsDir string

	// Data Retention
	DefaultRetentionDays int

	// Security
	TrustedProxies []string // CIDR ranges of trusted reverse proxies
	// TrustedProxyPrefixes holds the parsed form of TrustedProxies. Load
	// rejects a malformed entry, so this field agrees with TrustedProxies.
	TrustedProxyPrefixes []netip.Prefix
	// WebhookSecret authenticates the email provider webhooks. The routes
	// answer 404 while this value is empty, so an instance that does not set
	// it cannot be reached.
	WebhookSecret string

	// Limits
	MaxCoHostsPerEvent int

	// NotificationWorkers is the number of emails and texts sent at once.
	NotificationWorkers int

	// Replies lets guests answer an email in their own words.
	Replies RepliesConfig

	// Email Tracking
	EmailOpenTrackingEnabled  bool
	EmailClickTrackingEnabled bool

	// Admin
	AdminEmails []string

	// Instance settings overlaid from the database (first-run setup wizard).
	// These are non-secret values that an operator may set via the UI instead
	// of editing .env. Empty/zero when the wizard has not been run.
	InstanceName    string
	DefaultTimezone string
	AllowSignups    bool
	SupportEmail    string
}

// RepliesConfig says where the answers of guests arrive and what reads them. The
// feature is off while Address is empty.
type RepliesConfig struct {
	// Address is what guests answer to, with {token} where the secret of each
	// guest goes.
	Address      string
	IMAPHost     string
	IMAPPort     int
	IMAPUsername string
	IMAPPassword string
	IMAPFolder   string
	IMAPDelete   bool
	CheckEvery   time.Duration
	KeepDays     int
	// A language model, if ModelProvider is not empty.
	ModelProvider string
	ModelURL      string
	ModelName     string
	ModelKey      string
	// TLS is for tests, which have a certificate of their own.
	TLS *tls.Config
}

// loadReplies reads the settings for answers by email.
func loadReplies() (RepliesConfig, error) {
	c := RepliesConfig{
		Address:       strings.TrimSpace(getEnv("REPLY_ADDRESS", "")),
		IMAPHost:      strings.TrimSpace(getEnv("IMAP_HOST", "")),
		IMAPUsername:  getEnv("IMAP_USERNAME", ""),
		IMAPPassword:  getEnv("IMAP_PASSWORD", ""),
		IMAPFolder:    getEnv("IMAP_FOLDER", "INBOX"),
		IMAPDelete:    getEnv("IMAP_DELETE", "false") == "true",
		ModelProvider: strings.ToLower(strings.TrimSpace(getEnv("REPLY_MODEL_PROVIDER", ""))),
		ModelURL:      strings.TrimSpace(getEnv("REPLY_MODEL_URL", "")),
		ModelName:     strings.TrimSpace(getEnv("REPLY_MODEL_NAME", "")),
		ModelKey:      getEnv("REPLY_MODEL_KEY", ""),
	}
	var err error
	if c.KeepDays, err = strconv.Atoi(getEnv("REPLY_KEEP_DAYS", "14")); err != nil || c.KeepDays < 1 || c.KeepDays > 365 {
		return c, fmt.Errorf("invalid REPLY_KEEP_DAYS: must be a number from 1 to 365")
	}
	if c.Address == "" {
		// Replies that came while it was on are still erased in time.
		return RepliesConfig{KeepDays: c.KeepDays}, nil
	}
	if c.IMAPHost == "" || c.IMAPUsername == "" || c.IMAPPassword == "" {
		return c, fmt.Errorf("REPLY_ADDRESS needs a mailbox: set IMAP_HOST, IMAP_USERNAME and IMAP_PASSWORD")
	}
	if c.IMAPPort, err = strconv.Atoi(getEnv("IMAP_PORT", "993")); err != nil || c.IMAPPort < 1 || c.IMAPPort > 65535 {
		return c, fmt.Errorf("invalid IMAP_PORT: must be 993, or 143 for STARTTLS")
	}
	if c.CheckEvery, err = time.ParseDuration(getEnv("REPLY_CHECK_EVERY", "1m")); err != nil || c.CheckEvery < 10*time.Second || c.CheckEvery > 24*time.Hour {
		return c, fmt.Errorf("invalid REPLY_CHECK_EVERY: must be a time from 10s to 24h, such as 1m")
	}
	return c, nil
}

// Load reads environment variables (optionally from .env) and returns a Config.
func Load() (*Config, error) {
	// Load .env file if it exists; ignore error if missing.
	_ = godotenv.Load()

	port := getEnv("PORT", "8080")
	env := getEnv("ENV", "development")

	dbDriver := getEnv("DB_DRIVER", "sqlite")
	dbDSN := getEnv("DB_DSN", "/data/openrsvp.db")

	if dbDriver != "sqlite" && dbDriver != "postgres" {
		return nil, fmt.Errorf("unsupported DB_DRIVER: %s (must be sqlite or postgres)", dbDriver)
	}

	magicLinkExpiry, err := time.ParseDuration(getEnv("MAGIC_LINK_EXPIRY", "15m"))
	if err != nil {
		return nil, fmt.Errorf("invalid MAGIC_LINK_EXPIRY: %w", err)
	}

	sessionExpiry, err := time.ParseDuration(getEnv("SESSION_EXPIRY", "168h"))
	if err != nil {
		return nil, fmt.Errorf("invalid SESSION_EXPIRY: %w", err)
	}

	// Links are built as BASE_URL + "/path", so a slash at the end would double.
	baseURL := strings.TrimRight(strings.TrimSpace(getEnv("BASE_URL", "http://localhost:8080")), "/")

	smtpPort, err := strconv.Atoi(getEnv("SMTP_PORT", "587"))
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT: %w", err)
	}

	if env != "development" && env != "production" {
		return nil, fmt.Errorf("invalid ENV: %s (must be development or production)", env)
	}

	portInt, err := strconv.Atoi(port)
	if err != nil || portInt < 1 || portInt > 65535 {
		return nil, fmt.Errorf("invalid PORT: %s (must be an integer between 1 and 65535)", port)
	}

	retentionDays, err := strconv.Atoi(getEnv("DEFAULT_RETENTION_DAYS", "30"))
	if err != nil {
		return nil, fmt.Errorf("invalid DEFAULT_RETENTION_DAYS: %w", err)
	}
	if retentionDays <= 0 {
		return nil, fmt.Errorf("invalid DEFAULT_RETENTION_DAYS: %d (must be greater than 0)", retentionDays)
	}

	// Parse TRUSTED_PROXIES (comma-separated CIDR ranges or IPs). A malformed
	// entry stops startup. It used to be accepted and then ignored, which let
	// a typo silently turn off the protection it was written to enable.
	var trustedProxies []string
	var trustedProxyPrefixes []netip.Prefix
	if raw := getEnv("TRUSTED_PROXIES", ""); raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			prefix, err := parseProxyPrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid TRUSTED_PROXIES entry %q: %w", entry, err)
			}
			trustedProxies = append(trustedProxies, entry)
			trustedProxyPrefixes = append(trustedProxyPrefixes, prefix)
		}
	}

	// WEBHOOK_SECRET authenticates the provider webhook routes. A short value
	// is worse than none, because it looks like protection. Require 32
	// characters, which is the length of the token the README tells the
	// operator to generate.
	webhookSecret := getEnv("WEBHOOK_SECRET", "")
	if webhookSecret != "" && len(webhookSecret) < minWebhookSecretLen {
		return nil, fmt.Errorf("invalid WEBHOOK_SECRET: must be at least %d characters", minWebhookSecretLen)
	}

	maxCoHosts, err := strconv.Atoi(getEnv("MAX_COHOSTS_PER_EVENT", "10"))
	if err != nil {
		return nil, fmt.Errorf("invalid MAX_COHOSTS_PER_EVENT: %w", err)
	}
	if maxCoHosts < 1 {
		return nil, fmt.Errorf("invalid MAX_COHOSTS_PER_EVENT: %d (must be at least 1)", maxCoHosts)
	}

	workers, err := strconv.Atoi(getEnv("NOTIFICATION_WORKERS", "5"))
	if err != nil {
		return nil, fmt.Errorf("invalid NOTIFICATION_WORKERS: %w", err)
	}
	if workers < 1 || workers > 100 {
		return nil, fmt.Errorf("invalid NOTIFICATION_WORKERS: %d (must be between 1 and 100)", workers)
	}

	replies, err := loadReplies()
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Port: port,
		Env:  env,

		DBDriver: dbDriver,
		DBDSN:    dbDSN,

		MagicLinkExpiry: magicLinkExpiry,
		SessionExpiry:   sessionExpiry,
		BaseURL:         baseURL,
		AllowHTTP:       getEnv("ALLOW_HTTP", "false") == "true",
		SetupCode:       getEnv("SETUP_CODE", ""),

		NotificationEmailProvider: getEnv("NOTIFICATION_EMAIL_PROVIDER", "smtp"),
		NotificationSMSProvider:   getEnv("NOTIFICATION_SMS_PROVIDER", ""),
		SMTPHost:                  getEnv("SMTP_HOST", "localhost"),
		SMTPPort:                  smtpPort,
		SMTPUsername:              getEnv("SMTP_USERNAME", ""),
		SMTPPassword:              getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:                  getEnv("SMTP_FROM", "noreply@openrsvp.local"),
		SendGridAPIKey:            getEnv("SENDGRID_API_KEY", ""),
		SendGridFrom:              getEnv("SENDGRID_FROM", ""),
		SESRegion:                 getEnv("SES_REGION", ""),
		SESUsername:               getEnv("SES_USERNAME", ""),
		SESPassword:               getEnv("SES_PASSWORD", ""),
		SESFrom:                   getEnv("SES_FROM", ""),
		TwilioAccountSID:          getEnv("TWILIO_ACCOUNT_SID", ""),
		TwilioAuthToken:           getEnv("TWILIO_AUTH_TOKEN", ""),
		TwilioFromNumber:          getEnv("TWILIO_FROM_NUMBER", ""),
		VonageAPIKey:              getEnv("VONAGE_API_KEY", ""),
		VonageAPISecret:           getEnv("VONAGE_API_SECRET", ""),
		VonageFrom:                getEnv("VONAGE_FROM", ""),
		SNSRegion:                 getEnv("SNS_SMS_REGION", ""),
		SNSAccessKeyID:            getEnv("SNS_SMS_ACCESS_KEY_ID", ""),
		SNSSecretAccessKey:        getEnv("SNS_SMS_SECRET_ACCESS_KEY", ""),

		FeedbackGitHubToken: getEnv("FEEDBACK_GITHUB_TOKEN", ""),
		FeedbackGitHubRepo:  getEnv("FEEDBACK_GITHUB_REPO", ""),
		FeedbackEmail:       getEnv("FEEDBACK_EMAIL", ""),

		UploadsDir: getEnv("UPLOADS_DIR", "/data/uploads"),

		DefaultRetentionDays: retentionDays,

		TrustedProxies:       trustedProxies,
		TrustedProxyPrefixes: trustedProxyPrefixes,
		WebhookSecret:        webhookSecret,

		MaxCoHostsPerEvent: maxCoHosts,

		NotificationWorkers: workers,
		Replies:             replies,

		EmailOpenTrackingEnabled:  getEnv("EMAIL_OPEN_TRACKING_ENABLED", "true") == "true",
		EmailClickTrackingEnabled: getEnv("EMAIL_CLICK_TRACKING_ENABLED", "false") == "true",

		// Instance settings: env-provided defaults. The DB (setup wizard) may
		// overlay these at startup via ApplyInstanceOverrides.
		InstanceName:    getEnv("INSTANCE_NAME", "OpenRSVP"),
		DefaultTimezone: getEnv("DEFAULT_TIMEZONE", "UTC"),
		AllowSignups:    getEnv("ALLOW_SIGNUPS", "true") == "true",
		SupportEmail:    getEnv("SUPPORT_EMAIL", ""),
	}

	// Parse ADMIN_EMAILS (comma-separated list of admin email addresses).
	if raw := getEnv("ADMIN_EMAILS", ""); raw != "" {
		for _, email := range strings.Split(raw, ",") {
			email = strings.TrimSpace(strings.ToLower(email))
			if email != "" {
				cfg.AdminEmails = append(cfg.AdminEmails, email)
			}
		}
	}

	return cfg, nil
}

// IsAdminEmail returns true if the given email is in the ADMIN_EMAILS list.
func (c *Config) IsAdminEmail(email string) bool {
	email = strings.ToLower(email)
	for _, ae := range c.AdminEmails {
		if ae == email {
			return true
		}
	}
	return false
}

// ApplyInstanceOverrides overlays non-secret instance settings loaded from the
// database (the first-run setup wizard) on top of the env-derived defaults.
// Only keys present in the map are applied, so partial configuration is safe.
// Secrets (SMTP passwords, API keys, Twilio tokens) are never sourced here —
// they remain env-only. Intended to be called once at startup after the DB is
// available, e.g.:
//
//	overrides, _ := instanceConfigStore.GetAll(ctx)
//	cfg.ApplyInstanceOverrides(overrides)
func (c *Config) ApplyInstanceOverrides(overrides map[string]string) {
	if v, ok := overrides["instance_name"]; ok && v != "" {
		c.InstanceName = v
	}
	if v, ok := overrides["default_timezone"]; ok && v != "" {
		c.DefaultTimezone = v
	}
	if v, ok := overrides["allow_signups"]; ok && v != "" {
		c.AllowSignups = v == "true"
	}
	if v, ok := overrides["support_email"]; ok && v != "" {
		c.SupportEmail = v
	}
}

// IsDevelopment returns true if the environment is development.
// minWebhookSecretLen is the shortest WEBHOOK_SECRET that Load accepts.
const minWebhookSecretLen = 32

// parseProxyPrefix reads one TRUSTED_PROXIES entry. It accepts a CIDR range
// and a bare address. A bare address becomes a single-address range.
func parseProxyPrefix(entry string) (netip.Prefix, error) {
	if strings.Contains(entry, "/") {
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return netip.Prefix{}, err
		}
		return prefix.Masked(), nil
	}
	addr, err := netip.ParseAddr(entry)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

func (c *Config) IsDevelopment() bool {
	return c.Env == "development"
}

// SecureCookies reports whether the session cookie carries the Secure flag for a
// page of the given origin. Browsers drop such a cookie on a page opened over
// plain http://, localhost excepted.
func (c *Config) SecureCookies(origin string) bool {
	if u, err := url.Parse(origin); err == nil && strings.EqualFold(u.Scheme, "http") && c.RelaxedHost(u.Host) {
		return false
	}
	return !c.IsDevelopment()
}

// RelaxedHost reports whether ALLOW_HTTP applies to a host, with or without a
// port. It does not apply to the host of an https:// BASE_URL: that site has
// TLS, and opening it over http:// is a mistake or an attack.
func (c *Config) RelaxedHost(host string) bool {
	if !c.AllowHTTP {
		return false
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil || !strings.EqualFold(base.Scheme, "https") {
		return true
	}
	u, err := url.Parse("//" + host)
	if err != nil || u.Hostname() == "" {
		return false
	}
	name := func(h string) string { return strings.TrimSuffix(strings.ToLower(h), ".") }
	return name(u.Hostname()) != name(base.Hostname())
}

// ValidBaseURL reports whether BASE_URL is an address that a browser can open.
// Without http:// or https:// the links in emails lead nowhere.
func (c *Config) ValidBaseURL() bool {
	u, err := url.Parse(c.BaseURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// InsecureBaseURL reports whether the links in emails lead to a page where the
// browser drops the session cookie, so that nobody stays signed in.
func (c *Config) InsecureBaseURL() bool {
	return c.SecureCookies(c.BaseURL) && IsPlainHTTP(c.BaseURL)
}

// IsPlainHTTP reports whether a URL uses http:// on a host that is not this
// computer. Chrome and Firefox treat http://localhost like https://.
func IsPlainHTTP(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	return err == nil && strings.EqualFold(u.Scheme, "http") && !IsLoopbackHost(u.Hostname())
}

// IsLoopbackHost reports whether a host name or address is this computer.
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

// SMSEnabled returns true if an SMS notification provider is configured.
func (c *Config) SMSEnabled() bool {
	return c.NotificationSMSProvider != ""
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}
