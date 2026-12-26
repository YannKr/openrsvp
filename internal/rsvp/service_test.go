package rsvp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/invite"
	"github.com/yannkr/openrsvp/internal/question"
	"github.com/yannkr/openrsvp/internal/testutil"
)

func setupRSVP(t testing.TB) (*Service, *event.Service, *auth.Store) {
	t.Helper()
	db := testutil.NewTestDB(t)
	cfg := testutil.TestConfig()

	authStore := auth.NewStore(db)
	eventStore := event.NewStore(db)
	eventSvc := event.NewService(eventStore, cfg.DefaultRetentionDays)
	inviteStore := invite.NewStore(db)
	inviteSvc := invite.NewService(inviteStore, t.TempDir())
	rsvpStore := NewStore(db)
	logger := zerolog.New(os.Stderr).With().Timestamp().Logger()
	svc := NewService(rsvpStore, eventSvc, inviteSvc, logger)

	return svc, eventSvc, authStore
}

func createPublishedEvent(t testing.TB, eventSvc *event.Service, orgID string) *event.Event {
	t.Helper()
	ctx := context.Background()
	ev, err := eventSvc.Create(ctx, orgID, event.CreateEventRequest{
		Title: "Test Event", EventDate: "2026-06-15T14:00",
	})
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	return published
}

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestSubmitRSVP(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name:       "Alice",
		Email:      strPtr("alice@example.com"),
		RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "Alice", attendee.Name)
	assert.Equal(t, "attending", attendee.RSVPStatus)
	assert.NotEmpty(t, attendee.RSVPToken)
	assert.Equal(t, "email", attendee.ContactMethod)
}

func TestSubmitRSVPDuplicateEmail(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	first, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	emailSent := make(chan string, 1)
	svc.SetQueueLookup(func(_ context.Context, _ string, a *Attendee, _, _, plainBody string) error {
		emailSent <- plainBody
		return nil
	})

	// A second submission with the same email must not overwrite the RSVP or
	// return its token: anyone who knows the address could otherwise take it
	// over. The manage link goes to the inbox of the owner instead.
	second, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice Updated", Email: strPtr("alice@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)
	assert.Empty(t, second.RSVPToken)
	assert.Empty(t, second.ID)

	stored, err := svc.GetByToken(ctx, first.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "Alice", stored.Name)
	assert.Equal(t, "attending", stored.RSVPStatus)

	select {
	case body := <-emailSent:
		assert.Contains(t, body, first.RSVPToken)
	case <-time.After(2 * time.Second):
		t.Fatal("expected lookup email to be sent")
	}
}

func TestSubmitRSVPDuplicatePhone(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	svc.SetSMSEnabled(true)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	cr := "email_or_phone"
	raw, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Test Event", EventDate: "2026-06-15T14:00", ContactRequirement: &cr,
	})
	require.NoError(t, err)
	ev, err := eventSvc.Publish(ctx, raw.ID, org.ID)
	require.NoError(t, err)

	first, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Phone: strPtr("+15551234567"), RSVPStatus: "attending", ContactMethod: "sms",
	})
	require.NoError(t, err)

	second, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob Updated", Phone: strPtr("+15551234567"), RSVPStatus: "declined", ContactMethod: "sms",
	})
	require.NoError(t, err)
	assert.Empty(t, second.RSVPToken)

	stored, err := svc.GetByToken(ctx, first.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "Bob", stored.Name)
	assert.Equal(t, "attending", stored.RSVPStatus)
}

func TestSubmitRSVPUnpublishedEvent(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Draft Event", EventDate: "2026-06-15T14:00",
	})
	require.NoError(t, err)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not accepting RSVPs")
}

func TestSubmitRSVPMissingName(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "name is required")
}

func TestSubmitRSVPInvalidStatus(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "invalid",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid rsvpStatus")
}

func TestGetPublicInvite(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	assert.Equal(t, ev.Title, data.Event.Title)
	assert.NotNil(t, data.Invite)
	assert.Equal(t, "balloon-party", data.Invite.TemplateID)
}

