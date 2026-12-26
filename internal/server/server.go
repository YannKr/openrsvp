package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/calendar"
	"github.com/yannkr/openrsvp/internal/comment"
	"github.com/yannkr/openrsvp/internal/config"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/feedback"
	"github.com/yannkr/openrsvp/internal/instanceconfig"
	"github.com/yannkr/openrsvp/internal/invite"
	"github.com/yannkr/openrsvp/internal/message"
	"github.com/yannkr/openrsvp/internal/notification"
	"github.com/yannkr/openrsvp/internal/notification/email"
	"github.com/yannkr/openrsvp/internal/notification/templates"
	"github.com/yannkr/openrsvp/internal/preview"
	"github.com/yannkr/openrsvp/internal/question"
	"github.com/yannkr/openrsvp/internal/reply"
	"github.com/yannkr/openrsvp/internal/rsvp"
	"github.com/yannkr/openrsvp/internal/scheduler"
	"github.com/yannkr/openrsvp/internal/seating"
	"github.com/yannkr/openrsvp/internal/security"
	"github.com/yannkr/openrsvp/internal/signup"
	"github.com/yannkr/openrsvp/internal/stats"
	"github.com/yannkr/openrsvp/internal/suppression"
	"github.com/yannkr/openrsvp/internal/webhook"
)

// Server is the main HTTP server for OpenRSVP.
type Server struct {
	cfg                   *config.Config
	db                    database.DB
	logger                zerolog.Logger
	http                  *http.Server
	authHandler           *auth.Handler
	eventHandler          *event.Handler
	seriesHandler         *event.SeriesHandler
	rsvpHandler           *rsvp.Handler
	inviteHandler         *invite.Handler
	messageHandler        *message.Handler
	questionHandler       *question.Handler
	seatingHandler        *seating.Handler
	signupHandler         *signup.Handler
	feedbackHandler       *feedback.Handler
	reminderHandler       *scheduler.Handler
	commentHandler        *comment.Handler
	webhookHandler        *webhook.Handler
	notifHandler          *notification.Handler
	notifService          *notification.Service
	authService           *auth.Service
	setupErr              error                       // stops Start
	checkEmail            func(context.Context) error // nil without an email provider
	statsHandler          *stats.Handler
	suppressionHandler    *suppression.Handler
	instanceConfigHandler *instanceconfig.Handler
	scheduler             *scheduler.Scheduler
	securityMw            *security.Middleware
	uploadsDir            string
	previewHandler        *preview.Handler
	replies               *reply.Service
	replyHandler          *reply.Handler
}

// commentEventStoreAdapter adapts event.Service to comment.EventStore.
type commentEventStoreAdapter struct {
	svc *event.Service
}

func (a *commentEventStoreAdapter) FindByShareToken(ctx context.Context, shareToken string) (*comment.Event, error) {
	ev, err := a.svc.GetByShareToken(ctx, shareToken)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, nil
	}
	return &comment.Event{
		ID:              ev.ID,
		Status:          ev.Status,
		CommentsEnabled: ev.CommentsEnabled,
	}, nil
}

// commentRSVPStoreAdapter adapts rsvp.Store to comment.RSVPStore.
type commentRSVPStoreAdapter struct {
	store *rsvp.Store
}

func (a *commentRSVPStoreAdapter) FindByToken(ctx context.Context, token string) (*comment.Attendee, error) {
	att, err := a.store.FindByRSVPToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if att == nil {
		return nil, nil
	}
	return &comment.Attendee{
		ID:      att.ID,
		EventID: att.EventID,
		Name:    att.Name,
	}, nil
}

