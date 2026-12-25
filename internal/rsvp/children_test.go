package rsvp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/event"
)

func createChildCountEvent(t *testing.T, eventSvc *event.Service, orgID string, req event.CreateEventRequest) *event.Event {
	t.Helper()
	ctx := context.Background()
	req.Title = "Kids Party"
	req.EventDate = "2036-06-15T14:00"
	req.ChildCountEnabled = boolPtr(true)
	ev, err := eventSvc.Create(ctx, orgID, req)
	require.NoError(t, err)
	published, err := eventSvc.Publish(ctx, ev.ID, orgID)
	require.NoError(t, err)
	require.True(t, published.ChildCountEnabled)
	return published
}

func TestChildCountStats(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createChildCountEvent(t, eventSvc, org.ID, event.CreateEventRequest{})

	for _, r := range []RSVPRequest{
		{Name: "Family", Email: strPtr("family@example.com"), RSVPStatus: "attending", PlusOnes: 3, Children: 2},
		{Name: "Drop-off", Email: strPtr("dropoff@example.com"), RSVPStatus: "attending", Children: 1},
		{Name: "Perhaps", Email: strPtr("perhaps@example.com"), RSVPStatus: "maybe", PlusOnes: 1, Children: 1},
		{Name: "No", Email: strPtr("no@example.com"), RSVPStatus: "declined", PlusOnes: 1, Children: 1},
	} {
		_, err := svc.SubmitRSVP(ctx, ev.ShareToken, r)
		require.NoError(t, err)
	}

	stats, err := svc.GetStats(ctx, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 5, stats.AttendingHeadcount)
	assert.Equal(t, 2, stats.AttendingAdults)
	assert.Equal(t, 3, stats.AttendingChildren)
	assert.Equal(t, 1, stats.MaybeAdults)
	assert.Equal(t, 1, stats.MaybeChildren)
	assert.Equal(t, 7, stats.TotalHeadcount)
	assert.Equal(t, 3, stats.TotalAdults)
	assert.Equal(t, 4, stats.TotalChildren)
}

func TestSubmitRSVPChildrenValidation(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createChildCountEvent(t, eventSvc, org.ID, event.CreateEventRequest{})

	for _, children := range []int{-1, 3} {
		_, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
			Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 1, Children: children,
		})
		assert.ErrorContains(t, err, "children must not be", "children=%d", children)
	}
}

func TestChildrenIgnoredWhenDisabled(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 2, Children: 2,
	})
	require.NoError(t, err)
	assert.Equal(t, 2, a.PlusOnes)
	assert.Equal(t, 0, a.Children)

	a, err = svc.UpdateByToken(ctx, a.RSVPToken, UpdateRSVPRequest{Children: intPtr(1)})
	require.NoError(t, err)
	assert.Equal(t, 0, a.Children)
}

func TestUpdateChildren(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createChildCountEvent(t, eventSvc, org.ID, event.CreateEventRequest{})

	a, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 3, Children: 3,
	})
	require.NoError(t, err)
	token := a.RSVPToken

	// A client that does not know the field keeps the number of children.
	a, err = svc.UpdateByToken(ctx, token, UpdateRSVPRequest{DietaryNotes: strPtr("No nuts")})
	require.NoError(t, err)
	assert.Equal(t, 3, a.Children)

	// A smaller party without a new number of children lowers it to fit.
	a, err = svc.UpdateByToken(ctx, token, UpdateRSVPRequest{PlusOnes: intPtr(1)})
	require.NoError(t, err)
	assert.Equal(t, 2, a.Children)

	_, err = svc.UpdateByToken(ctx, token, UpdateRSVPRequest{Children: intPtr(3)})
	assert.ErrorContains(t, err, "children must not be more")

	a, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, a.ID, OrganizerUpdateAttendeeRequest{PlusOnes: intPtr(4), Children: intPtr(3)})
	require.NoError(t, err)
	assert.Equal(t, 3, a.Children)

	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, a.ID, OrganizerUpdateAttendeeRequest{Children: intPtr(6)})
	assert.ErrorContains(t, err, "children must not be more")

	a, err = svc.UpdateByToken(ctx, token, UpdateRSVPRequest{RSVPStatus: strPtr("declined")})
	require.NoError(t, err)
	assert.Equal(t, 0, a.PlusOnes)
	assert.Equal(t, 0, a.Children)
}

func TestChildrenCountTowardCapacity(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createChildCountEvent(t, eventSvc, org.ID, event.CreateEventRequest{MaxCapacity: intPtr(3)})

	_, err = svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{
		Name: "Alice", Email: strPtr("alice@example.com"), RSVPStatus: "attending", PlusOnes: 3, Children: 3,
	})
	assert.ErrorContains(t, err, "at capacity")
}

func TestPartyLabel(t *testing.T) {
	assert.Equal(t, "1 adult", (&Attendee{}).PartyLabel())
	assert.Equal(t, "1 child", (&Attendee{Children: 1}).PartyLabel())
	assert.Equal(t, "2 adults, 1 child", (&Attendee{PlusOnes: 2, Children: 1}).PartyLabel())
	assert.Equal(t, "1 adult, 2 children", (&Attendee{PlusOnes: 2, Children: 2}).PartyLabel())
}