func TestGetPublicInviteDraftEvent(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Draft", EventDate: "2026-06-15T14:00",
	})
	require.NoError(t, err)

	_, err = svc.GetPublicInvite(ctx, ev.ShareToken)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "event not found")
}

func TestGetRSVPByToken(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	found, err := svc.GetByToken(ctx, attendee.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, attendee.ID, found.ID)
}

func TestUpdateRSVPByToken(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	newStatus := "maybe"
	newNotes := "Vegan"
	newPlusOnes := 2
	updated, err := svc.UpdateByToken(ctx, attendee.RSVPToken, UpdateRSVPRequest{
		RSVPStatus:   &newStatus,
		DietaryNotes: &newNotes,
		PlusOnes:     &newPlusOnes,
	})
	require.NoError(t, err)
	assert.Equal(t, "maybe", updated.RSVPStatus)
	assert.Equal(t, "Vegan", updated.DietaryNotes)
	assert.Equal(t, 2, updated.PlusOnes)

	// Declining zeroes out plus ones.
	declinedStatus := "declined"
	declined, err := svc.UpdateByToken(ctx, attendee.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: &declinedStatus,
	})
	require.NoError(t, err)
	assert.Equal(t, "declined", declined.RSVPStatus)
	assert.Equal(t, 0, declined.PlusOnes)
}

func TestListAttendeesByEvent(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)

	attendees, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	assert.Len(t, attendees, 2)
}

func TestGetStats(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 2,
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Email: strPtr("carol@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Dave", Email: strPtr("dave@example.com"), RSVPStatus: "declined",
	})
	require.NoError(t, err)

	stats, err := svc.GetStats(ctx, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Attending)
	assert.Equal(t, 5, stats.AttendingHeadcount) // 2 attendees + 2 + 1 plus ones
	assert.Equal(t, 1, stats.Maybe)
	assert.Equal(t, 1, stats.MaybeHeadcount)
	assert.Equal(t, 1, stats.Declined)
	assert.Equal(t, 0, stats.Pending)
	assert.Equal(t, 4, stats.Total)
	assert.Equal(t, 6, stats.TotalHeadcount) // excludes declined: 2+2+1 attending + 1 maybe
}

func TestRemoveAttendee(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	err = svc.RemoveAttendee(ctx, ev.ID, attendee.ID)
	require.NoError(t, err)

	attendees, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	assert.Empty(t, attendees)
}

func createPublishedEventWithContactReq(t *testing.T, eventSvc *event.Service, orgID, contactReq string) *event.Event {
	t.Helper()
	ctx := context.Background()
	cr := contactReq
	ev, err := eventSvc.Create(ctx, orgID, event.CreateEventRequest{
		Title:              "Test Event",
		EventDate:          "2026-06-15T14:00",
		ContactRequirement: &cr,
	})
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	return published
}

func TestSubmitRSVPContactRequirementEmail(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEventWithContactReq(t, eventSvc, org.ID, "email")

	// Email only — should succeed with email.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	assert.NoError(t, err)

	// Phone only — should fail.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Phone: strPtr("+15551234567"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "email is required")
}

func TestSubmitRSVPContactRequirementPhone(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	svc.SetSMSEnabled(true)
	eventSvc.SetSMSEnabled(true)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEventWithContactReq(t, eventSvc, org.ID, "phone")

	// Phone only — should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Phone: strPtr("+15551234567"), RSVPStatus: "attending", ContactMethod: "sms",
	})
	assert.NoError(t, err)

	// Email only — should fail.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "phone is required")
}

func TestSubmitRSVPContactRequirementBoth(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	svc.SetSMSEnabled(true)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEventWithContactReq(t, eventSvc, org.ID, "email_and_phone")

	// Both provided — should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), Phone: strPtr("+15551234567"), RSVPStatus: "attending",
	})
	assert.NoError(t, err)

	// Email only — should fail.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "phone is required")

	// Phone only — should fail.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Phone: strPtr("+15559876543"), RSVPStatus: "attending", ContactMethod: "sms",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "email is required")
}

