package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/calendar"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/templates"
)

// ReminderJob polls for due reminders and sends notifications to the
// appropriate attendees.
type ReminderJob struct {
	store        *ReminderStore
	db           database.DB
	notifService *notification.Service
	baseURL      string
	logger       zerolog.Logger
	signUps      SignUpsFunc
}

// SignUpsFunc returns what each guest of an event signed up for, by guest ID.
type SignUpsFunc func(ctx context.Context, eventID string) (map[string][]string, error)

// NewReminderJob creates a new ReminderJob.
func NewReminderJob(store *ReminderStore, db database.DB, notifService *notification.Service, baseURL string, logger zerolog.Logger) *ReminderJob {
	return &ReminderJob{
		store:        store,
		db:           db,
		notifService: notifService,
		baseURL:      baseURL,
		logger:       logger,
	}
}

// SetSignUps registers the function that reads the sign-up lists.
func (j *ReminderJob) SetSignUps(fn SignUpsFunc) { j.signUps = fn }

// Name returns the job identifier.
func (j *ReminderJob) Name() string {
	return "reminder"
}

// Interval returns how often this job runs.
func (j *ReminderJob) Interval() time.Duration {
	return 30 * time.Second
}

// Run executes one iteration of the reminder job: it finds the due reminders
// and queues their messages.
func (j *ReminderJob) Run(ctx context.Context) error {
	due, err := j.store.FindDue(ctx)
	if err != nil {
		return fmt.Errorf("find due reminders: %w", err)
	}

	if len(due) == 0 {
		return nil
	}

	j.logger.Info().Int("count", len(due)).Msg("found due reminders")

	for _, reminder := range due {
		if err := j.processReminder(ctx, reminder); err != nil {
			j.logger.Error().
				Err(err).
				Str("reminder_id", reminder.ID).
				Str("event_id", reminder.EventID).
				Msg("failed to process reminder")
		}
	}

	return nil
}

// processReminder queues a reminder for every attendee in its target group and
// marks it as sent, both in one transaction. The outbox delivers it from there.
func (j *ReminderJob) processReminder(ctx context.Context, reminder *Reminder) error {
	ev, err := j.lookupEvent(ctx, reminder.EventID)
	if err != nil {
		return fmt.Errorf("lookup event for reminder: %w", err)
	}

	// The server may have been down when the reminder was due. "In 3 days!" is
	// of no use once the event is over.
	var deadline time.Time
	if reminder.RemindAt.Before(ev.eventDate) {
		deadline = ev.eventDate
		if time.Now().After(deadline) {
			_, err := j.store.Complete(ctx, reminder.ID, "cancelled", nil)
			return err
		}
	}

	attendees, err := j.findTargetAttendees(ctx, reminder.EventID, reminder.TargetGroup)
	if err != nil {
		return fmt.Errorf("find target attendees: %w", err)
	}

	var signUps map[string][]string
	if j.signUps != nil {
		if signUps, err = j.signUps(ctx, reminder.EventID); err != nil {
			// The reminder is still useful without them.
			j.logger.Error().Err(err).Str("event_id", reminder.EventID).Msg("failed to read the sign-up lists for a reminder")
		}
	}

	var messages []*notification.Outgoing
	for _, attendee := range attendees {
		channel, msg := j.buildMessage(reminder, attendee, ev, signUps[attendee.id])
		if msg == nil {
			continue
		}
		messages = append(messages, &notification.Outgoing{
			Key:        "reminder:" + reminder.ID + ":" + attendee.id,
			Kind:       notification.KindReminder,
			EventID:    reminder.EventID,
			AttendeeID: attendee.id,
			Channel:    channel,
			Message:    msg,
			Deadline:   deadline,
		})
	}

	done, err := j.store.Complete(ctx, reminder.ID, "sent", j.notifService.Queued(messages...))
	if err != nil {
		return err
	}
	if done {
		j.logger.Info().
			Str("reminder_id", reminder.ID).
			Str("target_group", reminder.TargetGroup).
			Int("messages", len(messages)).
			Msg("reminder queued")
	}
	return nil
}

// attendeeTarget holds the minimal info needed to send a notification.
type attendeeTarget struct {
	id        string
	email     *string
	phone     *string
	rsvpToken string
}

