package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/question"
	"github.com/yannkr/openrsvp/internal/reply"
	"github.com/yannkr/openrsvp/internal/rsvp"
	"github.com/yannkr/openrsvp/internal/suppression"
)

// replyParts are the layers that answers by email need.
type replyParts struct {
	db          database.DB
	events      *event.Service
	rsvps       *rsvp.Service
	questions   *question.Service
	notify      *notification.Service
	organizers  *auth.Store
	suppression *suppression.Service
}

// newReplies wires up the answers by email. The mailbox is nil while the owner has
// not set one up, and then nothing about the emails or the events changes; the
// service only shows and erases what came before. A wrong setting is an error that
// stops the server: a mailbox that nobody reads would lose answers without a word.
func newReplies(cfg *config.Config, p replyParts, logger zerolog.Logger) (*reply.Service, *reply.Mailbox, error) {
	c := cfg.Replies
	opts := reply.Options{
		BaseURL:  cfg.BaseURL,
		KeepDays: max(c.KeepDays, 1),
		HostEmail: func(ctx context.Context, organizerID string) (string, error) {
			organizer, err := p.organizers.FindOrganizerByID(ctx, organizerID)
			if err != nil || organizer == nil {
				return "", err
			}
			return organizer.Email, nil
		},
		Suppressed: p.suppression.IsSuppressed,
	}
	store := reply.NewStore(p.db)
	var err error
	if c.Address != "" {
		err = receive(c, p.notify, &opts)
	}
	service := reply.NewService(store, p.events, p.rsvps, p.questions, p.notify, opts, logger)
	if c.Address == "" || err != nil {
		return service, nil, err
	}
	p.events.SetRepliesEnabled(true)
	p.notify.SetReplyAddress(service.AddressFor)
	return service, reply.NewMailbox(mailboxConfig(c), store, service, logger), nil
}

// receive checks the settings that receiving answers needs, and adds them to opts.
func receive(c config.RepliesConfig, notify *notification.Service, opts *reply.Options) error {
	address, err := reply.ParseAddress(c.Address)
	if err != nil {
		return fmt.Errorf("invalid REPLY_ADDRESS: %w", err)
	}
	if !notify.Has(notification.ChannelEmail) {
		return errors.New("REPLY_ADDRESS is set, but the server cannot send email")
	}
	if c.ModelProvider != "" {
		if opts.Model, err = reply.NewModel(c.ModelProvider, c.ModelURL, c.ModelName, c.ModelKey); err != nil {
			return fmt.Errorf("invalid REPLY_MODEL settings: %w", err)
		}
	}
	opts.Address = address
	return nil
}

func mailboxConfig(c config.RepliesConfig) reply.MailboxConfig {
	return reply.MailboxConfig{
		Host: c.IMAPHost, Port: c.IMAPPort, Username: c.IMAPUsername, Password: c.IMAPPassword,
		Folder: c.IMAPFolder, Delete: c.IMAPDelete, Every: c.CheckEvery, TLS: c.TLS,
	}
}

// CheckMailbox signs in to the mailbox for answers by email and changes nothing.
func CheckMailbox(ctx context.Context, cfg *config.Config) error {
	return reply.NewMailbox(mailboxConfig(cfg.Replies), nil, nil, zerolog.Nop()).Check(ctx)
}
