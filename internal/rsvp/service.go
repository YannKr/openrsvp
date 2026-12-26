package rsvp

import (
	"context"
	"errors"
	"crypto/rand"
	"fmt"
	"hash/fnv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/calendar"
	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/invite"
	"github.com/yannkr/openrsvp/internal/notification/templates"
	"github.com/yannkr/openrsvp/internal/security"
)

// base62Chars is the alphabet used for generating RSVP tokens.
const base62Chars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// Field length limits.
const (
	maxNameLen         = 200
	maxEmailLen        = 254 // RFC 5321
	maxPhoneLen        = 20
	maxDietaryNotesLen = 500
	maxPlusOnes        = 20
)

// validationErrorf builds a client-safe validation error. See
// errcode.ErrValidation for why classification uses a sentinel rather than
// matching on message text.
func validationErrorf(format string, args ...any) error {
	return errcode.Validationf(format, args...)
}

// PrepareEmailFunc prepares the email that goes with a change to an attendee.
// The returned work is committed together with that change, so the email is
// queued exactly when the change is stored. Nil means that there is no email.
type PrepareEmailFunc func(ctx context.Context, eventID string, attendee *Attendee) (database.TxFunc, error)

// QueueLookupFunc queues the email with the RSVP link that a guest asked for. It
// goes to the stored address, because a request can spell it differently.
type QueueLookupFunc func(ctx context.Context, eventID string, attendee *Attendee, subject, htmlBody, plainBody string) error

// capacityMutexPool provides per-event locking for capacity checks to prevent
// race conditions in the check-then-insert pattern. Uses a fixed-size pool
// of mutexes indexed by FNV hash of the event ID. Two different event IDs may
// share a mutex (causing serialization, not correctness issues), but the pool
// never grows. This works for single-instance deployments. Multi-instance
// PostgreSQL deployments should use advisory locks instead.
// TODO: Add advisory lock support for multi-instance PostgreSQL deployments.
const capacityMutexPoolSize = 256

var capacityMutexPool [capacityMutexPoolSize]sync.Mutex

// getEventMutex returns a mutex for the given event ID from the fixed-size pool.
func getEventMutex(eventID string) *sync.Mutex {
	h := fnv.New32a()
	h.Write([]byte(eventID))
	return &capacityMutexPool[h.Sum32()%capacityMutexPoolSize]
}

// ValidateAndSaveAnswersFunc validates and saves question answers for an attendee.
type ValidateAndSaveAnswersFunc func(ctx context.Context, attendeeID, eventID string, answers map[string]string) error

// CheckAnswersFunc validates question answers without saving them. The attendee
// ID is empty for a new guest, and coming is false for one who declines.
type CheckAnswersFunc func(ctx context.Context, attendeeID, eventID string, answers map[string]string, coming bool) error

// ListQuestionsFunc returns questions for an event (avoids import cycles).
type ListQuestionsFunc func(ctx context.Context, eventID string) (any, error)

// GetAnswersFunc returns answers for an attendee (avoids import cycles).
type GetAnswersFunc func(ctx context.Context, attendeeID string) (any, error)

// SignupListsFunc returns the sign-up lists of an event as one guest may see
// them, or nil when there are none (avoids import cycles).
type SignupListsFunc func(ctx context.Context, ev *event.Event, attendee *Attendee) (any, error)

// HasSignupListsFunc reports whether an event has sign-up lists.
type HasSignupListsFunc func(ctx context.Context, eventID string) (bool, error)

// ExportQuestionsData holds structured data for CSV export of custom questions.
type ExportQuestionsData struct {
	Labels            []string                     // Question labels (for CSV header columns)
	QuestionIDs       []string                     // Question IDs in order
	PerPerson         []bool                       // Whether each question is asked for each person in a party
	Checkboxes        map[string]bool              // IDs of the questions whose answer is a JSON list
	AnswersByAttendee map[string]map[string]string // attendeeID -> questionID -> answer
}

// GetExportQuestionsFunc returns question labels and answers for CSV export.
type GetExportQuestionsFunc func(ctx context.Context, eventID string) (*ExportQuestionsData, error)

// Service contains the business logic for the RSVP system.
type Service struct {
	store                   *Store
	eventService            *event.Service
	inviteService           *invite.Service
	confirmRSVP             PrepareEmailFunc
	onRSVPCreated           func(ctx context.Context, eventID string, attendee *Attendee)
	notifyWaitlistPromotion PrepareEmailFunc
	queueLookup             QueueLookupFunc
	smsEnabled              bool
	baseURL                 string
	validateAnswers         ValidateAndSaveAnswersFunc
	checkAnswers            CheckAnswersFunc
	checkPersonAnswers      CheckPersonAnswersFunc
	listQuestions           ListQuestionsFunc
	getAnswers              GetAnswersFunc
	getExportQuestions      GetExportQuestionsFunc
	signupLists             SignupListsFunc
	hasSignupLists          HasSignupListsFunc
	onImportInvite          PrepareEmailFunc
	logger                  zerolog.Logger
}

// NewService creates a new RSVP Service.
func NewService(store *Store, eventService *event.Service, inviteService *invite.Service, logger zerolog.Logger) *Service {
	return &Service{
		store:         store,
		eventService:  eventService,
		inviteService: inviteService,
		logger:        logger,
	}
}

// SetBaseURL sets the base URL used for constructing public links (e.g., calendar URLs).
func (s *Service) SetBaseURL(baseURL string) {
	s.baseURL = baseURL
}

// SetConfirmRSVP registers the function that prepares the emails for a new
// RSVP: the confirmation to the guest and the notice to the organizer.
func (s *Service) SetConfirmRSVP(fn PrepareEmailFunc) {
	s.confirmRSVP = fn
}

