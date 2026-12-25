package email

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/yannkr/openrsvp/internal/notification"
)

// Special replies of a scriptedSMTP step.
const (
	replyHang  = "hang"  // never answer
	replyClose = "close" // drop the connection
)

// scriptedSMTP is an SMTP server for one session. Its steps are GREETING, EHLO,
// STARTTLS, AUTH, MAIL, RCPT, DATA, BODY (after the final dot) and QUIT.
type scriptedSMTP struct {
	host, port string
	replies    map[string]string // overrides, by step
	starttls   *tls.Config       // for the STARTTLS step
	stop       chan struct{}
	done       chan struct{}
	commands   []string // read after done
	message    string   // read after done
}

func newScriptedSMTP(t *testing.T, replies map[string]string, implicit, starttls *tls.Config) *scriptedSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &scriptedSMTP{replies: replies, starttls: starttls, stop: make(chan struct{}), done: make(chan struct{})}
	s.host, s.port, _ = net.SplitHostPort(ln.Addr().String())
	go func() {
		defer close(s.done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		if implicit != nil {
			conn = tls.Server(conn, implicit)
		}
		s.serve(conn)
	}()
	t.Cleanup(func() {
		close(s.stop)
		_ = ln.Close()
		<-s.done
	})
	return s
}

func (s *scriptedSMTP) serve(conn net.Conn) {
	reply := func(step, standard string) bool {
		if r, ok := s.replies[step]; ok {
			standard = r
		}
		switch standard {
		case replyHang:
			<-s.stop
			return false
		case replyClose:
			return false
		}
		_, err := conn.Write([]byte(standard + "\r\n"))
		return err == nil
	}

	if !reply("GREETING", "220 test ESMTP") {
		return
	}
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.commands = append(s.commands, line)
		step, _, _ := strings.Cut(line, " ")
		standard := map[string]string{
			"EHLO": "250 test", "STARTTLS": "220 go", "AUTH": "235 ok", "DATA": "354 go", "QUIT": "221 bye",
		}[step]
		if standard == "" {
			standard = "250 ok"
		}
		if !reply(step, standard) {
			return
		}
		switch step {
		case "STARTTLS":
			conn = tls.Server(conn, s.starttls)
			r = bufio.NewReader(conn)
			s.replies["EHLO"] = "250-test\r\n250 AUTH PLAIN"
		case "DATA":
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				s.message += line
			}
			if !reply("BODY", "250 ok") {
				return
			}
		}
	}
}

func (s *scriptedSMTP) got(prefix string) bool {
	<-s.done
	for _, c := range s.commands {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// testTLS returns the server config with a self-signed certificate for
// 127.0.0.1, and the client config that trusts it.
func testTLS(t *testing.T) (server, client *tls.Config) {
	t.Helper()
	srv := httptest.NewTLSServer(nil)
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return &tls.Config{Certificates: srv.TLS.Certificates}, &tls.Config{RootCAs: pool}
}

func testMessage() *notification.Message {
	return &notification.Message{ID: "id-1", To: "to@example.com", Subject: "Subj", Body: "x"}
}

func TestSMTPProvider_Send_Errors(t *testing.T) {
	cases := []struct {
		name      string
		replies   map[string]string
		wantErr   bool
		permanent bool
	}{
		{"accepted", map[string]string{}, false, false},
		{"accepted then quit refused", map[string]string{"QUIT": "554 no"}, false, false},
		{"accepted then connection dropped", map[string]string{"QUIT": replyClose}, false, false},
		{"greeting 5xx", map[string]string{"GREETING": "554 go away"}, true, false},
		{"hello 5xx", map[string]string{"EHLO": "550 no", "HELO": "550 no"}, true, false},
		{"mail 4xx", map[string]string{"MAIL": "451 later"}, true, false},
		{"mail 5xx", map[string]string{"MAIL": "550 bad sender"}, true, false},
		{"mail needs auth", map[string]string{"MAIL": "530 authentication required"}, true, false},
		{"rcpt 4xx", map[string]string{"RCPT": "450 greylisted"}, true, false},
		{"rcpt 5xx", map[string]string{"RCPT": "550 no such user"}, true, true},
		{"unknown user", map[string]string{"RCPT": "550 5.1.1 no such user"}, true, true},
		{"sending limit", map[string]string{"RCPT": "550 5.4.5 daily limit"}, true, false},
		{"relay denied", map[string]string{"RCPT": "554 5.7.1 relay access denied"}, true, false},
		{"sending limit after data", map[string]string{"BODY": "550-5.4.5 daily\r\n550 5.4.5 limit"}, true, false},
		{"data 5xx", map[string]string{"DATA": "554 no"}, true, true},
		{"body 4xx", map[string]string{"BODY": "452 full"}, true, false},
		{"body 5xx", map[string]string{"BODY": "552 too big"}, true, true},
		{"dropped before the reply", map[string]string{"BODY": replyClose}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newScriptedSMTP(t, tc.replies, nil, nil)
			p := NewSMTPProvider(srv.host, srv.port, "", "", "from@example.com")
			res, err := p.Send(context.Background(), testMessage())
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error: %v", err, tc.wantErr)
			}
			if notification.IsPermanent(err) != tc.permanent {
				t.Fatalf("permanent = %v, want %v: %v", !tc.permanent, tc.permanent, err)
			}
			if err == nil && res.MessageID != "id-1@example.com" {
				t.Fatalf("MessageID = %q", res.MessageID)
			}
		})
	}
}

