package rsvp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
)

// storeGuest writes a guest directly, the way an older version could have.
func storeGuest(t *testing.T, svc *Service, eventID, id, name, email string) {
	t.Helper()
	require.NoError(t, svc.store.Create(context.Background(), &Attendee{
		ID: id, EventID: eventID, Name: name, Email: &email,
		RSVPStatus: "pending", RSVPToken: "token-" + id, ContactMethod: "email",
	}))
}

func TestGuestEmailMatchIgnoresCase(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	type mail struct{ to, body string }
	sent := make(chan mail, 4)
	svc.SetQueueLookup(func(_ context.Context, _ string, a *Attendee, _, _, plain string) error {
		sent <- mail{*a.Email, plain}
		return nil
	})
	expectLink := func(token string) {
		t.Helper()
		select {
		case m := <-sent:
			// To the stored address, not to the spelling of the request.
			assert.Equal(t, "Ana@Example.com", m.to)
			assert.Contains(t, m.body, "/r/"+token)
		case <-time.After(5 * time.Second):
			t.Fatal("no email was sent")
		}
	}

	storeGuest(t, svc, ev.ID, "a", "Ana", "Ana@Example.com")

	// A second RSVP is a duplicate, and gives no token away.
	got, err := svc.SubmitRSVP(ctx, ev.ShareToken, RSVPRequest{Name: "Ana", Email: strPtr("ana@example.com"), RSVPStatus: "attending"})
	require.NoError(t, err)
	assert.Empty(t, got.RSVPToken)
	expectLink("token-a")

	require.NoError(t, svc.SendRSVPLookupEmail(ctx, ev.ShareToken, "ANA@example.COM"))
	expectLink("token-a")

	result, err := svc.ExecuteCSVImport(ctx, ev.ID, org.ID, CSVImportRequest{Rows: []CSVImportRow{{Name: "Ana", Email: "aNA@example.com"}}})
	require.NoError(t, err)
	assert.Equal(t, 1, result.Duplicates)

	// An organizer cannot give a second guest the same address.
	storeGuest(t, svc, ev.ID, "b", "Ben", "ben@example.com")
	_, err = svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, "b", OrganizerUpdateAttendeeRequest{Email: strPtr("ana@example.com")})
	require.Error(t, err)
	assert.True(t, errcode.IsValidation(err), "%v", err)

	// The guest's own address can still change its spelling.
	updated, err := svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, "a", OrganizerUpdateAttendeeRequest{Email: strPtr("ana@example.com")})
	require.NoError(t, err)
	assert.Equal(t, "ana@example.com", *updated.Email)

	guests, err := svc.ListByEvent(ctx, ev.ID)
	require.NoError(t, err)
	assert.Len(t, guests, 2)
}

// Older versions stored both spellings. Those events must keep working.
func TestGuestEmailMatch_BothSpellingsStored(t *testing.T) {
	svc, eventSvc, authStore := setupRSVP(t)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(t, err)
	ev := createPublishedEvent(t, eventSvc, org.ID)

	storeGuest(t, svc, ev.ID, "2-newer", "Newer", "ana@example.com")
	storeGuest(t, svc, ev.ID, "1-oldest", "Oldest", "Ana@example.com")
	_, err = svc.store.db.ExecContext(ctx, "UPDATE attendees SET created_at = ? WHERE id = ?", "2025-01-01T00:00:00Z", "1-oldest")
	require.NoError(t, err)

	// The guest who replied under the other spelling must still find that reply.
	for email, want := range map[string]string{"ana@example.com": "Newer", "Ana@example.com": "Oldest", "ANA@EXAMPLE.COM": "Oldest"} {
		a, err := svc.store.FindByEventAndEmail(ctx, ev.ID, email)
		require.NoError(t, err)
		require.NotNil(t, a)
		assert.Equal(t, want, a.Name, email)
	}

	// The edit form always sends the address along.
	for id, email := range map[string]string{"2-newer": "ana@example.com", "1-oldest": "Ana@example.com"} {
		a, err := svc.UpdateAttendeeAsOrganizer(ctx, ev.ID, id, OrganizerUpdateAttendeeRequest{Name: strPtr("Renamed"), Email: &email})
		require.NoError(t, err)
		assert.Equal(t, email, *a.Email)
	}

	// An event without the address does not match.
	other := createPublishedEvent(t, eventSvc, org.ID)
	a, err := svc.store.FindByEventAndEmail(ctx, other.ID, "ana@example.com")
	require.NoError(t, err)
	assert.Nil(t, a)
}

// BenchmarkFindByEventAndEmail measures a lookup on an event with 5,000 guests
// in a database with 20,000 others.
func BenchmarkFindByEventAndEmail(b *testing.B) {
	svc, ids := benchmarkGuests(b)
	for b.Loop() {
		a, err := svc.store.FindByEventAndEmail(context.Background(), ids[2], "GUEST4321@example.com")
		if err != nil || a == nil {
			b.Fatal(a, err)
		}
	}
}

func benchmarkGuests(b *testing.B) (*Service, []string) {
	b.Helper()
	svc, eventSvc, authStore := setupRSVP(b)
	ctx := context.Background()
	org, err := authStore.CreateOrganizer(ctx, "org@example.com")
	require.NoError(b, err)
	var ids []string
	for range 5 {
		ids = append(ids, createPublishedEvent(b, eventSvc, org.ID).ID)
	}
	require.NoError(b, database.InTx(ctx, svc.store.db, func(ctx context.Context, tx database.Tx) error {
		for i := 0; i < 5000; i += 100 {
			var values []string
			for n := i; n < i+100; n++ {
				for e, id := range ids {
					values = append(values, fmt.Sprintf("('%d-%d','%s','Guest','Guest%d@example.com','pending','%d-%d','email','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')", e, n, id, n, e, n))
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO attendees (id, event_id, name, email, rsvp_status, rsvp_token, contact_method, created_at, updated_at) VALUES `+strings.Join(values, ",")); err != nil {
				return err
			}
		}
		return nil
	}))
	return svc, ids
}