// SetOnRSVPCreated registers a callback that is invoked after a new RSVP is
// stored.
func (s *Service) SetOnRSVPCreated(fn func(ctx context.Context, eventID string, attendee *Attendee)) {
	s.onRSVPCreated = fn
}

// SetQueueLookup registers the function that queues the email with a guest's own
// RSVP link. Called after notification wiring is complete to break the circular
// dependency.
func (s *Service) SetQueueLookup(fn QueueLookupFunc) {
	s.queueLookup = fn
}

// SetSMSEnabled sets whether SMS notifications are available. When disabled,
// email is always required on RSVP submissions.
func (s *Service) SetSMSEnabled(enabled bool) {
	s.smsEnabled = enabled
}

// SetNotifyWaitlistPromotion registers the function that sends promotion
// notifications when a waitlisted attendee is moved to attending.
func (s *Service) SetNotifyWaitlistPromotion(fn PrepareEmailFunc) {
	s.notifyWaitlistPromotion = fn
}

// SetValidateAnswers registers the function that validates and saves question
// answers. Called after question layer wiring to break circular dependencies.
func (s *Service) SetValidateAnswers(fn ValidateAndSaveAnswersFunc) {
	s.validateAnswers = fn
}

// SetCheckAnswers registers the function that validates question answers
// before the attendee is stored.
func (s *Service) SetCheckAnswers(fn CheckAnswersFunc) {
	s.checkAnswers = fn
}

// SetListQuestions registers the function that lists questions for an event.
func (s *Service) SetListQuestions(fn ListQuestionsFunc) {
	s.listQuestions = fn
}

// SetGetAnswers registers the function that gets answers for an attendee.
func (s *Service) SetGetAnswers(fn GetAnswersFunc) {
	s.getAnswers = fn
}

// SetGetExportQuestions registers the function that gets question data for CSV export.
func (s *Service) SetGetExportQuestions(fn GetExportQuestionsFunc) {
	s.getExportQuestions = fn
}

// SetSignupLists registers the functions that read sign-up lists for guests.
func (s *Service) SetSignupLists(lists SignupListsFunc, has HasSignupListsFunc) {
	s.signupLists, s.hasSignupLists = lists, has
}

// GetExportQuestions returns question data for CSV export. Returns nil if no
// question export function has been wired.
func (s *Service) GetExportQuestions(ctx context.Context, eventID string) (*ExportQuestionsData, error) {
	if s.getExportQuestions == nil {
		return nil, nil
	}
	return s.getExportQuestions(ctx, eventID)
}

// prepareEmail calls fn if one is registered.
func (s *Service) prepareEmail(ctx context.Context, fn PrepareEmailFunc, eventID string, a *Attendee) (database.TxFunc, error) {
	if fn == nil {
		return nil, nil
	}
	return fn(ctx, eventID, a)
}

// PublicAttendance holds the attendance data visible on the public invite page.
type PublicAttendance struct {
	Headcount int      `json:"headcount"`
	Names     []string `json:"names,omitempty"`
}

// PublicInviteData holds the combined event and invite data for the public invite page.
// It uses PublicEvent to avoid leaking internal fields (organizer ID, retention
// config, share token, visibility toggles, status, timestamps).
type PublicInviteData struct {
	Event      *event.PublicEvent `json:"event"`
	Invite     *invite.InviteCard `json:"invite"`
	Attendance *PublicAttendance  `json:"attendance,omitempty"`
	Questions  any                `json:"questions,omitempty"`
	// HasSignupLists tells a guest who replies that the own page has more to do.
	HasSignupLists bool `json:"hasSignupLists,omitempty"`
}

// GetPublicInvite retrieves event and invite card data by share token for the
// public invitation page.
func (s *Service) GetPublicInvite(ctx context.Context, shareToken string) (*PublicInviteData, error) {
	ev, err := s.eventService.GetByShareToken(ctx, shareToken)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return nil, fmt.Errorf("event not found")
	}

	card, err := s.inviteService.GetByEventID(ctx, ev.ID)
	if err != nil {
		// Return a default card if none exists.
		card = &invite.InviteCard{
			EventID:        ev.ID,
			TemplateID:     "balloon-party",
			Heading:        "You're Invited!",
			Body:           "",
			Footer:         "",
			PrimaryColor:   "#6366f1",
			SecondaryColor: "#f0abfc",
			Font:           "Inter",
			CustomData:     "{}",
		}
	}

	data := &PublicInviteData{
		Event:  ev.ToPublic(),
		Invite: card,
	}

	if ev.ShowHeadcount || ev.ShowGuestList {
		headcount, names, err := s.store.GetPublicAttendance(ctx, ev.ID)
		if err != nil {
			return nil, fmt.Errorf("get public attendance: %w", err)
		}
		attendance := &PublicAttendance{}
		if ev.ShowHeadcount {
			attendance.Headcount = headcount
		}
		if ev.ShowGuestList {
			attendance.Names = names
		}
		data.Attendance = attendance
	}

	// Populate capacity info on the public event.
	if ev.MaxCapacity != nil {
		headcount, _, err := s.store.GetPublicAttendance(ctx, ev.ID)
		if err == nil {
			spotsLeft := *ev.MaxCapacity - headcount
			if spotsLeft < 0 {
				spotsLeft = 0
			}
			// Only expose capacity details when headcount visibility is enabled.
			if ev.ShowHeadcount {
				data.Event.MaxCapacity = ev.MaxCapacity
				data.Event.SpotsLeft = &spotsLeft
			}
			data.Event.AtCapacity = spotsLeft <= 0
		}
	}

	// Include custom questions for the public invite form.
	if s.listQuestions != nil {
		questions, err := s.listQuestions(ctx, ev.ID)
		if err == nil && questions != nil {
			data.Questions = questions
		}
	}
	if s.hasSignupLists != nil {
		has, err := s.hasSignupLists(ctx, ev.ID)
		data.HasSignupLists = err == nil && has
	}

	return data, nil
}