func TestSubmitRSVPContactRequirementEmailOrPhone(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	svc.SetSMSEnabled(true)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEventWithContactReq(t, eventSvc, org.ID, "email_or_phone")

	// Email only — should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	assert.NoError(t, err)

	// Phone only — should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Phone: strPtr("+15551234567"), RSVPStatus: "attending", ContactMethod: "sms",
	})
	assert.NoError(t, err)

	// Neither — should fail.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "email or phone is required")
}

func TestUpdateAttendeeAsOrganizer(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	updated, err := svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, attendee.ID, OrganizerUpdateAttendeeRequest{
		Name:         strPtr("Alice Smith"),
		Email:        strPtr("alice.smith@example.com"),
		RSVPStatus:   strPtr("maybe"),
		DietaryNotes: strPtr("Vegetarian"),
		PlusOnes:     intPtr(3),
	})
	require.NoError(t, err)
	assert.Equal(t, "Alice Smith", updated.Name)
	assert.Equal(t, "alice.smith@example.com", *updated.Email)
	assert.Equal(t, "maybe", updated.RSVPStatus)
	assert.Equal(t, "Vegetarian", updated.DietaryNotes)
	assert.Equal(t, 3, updated.PlusOnes)
}

func TestUpdateAttendeeAsOrganizerWrongEvent(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev1 := createPublishedEvent(t, eventSvc, org.ID)

	ev2, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Other Event", EventDate: "2026-07-15T14:00",
	})
	require.NoError(t, err)

	attendee, err := svc.SubmitRSVP(ctx, ev1.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev2.ID, attendee.ID, OrganizerUpdateAttendeeRequest{
		RSVPStatus: strPtr("declined"),
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not belong to this event")
}

func TestUpdateAttendeeAsOrganizerInvalidStatus(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, attendee.ID, OrganizerUpdateAttendeeRequest{
		RSVPStatus: strPtr("invalid"),
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid rsvpStatus")
}

func TestSendRSVPLookupEmailSendsEmail(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)
	svc.SetBaseURL("https://example.com")

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Track whether email was sent.
	emailSent := make(chan string, 1)
	svc.SetQueueLookup(func(_ context.Context, _ string, a *Attendee, _, _, plainBody string) error {
		emailSent <- *a.Email
		return nil
	})

	err = svc.SendRSVPLookupEmail(ctx, ev.ShareToken, "alice@example.com")
	require.NoError(t, err)

	// Wait for async email send.
	select {
	case to := <-emailSent:
		assert.Equal(t, "alice@example.com", to)
	case <-time.After(2 * time.Second):
		t.Fatal("expected email to be sent")
	}
}

func TestSendRSVPLookupEmailNotFoundNoError(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	// Looking up a non-existent email should return nil (no enumeration).
	err = svc.SendRSVPLookupEmail(ctx, ev.ShareToken, "nobody@example.com")
	assert.NoError(t, err)
}

func TestSendRSVPLookupEmailUnpublished(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Draft Event", EventDate: "2026-06-15T14:00",
	})
	require.NoError(t, err)

	err = svc.SendRSVPLookupEmail(ctx, ev.ShareToken, "alice@example.com")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "event not found")
}

func boolPtr(b bool) *bool { return &b }

func TestGetPublicAttendanceNoAttendees(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00",
		ShowHeadcount: boolPtr(true),
		ShowGuestList: boolPtr(true),
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	require.NotNil(t, data.Attendance)
	assert.Equal(t, 0, data.Attendance.Headcount)
	assert.Empty(t, data.Attendance.Names)
}

func TestGetPublicAttendanceWithAttendees(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00",
		ShowHeadcount: boolPtr(true),
		ShowGuestList: boolPtr(true),
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 2,
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Email: strPtr("carol@example.com"), RSVPStatus: "declined",
	})
	require.NoError(t, err)
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Dave", Email: strPtr("dave@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	require.NotNil(t, data.Attendance)
	// Headcount = Alice(1+2) + Bob(1+1) = 5 (only attending)
	assert.Equal(t, 5, data.Attendance.Headcount)
	// Names = only attending, sorted alphabetically
	assert.Equal(t, []string{"Alice", "Bob"}, data.Attendance.Names)
}

