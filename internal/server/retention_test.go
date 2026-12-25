package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/database"
)

// host is a signed-in organizer who uses the real API.
type host struct {
	t     *testing.T
	srv   *Server
	db    database.DB
	token string
}

func (h host) do(method, path, contentType string, body []byte, out any) {
	h.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("Content-Type", contentType)
	rr := httptest.NewRecorder()
	h.srv.http.Handler.ServeHTTP(rr, req)
	require.Less(h.t, rr.Code, 300, "%s %s: %s", method, path, rr.Body.String())
	if out != nil {
		require.NoError(h.t, json.Unmarshal(rr.Body.Bytes(), &struct {
			Data any `json:"data"`
		}{out}))
	}
}

func (h host) json(method, path string, body, out any) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(h.t, err)
	h.do(method, path, "application/json", raw, out)
}

func (h host) createEvent(date time.Time) string {
	h.t.Helper()
	var ev struct{ ID string }
	h.json(http.MethodPost, "/events", map[string]any{
		"title": "Party", "eventDate": date.Format(time.RFC3339), "timezone": "UTC", "retentionDays": 30,
	}, &ev)
	return ev.ID
}

func (h host) duplicate(eventID string) string {
	h.t.Helper()
	var ev struct{ ID string }
	h.json(http.MethodPost, "/events/"+eventID+"/duplicate", nil, &ev)
	return ev.ID
}