// New creates a new Server instance.
func New(cfg *config.Config, db database.DB, logger zerolog.Logger) *Server {
	// Wire up auth layer.
	authStore := auth.NewStore(db)
	authService := auth.NewService(authStore, cfg, logger)
	authHandler := auth.NewHandler(authService, cfg, logger)
	authMiddleware := auth.RequireAuth(authService)

	organizerFromCtx := func(ctx context.Context) (string, bool) {
		org := auth.OrganizerFromContext(ctx)
		if org == nil {
			return "", false
		}
		return org.ID, true
	}

	// Wire up event layer.
	eventStore := event.NewStore(db)
	eventService := event.NewService(eventStore, cfg.DefaultRetentionDays)

	// Wire up co-host store and set it on the event service.
	cohostStore := event.NewCoHostStore(db)
	eventService.SetCoHostStore(cohostStore)

	// Organizer lookup by email for co-host management.
	organizerLookupByEmail := event.OrganizerLookupByEmail(func(ctx context.Context, email string) (string, string, error) {
		org, err := authStore.FindOrganizerByEmail(ctx, email)
		if err != nil {
			return "", "", err
		}
		if org == nil {
			return "", "", nil
		}
		return org.ID, org.Name, nil
	})

	eventHandler := event.NewHandler(
		eventService, authMiddleware, event.OrganizerFromCtx(organizerFromCtx), logger,
		event.WithCoHostStore(cohostStore),
		event.WithOrganizerLookup(organizerLookupByEmail),
		event.WithMaxCoHosts(cfg.MaxCoHostsPerEvent),
	)

	// Wire up event series layer.
	seriesStore := event.NewSeriesStore(db)
	seriesService := event.NewSeriesService(seriesStore, eventStore, eventService, cfg.DefaultRetentionDays, logger)
	seriesHandler := event.NewSeriesHandler(seriesService, authMiddleware, event.OrganizerFromCtx(organizerFromCtx), logger)

	// checkEventOwner verifies that the given organizer can manage the event
	// (either as owner or co-host).
	// Returns nil if the organizer can manage the event; a non-nil error otherwise.
	checkEventOwner := func(ctx context.Context, eventID, organizerID string) error {
		canManage, err := eventService.CanManageEvent(ctx, eventID, organizerID)
		if err != nil {
			return err
		}
		if !canManage {
			return fmt.Errorf("event not found")
		}
		return nil
	}

	// Ensure uploads directory exists.
	uploadsDir := cfg.UploadsDir
	if err := os.MkdirAll(uploadsDir, 0755); err != nil {
		logger.Error().Err(err).Str("dir", uploadsDir).Msg("failed to create uploads directory")
	}

	// Wire up invite layer (before RSVP since RSVP depends on it).
	inviteStore := invite.NewStore(db)
	inviteService := invite.NewService(inviteStore, uploadsDir)
	inviteHandler := invite.NewHandler(inviteService, authMiddleware, invite.OrganizerFromCtx(organizerFromCtx), uploadsDir, invite.EventOwnershipChecker(checkEventOwner), logger)

	// Configure SMS availability on event service.
	eventService.SetSMSEnabled(cfg.SMSEnabled())

	// Wire up RSVP layer.
	rsvpStore := rsvp.NewStore(db)
	rsvpService := rsvp.NewService(rsvpStore, eventService, inviteService, logger)
	rsvpService.SetSMSEnabled(cfg.SMSEnabled())
	rsvpService.SetBaseURL(cfg.BaseURL)
	rsvpHandler := rsvp.NewHandler(rsvpService, authMiddleware, rsvp.OrganizerFromCtx(organizerFromCtx), rsvp.EventOwnershipChecker(checkEventOwner), logger)

	// Wire up question layer.
	questionStore := question.NewStore(db)
	questionService := question.NewService(questionStore)
	questionHandler := question.NewHandler(questionService, authMiddleware, question.OrganizerFromCtx(organizerFromCtx), question.EventOwnershipChecker(checkEventOwner), logger)

	// Wire question validation and listing into the RSVP service.
	rsvpService.SetValidateAnswers(questionService.ValidateAndSaveAnswers)
	rsvpService.SetCheckAnswers(questionService.ValidateAnswers)
	rsvpService.SetCheckPersonAnswers(questionService.CheckPersonAnswers)
	rsvpService.SetListQuestions(func(ctx context.Context, eventID string) (any, error) {
		return questionService.ListByEvent(ctx, eventID)
	})
	rsvpService.SetGetAnswers(func(ctx context.Context, attendeeID string) (any, error) {
		return questionService.GetAnswersForAttendee(ctx, attendeeID)
	})
	rsvpService.SetGetExportQuestions(func(ctx context.Context, eventID string) (*rsvp.ExportQuestionsData, error) {
		questions, err := questionService.ListByEvent(ctx, eventID)
		if err != nil {
			return nil, err
		}
		if len(questions) == 0 {
			return nil, nil
		}
		answersByEvent, err := questionService.GetAnswersByEvent(ctx, eventID)
		if err != nil {
			return nil, err
		}
		data := exportQuestions(questions)
		data.AnswersByAttendee = make(map[string]map[string]string)
		for attendeeID, answers := range answersByEvent {
			if data.AnswersByAttendee[attendeeID] == nil {
				data.AnswersByAttendee[attendeeID] = make(map[string]string)
			}
			for _, a := range answers {
				data.AnswersByAttendee[attendeeID][a.QuestionID] = a.Answer
			}
		}
		return data, nil
	})

	// Wire up seating plan layer.
	seatingService := seating.NewService(db, func(ctx context.Context, eventID string) ([]seating.Guest, []seating.Question, error) {
		return seatingGuests(ctx, rsvpService, eventID)
	})
	seatingHandler := seating.NewHandler(seatingService, authMiddleware, seating.OrganizerFromCtx(organizerFromCtx), seating.EventOwnershipChecker(checkEventOwner), logger)

	// Wire up sign-up lists.
	signupGuest := func(ev *event.Event, a *rsvp.Attendee) *signup.Guest {
		return &signup.Guest{
			ID: a.ID, EventID: ev.ID, ShowNames: ev.ShowGuestList,
			EventEnded: ev.Status != "published" || time.Now().After(lastUseful(ev)),
		}
	}
	signupService := signup.NewService(db, func(ctx context.Context, rsvpToken string) (*signup.Guest, error) {
		a, err := rsvpStore.FindByRSVPToken(ctx, rsvpToken)
		if err != nil {
			return nil, err
		}
		if a == nil {
			return nil, signup.ErrNotFound
		}
		ev, err := eventService.GetByID(ctx, a.EventID)
		if err != nil {
			return nil, err
		}
		return signupGuest(ev, a), nil
	})
	rsvpService.SetSignupLists(func(ctx context.Context, ev *event.Event, a *rsvp.Attendee) (any, error) {
		guest := signupGuest(ev, a)
		if a.RSVPStatus == "declined" || guest.EventEnded {
			return nil, nil
		}
		lists, err := signupService.ForGuest(ctx, guest)
		if err != nil || len(lists) == 0 {
			return nil, err
		}
		return lists, nil
	}, signupService.Has)
	eventStore.SetBeforeUpdate(signupService.FollowEvent)
	signupHandler := signup.NewHandler(signupService, authMiddleware, signup.OrganizerFromCtx(organizerFromCtx), signup.EventOwnershipChecker(checkEventOwner), logger)

	// Wire up comment/guestbook layer.
	commentStore := comment.NewStore(db)
	commentEventAdapter := &commentEventStoreAdapter{svc: eventService}
	commentRSVPAdapter := &commentRSVPStoreAdapter{store: rsvpStore}
	commentService := comment.NewService(commentStore, commentEventAdapter, commentRSVPAdapter)
	commentHandler := comment.NewHandler(commentService, authMiddleware, comment.OrganizerFromCtx(organizerFromCtx), comment.EventOwnershipChecker(checkEventOwner), logger)

	// Wire up webhook layer.
	webhookStore := webhook.NewStore(db)
	webhookService := webhook.NewService(webhookStore, logger, !cfg.IsDevelopment())
	webhookDispatcher := webhook.NewDispatcher(webhookStore, logger)
	webhookHandler := webhook.NewHandler(webhookService, webhookDispatcher, authMiddleware, webhook.OrganizerFromCtx(organizerFromCtx), webhook.EventOwnershipChecker(checkEventOwner), logger)

	// Wire up email suppression / unsubscribe layer (consumed by notification).
	suppressionStore := suppression.NewStore(db)
	suppressionService := suppression.NewService(suppressionStore)
	suppressionHandler := suppression.NewHandler(suppressionService, logger)

	// Wire up notification layer.
	notifRegistry := buildNotificationRegistry(cfg, logger)
	notifService := notification.NewServiceWithOptions(notifRegistry, db, logger, notification.Options{
		BaseURL:             cfg.BaseURL,
		OpenTrackingEnabled: cfg.EmailOpenTrackingEnabled,
		Suppression:         suppressionService,
		Workers:             cfg.NotificationWorkers,
	})

	// Wire up notification tracking layer.
	trackingService := notification.NewTrackingService(db, logger)
	notifHandler := notification.NewHandler(trackingService, notifService, suppressionService, cfg.WebhookSecret, authMiddleware, notification.OrganizerFromCtx(organizerFromCtx), notification.EventOwnershipChecker(checkEventOwner), logger)

	// Warn the operator whose email provider posts delivery events. Without
	// WEBHOOK_SECRET the webhook routes answer 404 for every request.
	if cfg.WebhookSecret == "" && notifRegistry.Has(notification.ChannelEmail) {
		logger.Warn().Msg("WEBHOOK_SECRET is not set: provider delivery webhooks are disabled")
	}

	// Wire email sending into auth service (breaks circular dep via function).
	// Without a provider both functions fail, and the sign-in page says so.
	emailProvider := func() (notification.Provider, error) {
		if provider, err := notifRegistry.Get(notification.ChannelEmail); err == nil {
			return provider, nil
		}
		return email.FromConfig(cfg) // for its error
	}
	authService.SetEmailSender(func(ctx context.Context, to, subject, htmlBody, plainBody string) error {
		provider, err := emailProvider()
		if err != nil {
			return err
		}
		_, err = provider.Send(ctx, &notification.Message{
			To:      to,
			Subject: subject,
			Body:    htmlBody,
			Plain:   plainBody,
		})
		return explained(cfg, err)
	})
	checkEmail := func(ctx context.Context) error {
		provider, err := emailProvider()
		if err != nil {
			return err
		}
		return explained(cfg, provider.HealthCheck(ctx))
	}
	authService.SetEmailCheck(checkEmail)

	if !cfg.ValidBaseURL() {
		logger.Error().Str("base_url", cfg.BaseURL).Msg("links in emails do not work: set BASE_URL to the full address of the site, such as https://rsvp.example.com")
	}
	if cfg.InsecureBaseURL() {
		logger.Error().Str("base_url", cfg.BaseURL).Msg("nobody can stay signed in: BASE_URL starts with http://, and with ENV=production browsers keep the sign-in only over https://. " +
			"Put the site behind a proxy with TLS and set BASE_URL to its https:// address. " +
			"On your own network, ALLOW_HTTP=true lets people sign in without TLS")
	}

	// Guests who lost their RSVP link can ask for it. Asking again within a
	// minute sends it once.
	if notifRegistry.Has(notification.ChannelEmail) {
		rsvpService.SetQueueLookup(func(ctx context.Context, eventID string, a *rsvp.Attendee, subject, htmlBody, plainBody string) error {
			return notifService.Enqueue(ctx, &notification.Outgoing{
				Key:        fmt.Sprintf("lookup:%s:%d", a.ID, time.Now().Unix()/60),
				Kind:       notification.KindLookup,
				EventID:    eventID,
				AttendeeID: a.ID,
				Channel:    notification.ChannelEmail,
				Message:    &notification.Message{To: *a.Email, Subject: subject, Body: htmlBody, Plain: plainBody},
			})
		})
	}

	// Dispatch a webhook for every new RSVP.
	rsvpService.SetOnRSVPCreated(func(_ context.Context, eventID string, attendee *rsvp.Attendee) {
		go webhookDispatcher.Dispatch(context.Background(), eventID, "rsvp.created", map[string]any{
			"attendeeId":   attendee.ID,
			"attendeeName": attendee.Name,
			"rsvpStatus":   attendee.RSVPStatus,
			"eventId":      eventID,
		})
	})

	// Wire RSVP confirmation emails into the RSVP service. A problem with an
	// email must not refuse the RSVP, so it is logged and the RSVP is stored.
	if notifRegistry.Has(notification.ChannelEmail) {
		rsvpService.SetConfirmRSVP(func(ctx context.Context, eventID string, attendee *rsvp.Attendee) (database.TxFunc, error) {
			var emails []*notification.Outgoing
			ev, err := eventService.GetByID(ctx, eventID)
			if err != nil {
				logger.Error().Err(err).Str("event_id", eventID).Msg("rsvp notify: failed to get event")
				return nil, nil
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}

			// Send confirmation email to the attendee.
			if attendee.Email != nil && *attendee.Email != "" {
				modifyURL := cfg.BaseURL + "/r/" + attendee.RSVPToken
				htmlBody, plainBody, err := templates.RenderRSVPConfirmation(ev.Title, eventDate, location, attendee.RSVPStatus, modifyURL)
				if err != nil {
					logger.Error().Err(err).Str("attendee_id", attendee.ID).Msg("rsvp notify: failed to render attendee template")
				} else {
					confirmMsg := &notification.Message{
						To:      *attendee.Email,
						Subject: "RSVP Confirmation — " + ev.Title,
						Body:    htmlBody,
						Plain:   plainBody,
					}

					// Attach ICS calendar file for attending and maybe RSVPs.
					// Use the RSVP management URL so the guest can manage their response.
					if attendee.RSVPStatus == "attending" || attendee.RSVPStatus == "maybe" {
						rsvpURL := cfg.BaseURL + "/r/" + attendee.RSVPToken
						icsData := calendar.GenerateICS(calendar.EventData{
							ID:          ev.ID,
							Title:       ev.Title,
							Description: ev.Description,
							Location:    ev.Location,
							EventDate:   ev.EventDate,
							EndDate:     ev.EndDate,
							Timezone:    ev.Timezone,
							URL:         rsvpURL,
						})
						confirmMsg.Attachments = []notification.Attachment{
							{
								Filename:    "event.ics",
								ContentType: "text/calendar; charset=utf-8; method=PUBLISH",
								Data:        []byte(icsData),
							},
						}
					}

					emails = append(emails, &notification.Outgoing{
						Key:        "confirmation:" + attendee.ID,
						Kind:       notification.KindConfirmation,
						EventID:    eventID,
						AttendeeID: attendee.ID,
						Channel:    notification.ChannelEmail,
						Message:    confirmMsg,
					})
				}
			}

			// Notify the organizer about the new RSVP.
			organizer, err := authStore.FindOrganizerByID(ctx, ev.OrganizerID)
			if err != nil {
				logger.Error().Err(err).Str("organizer_id", ev.OrganizerID).Msg("rsvp notify: failed to get organizer")
				return notifService.Queued(emails...), nil
			}
			if organizer == nil || organizer.Email == "" {
				return notifService.Queued(emails...), nil
			}

			guestEmail := ""
			if attendee.Email != nil {
				guestEmail = *attendee.Email
			}
			guestPhone := ""
			if attendee.Phone != nil {
				guestPhone = *attendee.Phone
			}
			dashboardURL := cfg.BaseURL + "/events/" + eventID

			party := ""
			if attendee.RSVPStatus != "declined" {
				if ev.ChildCountEnabled {
					party = attendee.PartyLabel()
				}
				questions, err := questionService.ListByEvent(ctx, eventID)
				if err != nil {
					// The email is still useful without the answers.
					logger.Error().Err(err).Str("event_id", eventID).Msg("rsvp notify: failed to get questions")
				}
				if others := attendee.OthersLabel(exportQuestions(questions)); others != "" {
					if party == "" {
						party = fmt.Sprintf("%d people", 1+attendee.PlusOnes)
					}
					party += ", with " + others
				}
			}

			htmlBody, plainBody, err := templates.RenderOrganizerRSVPNotification(
				ev.Title, eventDate, attendee.Name, attendee.RSVPStatus,
				guestEmail, guestPhone, attendee.PlusOnes, party, dashboardURL,
			)
			if err != nil {
				logger.Error().Err(err).Str("event_id", eventID).Msg("rsvp notify: failed to render organizer template")
				return notifService.Queued(emails...), nil
			}

			emails = append(emails, &notification.Outgoing{
				Key:        "new-rsvp:" + attendee.ID,
				Kind:       notification.KindOrganizer,
				EventID:    eventID,
				AttendeeID: attendee.ID,
				Channel:    notification.ChannelEmail,
				Message: &notification.Message{
					To:      organizer.Email,
					Subject: "New RSVP — " + attendee.Name + " — " + ev.Title + " (" + templates.FormatEventDate(ev.EventDate, ev.Timezone, "Jan 2") + ")",
					Body:    htmlBody,
					Plain:   plainBody,
				},
			})
			return notifService.Queued(emails...), nil
		})
	}

	// Wire import invitation emails into the RSVP service.
	if notifRegistry.Has(notification.ChannelEmail) {
		rsvpService.SetOnImportInvite(func(ctx context.Context, eventID string, attendee *rsvp.Attendee) (database.TxFunc, error) {
			ev, err := eventService.GetByID(ctx, eventID)
			if err != nil {
				return nil, err
			}

			if attendee.Email == nil || *attendee.Email == "" {
				return nil, nil
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}
			// Link to the guest's own RSVP. The public invite page would make
			// a known guest submit a new RSVP, which the duplicate check refuses.
			inviteURL := cfg.BaseURL + "/r/" + attendee.RSVPToken

			htmlBody, plainBody, err := templates.RenderEventReminder(
				ev.Title, eventDate, location,
				"You've been invited! Click the link below to RSVP.",
				inviteURL,
			)
			if err != nil {
				return nil, err
			}

			return notifService.Queued(&notification.Outgoing{
				Key:        "invitation:" + attendee.ID,
				Kind:       notification.KindInvitation,
				EventID:    eventID,
				AttendeeID: attendee.ID,
				Channel:    notification.ChannelEmail,
				Deadline:   lastUseful(ev),
				Message: &notification.Message{
					To:      *attendee.Email,
					Subject: "You're Invited — " + ev.Title,
					Body:    htmlBody,
					Plain:   plainBody,
				},
			}), nil
		})
	}

	// Wire co-host invitation notifications into the event handler.
	if notifRegistry.Has(notification.ChannelEmail) {
		eventHandler.SetNotifyCoHost(func(ctx context.Context, coHostEmail, eventID, addedByOrganizerID string) {
			ev, err := eventService.GetByID(ctx, eventID)
			if err != nil {
				logger.Error().Err(err).Str("event_id", eventID).Msg("cohost notify: failed to get event")
				return
			}

			organizer, err := authStore.FindOrganizerByID(ctx, addedByOrganizerID)
			if err != nil || organizer == nil {
				logger.Error().Err(err).Str("organizer_id", addedByOrganizerID).Msg("cohost notify: failed to get organizer")
				return
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}
			dashboardURL := cfg.BaseURL + "/events/" + eventID

			htmlBody, plainBody, err := templates.RenderCoHostInvitation(ev.Title, eventDate, location, organizer.Name, dashboardURL)
			if err != nil {
				logger.Error().Err(err).Str("event_id", eventID).Msg("cohost notify: failed to render template")
				return
			}

			if err := notifService.Enqueue(ctx, &notification.Outgoing{
				Key:     "cohost:" + uuid.Must(uuid.NewV7()).String(),
				Kind:    notification.KindOrganizer,
				EventID: eventID,
				Channel: notification.ChannelEmail,
				Message: &notification.Message{
					To:      coHostEmail,
					Subject: "You've been added as a co-host — " + ev.Title,
					Body:    htmlBody,
					Plain:   plainBody,
				},
			}); err != nil {
				logger.Error().Err(err).Str("cohost_email", coHostEmail).Msg("cohost notify: failed to queue email")
			}
		})
	}

	// Wire waitlist promotion notifications into the RSVP service.
	if notifRegistry.Has(notification.ChannelEmail) {
		rsvpService.SetNotifyWaitlistPromotion(func(ctx context.Context, eventID string, attendee *rsvp.Attendee) (database.TxFunc, error) {
			ev, err := eventService.GetByID(ctx, eventID)
			if err != nil {
				return nil, err
			}

			if attendee.Email == nil || *attendee.Email == "" {
				return nil, nil
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}
			modifyURL := cfg.BaseURL + "/r/" + attendee.RSVPToken

			htmlBody, plainBody, err := templates.RenderWaitlistPromotion(ev.Title, eventDate, location, modifyURL)
			if err != nil {
				return nil, err
			}

			return notifService.Queued(&notification.Outgoing{
				// A guest can lose the spot and be promoted again later.
				Key:        "promotion:" + uuid.Must(uuid.NewV7()).String(),
				Kind:       notification.KindPromotion,
				EventID:    eventID,
				AttendeeID: attendee.ID,
				Channel:    notification.ChannelEmail,
				Deadline:   lastUseful(ev),
				Message: &notification.Message{
					To:      *attendee.Email,
					Subject: "A spot opened up! — " + ev.Title,
					Body:    htmlBody,
					Plain:   plainBody,
				},
			}), nil
		})
	}

	// Wire up feedback layer.
	feedbackSvc := feedback.NewService(cfg.FeedbackGitHubToken, cfg.FeedbackGitHubRepo, cfg.FeedbackEmail)
	if cfg.FeedbackGitHubToken == "" && cfg.FeedbackEmail == "" {
		logger.Warn().Msg("feedback: no channel configured (set FEEDBACK_GITHUB_TOKEN+FEEDBACK_GITHUB_REPO or FEEDBACK_EMAIL) — submissions will be silently discarded")
	}
	if notifRegistry.Has(notification.ChannelEmail) {
		feedbackSvc.SetEmailSender(func(ctx context.Context, to, subject, body, plain string) error {
			provider, err := notifRegistry.Get(notification.ChannelEmail)
			if err != nil {
				return err
			}
			_, sendErr := provider.Send(ctx, &notification.Message{
				To:      to,
				Subject: subject,
				Body:    body,
				Plain:   plain,
			})
			return sendErr
		})
	}
	organizerEmailFromCtx := func(ctx context.Context) (string, bool) {
		org := auth.OrganizerFromContext(ctx)
		if org == nil {
			return "", false
		}
		return org.Email, true
	}
	feedbackHandler := feedback.NewHandler(feedbackSvc, authMiddleware, feedback.OrganizerFromCtx(organizerEmailFromCtx), logger)

	// Wire up security middleware (created early so rate limiters are available
	// for handler constructors that need them).
	secMw := security.NewMiddleware(security.SecurityConfig{
		AuthRateLimit:    10,
		RSVPRateLimit:    30,
		GeneralRateLimit: 200,
		RateWindow:       1 * time.Minute,
		CSRFExcludePaths: []string{
			"/api/v1/rsvp/public/",
			"/api/v1/auth/magic-link",
			"/api/v1/auth/verify",
			"/api/v1/auth/setup",
			"/api/v1/comments/public/",
			"/api/v1/feedback/public",         // unauthenticated guest bug reports
			"/api/v1/signup-lists/public/",    // with the personal link of a guest
			"/api/v1/unsubscribe",             // token-based email opt-out (no session)
			"/api/v1/notifications/webhooks/", // inbound SendGrid/SES delivery events
		},
		IsProduction: cfg.Env == "production",
	})

	// Wire up message layer.
	messageStore := message.NewStore(db)
	messageService := message.NewService(messageStore, logger)
	attendeeFromToken := func(ctx context.Context, rsvpToken string) (*message.AttendeeInfo, error) {
		attendee, err := rsvpService.GetByToken(ctx, rsvpToken)
		if err != nil {
			return nil, err
		}
		return &message.AttendeeInfo{ID: attendee.ID, EventID: attendee.EventID}, nil
	}
	messageHandler := message.NewHandler(messageService, authMiddleware, security.RateLimitMiddleware(secMw.RSVPRateLimiter), message.OrganizerFromCtx(organizerFromCtx), attendeeFromToken, message.EventOwnershipChecker(checkEventOwner), logger)

	// Wire email dispatch into message service so organizer messages are
	// delivered to attendees via email.
	if notifRegistry.Has(notification.ChannelEmail) {
		messageService.SetNotifyAttendees(func(ctx context.Context, msg *message.Message) (database.TxFunc, error) {
			ev, err := eventService.GetByID(ctx, msg.EventID)
			if err != nil {
				return nil, err
			}

			attendees, err := rsvpService.ListByEvent(ctx, msg.EventID)
			if err != nil {
				return nil, err
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}

			var emails []*notification.Outgoing
			for _, a := range attendees {
				// Filter by group.
				if msg.RecipientID != "all" && a.RSVPStatus != msg.RecipientID {
					continue
				}
				if a.Email == nil || *a.Email == "" {
					continue
				}

				// Each recipient is a known guest: link to their own RSVP.
				inviteURL := cfg.BaseURL + "/r/" + a.RSVPToken
				htmlBody, plainBody, err := templates.RenderEventReminder(ev.Title, eventDate, location, msg.Body, inviteURL)
				if err != nil {
					return nil, err
				}

				emails = append(emails, &notification.Outgoing{
					Key:        "message:" + msg.ID + ":" + a.ID,
					Kind:       notification.KindMessage,
					EventID:    msg.EventID,
					AttendeeID: a.ID,
					Channel:    notification.ChannelEmail,
					Message: &notification.Message{
						To:      *a.Email,
						Subject: msg.Subject,
						Body:    htmlBody,
						Plain:   plainBody,
					},
				})
			}

			logger.Info().
				Str("event_id", msg.EventID).
				Str("group", msg.RecipientID).
				Int("emails", len(emails)).
				Msg("message notify: emails prepared")
			return notifService.Queued(emails...), nil
		})

		messageService.SetNotifyOrganizer(func(ctx context.Context, msg *message.Message) (database.TxFunc, error) {
			ev, err := eventService.GetByID(ctx, msg.EventID)
			if err != nil {
				return nil, err
			}

			organizer, err := authStore.FindOrganizerByID(ctx, ev.OrganizerID)
			if err != nil {
				return nil, err
			}
			if organizer == nil || organizer.Email == "" {
				return nil, nil
			}

			// Look up attendee name for a personalized notification.
			senderName, attendeeID := "A guest", ""
			if attendee, err := rsvpStore.FindByID(ctx, msg.SenderID); err == nil && attendee != nil {
				senderName = attendee.Name
				attendeeID = attendee.ID
			}

			eventDate := templates.FormatEventDate(ev.EventDate, ev.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := ev.Location
			if location == "" {
				location = "TBD"
			}

			dashboardURL := cfg.BaseURL + "/events/" + msg.EventID + "/messages"
			htmlBody, plainBody, err := templates.RenderEventReminder(
				ev.Title,
				eventDate,
				location,
				senderName+" sent you a message:\n\n"+msg.Body,
				dashboardURL,
			)
			if err != nil {
				return nil, err
			}

			return notifService.Queued(&notification.Outgoing{
				Key:        "message:" + msg.ID,
				Kind:       notification.KindOrganizer,
				EventID:    msg.EventID,
				AttendeeID: attendeeID,
				Channel:    notification.ChannelEmail,
				Message: &notification.Message{
					To:      organizer.Email,
					Subject: "New message from " + senderName + " — " + msg.Subject,
					Body:    htmlBody,
					Plain:   plainBody,
				},
			}), nil
		})
	}

	// Wire up scheduler and reminder layer.
	reminderStore := scheduler.NewReminderStore(db)
	reminderHandler := scheduler.NewHandler(reminderStore, authMiddleware, scheduler.OrganizerFromCtx(organizerFromCtx), scheduler.EventOwnershipChecker(checkEventOwner), logger)

	// Copy the invite card design and the sign-up lists when an event is duplicated.
	eventService.SetOnDuplicate(func(ctx context.Context, srcEventID, newEventID string) {
		if err := signupService.Copy(ctx, srcEventID, newEventID); err != nil {
			logger.Error().Err(err).
				Str("src_event_id", srcEventID).
				Str("new_event_id", newEventID).
				Msg("failed to copy sign-up lists during duplication")
		}
		card, err := inviteService.GetByEventID(ctx, srcEventID)
		if err != nil || card == nil {
			return
		}
		_, err = inviteService.Save(ctx, newEventID, invite.SaveInviteRequest{
			TemplateID:     card.TemplateID,
			Heading:        card.Heading,
			Body:           card.Body,
			Footer:         card.Footer,
			PrimaryColor:   card.PrimaryColor,
			SecondaryColor: card.SecondaryColor,
			Font:           card.Font,
			CustomData:     card.CustomData,
		})
		if err != nil {
			logger.Error().Err(err).
				Str("src_event_id", srcEventID).
				Str("new_event_id", newEventID).
				Msg("failed to copy invite card during duplication")
		}
	})

	// Create default reminders (1 week and 3 days before) when an event is published.
	eventService.SetOnPublish(func(ctx context.Context, e *event.Event) {
		go webhookDispatcher.Dispatch(context.Background(), e.ID, "event.published", map[string]any{
			"eventId": e.ID,
			"title":   e.Title,
		})

		type defaultReminder struct {
			offset  time.Duration
			message string
		}
		defaults := []defaultReminder{
			{7 * 24 * time.Hour, "Reminder: " + e.Title + " is in 1 week!"},
			{3 * 24 * time.Hour, "Reminder: " + e.Title + " is in 3 days!"},
		}

		// A reopened event keeps the reminders it had. Close the ones whose
		// time passed meanwhile, and do not add a default that is still there.
		existing, err := reminderStore.CloseMissed(ctx, e.ID)
		if err != nil {
			logger.Error().Err(err).Str("event_id", e.ID).Msg("failed to read existing reminders")
			return
		}

		now := time.Now().UTC()
		for _, d := range defaults {
			remindAt := e.EventDate.Add(-d.offset)
			if existing[remindAt.Unix()] {
				continue
			}
			if remindAt.Before(now) {
				logger.Debug().
					Str("event_id", e.ID).
					Time("remind_at", remindAt).
					Msg("skipping default reminder (already in the past)")
				continue
			}

			r := &scheduler.Reminder{
				ID:          uuid.Must(uuid.NewV7()).String(),
				EventID:     e.ID,
				RemindAt:    remindAt,
				TargetGroup: "all",
				Message:     d.message,
				Status:      "scheduled",
			}
			if err := reminderStore.Create(ctx, r); err != nil {
				logger.Error().Err(err).
					Str("event_id", e.ID).
					Time("remind_at", remindAt).
					Msg("failed to create default reminder")
				continue
			}
			logger.Info().
				Str("event_id", e.ID).
				Str("reminder_id", r.ID).
				Time("remind_at", remindAt).
				Msg("created default reminder")
		}
	})

	// Keep the default reminders 1 week and 3 days before when the date moves.
	eventService.SetOnReschedule(func(ctx context.Context, e *event.Event, previous time.Time) {
		if err := reminderStore.Shift(ctx, e.ID, e.EventDate.Sub(previous),
			previous.Add(-7*24*time.Hour), previous.Add(-3*24*time.Hour)); err != nil {
			logger.Error().Err(err).Str("event_id", e.ID).Msg("failed to move default reminders")
		}
	})

	eventService.SetOnCancelled(func(_ context.Context, e *event.Event) {
		go webhookDispatcher.Dispatch(context.Background(), e.ID, "event.cancelled", map[string]any{
			"eventId": e.ID,
			"title":   e.Title,
		})
	})

	// Send cancellation notifications to attending/maybe attendees when an event is cancelled.
	if notifRegistry.Has(notification.ChannelEmail) {
		eventService.SetOnCancel(func(ctx context.Context, e *event.Event) (database.TxFunc, error) {
			attendees, err := rsvpService.ListByEvent(ctx, e.ID)
			if err != nil {
				return nil, err
			}

			eventDate := templates.FormatEventDate(e.EventDate, e.Timezone, "January 2, 2006 at 3:04 PM MST")
			location := e.Location
			if location == "" {
				location = "TBD"
			}
			cancelMessage := "This event has been cancelled by the organizer. We apologize for any inconvenience."

			// Two clicks on Cancel see the same version of the event, so they
			// share the key and send one notice.
			key := "cancellation:" + e.ID + ":" + e.UpdatedAt.UTC().Format(time.RFC3339) + ":"

			var emails []*notification.Outgoing
			for _, a := range attendees {
				if a.RSVPStatus != "attending" && a.RSVPStatus != "maybe" {
					continue
				}
				if a.Email == nil || *a.Email == "" {
					continue
				}

				htmlBody, plainBody, err := templates.RenderEventReminder(
					e.Title, eventDate, location, cancelMessage,
					cfg.BaseURL+"/i/"+e.ShareToken,
				)
				if err != nil {
					return nil, err
				}

				emails = append(emails, &notification.Outgoing{
					Key:        key + a.ID,
					Kind:       notification.KindCancellation,
					EventID:    e.ID,
					AttendeeID: a.ID,
					Channel:    notification.ChannelEmail,
					Message: &notification.Message{
						To:      *a.Email,
						Subject: "Event Cancelled -- " + e.Title,
						Body:    htmlBody,
						Plain:   plainBody,
					},
				})
			}

			logger.Info().
				Str("event_id", e.ID).
				Int("emails", len(emails)).
				Msg("cancel notify: cancellation emails prepared")
			return notifService.Queued(emails...), nil
		})
	}

	sched := scheduler.New(logger)
	reminderJob := scheduler.NewReminderJob(reminderStore, db, notifService, cfg.BaseURL, logger)
	reminderJob.SetSignUps(signupService.Lines)
	cleanupJob := scheduler.NewCleanupJob(db, logger)

	// Wire retention warning notifications into the cleanup job.
	if notifRegistry.Has(notification.ChannelEmail) {
		// The key names the event and the day, so a restart does not repeat it.
		cleanupJob.SetRetentionNotify(func(ctx context.Context, eventID, organizerEmail, eventTitle string, expiresAt time.Time) error {
			htmlBody, plainBody, err := templates.RenderRetentionWarning(eventTitle, expiresAt.Format("January 2, 2006"), cfg.BaseURL+"/events")
			if err != nil {
				return err
			}
			return notifService.Enqueue(ctx, &notification.Outgoing{
				Key:      "retention:" + eventID + ":" + expiresAt.UTC().Format(time.DateOnly),
				Kind:     notification.KindRetention,
				EventID:  eventID,
				Channel:  notification.ChannelEmail,
				Message:  &notification.Message{To: organizerEmail, Subject: "Data Retention Notice — " + eventTitle, Body: htmlBody, Plain: plainBody},
				Deadline: expiresAt,
			})
		})
	}

	// Uploaded files go with the event or the account.
	cleanupJob.SetOnDeleteEvent(func(ctx context.Context, eventID string) {
		images, err := inviteService.Images(ctx, []string{eventID})
		if err == nil {
			err = inviteService.RemoveImages(images)
		}
		if err != nil {
			logger.Error().Err(err).Str("event_id", eventID).Msg("failed to remove the uploaded images of an expired event")
		}
	})
	authService.SetEventImages(inviteService)
	cleanupJob.SetExpireLogins(authService.DeleteExpired)

	sched.Register(reminderJob)
	sched.Register(cleanupJob)

	// Wire up answers by email. They arrive only if the owner configured a mailbox.
	replyService, mailbox, repliesErr := newReplies(cfg, replyParts{
		db: db, events: eventService, rsvps: rsvpService, questions: questionService,
		notify: notifService, organizers: authStore, suppression: suppressionService,
	}, logger)
	cleanupJob.SetEraseReplies(replyService.EraseOld)
	if mailbox != nil {
		sched.Register(mailbox)
	}
	replyHandler := reply.NewHandler(replyService, mailbox, authMiddleware, reply.OrganizerFromCtx(organizerFromCtx), reply.EventOwnershipChecker(checkEventOwner), logger)

	// Copy invite card when a new series occurrence is generated.
	seriesService.SetOnCreateOccurrence(func(ctx context.Context, seriesID, occurrenceID string) {
		events, err := eventStore.FindBySeriesID(ctx, seriesID)
		if err != nil || len(events) == 0 {
			return
		}
		for _, e := range events {
			if e.ID == occurrenceID {
				continue
			}
			card, err := inviteService.GetByEventID(ctx, e.ID)
			if err != nil || card == nil {
				continue
			}
			_, err = inviteService.Save(ctx, occurrenceID, invite.SaveInviteRequest{
				TemplateID:     card.TemplateID,
				Heading:        card.Heading,
				Body:           card.Body,
				Footer:         card.Footer,
				PrimaryColor:   card.PrimaryColor,
				SecondaryColor: card.SecondaryColor,
				Font:           card.Font,
				CustomData:     card.CustomData,
			})
			if err != nil {
				logger.Error().Err(err).
					Str("series_id", seriesID).
					Str("occurrence_id", occurrenceID).
					Msg("failed to copy invite card for series occurrence")
			}
			break
		}
	})

	// Register series generator background job.
	seriesJob := scheduler.NewSeriesGeneratorJob(seriesService, logger)
	sched.Register(seriesJob)

	// Wire up admin stats layer.
	statsStore := stats.NewStore(db)
	statsService := stats.NewService(statsStore, logger)
	adminMiddleware := auth.RequireAdmin()
	statsHandler := stats.NewHandler(statsService, authMiddleware, adminMiddleware, logger)

	// Wire up instance setup/config layer. DB-backed non-secret overrides
	// (instance name, default timezone, signups, support email) are overlaid
	// on top of the env-derived config at startup.
	instanceConfigStore := instanceconfig.NewStore(db)
	instanceConfigService := instanceconfig.NewService(instanceConfigStore)
	if overrides, err := instanceConfigStore.GetAll(context.Background()); err == nil {
		cfg.ApplyInstanceOverrides(overrides)
	}
	instanceConfigHandler := instanceconfig.NewHandler(instanceConfigService, authMiddleware, adminMiddleware, logger)
	// The stored setting is loaded into cfg above. From here the auth service
	// holds the value in effect, and a wizard save changes it.
	authService.SetAllowSignups(cfg.AllowSignups)
	instanceConfigHandler.SetBaseURL(cfg.BaseURL)
	instanceConfigHandler.SetAllowSignupsHooks(authService.AllowSignups, authService.SetAllowSignups)
	// Start returns an error from here, because a server that does not know its
	// owner must not run.
	waitsForOwner, setupErr := authService.LoadSetup(context.Background())
	if !cfg.AllowSignups && len(cfg.AdminEmails) == 0 && !waitsForOwner {
		logger.Warn().Msg("ALLOW_SIGNUPS is false and ADMIN_EMAILS is empty: only existing organizers can sign in")
	}

	// A missing provider is in the log already.
	startupCheck := checkEmail
	if !notifRegistry.Has(notification.ChannelEmail) {
		startupCheck = nil
	}

	s := &Server{
		cfg:                   cfg,
		db:                    db,
		logger:                logger,
		authHandler:           authHandler,
		eventHandler:          eventHandler,
		seriesHandler:         seriesHandler,
		rsvpHandler:           rsvpHandler,
		inviteHandler:         inviteHandler,
		messageHandler:        messageHandler,
		questionHandler:       questionHandler,
		seatingHandler:        seatingHandler,
		signupHandler:         signupHandler,
		feedbackHandler:       feedbackHandler,
		reminderHandler:       reminderHandler,
		commentHandler:        commentHandler,
		webhookHandler:        webhookHandler,
		notifHandler:          notifHandler,
		notifService:          notifService,
		authService:           authService,
		setupErr:              errors.Join(setupErr, repliesErr),
		checkEmail:            startupCheck,
		statsHandler:          statsHandler,
		suppressionHandler:    suppressionHandler,
		instanceConfigHandler: instanceConfigHandler,
		scheduler:             sched,
		securityMw:            secMw,
		uploadsDir:            uploadsDir,
		previewHandler:        preview.NewHandler(eventStore, rsvpStore, inviteStore, cfg.BaseURL, uploadsDir, logger),
		replies:               replyService,
		replyHandler:          replyHandler,
	}

	router := s.routes()

	s.http = &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	return s
}

// Start begins listening and blocks until the provided context is cancelled.
// It performs a graceful shutdown when the context is done.
func (s *Server) Start(ctx context.Context) error {
	if s.setupErr != nil {
		return s.setupErr
	}

	// Start sending queued messages, including any left from the last run.
	s.notifService.Start()

	if s.checkEmail != nil {
		go s.reportEmail(ctx, emailCheckPauses)
	}

	// Start background scheduler.
	s.scheduler.Start(ctx)

	// Show the setup code of a new instance in the log.
	s.authService.SetupOpen(ctx)

	errCh := make(chan error, 1)

	go func() {
		s.logger.Info().Str("addr", s.http.Addr).Msg("server listening")
		if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("server error: %w", err)
	case <-ctx.Done():
		s.logger.Info().Msg("shutting down server")
	}

	// Stop scheduler first.
	s.scheduler.Stop()

	// Stop rate limiter cleanup goroutines.
	s.securityMw.AuthRateLimiter.Stop()
	s.securityMw.RSVPRateLimiter.Stop()
	s.securityMw.GeneralRateLimiter.Stop()

	// Finish the messages that are being sent and take no new ones. The rest
	// waits in the outbox. This runs beside the shutdown of the HTTP server,
	// because Docker kills a container 10 seconds after asking it to stop.
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		s.notifService.Stop(7 * time.Second)
	}()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	if err := s.http.Shutdown(shutdownCtx); err != nil {
		// A stalled upload must not hold up the stop.
		s.logger.Warn().Err(err).Msg("closing connections that did not finish in time")
		_ = s.http.Close()
	}

	<-sent

	s.logger.Info().Msg("server stopped gracefully")
	return nil
}