func TestGetPublicAttendanceHeadcountOnly(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00",
		ShowHeadcount: boolPtr(true),
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	require.NotNil(t, data.Attendance)
	assert.Equal(t, 1, data.Attendance.Headcount)
	assert.Nil(t, data.Attendance.Names)
}

func TestGetPublicAttendanceGuestListOnly(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00",
		ShowGuestList: boolPtr(true),
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	require.NotNil(t, data.Attendance)
	assert.Equal(t, 0, data.Attendance.Headcount)
	assert.Equal(t, []string{"Alice"}, data.Attendance.Names)
}

func TestGetPublicAttendanceDisabled(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Both visibility flags off (default).
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)
	assert.Nil(t, data.Attendance)
}

func TestGetByTokenWithEventIncludesSavedInvite(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	_, err = svc.ExecuteCSVImport(ctx, ev.ID, org.ID, CSVImportRequest{Rows: []CSVImportRow{
		{Name: "Alice", Email: "alice@example.com"},
	}})
	require.NoError(t, err)
	attendees, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	require.Len(t, attendees, 1)
	token := attendees[0].RSVPToken

	withoutCard, err := svc.GetByTokenWithEvent(ctx, token)
	require.NoError(t, err)
	withoutCardJSON, err := json.Marshal(withoutCard)
	require.NoError(t, err)
	assert.NotContains(t, string(withoutCardJSON), `"invite":`)

	_, err = svc.inviteService.Save(ctx, ev.ID, invite.SaveInviteRequest{
		TemplateID: "confetti",
		Heading:    "Come celebrate!",
		Body:       "Join us in the garden.",
	})
	require.NoError(t, err)
	personalized, err := svc.GetByTokenWithEvent(ctx, token)
	require.NoError(t, err)
	public, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)

	privateJSON, err := json.Marshal(personalized)
	require.NoError(t, err)
	var response struct {
		Invite *invite.InviteCard `json:"invite"`
	}
	require.NoError(t, json.Unmarshal(privateJSON, &response))
	assert.Equal(t, public.Invite, response.Invite)
	assert.Equal(t, attendees[0].ID, personalized.Attendee.ID)
}

func TestGetByTokenWithEventIncludesAttendance(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00",
		ShowHeadcount: boolPtr(true),
		ShowGuestList: boolPtr(true),
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)

	result, err := svc.GetByTokenWithEvent(ctx, attendee.RSVPToken)
	require.NoError(t, err)
	require.NotNil(t, result.Attendance)
	assert.Equal(t, 2, result.Attendance.Headcount) // 1 + 1 plus one
	assert.Equal(t, []string{"Alice"}, result.Attendance.Names)
}

func TestRemoveAttendeeWrongEvent(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev1 := createPublishedEvent(t, eventSvc, org.ID)

	ev2, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Other Event", EventDate: "2026-07-15T14:00",
	})
	require.NoError(t, err)

	attendee, err := svc.SubmitRSVP(ctx, ev1.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	err = svc.RemoveAttendee(ctx, ev2.ID, attendee.ID)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not belong to this event")
}

// --- RSVP Deadline Enforcement Tests ---

// futureDeadline returns an RSVP deadline that is always ahead of now. A
// hardcoded date silently becomes a past deadline once that date passes, which
// turns these tests into a time bomb.
func futureDeadline() string {
	return time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
}

func createPublishedEventWithDeadline(t *testing.T, eventSvc *event.Service, orgID, deadline string) *event.Event {
	t.Helper()
	ctx := context.Background()
	ev, err := eventSvc.Create(ctx, orgID, event.CreateEventRequest{
		Title: "Test Event",
		// Relative for the same reason as futureDeadline: the deadline must be
		// on or before the event date, so a fixed event date eventually rejects
		// every future deadline.
		EventDate:    time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339),
		RSVPDeadline: &deadline,
	})
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	return published
}

func TestSubmitRSVPPastDeadline(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with a deadline in the past.
	ev := createPublishedEventWithDeadline(t, eventSvc, org.ID, "2020-01-01T00:00:00Z")

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "RSVPs are closed")
}

