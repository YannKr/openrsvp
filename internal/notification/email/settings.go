package email

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"

	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/notification"
)

// settings are the email settings in effect, with the names of the environment
// variables they come from, so that a message can name the one to change.
type settings struct {
	provider string

	hostVar, host string
	portVar, port string // portVar is empty if the port cannot be changed
	userVar, user string
	passVar, pass string // the API key for SendGrid
	fromVar, from string
}

func settingsOf(cfg *config.Config) settings {
	s := settings{provider: strings.ToLower(strings.TrimSpace(cfg.NotificationEmailProvider))}
	switch s.provider {
	case "", "smtp":
		s.provider = "smtp"
		s.hostVar, s.host = "SMTP_HOST", cfg.SMTPHost
		s.portVar, s.port = "SMTP_PORT", strconv.Itoa(cfg.SMTPPort)
		s.userVar, s.user = "SMTP_USERNAME", cfg.SMTPUsername
		s.passVar, s.pass = "SMTP_PASSWORD", cfg.SMTPPassword
		s.fromVar, s.from = "SMTP_FROM", cfg.SMTPFrom
	case "sendgrid":
		s.passVar, s.pass = "SENDGRID_API_KEY", cfg.SendGridAPIKey
		s.fromVar, s.from = "SENDGRID_FROM", cfg.SendGridFrom
	case "ses":
		s.hostVar, s.host = "SES_REGION", cfg.SESRegion
		s.port = "587"
		s.userVar, s.user = "SES_USERNAME", cfg.SESUsername
		s.passVar, s.pass = "SES_PASSWORD", cfg.SESPassword
		s.fromVar, s.from = "SES_FROM", cfg.SESFrom
	}
	if s.from == "" && s.fromVar != "" {
		s.fromVar, s.from = "SMTP_FROM", cfg.SMTPFrom
	}
	return s
}

// FromConfig returns the email provider that the settings select. The error
// names the settings that are missing.
func FromConfig(cfg *config.Config) (notification.Provider, error) {
	s := settingsOf(cfg)
	var missing []string
	need := func(name, value string) {
		if value == "" {
			missing = append(missing, name)
		}
	}
	switch s.provider {
	case "smtp":
		need(s.hostVar, s.host)
	case "sendgrid":
		need(s.passVar, s.pass)
		need(s.fromVar, s.from)
	case "ses":
		need(s.hostVar, s.host)
		need(s.userVar, s.user)
		need(s.passVar, s.pass)
		need(s.fromVar, s.from)
	default:
		return nil, fmt.Errorf("NOTIFICATION_EMAIL_PROVIDER is %q, but it must be smtp, sendgrid or ses", cfg.NotificationEmailProvider)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("email provider %s needs a value for %s", s.provider, strings.Join(missing, ", "))
	}

	switch s.provider {
	case "sendgrid":
		return NewSendGridProvider(s.pass, s.from), nil
	case "ses":
		return NewSESProvider(s.host, s.user, s.pass, s.from), nil
	default:
		return NewSMTPProvider(s.host, s.port, s.user, s.pass, s.from), nil
	}
}

// Describe lists the settings in effect, one per line, without the password.
func Describe(cfg *config.Config) string {
	s := settingsOf(cfg)
	var b strings.Builder
	line := func(name, format string, args ...any) {
		fmt.Fprintf(&b, "%-10s"+format+"\n", append([]any{name + ":"}, args...)...)
	}
	line("Provider", "%s", s.provider)
	switch s.provider {
	case "smtp":
		line("Server", "%s, port %s (SMTP_HOST, SMTP_PORT)", s.host, s.port)
	case "ses":
		line("Region", "%s (SES_REGION)", s.host)
	}
	if s.userVar != "" {
		switch {
		case s.user != "" && s.pass != "":
			line("Login", "%s, with a password (%s, %s)", s.user, s.userVar, s.passVar)
		case s.user != "":
			line("Login", "none, because %s is empty", s.passVar)
		case s.pass != "":
			line("Login", "none, because %s is empty", s.userVar)
		default:
			line("Login", "none (%s and %s are empty)", s.userVar, s.passVar)
		}
	}
	line("Sender", "%s (%s)", s.from, s.fromVar)
	return b.String()
}

// Explain says in plain words why sending failed and which setting to look at.
func Explain(cfg *config.Config, err error) string {
	s := settingsOf(cfg)
	if _, cfgErr := FromConfig(cfg); cfgErr != nil {
		return upperFirst(cfgErr.Error()) + "."
	}
	if _, parseErr := mail.ParseAddress(s.from); parseErr != nil {
		return fmt.Sprintf("%s is %q, which is not an email address. Write it as party@example.com or as Party <party@example.com>.", s.fromVar, s.from)
	}
	if s.provider == "sendgrid" {
		return s.explainSendGrid(err)
	}
	return s.explainSMTP(err)
}

func (s settings) explainSendGrid(err error) string {
	if !strings.HasPrefix(s.pass, "SG.") {
		return "SENDGRID_API_KEY is not a SendGrid API key. These start with \"SG.\". Copy the whole key."
	}
	var api *sendGridError
	if !errors.As(err, &api) {
		return "OpenRSVP could not reach api.sendgrid.com. Check the internet connection and the DNS of this server."
	}
	switch api.status {
	case http.StatusUnauthorized:
		return "SendGrid refused the API key. Check SENDGRID_API_KEY, or make a new key in SendGrid."
	case http.StatusForbidden:
		return fmt.Sprintf("SendGrid does not allow this. Either the key in SENDGRID_API_KEY lacks the permission \"Mail Send\", or the sender %s (%s) is not verified in SendGrid.", s.from, s.fromVar)
	case http.StatusTooManyRequests:
		return "SendGrid refused because too much was sent. Wait, or check the limits of your SendGrid plan."
	}
	return "SendGrid refused the message. Its answer is in the technical detail."
}