// SubmitRSVP processes an RSVP submission for an event identified by its share
// token. It deduplicates by email or phone. When a matching attendee already
// exists, it leaves the row unchanged, returns no token, and emails the manage
// link to the stored address.
func (s *Service) SubmitRSVP(ctx context.Context, shareToken string, req RSVPRequest) (*Attendee, error) {
	if req.Name == "" {
		return nil, validationErrorf("name is required")
	}
	if len(req.Name) > maxNameLen {
		return nil, validationErrorf("name must be %d characters or less", maxNameLen)
	}
	if req.Email != nil && *req.Email != "" && len(*req.Email) > maxEmailLen {
		return nil, validationErrorf("email must be %d characters or less", maxEmailLen)
	}
	// Normalize before validating and storing, so a guest can type the
	// separators every phone UI shows ("+32 479 12 34 56") and still be stored
	// as bare E.164.
	if req.Phone != nil && *req.Phone != "" {
		normalized := security.NormalizePhone(*req.Phone)
		req.Phone = &normalized
	}
	if req.Phone != nil && *req.Phone != "" && len(*req.Phone) > maxPhoneLen {
		return nil, validationErrorf("phone must be %d characters or less", maxPhoneLen)
	}
	if len(req.DietaryNotes) > maxDietaryNotesLen {
		return nil, validationErrorf("dietaryNotes must be %d characters or less", maxDietaryNotesLen)
	}
	if req.Email != nil && *req.Email != "" && !security.ValidateEmail(*req.Email) {
		return nil, validationErrorf("invalid email format")
	}
	if req.Phone != nil && *req.Phone != "" && !security.ValidatePhone(*req.Phone) {
		return nil, validationErrorf("invalid phone format: include your country code (e.g. +14155552671)")
	}
	if req.RSVPStatus == "" {
		return nil, validationErrorf("rsvpStatus is required")
	}
	// Public submissions may only use attending, maybe, or declined.
	// waitlisted is assigned server-side when at capacity; pending is internal.
	if req.RSVPStatus != "attending" && req.RSVPStatus != "maybe" && req.RSVPStatus != "declined" {
		return nil, validationErrorf("invalid rsvpStatus: must be attending, maybe, or declined")
	}
	if req.ContactMethod == "" {
		req.ContactMethod = "email"
	}
	if req.ContactMethod != "email" && req.ContactMethod != "sms" {
		return nil, validationErrorf("invalid contactMethod: must be email or sms")
	}
	if !s.smsEnabled && req.ContactMethod == "sms" {
		return nil, validationErrorf("sms contact method is not available when SMS is disabled")
	}
	if req.RSVPStatus == "declined" {
		req.PlusOnes = 0
		req.Children = 0
	}

	// Look up the event by share token.
	ev, err := s.eventService.GetByShareToken(ctx, shareToken)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return nil, fmt.Errorf("event is not accepting RSVPs")
	}

	// Check RSVP deadline.
	if ev.RSVPDeadline != nil && time.Now().UTC().After(*ev.RSVPDeadline) {
		return nil, validationErrorf("RSVPs are closed")
	}

	// Ignore the people unless the event asks for them. changeParty does the same
	// with the children.
	if !ev.NamedGuestsEnabled || req.RSVPStatus == "declined" {
		req.People = nil
	}
	party := &Attendee{}
	if err := s.changeParty(ctx, ev, party, &req.PlusOnes, &req.Children, req.People, false); err != nil {
		return nil, err
	}

	// Validate contact info based on the event's contact requirement.
	hasEmail := req.Email != nil && *req.Email != ""
	hasPhone := req.Phone != nil && *req.Phone != ""
	switch ev.ContactRequirement {
	case "email":
		if !hasEmail {
			return nil, validationErrorf("email is required")
		}
	case "phone":
		if !hasPhone {
			return nil, validationErrorf("phone is required")
		}
	case "email_and_phone":
		if !hasEmail {
			return nil, validationErrorf("email is required")
		}
		if !hasPhone {
			return nil, validationErrorf("phone is required")
		}
	default: // "email_or_phone"
		if !hasEmail && !hasPhone {
			return nil, validationErrorf("email or phone is required")
		}
	}

	// When SMS is disabled, email is always required regardless of contact requirement.
	if !s.smsEnabled && !hasEmail {
		return nil, validationErrorf("email is required")
	}

	// Acquire per-event mutex for capacity checks.
	if ev.MaxCapacity != nil {
		mu := getEventMutex(ev.ID)
		mu.Lock()
		defer mu.Unlock()
	}

	// Check for existing attendee (deduplicate by email or phone).
	var existing *Attendee
	if req.Email != nil && *req.Email != "" {
		existing, err = s.store.FindByEventAndEmail(ctx, ev.ID, *req.Email)
		if err != nil {
			return nil, fmt.Errorf("lookup attendee by email: %w", err)
		}
	}
	if existing == nil && req.Phone != nil && *req.Phone != "" {
		existing, err = s.store.FindByEventAndPhone(ctx, ev.ID, *req.Phone)
		if err != nil {
			return nil, fmt.Errorf("lookup attendee by phone: %w", err)
		}
	}

	if existing != nil {
		// Do not change the existing RSVP and do not return its token. Anyone
		// who knows the email or phone could otherwise take the RSVP over.
		// Send the manage link to the inbox of the owner instead. Without an
		// email address there is no safe channel, so send nothing.
		if hasEmail {
			if err := s.SendRSVPLookupEmail(ctx, shareToken, *req.Email); err != nil {
				s.logger.Error().Err(err).Str("event_id", ev.ID).Msg("duplicate rsvp: failed to send lookup email")
			}
		}
		return &Attendee{
			EventID:       ev.ID,
			Name:          req.Name,
			Email:         req.Email,
			Phone:         req.Phone,
			RSVPStatus:    req.RSVPStatus,
			ContactMethod: req.ContactMethod,
			DietaryNotes:  req.DietaryNotes,
			PlusOnes:      party.PlusOnes,
			Children:      party.Children,
			People:        party.People,
		}, nil
	}

	// Check capacity for new attendees.
	if req.RSVPStatus == "attending" && ev.MaxCapacity != nil {
		stats, err := s.store.GetStats(ctx, ev.ID)
		if err != nil {
			return nil, fmt.Errorf("check capacity: %w", err)
		}
		if stats.AttendingHeadcount+1+party.PlusOnes > *ev.MaxCapacity {
			if ev.WaitlistEnabled {
				req.RSVPStatus = "waitlisted"
			} else {
				return nil, validationErrorf("Event is at capacity")
			}
		}
	}

	// Validate answers before anything is stored. A client that sends none may
	// not know the questions, and can still reply.
	if req.Answers != nil && s.checkAnswers != nil {
		if err := s.checkAnswers(ctx, "", ev.ID, req.Answers, req.RSVPStatus != "declined"); err != nil {
			return nil, err
		}
	}

	// Create a new attendee.
	rsvpToken, err := generateBase62Token(12)
	if err != nil {
		return nil, fmt.Errorf("generate rsvp token: %w", err)
	}

	attendee := &Attendee{
		ID:            uuid.Must(uuid.NewV7()).String(),
		EventID:       ev.ID,
		Name:          req.Name,
		Email:         req.Email,
		Phone:         req.Phone,
		RSVPStatus:    req.RSVPStatus,
		RSVPToken:     rsvpToken,
		ContactMethod: req.ContactMethod,
		DietaryNotes:  req.DietaryNotes,
		PlusOnes:      party.PlusOnes,
		Children:      party.Children,
		People:        party.People,
	}

	emails, err := s.prepareEmail(ctx, s.confirmRSVP, ev.ID, attendee)
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateWith(ctx, attendee, emails); err != nil {
		return nil, err
	}

	// Validate and save question answers if provided.
	if len(req.Answers) > 0 && s.validateAnswers != nil {
		if err := s.validateAnswers(ctx, attendee.ID, ev.ID, req.Answers); err != nil {
			return nil, err
		}
	}

	if s.onRSVPCreated != nil {
		s.onRSVPCreated(ctx, ev.ID, attendee)
	}

	return attendee, nil
}

