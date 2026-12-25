package email

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yannkr/openrsvp/internal/config"
)

func smtpConfig(host, port string) *config.Config {
	n, _ := strconv.Atoi(port)
	return &config.Config{SMTPHost: host, SMTPPort: n, SMTPFrom: "from@example.com"}
}

// Each way in which a mail server can fail must name the setting to change.
// HealthCheck and Send share their steps, so the startup check says the same.
func TestExplain_SMTP(t *testing.T) {
	withAuth := map[string]string{"EHLO": "250-test\r\n250 AUTH PLAIN"}
	with := func(extra ...string) map[string]string {
		m := map[string]string{}
		for k, v := range withAuth {
			m[k] = v
		}
		for i := 0; i < len(extra); i += 2 {
			m[extra[i]] = extra[i+1]
		}
		return m
	}
	for _, tc := range []struct {
		name    string
		replies map[string]string
		login   bool
		host    string // instead of the server's address
		want    []string
		noCheck bool // only a real message shows this one
	}{
		{"wrong password", with("AUTH", "535 5.7.8 bad"), true, "", []string{"SMTP_USERNAME", "SMTP_PASSWORD", "app password"}, false},
		{"no login offered", map[string]string{}, true, "", []string{"does not let anyone sign in", "leave SMTP_USERNAME and SMTP_PASSWORD empty"}, false},
		{"no TLS", with(), true, "LOCALHOST", []string{"offers no TLS", "587 or 465"}, false},
		{"sender refused", with("MAIL", "553 5.7.1 not yours"), true, "", []string{"refused the sender from@example.com", "SMTP_FROM"}, false},
		{"login needed", map[string]string{"MAIL": "530 5.7.0 authentication required"}, false, "", []string{"did not sign in", "SMTP_USERNAME", "SMTP_PASSWORD"}, false},
		{"relay denied without login", map[string]string{"RCPT": "554 5.7.1 relay access denied"}, false, "", []string{"did not sign in", "SMTP_USERNAME"}, true},
		{"recipient refused", with("RCPT", "550 5.1.1 no such user"), true, "", []string{"refused the recipient"}, true},
		{"message refused", with("BODY", "554 not verified"), true, "", []string{"refused the message", "SMTP_FROM"}, true},
		{"try later", map[string]string{"RCPT": "450 greylisted"}, false, "", []string{"for now", "later"}, true},
		{"silent server", map[string]string{"GREETING": replyHang}, false, "", []string{"said nothing", "SMTP_PORT=465"}, false},
		{"not a mail server", map[string]string{"GREETING": "HTTP/1.1 400 Bad Request"}, false, "", []string{"did not answer like a mail server", "SMTP_PORT"}, false},
		{"blocked", map[string]string{"GREETING": "554 go away"}, false, "", []string{"refused to talk"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, call := range []string{"send", "check"} {
				if call == "check" && tc.noCheck {
					continue
				}
				srv := newScriptedSMTP(t, tc.replies, nil, nil)
				host := srv.host
				if tc.host != "" {
					host = tc.host
				}
				cfg := smtpConfig(host, srv.port)
				if tc.login {
					cfg.SMTPUsername, cfg.SMTPPassword = "user", "secret-pass"
				}
				provider, err := FromConfig(cfg)
				if err != nil {
					t.Fatal(err)
				}
				p := provider.(*SMTPProvider)
				p.timeout = 300 * time.Millisecond
				if call == "send" {
					_, err = p.Send(context.Background(), testMessage())
				} else {
					err = p.HealthCheck(context.Background())
				}
				if err == nil {
					t.Fatalf("%s: no error", call)
				}
				got := Explain(cfg, err)
				for _, want := range tc.want {
					if !strings.Contains(got, want) {
						t.Errorf("%s: %q does not contain %q (error: %v)", call, got, want, err)
					}
				}
				if strings.Contains(got+err.Error()+Describe(cfg), "secret-pass") {
					t.Error("the password is in the output")
				}
			}
		})
	}
}