// upload stores an image for an event and returns its URL, without saving it on
// the card.
func (h host) upload(eventID string) string {
	h.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("image", "a.png")
	require.NoError(h.t, err)
	require.NoError(h.t, png.Encode(part, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	require.NoError(h.t, form.Close())
	var out struct{ URL string }
	h.do(http.MethodPost, "/invite/event/"+eventID+"/image", form.FormDataContentType(), body.Bytes(), &out)
	return out.URL
}

func (h host) setImage(eventID, url string) {
	h.t.Helper()
	custom, err := json.Marshal(map[string]string{"backgroundImage": url})
	require.NoError(h.t, err)
	h.json(http.MethodPut, "/invite/event/"+eventID, map[string]string{"customData": string(custom)}, nil)
}

func (h host) exec(query string, args ...any) {
	h.t.Helper()
	_, err := h.db.ExecContext(context.Background(), query, args...)
	require.NoError(h.t, err)
}

func (h host) count(query string, args ...any) (n int) {
	h.t.Helper()
	require.NoError(h.t, h.db.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

// expire moves an event so far back that its retention period is over.
func (h host) expire(eventID string) {
	h.t.Helper()
	h.exec("UPDATE events SET event_date = '2020-01-01T00:00:00Z' WHERE id = ?", eventID)
}

func (h host) cleanup() {
	h.t.Helper()
	require.NoError(h.t, h.srv.scheduler.RunNow(context.Background(), "cleanup"))
}

func (h host) hasImage(url string) bool {
	h.t.Helper()
	_, err := os.Stat(filepath.Join(h.srv.uploadsDir, filepath.Base(url)))
	return err == nil
}

func newHosts(t *testing.T) (alice, bob host) {
	t.Helper()
	srv, db := newTestServer(t)
	return host{t, srv, db, createSession(t, db, "alice@example.com")}, host{t, srv, db, createSession(t, db, "bob@example.com")}
}

func TestSharedImageSurvivesTheOtherEvent(t *testing.T) {
	future := time.Now().AddDate(0, 1, 0)
	for name, change := range map[string]func(h host, original, dup string) (survivor string){
		"copy removes its image": func(h host, original, dup string) string {
			h.setImage(dup, "")
			return original
		},
		"copy gets another image": func(h host, original, dup string) string {
			h.setImage(dup, h.upload(dup))
			return original
		},
		"original gets another image": func(h host, original, dup string) string {
			h.setImage(original, h.upload(original))
			return dup
		},
		"original expires": func(h host, original, dup string) string {
			h.expire(original)
			h.cleanup()
			return dup
		},
		"copy expires": func(h host, original, dup string) string {
			h.expire(dup)
			h.cleanup()
			return original
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := newHosts(t)
			original := h.createEvent(future)
			url := h.upload(original)
			h.setImage(original, url)
			dup := h.duplicate(original)

			survivor := change(h, original, dup)
			require.True(t, h.hasImage(url), "the image is still in use")

			// The last event that shows it takes the image along.
			h.expire(original)
			h.expire(dup)
			h.cleanup()
			assert.Zero(t, h.count("SELECT COUNT(*) FROM events WHERE id = ?", survivor))
			left, err := os.ReadDir(h.srv.uploadsDir)
			require.NoError(t, err)
			assert.Empty(t, left)
		})
	}
}

func TestSeriesOccurrencesShareTheImage(t *testing.T) {
	h, _ := newHosts(t)
	first := h.createEvent(time.Now().AddDate(0, 0, 1))
	url := h.upload(first)
	h.setImage(first, url)

	var series struct{ ID string }
	h.json(http.MethodPost, "/events/series", map[string]any{
		"title": "Club", "startDate": time.Now().AddDate(0, 0, 2).Format("2006-01-02"), "eventTime": "18:00",
		"timezone": "UTC", "recurrenceRule": "weekly",
	}, &series)
	h.exec("UPDATE events SET series_id = ? WHERE id = ?", series.ID, first)
	h.exec("DELETE FROM events WHERE series_id = ? AND id <> ?", series.ID, first)
	require.NoError(t, h.srv.scheduler.RunNow(context.Background(), "series_generator"))
	require.Equal(t, 4, h.count("SELECT COUNT(*) FROM invite_cards WHERE custom_data LIKE ?", "%"+url+"%"))

	h.expire(first)
	h.cleanup()
	assert.True(t, h.hasImage(url))
}

func TestHostCannotDeleteTheImageOfAnother(t *testing.T) {
	alice, bob := newHosts(t)
	target := alice.createEvent(time.Now().AddDate(0, 1, 0))
	own := bob.createEvent(time.Now().AddDate(0, 1, 0))
	saved := alice.upload(target)
	alice.setImage(target, saved)
	unsaved := alice.upload(target)

	for _, url := range []string{saved, unsaved, "https://example.com" + saved} {
		bob.setImage(own, url)
		bob.setImage(own, "")
	}
	assert.True(t, alice.hasImage(saved))
	assert.True(t, alice.hasImage(unsaved))
}

// The card guests see keeps its image until the host saves the new one.
func TestUploadKeepsTheSavedImage(t *testing.T) {
	h, _ := newHosts(t)
	id := h.createEvent(time.Now().AddDate(0, 1, 0))
	saved := h.upload(id)
	h.setImage(id, saved)

	abandoned := h.upload(id)
	assert.True(t, h.hasImage(saved))

	next := h.upload(id)
	assert.False(t, h.hasImage(abandoned))
	h.setImage(id, next)
	assert.False(t, h.hasImage(saved))
	assert.True(t, h.hasImage(next))
}

func TestDeletedAccountTakesItsImagesAlong(t *testing.T) {
	alice, bob := newHosts(t)
	own := alice.createEvent(time.Now().AddDate(0, 1, 0))
	saved := alice.upload(own)
	alice.setImage(own, saved)
	unsaved := alice.upload(own)

	deleted := alice.createEvent(time.Now().AddDate(0, 1, 0))
	fromDeleted := alice.upload(deleted)
	alice.setImage(deleted, fromDeleted)
	alice.json(http.MethodDelete, "/events/"+deleted, nil, nil)

	// Bob got a copy of one of the events.
	given := alice.createEvent(time.Now().AddDate(0, 1, 0))
	shared := alice.upload(given)
	alice.setImage(given, shared)
	bobs := bob.createEvent(time.Now().AddDate(0, 1, 0))
	bob.setImage(bobs, shared)

	alice.do(http.MethodDelete, "/auth/me", "application/json", nil, nil)
	assert.False(t, alice.hasImage(saved))
	assert.False(t, alice.hasImage(unsaved))
	assert.False(t, alice.hasImage(fromDeleted))
	assert.True(t, bob.hasImage(shared))

	bob.do(http.MethodDelete, "/auth/me", "application/json", nil, nil)
	assert.False(t, bob.hasImage(shared))
}

func TestDeletedEventIsPurged(t *testing.T) {
	h, _ := newHosts(t)
	ago := func(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339) }
	create := func(date time.Time) (id, url string) {
		id = h.createEvent(date)
		url = h.upload(id)
		h.setImage(id, url)
		h.exec(`INSERT INTO attendees (id, event_id, name, rsvp_token, created_at, updated_at) VALUES (?, ?, 'Guest', ?, '', '')`, id, id, id)
		h.json(http.MethodDelete, "/events/"+id, nil, nil)
		return id, url
	}

	past, pastURL := create(time.Now().AddDate(0, 1, 0))
	h.exec("UPDATE events SET event_date = ?, updated_at = ? WHERE id = ?", ago(31), ago(1), past)
	farOff, farOffURL := create(time.Now().AddDate(5, 0, 0))
	h.exec("UPDATE events SET updated_at = ? WHERE id = ?", ago(31), farOff)
	recent, recentURL := create(time.Now().AddDate(5, 0, 0))

	h.cleanup()
	for id, url := range map[string]string{past: pastURL, farOff: farOffURL} {
		assert.Zero(t, h.count("SELECT COUNT(*) FROM events WHERE id = ?", id))
		assert.Zero(t, h.count("SELECT COUNT(*) FROM attendees WHERE id = ?", id))
		assert.False(t, h.hasImage(url))
	}
	assert.Equal(t, 1, h.count("SELECT COUNT(*) FROM attendees WHERE id = ?", recent))
	assert.True(t, h.hasImage(recentURL))
}

// The purge must not make a series forget what it already created.
func TestPurgeDoesNotExtendASeries(t *testing.T) {
	h, _ := newHosts(t)
	var series struct{ ID string }
	h.json(http.MethodPost, "/events/series", map[string]any{
		"title": "Club", "startDate": time.Now().AddDate(0, 0, 2).Format("2006-01-02"), "eventTime": "18:00",
		"timezone": "UTC", "recurrenceRule": "weekly", "maxOccurrences": 6,
	}, &series)
	generate := func() int {
		require.NoError(t, h.srv.scheduler.RunNow(context.Background(), "series_generator"))
		return h.count("SELECT COUNT(*) FROM events WHERE series_id = ?", series.ID)
	}
	require.Equal(t, 4, generate())

	h.exec("UPDATE events SET event_date = '2020-01-01T00:00:00Z', status = 'archived' WHERE series_id = ?", series.ID)
	h.cleanup()
	require.Equal(t, 2, generate(), "two of six are left")
	assert.Equal(t, 6, h.count("SELECT MAX(series_index) FROM events WHERE series_id = ?", series.ID))

	h.exec("UPDATE events SET event_date = '2020-01-01T00:00:00Z' WHERE series_id = ?", series.ID)
	h.cleanup()
	assert.Zero(t, generate(), "the series is complete")
}

func TestCleanupRemovesExpiredLogins(t *testing.T) {
	h, _ := newHosts(t)
	past, future := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	for id, expires := range map[string]string{"old": past, "current": future} {
		for _, table := range []string{"sessions", "magic_links"} {
			h.exec("INSERT INTO "+table+` (id, token_hash, organizer_id, expires_at, created_at)
				SELECT ?, ?, id, ?, created_at FROM organizers WHERE email = 'alice@example.com'`, id, id, expires)
		}
	}
	h.cleanup()
	for _, table := range []string{"sessions", "magic_links"} {
		assert.Zero(t, h.count("SELECT COUNT(*) FROM "+table+" WHERE id = 'old'"), table)
		assert.Equal(t, 1, h.count("SELECT COUNT(*) FROM "+table+" WHERE id = 'current'"), table)
	}
}