// RsvpWithEvent bundles an attendee with their event for the public RSVP page.
// It uses PublicEvent to avoid leaking internal fields to unauthenticated users.
type RsvpWithEvent struct {
	Attendee         *Attendee          `json:"attendee"`
	Event            *event.PublicEvent `json:"event"`
	Invite           *invite.InviteCard `json:"invite,omitempty"`
	Attendance       *PublicAttendance  `json:"attendance,omitempty"`
	ShareToken       string             `json:"shareToken,omitempty"`
	WaitlistPosition *int               `json:"waitlistPosition,omitempty"`
	Questions        any                `json:"questions,omitempty"`
	Answers          any                `json:"answers,omitempty"`
	SignupLists      any                `json:"signupLists,omitempty"`
}

// GetByID retrieves an attendee by ID. It returns nil when there is none.
func (s *Service) GetByID(ctx context.Context, attendeeID string) (*Attendee, error) {
	return s.store.FindByID(ctx, attendeeID)
}

// GetByToken retrieves an attendee by their RSVP token.
func (s *Service) GetByToken(ctx context.Context, rsvpToken string) (*Attendee, error) {
	a, err := s.store.FindByRSVPToken(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("rsvp not found")
	}
	return a, nil
}

// GetByTokenWithEvent retrieves an attendee and their associated event.
func (s *Service) GetByTokenWithEvent(ctx context.Context, rsvpToken string) (*RsvpWithEvent, error) {
	a, err := s.store.FindByRSVPToken(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("rsvp not found")
	}

	ev, err := s.eventService.GetByID(ctx, a.EventID)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}

	result := &RsvpWithEvent{
		Attendee:   a,
		Event:      ev.ToPublic(),
		ShareToken: ev.ShareToken,
	}

	// A missing or unavailable design should not prevent guests from managing their RSVP.
	if card, err := s.inviteService.GetByEventID(ctx, ev.ID); err == nil {
		result.Invite = card
	}

	if ev.ShowHeadcount || ev.ShowGuestList {
		headcount, names, err := s.store.GetPublicAttendance(ctx, a.EventID)
		if err != nil {
			return nil, fmt.Errorf("get public attendance: %w", err)
		}
		attendance := &PublicAttendance{}
		if ev.ShowHeadcount {
			attendance.Headcount = headcount
		}
		if ev.ShowGuestList {
			attendance.Names = names
		}
		result.Attendance = attendance
	}

	// Populate capacity info on the public event.
	if ev.MaxCapacity != nil {
		headcount, _, err := s.store.GetPublicAttendance(ctx, a.EventID)
		if err == nil {
			spotsLeft := *ev.MaxCapacity - headcount
			if spotsLeft < 0 {
				spotsLeft = 0
			}
			// Only expose capacity details when headcount visibility is enabled.
			if ev.ShowHeadcount {
				result.Event.MaxCapacity = ev.MaxCapacity
				result.Event.SpotsLeft = &spotsLeft
			}
			result.Event.AtCapacity = spotsLeft <= 0
		}
	}

	// Include waitlist position for waitlisted attendees.
	if a.RSVPStatus == "waitlisted" {
		pos, err := s.store.GetWaitlistPosition(ctx, a.EventID, a.ID)
		if err == nil {
			result.WaitlistPosition = &pos
		}
	}

	// Include custom questions and the attendee's answers.
	if s.listQuestions != nil {
		questions, err := s.listQuestions(ctx, a.EventID)
		if err == nil && questions != nil {
			result.Questions = questions
		}
	}
	if s.getAnswers != nil {
		answers, err := s.getAnswers(ctx, a.ID)
		if err == nil && answers != nil {
			result.Answers = answers
		}
	}
	if s.signupLists != nil {
		lists, err := s.signupLists(ctx, ev, a)
		if err != nil {
			// The guest can still see and change the reply.
			s.logger.Error().Err(err).Str("event_id", ev.ID).Msg("failed to read the sign-up lists")
		} else if lists != nil {
			result.SignupLists = lists
		}
	}

	return result, nil
}

