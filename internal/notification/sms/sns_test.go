package sms

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sns"

	"github.com/yannkr/openrsvp/internal/notification"
)

func TestSNSProvider_ConstructAndIdentity(t *testing.T) {
	p, err := NewSNSProvider("us-east-1", "AKIAEXAMPLE", "secretexample")
	if err != nil {
		t.Fatalf("NewSNSProvider: %v", err)
	}
	if p.Name() != "sns" {
		t.Fatalf("Name = %q", p.Name())
	}
	if p.Channel() != notification.ChannelSMS {
		t.Fatalf("Channel = %q", p.Channel())
	}
	if p.snsClient == nil {
		t.Fatal("snsClient should be initialized")
	}
}

func TestSNSProvider_Send_PermanentErrors(t *testing.T) {
	cases := []struct {
		code      string
		status    int
		permanent bool
	}{
		{"InvalidParameter", 400, true},
		{"OptedOut", 400, true},
		{"AuthorizationError", 403, false},
		{"Throttled", 429, false},
		{"InternalError", 500, false},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/xml")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("<ErrorResponse><Error><Code>" + tc.code + "</Code><Message>m</Message></Error></ErrorResponse>"))
		}))
		p := &SNSProvider{snsClient: sns.New(sns.Options{
			Region:       "us-east-1",
			BaseEndpoint: aws.String(srv.URL),
			Credentials:  credentials.NewStaticCredentialsProvider("AKIAEXAMPLE", "secretexample", ""),
			Retryer:      aws.NopRetryer{},
		})}
		_, err := p.Send(context.Background(), &notification.Message{To: "+1", Body: "x"})
		srv.Close()
		if err == nil || notification.IsPermanent(err) != tc.permanent {
			t.Errorf("%s: err = %v, want permanent = %v", tc.code, err, tc.permanent)
		}
	}
}