func (s settings) explainSMTP(err error) string {
	server := s.host + " on port " + s.port
	hostHint, portHint := "Check "+s.hostVar, "Check "+s.hostVar
	if s.provider == "ses" {
		server = "Amazon SES in " + s.host
	}
	if s.portVar != "" {
		portHint += " and " + s.portVar
	}

	step := smtpStep("")
	var at *stepError
	if errors.As(err, &at) {
		step = at.step
	}
	var netErr net.Error
	timeout := errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()

	// TLS problems show up in the greeting (port 465) or in STARTTLS.
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		var name x509.HostnameError
		if errors.As(err, &name) {
			return fmt.Sprintf("The TLS certificate of the mail server is for another name than %s. Set %s to the name in the certificate.", s.host, s.hostVar)
		}
		return fmt.Sprintf("The TLS certificate of %s is not valid: it is expired, self-signed or from an unknown issuer. Fix the certificate on the mail server.", s.host)
	}
	var notTLS tls.RecordHeaderError
	if errors.As(err, &notTLS) {
		return fmt.Sprintf("%s does not use TLS from the start of the connection, but port 465 needs that. Try SMTP_PORT=587.", s.host)
	}

	reply := 0
	var answer *textproto.Error
	if errors.As(err, &answer) {
		reply = answer.Code
	}

	switch step {
	case "":
		return s.explainConnect(err, server, hostHint, portHint, timeout)
	case stepGreeting, stepHello:
		switch {
		case timeout && s.portVar != "" && s.port != "465":
			return fmt.Sprintf("%s accepted the connection but said nothing. The port probably expects TLS from the start: try SMTP_PORT=465. Otherwise check that this is the port of a mail server.", server)
		case reply != 0:
			return fmt.Sprintf("%s refused to talk to this server. It may block the address of this server. Its answer is in the technical detail.", server)
		}
		return fmt.Sprintf("%s did not answer like a mail server. %s.", server, portHint)
	case stepStartTLS:
		return fmt.Sprintf("%s offered TLS, but it could not be turned on.", server)
	case stepAuth:
		switch {
		case errors.Is(err, errNoAuth):
			return fmt.Sprintf("%s does not let anyone sign in on this connection. Most mail servers do that on port 587 or 465. If yours needs no login, leave %s and %s empty.", server, s.userVar, s.passVar)
		case strings.Contains(err.Error(), "unencrypted connection"):
			return fmt.Sprintf("%s offers no TLS, so OpenRSVP did not send the password. Use a port with TLS: 587 or 465.", server)
		case reply >= 500:
			return fmt.Sprintf("%s refused the user name or the password. Check %s and %s. Some providers, such as Gmail, need an app password instead of your normal password.", server, s.userVar, s.passVar)
		}
		return fmt.Sprintf("Signing in to %s failed. Try again later. If it keeps failing, check %s and %s.", server, s.userVar, s.passVar)
	}

	// From here on the server talks about the sender, the recipient or the
	// message. Without a login, that is the first thing to fix.
	if timeout || reply == 0 {
		return fmt.Sprintf("%s stopped answering while the message was sent. Try again.", server)
	}
	if reply < 500 {
		return fmt.Sprintf("%s refused the message for now. Try again later. Its answer is in the technical detail.", server)
	}
	if s.user == "" || s.pass == "" {
		if step != stepMessage || reply == 530 {
			return fmt.Sprintf("%s refused the message, and OpenRSVP did not sign in. Most mail servers want a login: set %s and %s. If yours needs none, check the sender %s (%s).", server, s.userVar, s.passVar, s.from, s.fromVar)
		}
	}
	switch step {
	case stepSender:
		return fmt.Sprintf("%s refused the sender %s. Set %s to an address that your account may send from.", server, s.from, s.fromVar)
	case stepRecipient:
		return fmt.Sprintf("%s refused the recipient. Check that address. If it is right, check that your account may send from %s (%s).", server, s.from, s.fromVar)
	}
	return fmt.Sprintf("%s refused the message. The usual reason is a sender that is not allowed: check that your account may send from %s (%s).", server, s.from, s.fromVar)
}

// explainConnect explains a connection that could not be opened.
func (s settings) explainConnect(err error, server, hostHint, portHint string, timeout bool) string {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return fmt.Sprintf("There is no server with the name %s. %s for a typo.", dns.Name, hostHint)
	case errors.As(err, &dns):
		return fmt.Sprintf("The name %s could not be looked up. Check the DNS of this server.", dns.Name)
	case timeout:
		return fmt.Sprintf("%s did not answer. A firewall may block the port, and many hosting providers block outgoing mail. %s.", server, portHint)
	case config.IsLoopbackHost(s.host):
		return fmt.Sprintf("Nothing answers at %s. Inside a container, that name means the container itself and not your computer. Set %s to the name of your mail server.", server, s.hostVar)
	}
	return fmt.Sprintf("Nothing accepts mail at %s. %s.", server, portHint)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