// validateChildren checks that the number of children fits in a party of one
// guest plus plusOnes. All members can be children, because a parent can RSVP
// for a child and not attend.
func validateChildren(children, plusOnes int) error {
	if children < 0 {
		return validationErrorf("children must not be negative")
	}
	if children > 1+plusOnes {
		return validationErrorf("children must not be more than the number of people in the party (%d)", 1+plusOnes)
	}
	return nil
}

// declines reports whether the guest does not come after an update to status,
// which is nil when the update leaves it alone.
func declines(status *string, a *Attendee) bool {
	if status != nil {
		return *status == "declined"
	}
	return a.RSVPStatus == "declined"
}

// ErrChanged means that an RSVP is not what UpdateOptions.Only says.
var ErrChanged = errors.New("the RSVP was changed in the meantime")

// UpdateOptions says how an update differs from one that a guest makes on the
// RSVP page.
type UpdateOptions struct {
	// ByHost is an update that the host makes: also after the RSVP deadline,
	// with the names of people when the event does not ask for them, and without
	// the answers to required questions.
	ByHost bool
	// Only enters the update into the RSVP as it is here. If it was changed since,
	// nothing happens and the error is ErrChanged. It can be nil.
	Only *Attendee
	// Also returns work to commit together with the update, for the RSVP as it is
	// going to be stored. It can be nil.
	Also func(*Attendee) (database.TxFunc, error)
}

// UpdateByToken applies partial updates to an RSVP identified by its token.
func (s *Service) UpdateByToken(ctx context.Context, rsvpToken string, req UpdateRSVPRequest) (*Attendee, error) {
	return s.UpdateByTokenWith(ctx, rsvpToken, req, UpdateOptions{})
}