func TestSMTPProvider_Send_SlowServer(t *testing.T) {
	for _, step := range []string{"GREETING", "EHLO", "RCPT", "BODY"} {
		t.Run(step, func(t *testing.T) {
			srv := newScriptedSMTP(t, map[string]string{step: replyHang}, nil, nil)
			p := NewSMTPProvider(srv.host, srv.port, "", "", "from@example.com")
			p.timeout = 100 * time.Millisecond
			_, err := p.Send(context.Background(), testMessage())
			if !errors.Is(err, context.DeadlineExceeded) || notification.IsPermanent(err) {
				t.Fatalf("err = %v, want a temporary deadline error", err)
			}
		})
	}

	t.Run("canceled", func(t *testing.T) {
		srv := newScriptedSMTP(t, map[string]string{"GREETING": replyHang}, nil, nil)
		p := NewSMTPProvider(srv.host, srv.port, "", "", "from@example.com")
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		if _, err := p.Send(ctx, testMessage()); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("silent during the TLS handshake", func(t *testing.T) {
		srv := newScriptedSMTP(t, map[string]string{"GREETING": replyHang}, nil, nil)
		p := NewSMTPProvider(srv.host, srv.port, "", "", "from@example.com")
		p.implicitTLS = true
		p.timeout = 100 * time.Millisecond
		if _, err := p.Send(context.Background(), testMessage()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want a deadline error", err)
		}
	})
}

func TestSMTPProvider_Send_ImplicitTLS(t *testing.T) {
	if !NewSMTPProvider("h", "465", "", "", "f@x").implicitTLS || NewSMTPProvider("h", "587", "", "", "f@x").implicitTLS {
		t.Fatal("only port 465 must use implicit TLS")
	}

	serverTLS, clientTLS := testTLS(t)
	srv := newScriptedSMTP(t, map[string]string{"EHLO": "250-test\r\n250 AUTH PLAIN"}, serverTLS, nil)
	p := NewSMTPProvider(srv.host, srv.port, "user", "pass", "from@example.com")
	p.implicitTLS, p.tlsConfig = true, clientTLS
	if _, err := p.Send(context.Background(), testMessage()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !srv.got("AUTH PLAIN") {
		t.Fatalf("no AUTH in %q", srv.commands)
	}

	// Without the CA, the certificate is refused.
	srv = newScriptedSMTP(t, nil, serverTLS, nil)
	p = NewSMTPProvider(srv.host, srv.port, "", "", "from@example.com")
	p.implicitTLS = true
	if _, err := p.Send(context.Background(), testMessage()); err == nil || notification.IsPermanent(err) {
		t.Fatalf("err = %v, want a temporary certificate error", err)
	}
}

func TestSMTPProvider_Send_StartTLS(t *testing.T) {
	serverTLS, clientTLS := testTLS(t)
	srv := newScriptedSMTP(t, map[string]string{"EHLO": "250-test\r\n250 STARTTLS"}, nil, serverTLS)
	p := NewSMTPProvider(srv.host, srv.port, "user", "pass", "from@example.com")
	p.tlsConfig = clientTLS
	if _, err := p.Send(context.Background(), testMessage()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !srv.got("STARTTLS") || !srv.got("AUTH PLAIN") {
		t.Fatalf("commands = %q", srv.commands)
	}
}

func TestSMTPProvider_Send_Auth(t *testing.T) {
	replies := map[string]string{"EHLO": "250-test\r\n250 AUTH PLAIN", "AUTH": "535 bad password"}
	srv := newScriptedSMTP(t, replies, nil, nil)
	p := NewSMTPProvider(srv.host, srv.port, "user", "pass", "from@example.com")
	if _, err := p.Send(context.Background(), testMessage()); err == nil || notification.IsPermanent(err) {
		t.Fatalf("err = %v, want a temporary auth error", err)
	}

	// "LOCALHOST" reaches the same server, but net/smtp does not count it as
	// local, so it stands for a remote host without TLS.
	srv = newScriptedSMTP(t, replies, nil, nil)
	p = NewSMTPProvider("LOCALHOST", srv.port, "user", "pass", "from@example.com")
	_, err := p.Send(context.Background(), testMessage())
	if err == nil || !strings.Contains(err.Error(), "unencrypted connection") {
		t.Fatalf("err = %v, want a refusal to send credentials", err)
	}
	if srv.got("AUTH") {
		t.Fatalf("credentials sent without TLS: %q", srv.commands)
	}
}

func TestSMTPProvider_Send_Headers(t *testing.T) {
	send := func(id string) (*scriptedSMTP, mail.Header, string) {
		srv := newScriptedSMTP(t, nil, nil, nil)
		p := NewSMTPProvider(srv.host, srv.port, "", "", "Fête <party@example.com>")
		msg := testMessage()
		msg.ID = id
		msg.UnsubscribeURL = "https://example.com/u?t=1"
		res, err := p.Send(context.Background(), msg)
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		<-srv.done
		m, err := mail.ReadMessage(strings.NewReader(srv.message))
		if err != nil {
			t.Fatal(err)
		}
		return srv, m.Header, res.MessageID
	}

	srv, h, id := send("id-1")
	if !srv.got("MAIL FROM:<party@example.com>") {
		t.Fatalf("envelope: %q", srv.commands)
	}
	if got := h.Get("From"); got != "=?utf-8?q?F=C3=AAte?= <party@example.com>" {
		t.Fatalf("From = %q", got)
	}
	if got := h.Get("Message-ID"); got != "<id-1@example.com>" || id != "id-1@example.com" {
		t.Fatalf("Message-ID = %q, result %q", got, id)
	}
	if got := h.Get("List-Unsubscribe"); got != "<https://example.com/u?t=1>" {
		t.Fatalf("List-Unsubscribe = %q", got)
	}
	if d, err := h.Date(); err != nil || time.Since(d).Abs() > time.Minute {
		t.Fatalf("Date = %v, %v", d, err)
	}

	_, _, a := send("")
	_, _, b := send("")
	if a == b || !strings.HasSuffix(a, "@example.com") {
		t.Fatalf("random ids = %q, %q", a, b)
	}
}

func TestSESProvider_Send_ReturnsSESMessageID(t *testing.T) {
	srv := newScriptedSMTP(t, map[string]string{"BODY": "250 Ok 0100018f-abc-000000"}, nil, nil)
	p := NewSESProvider("us-east-1", "", "", "Party <from@example.com>")
	p.smtp.host, p.smtp.port = srv.host, srv.port
	res, err := p.Send(context.Background(), testMessage())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.MessageID != "0100018f-abc-000000" {
		t.Fatalf("MessageID = %q", res.MessageID)
	}
	if !srv.got("MAIL FROM:<from@example.com>") {
		t.Fatalf("envelope: %q", srv.commands)
	}
}