func TestSubmitRSVPFutureDeadline(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with a future deadline.
	ev := createPublishedEventWithDeadline(t, eventSvc, org.ID, futureDeadline())

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "Alice", attendee.Name)
}

func TestUpdateByTokenPastDeadline(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with a future deadline first so we can submit an RSVP.
	ev := createPublishedEventWithDeadline(t, eventSvc, org.ID, futureDeadline())

	attendee, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Now set the deadline to the past.
	pastDeadline := "2020-01-01T00:00:00Z"
	_, err = eventSvc.Update(ctx, ev.ID, org.ID, event.UpdateEventRequest{
		RSVPDeadline: &pastDeadline,
	})
	require.NoError(t, err)

	// Trying to update should fail.
	newStatus := "declined"
	_, err = svc.UpdateByToken(ctx, attendee.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: &newStatus,
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "RSVPs are closed")
}

// --- Capacity Enforcement Tests ---

func createPublishedEventWithCapacity(t *testing.T, eventSvc *event.Service, orgID string, capacity int) *event.Event {
	t.Helper()
	ctx := context.Background()
	ev, err := eventSvc.Create(ctx, orgID, event.CreateEventRequest{
		Title:       "Test Event",
		EventDate:   "2026-06-15T14:00:00Z",
		MaxCapacity: &capacity,
	})
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	return published
}

func TestSubmitRSVPCapacityEnforced(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 2.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 2)

	// First attendee should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Second attendee should succeed (capacity = 2).
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Third attendee should fail (over capacity).
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Email: strPtr("carol@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Event is at capacity")
}

func TestSubmitRSVPCapacityIncludesPlusOnes(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 3.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 3)

	// First attendee with 2 plus-ones (total: 3). Should succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 2,
	})
	require.NoError(t, err)

	// Second attendee should fail (capacity full: 1+2=3).
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Event is at capacity")
}

func TestSubmitRSVPDeclinedDoesNotCountTowardCapacity(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 1.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 1)

	// Declined RSVP should not count.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "declined",
	})
	require.NoError(t, err)

	// This attending RSVP should still succeed.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
}

func TestSubmitRSVPNoCapacityLimit(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event without capacity limit.
	ev := createPublishedEvent(t, eventSvc, org.ID)

	// Should accept many RSVPs without error.
	for i := 0; i < 5; i++ {
		_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
			Name:       fmt.Sprintf("Guest %d", i),
			Email:      strPtr(fmt.Sprintf("guest%d@example.com", i)),
			RSVPStatus: "attending",
		})
		require.NoError(t, err)
	}
}

func TestSubmitRSVPUpsertCapacityCheck(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 2.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 2)

	// Submit as "maybe" (does not count toward capacity).
	alice, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)

	// Fill capacity with another attendee.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)

	// A resubmission with Alice's email no longer updates her RSVP, so it
	// cannot push the event over capacity.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	stats, err := svc.GetStats(ctx, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.AttendingHeadcount)
	stored, err := svc.GetByToken(ctx, alice.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "maybe", stored.RSVPStatus)
}

func TestUpdateByTokenCapacityEnforced(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 2.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 2)

	// Submit Alice as "maybe".
	alice, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "maybe",
	})
	require.NoError(t, err)

	// Fill capacity.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)

	// Alice trying to change to "attending" should fail.
	attendingStatus := "attending"
	_, err = svc.UpdateByToken(ctx, alice.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: &attendingStatus,
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Event is at capacity")
}

func TestUpdateByTokenPlusOneCapacityEnforced(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 3.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 3)

	// Alice attending with 1 plus-one (2 spots used).
	alice, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)

	// Bob takes the last spot.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Alice trying to increase plus-ones should fail.
	morePlusOnes := 2
	_, err = svc.UpdateByToken(ctx, alice.RSVPToken, UpdateRSVPRequest{
		PlusOnes: &morePlusOnes,
	})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "Event is at capacity")
}