// UpdateByTokenWith is UpdateByToken with options.
func (s *Service) UpdateByTokenWith(ctx context.Context, rsvpToken string, req UpdateRSVPRequest, opts UpdateOptions) (*Attendee, error) {
	a, err := s.store.FindByRSVPToken(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("rsvp not found")
	}

	// Check if RSVPs are closed for this event (deadline enforcement).
	ev, err := s.eventService.GetByID(ctx, a.EventID)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	if !opts.ByHost && ev.RSVPDeadline != nil && time.Now().UTC().After(*ev.RSVPDeadline) {
		return nil, validationErrorf("RSVPs are closed")
	}

	// Capacity enforcement for UpdateByToken. Another change to this party can
	// have finished while this one waited, so the guest is read again.
	if ev.MaxCapacity != nil {
		mu := getEventMutex(ev.ID)
		mu.Lock()
		defer mu.Unlock()
		if a, err = s.GetByToken(ctx, rsvpToken); err != nil {
			return nil, err
		}
	}

	// Public updates may only use attending, maybe, or declined.
	if req.RSVPStatus != nil {
		if *req.RSVPStatus != "attending" && *req.RSVPStatus != "maybe" && *req.RSVPStatus != "declined" {
			return nil, validationErrorf("invalid rsvpStatus: must be attending, maybe, or declined")
		}
	}
	// People whom the host named can be changed also when the event does not ask.
	// Nobody else comes along with a guest who declines, so nothing is missing.
	declined := declines(req.RSVPStatus, a)
	if declined || !opts.ByHost && !ev.NamedGuestsEnabled && len(a.People) == 0 {
		req.People = nil
	}
	party := *a
	if err := s.changeParty(ctx, ev, &party, req.PlusOnes, req.Children, req.People, opts.ByHost); err != nil {
		return nil, err
	}

	// Prevent waitlisted guests from changing directly to attending.
	if a.RSVPStatus == "waitlisted" && req.RSVPStatus != nil && *req.RSVPStatus == "attending" {
		return nil, validationErrorf("waitlisted guests cannot change to attending directly")
	}

	oldStatus, oldPlusOnes := a.RSVPStatus, a.PlusOnes

	if req.RSVPStatus != nil && *req.RSVPStatus == "attending" && ev.MaxCapacity != nil {
		if a.RSVPStatus != "attending" {
			// Changing TO attending from a non-attending status.
			stats, err := s.store.GetStats(ctx, a.EventID)
			if err != nil {
				return nil, fmt.Errorf("check capacity: %w", err)
			}
			if stats.AttendingHeadcount+1+party.PlusOnes > *ev.MaxCapacity {
				// Join the waitlist, as a public submission does. An imported
				// (pending) guest gives the first reply here.
				if !ev.WaitlistEnabled {
					return nil, validationErrorf("Event is at capacity")
				}
				waitlisted := "waitlisted"
				req.RSVPStatus = &waitlisted
			}
		} else if party.PlusOnes > a.PlusOnes {
			// Already attending but increasing plus-ones.
			stats, err := s.store.GetStats(ctx, a.EventID)
			if err != nil {
				return nil, fmt.Errorf("check capacity: %w", err)
			}
			additional := party.PlusOnes - a.PlusOnes
			if stats.AttendingHeadcount+additional > *ev.MaxCapacity {
				return nil, validationErrorf("Event is at capacity")
			}
		}
	} else if a.RSVPStatus == "attending" && ev.MaxCapacity != nil && party.PlusOnes > a.PlusOnes {
		// Status not changing but plus-ones increasing while already attending.
		stats, err := s.store.GetStats(ctx, a.EventID)
		if err != nil {
			return nil, fmt.Errorf("check capacity: %w", err)
		}
		additional := party.PlusOnes - a.PlusOnes
		if stats.AttendingHeadcount+additional > *ev.MaxCapacity {
			return nil, validationErrorf("Event is at capacity")
		}
	}

	// Validate field lengths and formats for UpdateByToken.
	if req.Name != nil {
		if *req.Name == "" {
			return nil, validationErrorf("name is required")
		}
		if len(*req.Name) > maxNameLen {
			return nil, validationErrorf("name must be %d characters or less", maxNameLen)
		}
	}
	if req.DietaryNotes != nil && len(*req.DietaryNotes) > maxDietaryNotesLen {
		return nil, validationErrorf("dietaryNotes must be %d characters or less", maxDietaryNotesLen)
	}

	if req.Answers != nil && s.checkAnswers != nil {
		if err := s.checkAnswers(ctx, a.ID, a.EventID, req.Answers, !declined && !opts.ByHost); err != nil {
			return nil, err
		}
	}

	if req.Name != nil {
		a.Name = *req.Name
	}
	if req.RSVPStatus != nil {
		// Validation already done above — only attending/maybe/declined allowed,
		// or waitlisted when the capacity check set it.
		a.RSVPStatus = *req.RSVPStatus
	}
	if req.DietaryNotes != nil {
		a.DietaryNotes = *req.DietaryNotes
	}
	a.PlusOnes, a.Children, a.People = party.PlusOnes, party.Children, party.People
	if a.RSVPStatus == "declined" {
		a.PlusOnes, a.Children, a.People = 0, 0, nil
	}

	var also database.TxFunc
	if opts.Also != nil {
		if also, err = opts.Also(a); err != nil {
			return nil, err
		}
	}
	if err := s.store.updateOnly(ctx, a, opts.Only, also); err != nil {
		return nil, err
	}

	// Validate and save question answers if provided.
	if len(req.Answers) > 0 && s.validateAnswers != nil {
		if err := s.validateAnswers(ctx, a.ID, a.EventID, req.Answers); err != nil {
			return nil, err
		}
	}

	// If a spot was freed, by the guest or by one of the party, promote from
	// waitlist.
	if oldStatus == "attending" && (a.RSVPStatus != "attending" || a.PlusOnes < oldPlusOnes) {
		s.promoteWaitlistLoop(ctx, a.EventID)
	}

	return a, nil
}

// ListByEvent retrieves all attendees for a given event.
func (s *Service) ListByEvent(ctx context.Context, eventID string) ([]*Attendee, error) {
	attendees, err := s.store.FindByEventID(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if attendees == nil {
		attendees = []*Attendee{}
	}
	return attendees, nil
}

// ListWithAnswers retrieves all attendees for a given event with their answers
// to its questions, which are nil when there are none.
func (s *Service) ListWithAnswers(ctx context.Context, eventID string) ([]*Attendee, *ExportQuestionsData, error) {
	attendees, err := s.ListByEvent(ctx, eventID)
	if err != nil {
		return nil, nil, err
	}
	questions, err := s.GetExportQuestions(ctx, eventID)
	if err != nil {
		return nil, nil, fmt.Errorf("list answers: %w", err)
	}
	if questions != nil {
		for _, a := range attendees {
			a.Answers = questions.AnswersByAttendee[a.ID]
		}
	}
	return attendees, questions, nil
}

// GetStats returns aggregate RSVP statistics for an event.
func (s *Service) GetStats(ctx context.Context, eventID string) (*RSVPStats, error) {
	return s.store.GetStats(ctx, eventID)
}

// GetEventForCalendar retrieves event data for calendar generation by share token.
// Only published events are returned.
func (s *Service) GetEventForCalendar(ctx context.Context, shareToken string) (*calendar.EventData, error) {
	ev, err := s.eventService.GetByShareToken(ctx, shareToken)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return nil, fmt.Errorf("event not found")
	}

	var inviteURL string
	if s.baseURL != "" {
		inviteURL = s.baseURL + "/i/" + shareToken
	}

	return &calendar.EventData{
		ID:          ev.ID,
		Title:       ev.Title,
		Description: ev.Description,
		Location:    ev.Location,
		EventDate:   ev.EventDate,
		EndDate:     ev.EndDate,
		Timezone:    ev.Timezone,
		URL:         inviteURL,
	}, nil
}

// GetEventByID retrieves an event by its ID. This is used by the handler
// for operations that need event data (e.g., CSV export filename).
func (s *Service) GetEventByID(ctx context.Context, eventID string) (*event.Event, error) {
	return s.eventService.GetByID(ctx, eventID)
}