// findTargetAttendees queries for attendees matching the reminder's target
// group. The target_group field filters by RSVP status ('all' means everyone).
func (j *ReminderJob) findTargetAttendees(ctx context.Context, eventID, targetGroup string) ([]attendeeTarget, error) {
	var query string
	var args []any

	if targetGroup == "all" {
		query = `SELECT id, email, phone, rsvp_token FROM attendees WHERE event_id = ?`
		args = []any{eventID}
	} else {
		query = `SELECT id, email, phone, rsvp_token FROM attendees WHERE event_id = ? AND rsvp_status = ?`
		args = []any{eventID, targetGroup}
	}

	rows, err := j.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query attendees: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var attendees []attendeeTarget
	for rows.Next() {
		var a attendeeTarget
		var email, phone *string
		if err := rows.Scan(&a.id, &email, &phone, &a.rsvpToken); err != nil {
			return nil, fmt.Errorf("scan attendee: %w", err)
		}
		a.email = email
		a.phone = phone
		attendees = append(attendees, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate attendees: %w", err)
	}

	return attendees, nil
}

// eventInfo holds the minimal event data needed to render reminder emails.
type eventInfo struct {
	id          string
	title       string
	description string
	eventDate   time.Time
	endDate     *time.Time
	location    string
	timezone    string
	shareToken  string
}

// lookupEvent fetches event details needed for rendering the reminder template.
func (j *ReminderJob) lookupEvent(ctx context.Context, eventID string) (*eventInfo, error) {
	var info eventInfo
	var description, timezone *string
	var eventDate string
	var endDate *string
	err := j.db.QueryRowContext(ctx,
		`SELECT id, title, description, event_date, end_date, location, timezone, share_token FROM events WHERE id = ?`,
		eventID,
	).Scan(&info.id, &info.title, &description, &eventDate, &endDate, &info.location, &timezone, &info.shareToken)
	if err != nil {
		return nil, fmt.Errorf("lookup event %s: %w", eventID, err)
	}
	if description != nil {
		info.description = *description
	}
	if timezone != nil {
		info.timezone = *timezone
	}
	// Timestamps are stored as RFC3339 TEXT; parse them like every other
	// scanner in the codebase rather than relying on driver time conversion.
	info.eventDate, err = time.Parse(time.RFC3339, eventDate)
	if err != nil {
		return nil, fmt.Errorf("parse event_date for event %s: %w", eventID, err)
	}
	if endDate != nil && *endDate != "" {
		parsed, perr := time.Parse(time.RFC3339, *endDate)
		if perr != nil {
			return nil, fmt.Errorf("parse end_date for event %s: %w", eventID, perr)
		}
		info.endDate = &parsed
	}
	return &info, nil
}

// buildMessage composes the reminder for a single attendee on their preferred
// channel (email if available, then SMS). It returns nil when there is no way
// to reach them. signUps is what the guest signed up for.
func (j *ReminderJob) buildMessage(reminder *Reminder, attendee attendeeTarget, ev *eventInfo, signUps []string) (notification.Channel, *notification.Message) {
	message := reminder.Message
	if message == "" {
		message = "You have an upcoming event. Don't forget!"
	}

	// Try email first.
	if attendee.email != nil && *attendee.email != "" && j.notifService.Has(notification.ChannelEmail) {
		eventDate := templates.FormatEventDate(ev.eventDate, ev.timezone, "January 2, 2006 at 3:04 PM MST")
		location := ev.location
		if location == "" {
			location = "TBD"
		}
		// Link a known guest to their own RSVP. The public invite page would
		// make them submit a new RSVP, which the duplicate check refuses.
		inviteURL := j.baseURL + "/i/" + ev.shareToken
		if attendee.rsvpToken != "" {
			inviteURL = j.baseURL + "/r/" + attendee.rsvpToken
		}

		htmlBody, plainBody, err := templates.RenderEventReminder(ev.title, eventDate, location, message, inviteURL, signUps...)
		if err != nil {
			j.logger.Error().Err(err).Str("reminder_id", reminder.ID).Msg("failed to render reminder template, falling back to plain text")
			htmlBody = message
			plainBody = message
		}

		msg := &notification.Message{
			To:      *attendee.email,
			Subject: "Event Reminder — " + ev.title,
			Body:    htmlBody,
			Plain:   plainBody,
		}

		// Attach ICS calendar file for attending and maybe attendees,
		// or when the reminder targets all attendees.
		if reminder.TargetGroup == "attending" || reminder.TargetGroup == "maybe" || reminder.TargetGroup == "all" {
			// inviteURL is already the RSVP management URL when the guest has
			// a token.
			calURL := inviteURL
			icsData := calendar.GenerateICS(calendar.EventData{
				ID:          ev.id,
				Title:       ev.title,
				Description: ev.description,
				Location:    ev.location,
				EventDate:   ev.eventDate,
				EndDate:     ev.endDate,
				Timezone:    ev.timezone,
				URL:         calURL,
			})
			msg.Attachments = []notification.Attachment{
				{
					Filename:    "event.ics",
					ContentType: "text/calendar; charset=utf-8; method=PUBLISH",
					Data:        []byte(icsData),
				},
			}
		}

		return notification.ChannelEmail, msg
	}

	// Fall back to SMS if available.
	if attendee.phone != nil && *attendee.phone != "" && j.notifService.Has(notification.ChannelSMS) {
		return notification.ChannelSMS, &notification.Message{
			To:   *attendee.phone,
			Body: message,
		}
	}

	j.logger.Warn().
		Str("attendee_id", attendee.id).
		Msg("attendee has no email or phone for notification")

	return "", nil
}
