package email

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yannkr/openrsvp/internal/notification"
)

func TestSendGridProvider_Send_RequestConstruction(t *testing.T) {
	var (
		gotPath   string
		gotAuth   string
		gotCType  string
		gotMethod string
		gotBody   sendGridRequest
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotCType = r.Header.Get("Content-Type")
		gotMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("X-Message-Id", "msg-123")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	p := NewSendGridProvider("SG.testkey.value", "sender@example.com")
	p.baseURL = srv.URL + "/v3/mail/send"

	res, err := p.Send(context.Background(), &notification.Message{
		To:      "rcpt@example.com",
		Subject: "Party Invite",
		Plain:   "plain version",
		Body:    "<html><body>rich</body></html>",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.MessageID != "msg-123" {
		t.Fatalf("MessageID = %q, want msg-123", res.MessageID)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("method = %q", gotMethod)
	}
	if gotPath != "/v3/mail/send" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer SG.testkey.value" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotCType != "application/json" {
		t.Fatalf("content-type = %q", gotCType)
	}

	// Body assertions.
	if gotBody.From.Email != "sender@example.com" {
		t.Fatalf("from = %q", gotBody.From.Email)
	}
	if gotBody.Subject != "Party Invite" {
		t.Fatalf("subject = %q", gotBody.Subject)
	}
	if len(gotBody.Personalizations) != 1 || len(gotBody.Personalizations[0].To) != 1 ||
		gotBody.Personalizations[0].To[0].Email != "rcpt@example.com" {
		t.Fatalf("personalizations = %+v", gotBody.Personalizations)
	}
	// Both text/plain and text/html content blocks.
	var hasPlain, hasHTML bool
	for _, c := range gotBody.Content {
		if c.Type == "text/plain" && c.Value == "plain version" {
			hasPlain = true
		}
		if c.Type == "text/html" && c.Value == "<html><body>rich</body></html>" {
			hasHTML = true
		}
	}
	if !hasPlain || !hasHTML {
		t.Fatalf("content blocks missing plain/html: %+v", gotBody.Content)
	}
}

func TestSendGridProvider_Send_WithAttachment(t *testing.T) {
	var gotBody sendGridRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	p := NewSendGridProvider("SG.key.value", "s@x.com")
	p.baseURL = srv.URL

	_, err := p.Send(context.Background(), &notification.Message{
		To:   "r@x.com",
		Body: "<p>x</p>",
		Attachments: []notification.Attachment{
			{Filename: "a.ics", ContentType: "text/calendar", Data: []byte("DATA")},
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(gotBody.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(gotBody.Attachments))
	}
	a := gotBody.Attachments[0]
	if a.Filename != "a.ics" || a.Type != "text/calendar" || a.Disposition != "attachment" {
		t.Fatalf("attachment fields wrong: %+v", a)
	}
	if a.Content != "REFUQQ==" { // base64("DATA")
		t.Fatalf("attachment content = %q", a.Content)
	}
}

func TestSendGridProvider_Send_Non2xxError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"message":"bad key"}]}`))
	}))
	defer srv.Close()

	p := NewSendGridProvider("SG.key.value", "s@x.com")
	p.baseURL = srv.URL
	_, err := p.Send(context.Background(), &notification.Message{To: "r@x", Body: "x"})
	if err == nil {
		t.Fatal("expected error on 401")
	}
}

func TestSendGridProvider_Send_PermanentErrors(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	p := NewSendGridProvider("SG.key.value", "s@x.com")
	p.baseURL = srv.URL
	for code, permanent := range map[int]bool{400: true, 401: false, 403: false, 413: true, 429: false, 500: false, 503: false} {
		status = code
		_, err := p.Send(context.Background(), &notification.Message{To: "r@x", Body: "x"})
		if err == nil || notification.IsPermanent(err) != permanent {
			t.Errorf("status %d: err = %v, want permanent = %v", code, err, permanent)
		}
	}
	srv.Close()
	_, err := p.Send(context.Background(), &notification.Message{To: "r@x", Body: "x"})
	if err == nil || notification.IsPermanent(err) {
		t.Errorf("network: err = %v, want a temporary error", err)
	}
}

func TestSendGridProvider_Send_IDSenderAndUnsubscribe(t *testing.T) {
	var got sendGridRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("X-Message-Id", "sg-1")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	p := NewSendGridProvider("SG.key.value", "Party <s@x.com>")
	p.baseURL = srv.URL
	res, err := p.Send(context.Background(), &notification.Message{
		ID: "id-1", To: "r@x", Body: "x", UnsubscribeURL: "https://x.com/u",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.MessageID != "sg-1" {
		t.Fatalf("MessageID = %q, want the id SendGrid assigned", res.MessageID)
	}
	if got.From != (sendGridAddress{Email: "s@x.com", Name: "Party"}) {
		t.Fatalf("from = %+v", got.From)
	}
	if got.CustomArgs["openrsvp_message_id"] != "id-1" || got.Headers["List-Unsubscribe"] != "<https://x.com/u>" {
		t.Fatalf("custom args = %v, headers = %v", got.CustomArgs, got.Headers)
	}
}

func TestSendGridProvider_NameChannel(t *testing.T) {
	p := NewSendGridProvider("SG.key.value", "s@x")
	if p.Name() != "sendgrid" {
		t.Fatalf("Name = %q", p.Name())
	}
	if p.Channel() != notification.ChannelEmail {
		t.Fatalf("Channel = %q", p.Channel())
	}
}

func TestSendGridProvider_HealthCheck(t *testing.T) {
	if err := NewSendGridProvider("", "s@x").HealthCheck(context.Background()); err == nil {
		t.Fatal("empty key should fail")
	}
	if err := NewSendGridProvider("bad", "s@x").HealthCheck(context.Background()); err == nil {
		t.Fatal("non-SG prefix should fail")
	}
	if err := NewSendGridProvider("SG.short", "s@x").HealthCheck(context.Background()); err == nil {
		t.Fatal("short key should fail")
	}

	// SendGrid itself has the last word on a key that looks right.
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer SG.aaaaaaaaaaaaaaaaaaaa" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	p := NewSendGridProvider("SG.aaaaaaaaaaaaaaaaaaaa", "s@x")
	p.scopesURL = srv.URL
	if err := p.HealthCheck(context.Background()); err != nil {
		t.Fatalf("valid key should pass: %v", err)
	}
	status = http.StatusUnauthorized
	if err := p.HealthCheck(context.Background()); err == nil {
		t.Fatal("a key that SendGrid refuses should fail")
	}
}

func TestSendGridProvider_SendBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	p := NewSendGridProvider("SG.key.value", "s@x")
	p.baseURL = srv.URL
	results, errs := p.SendBatch(context.Background(), []*notification.Message{
		{To: "a@x", Body: "1"},
		{To: "b@x", Body: "2"},
	})
	if len(results) != 2 || len(errs) != 2 {
		t.Fatalf("expected 2 results/errs, got %d/%d", len(results), len(errs))
	}
	for i, e := range errs {
		if e != nil {
			t.Fatalf("errs[%d] = %v", i, e)
		}
	}
}

func TestSendGridProvider_Send_ReplyHeaders(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	p := NewSendGridProvider("SG.test", "from@example.com")
	p.baseURL = srv.URL
	if _, err := p.Send(context.Background(), &notification.Message{
		To: "r@x", Body: "x", ReplyTo: "party+abc@example.com", InReplyTo: "a@b", Automatic: true,
	}); err != nil {
		t.Fatal(err)
	}
	headers := fmt.Sprint(got["headers"])
	if want := "map[Auto-Submitted:auto-generated In-Reply-To:<a@b> References:<a@b>]"; headers != want {
		t.Errorf("headers %s, want %s", headers, want)
	}
	if to := fmt.Sprint(got["reply_to"]); to != "map[email:party+abc@example.com]" {
		t.Errorf("reply_to %s", to)
	}
	// As ever without them.
	got = nil
	if _, err := p.Send(context.Background(), &notification.Message{To: "r@x", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if got["headers"] != nil || got["reply_to"] != nil {
		t.Errorf("unexpected headers: %v", got)
	}
}