// RemoveAttendee deletes an attendee from an event. When the event has a
// capacity limit, the attendee status is read under the per-event mutex to
// prevent TOCTOU races with concurrent status changes.
func (s *Service) RemoveAttendee(ctx context.Context, eventID, attendeeID string) error {
	// Look up the event to check if it has a capacity limit.
	ev, err := s.eventService.GetByID(ctx, eventID)
	if err != nil {
		return fmt.Errorf("event not found")
	}

	// Acquire the per-event mutex unconditionally when capacity is set.
	// This ensures the FindByID read and the Delete happen atomically
	// with respect to concurrent SubmitRSVP/UpdateByToken calls.
	if ev.MaxCapacity != nil {
		mu := getEventMutex(eventID)
		mu.Lock()
		defer mu.Unlock()
	}

	a, err := s.store.FindByID(ctx, attendeeID)
	if err != nil {
		return err
	}
	if a == nil {
		return fmt.Errorf("attendee not found")
	}
	if a.EventID != eventID {
		return fmt.Errorf("attendee does not belong to this event")
	}
	wasAttending := a.RSVPStatus == "attending"

	if err := s.store.Delete(ctx, attendeeID); err != nil {
		return err
	}
	// If an attending attendee was removed, promote from waitlist.
	if wasAttending {
		s.promoteWaitlistLoop(ctx, eventID)
	}
	return nil
}

// UpdateAttendeeAsOrganizer applies partial updates to an attendee as the
// event organizer. Unlike attendee self-service, this allows editing contact
// fields (email, phone). When the event has a capacity limit and the update
// changes an attendee to "attending", the per-event mutex is acquired and
// capacity is re-checked to prevent races with concurrent SubmitRSVP calls.
func (s *Service) UpdateAttendeeAsOrganizer(ctx context.Context, eventID, attendeeID string, req OrganizerUpdateAttendeeRequest) (*Attendee, error) {
	// Look up the event to check capacity constraints.
	ev, err := s.eventService.GetByID(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}

	// Acquire per-event mutex for capacity-limited events to prevent
	// races with concurrent SubmitRSVP/UpdateByToken calls.
	if ev.MaxCapacity != nil {
		mu := getEventMutex(eventID)
		mu.Lock()
		defer mu.Unlock()
	}

	a, err := s.store.FindByID(ctx, attendeeID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("attendee not found")
	}
	if a.EventID != eventID {
		return nil, fmt.Errorf("attendee does not belong to this event")
	}
	if declines(req.RSVPStatus, a) {
		req.People = nil
	}
	// The organizer can name people also when the event does not ask guests to.
	party := *a
	if err := s.changeParty(ctx, ev, &party, req.PlusOnes, req.Children, req.People, false); err != nil {
		return nil, err
	}

	oldStatus, oldPlusOnes := a.RSVPStatus, a.PlusOnes

	// Validate field lengths and formats for organizer updates.
	if req.Name != nil {
		if *req.Name == "" {
			return nil, validationErrorf("name is required")
		}
		if len(*req.Name) > maxNameLen {
			return nil, validationErrorf("name must be %d characters or less", maxNameLen)
		}
	}
	if req.Email != nil && *req.Email != "" {
		if len(*req.Email) > maxEmailLen {
			return nil, validationErrorf("email must be %d characters or less", maxEmailLen)
		}
		if !security.ValidateEmail(*req.Email) {
			return nil, validationErrorf("invalid email format")
		}
		// Only for a new address: guests who already share one, stored in two
		// spellings by an older version, can still be edited.
		if a.Email == nil || *a.Email != *req.Email {
			taken, err := s.store.EmailTaken(ctx, eventID, *req.Email, a.ID)
			if err != nil {
				return nil, err
			}
			if taken {
				return nil, validationErrorf("another guest already has this email")
			}
		}
	}
	if req.Phone != nil && *req.Phone != "" {
		normalized := security.NormalizePhone(*req.Phone)
		req.Phone = &normalized
		if len(*req.Phone) > maxPhoneLen {
			return nil, validationErrorf("phone must be %d characters or less", maxPhoneLen)
		}
		if !security.ValidatePhone(*req.Phone) {
			return nil, validationErrorf("invalid phone format: include your country code (e.g. +14155552671)")
		}
		if a.Phone == nil || *a.Phone != *req.Phone {
			other, err := s.store.FindByEventAndPhone(ctx, eventID, *req.Phone)
			if err != nil {
				return nil, err
			}
			if other != nil && other.ID != a.ID {
				return nil, validationErrorf("another guest already has this phone number")
			}
		}
	}
	if req.DietaryNotes != nil && len(*req.DietaryNotes) > maxDietaryNotesLen {
		return nil, validationErrorf("dietaryNotes must be %d characters or less", maxDietaryNotesLen)
	}

	// Check capacity when promoting to "attending" status.
	if req.RSVPStatus != nil && *req.RSVPStatus == "attending" && ev.MaxCapacity != nil && a.RSVPStatus != "attending" {
		stats, err := s.store.GetStats(ctx, eventID)
		if err != nil {
			return nil, fmt.Errorf("check capacity: %w", err)
		}
		if stats.AttendingHeadcount+1+party.PlusOnes > *ev.MaxCapacity {
			return nil, validationErrorf("Event is at capacity")
		}
	}

	if req.Name != nil {
		a.Name = *req.Name
	}
	if req.Email != nil {
		a.Email = req.Email
	}
	if req.Phone != nil {
		a.Phone = req.Phone
	}
	if req.RSVPStatus != nil {
		if !isValidRSVPStatus(*req.RSVPStatus) {
			return nil, validationErrorf("invalid rsvpStatus: must be attending, maybe, declined, pending, or waitlisted")
		}
		a.RSVPStatus = *req.RSVPStatus
	}
	if req.DietaryNotes != nil {
		a.DietaryNotes = *req.DietaryNotes
	}
	a.PlusOnes, a.Children, a.People = party.PlusOnes, party.Children, party.People
	if a.RSVPStatus == "declined" {
		a.PlusOnes, a.Children, a.People = 0, 0, nil
	}

	if err := s.store.Update(ctx, a); err != nil {
		return nil, err
	}

	// If a spot was freed, promote from waitlist.
	if oldStatus == "attending" && (a.RSVPStatus != "attending" || a.PlusOnes < oldPlusOnes) {
		s.promoteWaitlistLoop(ctx, eventID)
	}

	return a, nil
}

