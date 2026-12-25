package sms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yannkr/openrsvp/internal/notification"
)

// TwilioProvider sends SMS messages via the Twilio REST API using raw HTTP.
type TwilioProvider struct {
	accountSID string
	authToken  string
	fromNumber string
	client     *http.Client
	baseURL    string
}

// twilioDefaultBaseURL is the production Twilio REST API base.
const twilioDefaultBaseURL = "https://api.twilio.com"

// NewTwilioProvider creates a new TwilioProvider with the given Twilio
// Account SID, Auth Token, and sender phone number.
func NewTwilioProvider(accountSID, authToken, fromNumber string) *TwilioProvider {
	return &TwilioProvider{
		accountSID: accountSID,
		authToken:  authToken,
		fromNumber: fromNumber,
		client:     &http.Client{Timeout: 30 * time.Second},
		baseURL:    twilioDefaultBaseURL,
	}
}

// Name returns the provider identifier.
func (p *TwilioProvider) Name() string {
	return "twilio"
}

// Channel returns which channel this provider serves.
func (p *TwilioProvider) Channel() notification.Channel {
	return notification.ChannelSMS
}

// Send delivers a single SMS via the Twilio Messages API.
func (p *TwilioProvider) Send(ctx context.Context, msg *notification.Message) (*notification.SendResult, error) {
	apiURL := fmt.Sprintf("%s/2010-04-01/Accounts/%s/Messages.json", p.baseURL, p.accountSID)

	// Build form-encoded body.
	form := url.Values{}
	form.Set("To", msg.To)
	form.Set("From", p.fromNumber)
	form.Set("Body", msg.Body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("twilio create request: %w", err)
	}

	req.SetBasicAuth(p.accountSID, p.authToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("twilio request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		err := fmt.Errorf("twilio api error (status %d): %s", resp.StatusCode, string(respBody))
		var apiErr struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(respBody, &apiErr)
		switch apiErr.Code {
		case 21211, 21214, 21604, 21610, 21612, 21614, // recipient invalid, unreachable or opted out
			21602, 21617: // body empty or too long
			return nil, &notification.PermanentError{Err: err}
		}
		return nil, err
	}

	// Parse response to get message SID.
	var twilioResp struct {
		SID string `json:"sid"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&twilioResp); decodeErr == nil {
		return &notification.SendResult{MessageID: twilioResp.SID}, nil
	}

	return &notification.SendResult{}, nil
}

// SendBatch delivers multiple SMS messages by iterating and sending each
// one individually.
func (p *TwilioProvider) SendBatch(ctx context.Context, msgs []*notification.Message) ([]*notification.SendResult, []error) {
	results := make([]*notification.SendResult, len(msgs))
	errs := make([]error, len(msgs))
	for i, msg := range msgs {
		results[i], errs[i] = p.Send(ctx, msg)
	}
	return results, errs
}

// HealthCheck verifies the Twilio credentials by fetching the account info.
func (p *TwilioProvider) HealthCheck(ctx context.Context) error {
	if p.accountSID == "" || p.authToken == "" {
		return fmt.Errorf("twilio health check: account SID or auth token is empty")
	}

	apiURL := fmt.Sprintf("%s/2010-04-01/Accounts/%s.json", p.baseURL, p.accountSID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("twilio health check create request: %w", err)
	}

	req.SetBasicAuth(p.accountSID, p.authToken)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("twilio health check request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("twilio health check failed (status %d): %s", resp.StatusCode, string(respBody))
	}

	return nil
}