// emailCheckPauses are the waits before each repeat of the startup check. In a
// compose stack the mail server may start after OpenRSVP.
var emailCheckPauses = []time.Duration{5 * time.Second, 20 * time.Second}

// reportEmail checks the email settings once at startup and logs the result, so
// that the operator hears about a mistake before the first person signs in.
func (s *Server) reportEmail(ctx context.Context, pauses []time.Duration) {
	err := s.checkEmail(ctx)
	for _, pause := range pauses {
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		err = s.checkEmail(ctx)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		s.logger.Error().Err(err).Msg(emailBroken)
		return
	}
	s.logger.Info().Msg("email check passed: the mail server accepts our connection")
}

// explained puts the reason in plain words in front of a send error.
func explained(cfg *config.Config, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s Technical detail: %w", email.Explain(cfg, err), err)
}

// exportQuestions describes the questions of an event for lists of guests,
// without any answers.
func exportQuestions(questions []*question.Question) *rsvp.ExportQuestionsData {
	data := &rsvp.ExportQuestionsData{Checkboxes: map[string]bool{}}
	for _, q := range questions {
		data.Labels = append(data.Labels, q.Label)
		data.QuestionIDs = append(data.QuestionIDs, q.ID)
		data.PerPerson = append(data.PerPerson, q.PerPerson)
		data.Checkboxes[q.ID] = q.Type == "checkbox"
	}
	return data
}

// lastUseful is the time after which an invitation no longer makes sense: the
// end of the event or, without one, a day after it starts.
func lastUseful(e *event.Event) time.Time {
	if e.EndDate != nil {
		return *e.EndDate
	}
	return e.EventDate.Add(24 * time.Hour)
}