// PromoteAttendee manually promotes a waitlisted attendee to attending status.
// This is an organizer-only action that bypasses capacity checks.
func (s *Service) PromoteAttendee(ctx context.Context, eventID, attendeeID string) (*Attendee, error) {
	a, err := s.store.FindByID(ctx, attendeeID)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("attendee not found")
	}
	if a.EventID != eventID {
		return nil, fmt.Errorf("attendee does not belong to this event")
	}
	if a.RSVPStatus != "waitlisted" {
		return nil, validationErrorf("attendee is not waitlisted")
	}

	a.RSVPStatus = "attending"
	a.UpdatedAt = time.Now().UTC()
	email, err := s.prepareEmail(ctx, s.notifyWaitlistPromotion, eventID, a)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateWith(ctx, a, email); err != nil {
		return nil, err
	}

	return a, nil
}

// promoteFromWaitlist promotes the first eligible waitlisted attendee to attending.
func (s *Service) promoteFromWaitlist(ctx context.Context, eventID string) (*Attendee, error) {
	ev, err := s.eventService.GetByID(ctx, eventID)
	if err != nil || ev.MaxCapacity == nil || !ev.WaitlistEnabled {
		return nil, nil
	}
	// After the start, nobody expects to be told that there is a place.
	if !time.Now().Before(ev.EventDate) {
		return nil, nil
	}

	stats, err := s.store.GetStats(ctx, eventID)
	if err != nil {
		return nil, err
	}

	if stats.AttendingHeadcount >= *ev.MaxCapacity {
		return nil, nil // Still at capacity
	}

	waitlisted, err := s.store.FindFirstWaitlisted(ctx, eventID)
	if err != nil || waitlisted == nil {
		return nil, err
	}

	// Check if promoting this guest (with their plus-ones) would exceed capacity.
	if stats.AttendingHeadcount+1+waitlisted.PlusOnes > *ev.MaxCapacity {
		return nil, nil // This guest's party is too large, skip
	}

	waitlisted.RSVPStatus = "attending"
	waitlisted.UpdatedAt = time.Now().UTC()
	email, err := s.prepareEmail(ctx, s.notifyWaitlistPromotion, eventID, waitlisted)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateWith(ctx, waitlisted, email); err != nil {
		return nil, err
	}

	return waitlisted, nil
}

// promoteWaitlistLoop repeatedly promotes waitlisted attendees until no more
// spots are available or no eligible attendees remain.
func (s *Service) promoteWaitlistLoop(ctx context.Context, eventID string) {
	for {
		promoted, err := s.promoteFromWaitlist(ctx, eventID)
		if err != nil || promoted == nil {
			break
		}
	}
}

// SendRSVPLookupEmail sends a magic link email to the attendee so they can
// access their RSVP. It always returns nil to prevent email enumeration —
// callers cannot distinguish "email found" from "email not found".
// Returns an error only for invalid share tokens (unpublished/missing events).
func (s *Service) SendRSVPLookupEmail(ctx context.Context, shareToken, email string) error {
	ev, err := s.eventService.GetByShareToken(ctx, shareToken)
	if err != nil {
		return fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return fmt.Errorf("event not found")
	}

	a, err := s.store.FindByEventAndEmail(ctx, ev.ID, email)
	if err != nil || a == nil || a.Email == nil {
		// Silently succeed to prevent email enumeration.
		return nil
	}
	if s.queueLookup == nil {
		return nil
	}
	htmlBody, plainBody, err := templates.RenderRSVPLookup(ev.Title, s.baseURL+"/r/"+a.RSVPToken)
	if err != nil {
		s.logger.Error().Err(err).Msg("rsvp lookup: failed to render template")
		return nil
	}
	// The answer does not wait, or its timing would tell who is on the list.
	go func() {
		if err := s.queueLookup(context.WithoutCancel(ctx), ev.ID, a, "Your RSVP Link — "+ev.Title, htmlBody, plainBody); err != nil {
			s.logger.Error().Err(err).Str("attendee_id", a.ID).Msg("rsvp lookup: failed to queue email")
		}
	}()

	return nil
}

// isValidRSVPStatus checks whether the given status is one of the allowed values.
func isValidRSVPStatus(status string) bool {
	switch status {
	case "attending", "maybe", "declined", "pending", "waitlisted":
		return true
	default:
		return false
	}
}

// generateBase62Token generates a random token of the given length using base62
// characters (0-9, a-z, A-Z).
func generateBase62Token(length int) (string, error) {
	// max is the largest multiple of the alphabet size that fits in a byte.
	// Rejecting random bytes >= max eliminates the modulo bias that would
	// otherwise favor the first (256 % len(base62Chars)) characters.
	const max = 256 - (256 % len(base62Chars))
	out := make([]byte, length)
	buf := make([]byte, length)
	for i := 0; i < length; {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("read random bytes: %w", err)
		}
		for _, b := range buf {
			if int(b) >= max {
				continue
			}
			out[i] = base62Chars[int(b)%len(base62Chars)]
			i++
			if i == length {
				break
			}
		}
	}
	return string(out), nil
}
