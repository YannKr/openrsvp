package notification

import (
	"context"
	"errors"
)

// Channel represents a notification delivery channel.
type Channel string

const (
	ChannelEmail Channel = "email"
	ChannelSMS   Channel = "sms"
)

// Attachment represents a file to attach to an email.
type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Message represents a notification to be sent.
type Message struct {
	// ID identifies this message for its whole life, across retries. Email
	// providers that let us set a Message-ID build it from this value, so a
	// receiver can recognize a resend of the same message. May be empty.
	ID          string
	To          string       // email address or phone number
	Subject     string       // for email
	Body        string       // HTML for email, plain text for SMS
	Plain       string       // plain text fallback for email
	Attachments []Attachment // file attachments (email only)
	// UnsubscribeURL, when set, is announced in the List-Unsubscribe header.
	UnsubscribeURL string
	// ReplyTo is the address that answers to this email go to. Empty means the
	// sender.
	ReplyTo string
	// InReplyTo is the Message-ID, without angle brackets, of the mail that this
	// one answers.
	InReplyTo string
	// Automatic marks an email that answers another one, so that vacation
	// programs and other servers do not answer it again.
	Automatic bool
}

// PermanentError wraps a send error that a retry cannot fix, such as a mail
// server refusing the recipient address. Every other error is treated as
// temporary and retried.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// IsPermanent reports whether err, or an error it wraps, is a PermanentError.
func IsPermanent(err error) bool {
	var p *PermanentError
	return errors.As(err, &p)
}

// SendResult is returned by a provider after a successful send.
type SendResult struct {
	MessageID string // Provider-assigned message ID for delivery tracking correlation.
}

// Provider is the interface all notification providers must implement.
type Provider interface {
	// Name returns the provider identifier (e.g., "smtp", "sendgrid").
	Name() string
	// Channel returns which channel this provider serves.
	Channel() Channel
	// Send delivers a single notification and returns a result with the provider message ID.
	Send(ctx context.Context, msg *Message) (*SendResult, error)
	// SendBatch delivers multiple notifications. Default implementations can loop.
	SendBatch(ctx context.Context, msgs []*Message) ([]*SendResult, []error)
	// HealthCheck verifies the provider is operational.
	HealthCheck(ctx context.Context) error
}