func TestGetPublicInviteShowsCapacityInfo(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	cap := 5
	showHeadcount := true
	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00:00Z",
		MaxCapacity:   &cap,
		ShowHeadcount: &showHeadcount,
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	// Add 2 attending guests.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 1,
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)

	require.NotNil(t, data.Event.MaxCapacity)
	assert.Equal(t, 5, *data.Event.MaxCapacity)
	require.NotNil(t, data.Event.SpotsLeft)
	assert.Equal(t, 3, *data.Event.SpotsLeft) // 5 - 2 (Alice + 1 plus-one)
	assert.False(t, data.Event.AtCapacity)
}

func TestGetPublicInviteAtCapacity(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	cap := 1
	showHeadcount := true
	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title:         "Party",
		EventDate:     "2026-06-15T14:00:00Z",
		MaxCapacity:   &cap,
		ShowHeadcount: &showHeadcount,
	})
	require.NoError(t, err)
	_, err = eventSvc.Publish(ctx, ev.ID, org.ID)
	require.NoError(t, err)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	data, err := svc.GetPublicInvite(ctx, ev.ShareToken)
	require.NoError(t, err)

	assert.True(t, data.Event.AtCapacity)
	require.NotNil(t, data.Event.SpotsLeft)
	assert.Equal(t, 0, *data.Event.SpotsLeft)
}

// --- Calendar Integration Tests ---

func TestGetEventForCalendar(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	calData, err := svc.GetEventForCalendar(ctx, ev.ShareToken)
	require.NoError(t, err)
	assert.Equal(t, ev.ID, calData.ID)
	assert.Equal(t, "Test Event", calData.Title)
}

func TestGetEventForCalendarUnpublished(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev, err := eventSvc.Create(ctx, org.ID, event.CreateEventRequest{
		Title: "Draft", EventDate: "2026-06-15T14:00",
	})
	require.NoError(t, err)

	_, err = svc.GetEventForCalendar(ctx, ev.ShareToken)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "event not found")
}

// --- Waitlist Management Tests ---

func createPublishedEventWithCapacityAndWaitlist(t *testing.T, eventSvc *event.Service, orgID string, capacity int) *event.Event {
	t.Helper()
	ctx := context.Background()
	wl := true
	ev, err := eventSvc.Create(ctx, orgID, event.CreateEventRequest{
		Title:           "Test Event",
		EventDate:       "2036-06-15T14:00:00Z",
		MaxCapacity:     &capacity,
		WaitlistEnabled: &wl,
	})
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	return published
}

func TestSubmitRSVP_AtCapacity_WaitlistEnabled(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 1 and waitlist enabled.
	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// First attendee fills the event.
	a1, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "attending", a1.RSVPStatus)

	// Second attendee should be waitlisted (not rejected).
	a2, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", a2.RSVPStatus)
}

func TestSubmitRSVP_AtCapacity_WaitlistDisabled(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Create event with capacity of 1 but NO waitlist.
	ev := createPublishedEventWithCapacity(t, eventSvc, org.ID, 1)

	// First attendee fills the event.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Second attendee should be rejected with capacity error.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at capacity")
}

func TestPromoteFromWaitlist_SpotOpens(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	a1, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "attending", a1.RSVPStatus)

	// Waitlist Bob.
	a2, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", a2.RSVPStatus)

	// Alice declines, freeing a spot.
	updated, err := svc.UpdateByToken(ctx, a1.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: strPtr("declined"),
	})
	require.NoError(t, err)
	assert.Equal(t, "declined", updated.RSVPStatus)

	// Bob should now be promoted to attending.
	data, err := svc.GetByTokenWithEvent(ctx, a2.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "attending", data.Attendee.RSVPStatus)
}

