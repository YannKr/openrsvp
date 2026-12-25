package server

import (
	"strings"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/email"
	"github.com/yannkr/openrsvp/internal/notification/sms"
)

// emailBroken tells the operator what a broken email setup means and what to do.
const emailBroken = "OpenRSVP cannot send email, so sign-in links do not arrive. " +
	"To test the settings, run: openrsvp test-email you@example.com. " +
	"To sign in without email, run: openrsvp signin-link you@example.com"

func buildNotificationRegistry(cfg *config.Config, logger zerolog.Logger) *notification.Registry {
	registry := notification.NewRegistry()

	if provider, err := email.FromConfig(cfg); err != nil {
		logger.Error().Err(err).Msg(emailBroken)
	} else {
		registry.Register(provider)
	}

	switch strings.ToLower(strings.TrimSpace(cfg.NotificationSMSProvider)) {
	case "", "none":
		// Optional, no SMS provider configured.
	case "twilio":
		if cfg.TwilioAccountSID == "" || cfg.TwilioAuthToken == "" || cfg.TwilioFromNumber == "" {
			logger.Warn().Msg("sms provider twilio selected but TWILIO_ACCOUNT_SID/TWILIO_AUTH_TOKEN/TWILIO_FROM_NUMBER is missing")
			break
		}
		registry.Register(sms.NewTwilioProvider(cfg.TwilioAccountSID, cfg.TwilioAuthToken, cfg.TwilioFromNumber))
	case "vonage":
		if cfg.VonageAPIKey == "" || cfg.VonageAPISecret == "" || cfg.VonageFrom == "" {
			logger.Warn().Msg("sms provider vonage selected but VONAGE_API_KEY/VONAGE_API_SECRET/VONAGE_FROM is missing")
			break
		}
		registry.Register(sms.NewVonageProvider(cfg.VonageAPIKey, cfg.VonageAPISecret, cfg.VonageFrom))
	case "sns":
		if cfg.SNSRegion == "" || cfg.SNSAccessKeyID == "" || cfg.SNSSecretAccessKey == "" {
			logger.Warn().Msg("sms provider sns selected but SNS_SMS_REGION/SNS_SMS_ACCESS_KEY_ID/SNS_SMS_SECRET_ACCESS_KEY is missing")
			break
		}
		snsProvider, err := sms.NewSNSProvider(cfg.SNSRegion, cfg.SNSAccessKeyID, cfg.SNSSecretAccessKey)
		if err != nil {
			logger.Warn().Err(err).Msg("failed to initialize sns provider")
			break
		}
		registry.Register(snsProvider)
	default:
		logger.Warn().Str("provider", cfg.NotificationSMSProvider).Msg("unknown sms provider; no sms provider registered")
	}

	return registry
}