func TestExplain_Connection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPort, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()

	send := func(cfg *config.Config, change func(*SMTPProvider)) string {
		t.Helper()
		provider, err := FromConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		p := provider.(*SMTPProvider)
		p.timeout = 5 * time.Second
		if change != nil {
			change(p)
		}
		_, err = p.Send(context.Background(), testMessage())
		if err == nil {
			t.Fatal("no error")
		}
		return Explain(cfg, err)
	}
	expect := func(got string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%q does not contain %q", got, want)
			}
		}
	}

	// The defaults inside a container: the mistake behind most reports.
	expect(send(smtpConfig("localhost", closedPort), nil), "means the container itself", "SMTP_HOST")

	// A plain server on port 465, and a TLS server with an unknown certificate.
	srv := newScriptedSMTP(t, nil, nil, nil)
	expect(send(smtpConfig(srv.host, srv.port), func(p *SMTPProvider) { p.implicitTLS = true }), "SMTP_PORT=587")
	serverTLS, clientTLS := testTLS(t)
	srv = newScriptedSMTP(t, nil, serverTLS, nil)
	expect(send(smtpConfig(srv.host, srv.port), func(p *SMTPProvider) { p.implicitTLS = true }), "certificate", "not valid")
	srv = newScriptedSMTP(t, map[string]string{"EHLO": "250-test\r\n250 STARTTLS"}, nil, serverTLS)
	expect(send(smtpConfig("localhost", srv.port), func(p *SMTPProvider) {
		p.tlsConfig = &tls.Config{RootCAs: clientTLS.RootCAs}
	}), "another name than localhost", "SMTP_HOST")

	// Errors that need a network to happen.
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{Name: "smpt.example.com", IsNotFound: true}, "no server with the name smpt.example.com"},
		{&net.DNSError{Name: "smtp.example.com", IsTemporary: true}, "DNS"},
		{&net.OpError{Op: "dial", Err: context.DeadlineExceeded}, "firewall"},
		{errors.New("connect: no route to host"), "Nothing accepts mail"},
	} {
		expect(Explain(smtpConfig("smtp.example.com", "587"), tc.err), tc.want)
	}

	cfg := smtpConfig("smtp.example.com", "587")
	cfg.SMTPFrom = "OpenRSVP"
	expect(Explain(cfg, errors.New("x")), "SMTP_FROM", "not an email address")
}

func TestExplain_SendGrid(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusUnauthorized: "SENDGRID_API_KEY",
		http.StatusForbidden:    "SENDGRID_FROM",
		http.StatusBadRequest:   "technical detail",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		cfg := &config.Config{NotificationEmailProvider: "sendgrid", SendGridAPIKey: "SG.key", SendGridFrom: "a@example.com"}
		provider, err := FromConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		p := provider.(*SendGridProvider)
		p.baseURL = srv.URL
		_, err = p.Send(context.Background(), testMessage())
		srv.Close()
		if got := Explain(cfg, err); !strings.Contains(got, want) {
			t.Errorf("status %d: %q does not contain %q", status, got, want)
		}
	}
}

func TestFromConfig_NamesMissingSettings(t *testing.T) {
	for _, tc := range []struct {
		cfg  config.Config
		want []string
	}{
		{config.Config{NotificationEmailProvider: "ses", SESRegion: "eu-west-1", SMTPFrom: "a@b"}, []string{"SES_USERNAME", "SES_PASSWORD"}},
		{config.Config{NotificationEmailProvider: "sendgrid", SMTPFrom: "a@b"}, []string{"SENDGRID_API_KEY"}},
		{config.Config{NotificationEmailProvider: "gmail"}, []string{`"gmail"`, "smtp, sendgrid or ses"}},
	} {
		_, err := FromConfig(&tc.cfg)
		if err == nil {
			t.Fatalf("%+v: no error", tc.cfg.NotificationEmailProvider)
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%q does not contain %q", err, want)
			}
		}
	}
}