func TestPromoteFromWaitlist_PlusOnesExceedCapacity(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	// Capacity of 2.
	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 2)

	// Fill to capacity with Alice and Carol.
	a1, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "attending", a1.RSVPStatus)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Email: strPtr("carol@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Bob tries attending with +2 (total 3) but event is full -> waitlisted.
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending", PlusOnes: 2,
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	// Alice declines, freeing 1 spot. Headcount goes from 2 to 1, capacity = 2.
	// Bob needs 3 spots (1 + 2 plus-ones) but only 1 spot is available.
	// promoteFromWaitlist checks: 1 + 1 + 2 = 4 > 2, so Bob is skipped.
	_, err = svc.UpdateByToken(ctx, a1.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: strPtr("declined"),
	})
	require.NoError(t, err)

	// Bob should remain waitlisted because his party of 3 exceeds available capacity.
	bobData, err := svc.GetByTokenWithEvent(ctx, bob.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bobData.Attendee.RSVPStatus, "Bob with +2 plus-ones should remain waitlisted since party of 3 exceeds capacity 2")
}

func TestWaitlistPosition(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Waitlist Bob (position 1) and Carol (position 2).
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	carol, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Carol", Email: strPtr("carol@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", carol.RSVPStatus)

	// Check Bob's position via GetByTokenWithEvent.
	bobData, err := svc.GetByTokenWithEvent(ctx, bob.RSVPToken)
	require.NoError(t, err)
	require.NotNil(t, bobData.WaitlistPosition)
	assert.Equal(t, 1, *bobData.WaitlistPosition)

	// Check Carol's position via GetByTokenWithEvent.
	carolData, err := svc.GetByTokenWithEvent(ctx, carol.RSVPToken)
	require.NoError(t, err)
	require.NotNil(t, carolData.WaitlistPosition)
	assert.Equal(t, 2, *carolData.WaitlistPosition)
}

func TestManualPromote_ByOrganizer(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Bob is waitlisted.
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	// Organizer manually promotes Bob (bypasses capacity check).
	promoted, err := svc.PromoteAttendee(ctx, ev.ID, bob.ID)
	require.NoError(t, err)
	assert.Equal(t, "attending", promoted.RSVPStatus)

	// Verify the promotion persisted.
	data, err := svc.GetByTokenWithEvent(ctx, bob.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "attending", data.Attendee.RSVPStatus)
	assert.Nil(t, data.WaitlistPosition, "promoted attendee should have no waitlist position")
}

func TestWaitlistedCannotChangeToAttending(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Bob is waitlisted.
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	// Bob tries to change his status to attending via UpdateByToken.
	_, err = svc.UpdateByToken(ctx, bob.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: strPtr("attending"),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "waitlisted guests cannot change to attending directly")
}

func TestWaitlistedCanDecline(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Bob is waitlisted.
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	// Bob should be able to decline.
	updated, err := svc.UpdateByToken(ctx, bob.RSVPToken, UpdateRSVPRequest{
		RSVPStatus: strPtr("declined"),
	})
	require.NoError(t, err)
	assert.Equal(t, "declined", updated.RSVPStatus)
}

func TestRemoveAttendee_TriggersPromotion(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)

	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	// Fill the event.
	alice, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)

	// Bob is waitlisted.
	bob, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Bob", Email: strPtr("bob@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)

	// Organizer removes Alice.
	err = svc.RemoveAttendee(ctx, ev.ID, alice.ID)
	require.NoError(t, err)

	// Bob should be automatically promoted to attending.
	data, err := svc.GetByTokenWithEvent(ctx, bob.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "attending", data.Attendee.RSVPStatus)
}

// plusOnes had no upper bound. A value near 2^62 overflowed the SQLite SUM in
// GetStats, which broke the stats of the event for good, and wrapped the
// capacity arithmetic.
func TestPlusOnesUpperBound(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)
	huge := 1 << 62

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: huge,
	})
	require.Error(t, err)
	assert.True(t, isRSVPValidationError(err))

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: maxPlusOnes + 1,
	})
	require.Error(t, err)

	a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: maxPlusOnes,
	})
	require.NoError(t, err)

	_, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{PlusOnes: intPtr(huge)})
	require.Error(t, err)
	assert.True(t, isRSVPValidationError(err))

	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, a.ID, OrganizerUpdateAttendeeRequest{PlusOnes: intPtr(huge)})
	require.Error(t, err)
	assert.True(t, isRSVPValidationError(err))

	stats, err := svc.GetStats(ctx, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 1+maxPlusOnes, stats.AttendingHeadcount)
}

// SubmitRSVP stored the attendee before it validated the answers, so a
// rejected submission still left a row (and a token) behind.
func TestSubmitRSVPInvalidAnswersStoresNothing(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	qSvc := question.NewService(question.NewStore(svc.store.db))
	required := true
	_, err = qSvc.Create(ctx, ev.ID, question.CreateQuestionRequest{Label: "Meal", Type: "text", Required: &required})
	require.NoError(t, err)
	svc.SetValidateAnswers(qSvc.ValidateAndSaveAnswers)
	svc.SetCheckAnswers(qSvc.ValidateAnswers)

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
		Answers: map[string]string{"unknown": "x"},
	})
	require.Error(t, err)
	assert.True(t, isRSVPValidationError(err))

	attendees, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	assert.Empty(t, attendees)

	// The update path has the same order: a rejected update changes nothing.
	a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending",
	})
	require.NoError(t, err)
	_, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{
		Name: strPtr("Mallory"), Answers: map[string]string{"unknown": "x"},
	})
	require.Error(t, err)
	stored, err := svc.GetByToken(ctx, a.RSVPToken)
	require.NoError(t, err)
	assert.Equal(t, "Alice", stored.Name)
}

// An imported guest is pending and gets a /r/{token} link. The first reply
// goes through UpdateByToken, so it must work like a public submission: status,
// answers, and the waitlist when the event is full.
func TestUpdateByTokenFirstReplyFromPending(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()

	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEventWithCapacityAndWaitlist(t, eventSvc, org.ID, 1)

	qSvc := question.NewService(question.NewStore(svc.store.db))
	q, err := qSvc.Create(ctx, ev.ID, question.CreateQuestionRequest{Label: "Meal", Type: "text"})
	require.NoError(t, err)
	svc.SetValidateAnswers(qSvc.ValidateAndSaveAnswers)
	svc.SetCheckAnswers(qSvc.ValidateAnswers)

	result, err := svc.ExecuteCSVImport(ctx, ev.ID, org.ID, CSVImportRequest{Rows: []CSVImportRow{
		{Name: "Alice", Email: "alice@example.com"},
		{Name: "Bob", Email: "bob@example.com"},
	}})
	require.NoError(t, err)
	require.Equal(t, 2, result.Imported)
	attendees, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	byName := map[string]*Attendee{}
	for _, a := range attendees {
		require.Equal(t, "pending", a.RSVPStatus)
		byName[a.Name] = a
	}

	alice, err := svc.UpdateByToken(ctx, byName["Alice"].RSVPToken, UpdateRSVPRequest{
		RSVPStatus: strPtr("attending"), Answers: map[string]string{q.ID: "Fish"},
	})
	require.NoError(t, err)
	assert.Equal(t, "attending", alice.RSVPStatus)
	answers, err := qSvc.GetAnswersForAttendee(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, answers, 1)
	assert.Equal(t, "Fish", answers[0].Answer)

	// The event is now full. With the waitlist on, Bob joins it, as he would
	// through the public invite page.
	bob, err := svc.UpdateByToken(ctx, byName["Bob"].RSVPToken, UpdateRSVPRequest{RSVPStatus: strPtr("attending")})
	require.NoError(t, err)
	assert.Equal(t, "waitlisted", bob.RSVPStatus)
}

func TestOrganizerCannotGiveTwoGuestsOnePhone(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "phones@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)
	var guests []*Attendee
	for _, phone := range []string{"+14155550101", "+14155550102"} {
		a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{Name: "Guest", Email: strPtr(phone[1:] + "@example.com"), Phone: strPtr(phone), RSVPStatus: "attending"})
		require.NoError(t, err)
		guests = append(guests, a)
	}
	// Also in another spelling.
	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, guests[1].ID, OrganizerUpdateAttendeeRequest{Phone: strPtr("+1 (415) 555-0101")})
	require.ErrorContains(t, err, "another guest already has this phone number")
	// The guest's own number is fine.
	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, guests[0].ID, OrganizerUpdateAttendeeRequest{Phone: strPtr("+14155550101")})
	require.NoError(t, err)
}
