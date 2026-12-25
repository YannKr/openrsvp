package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/auth"
	"github.com/yannkr/openrsvp/internal/designs"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/invite"
	"github.com/yannkr/openrsvp/internal/rsvp"
	"github.com/yannkr/openrsvp/internal/testutil"
)

type fixture struct {
	t       *testing.T
	h       *Handler
	router  chi.Router
	page    string
	events  *event.Store
	cards   *invite.Store
	rsvps   *rsvp.Store
	uploads string
	orgID   string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db := testutil.NewTestDB(t)
	org, err := auth.NewStore(db).CreateOrganizer(context.Background(), "org@example.com")
	require.NoError(t, err)
	// The app's real page, so a change to it that breaks previews shows here.
	page, err := os.ReadFile("../../web/src/app.html")
	require.NoError(t, err)

	f := &fixture{
		t: t, page: string(page), uploads: t.TempDir(), orgID: org.ID,
		events: event.NewStore(db), cards: invite.NewStore(db), rsvps: rsvp.NewStore(db),
	}
	f.h = NewHandler(f.events, f.rsvps, f.cards, "https://party.example/", f.uploads, zerolog.Nop())
	f.router = chi.NewRouter()
	f.h.Mount(f.router, page, func(next http.Handler) http.Handler { return next })
	return f
}

func (f *fixture) event(change func(*event.Event)) *event.Event {
	f.t.Helper()
	ev := &event.Event{
		ID: "ev-1", OrganizerID: f.orgID, Title: "Mia's 6th Birthday", Status: "published", ShareToken: "share123",
		EventDate: time.Date(2027, 2, 13, 22, 0, 0, 0, time.UTC), Timezone: "America/Los_Angeles",
		Location: "Dolores Park Playground", ContactRequirement: "email", RetentionDays: 30,
	}
	if change != nil {
		change(ev)
	}
	require.NoError(f.t, f.events.Create(context.Background(), ev))
	return ev
}

func (f *fixture) guest(ev *event.Event) *rsvp.Attendee {
	f.t.Helper()
	email, phone := "secret.guest@example.com", "+14155550123"
	a := &rsvp.Attendee{
		ID: "at-1", EventID: ev.ID, Name: "Wilhelmina Guestname", Email: &email, Phone: &phone,
		RSVPStatus: "declined", RSVPToken: "guesttoken12", ContactMethod: "email", DietaryNotes: "peanutallergy",
	}
	require.NoError(f.t, f.rsvps.Create(context.Background(), a))
	return a
}

func (f *fixture) get(path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	return rr
}

var imagePath = regexp.MustCompile(`property="og:image" content="https://party\.example([^"]+)"`)

func (f *fixture) imageURL(page string) string {
	f.t.Helper()
	m := imagePath.FindStringSubmatch(f.get(page).Body.String())
	require.NotNil(f.t, m, "no og:image")
	return m[1]
}

func TestInvitePagePreview(t *testing.T) {
	f := setup(t)
	f.event(nil)
	rr := f.get("/i/share123")
	require.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "text/html; charset=utf-8", rr.Header().Get("Content-Type"))
	assert.Equal(t, "noindex", rr.Header().Get("X-Robots-Tag"))

	body := rr.Body.String()
	const when = "Saturday, February 13, 2027 at 2:00 PM PST · Dolores Park Playground"
	for _, want := range []string{
		"<title>Mia&#39;s 6th Birthday — You&#39;re Invited — OpenRSVP</title>",
		`<meta name="description" content="` + when + `" />`,
		`<meta property="og:title" content="Mia&#39;s 6th Birthday" />`,
		`<meta property="og:description" content="` + when + `" />`,
		`<meta property="og:type" content="website" />`,
		`<meta property="og:site_name" content="OpenRSVP" />`,
		`<meta property="og:url" content="https://party.example/i/share123" />`,
		`<meta property="og:image" content="https://party.example/i/share123/card.png?v=`,
		`<meta property="og:image:width" content="1200" />`,
		`<meta property="og:image:height" content="630" />`,
		`<meta property="og:image:alt" content="Invitation card for Mia&#39;s 6th Birthday" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		`<meta name="robots" content="noindex" />`,
	} {
		assert.Equal(t, 1, strings.Count(body, want), want)
	}
	assert.Equal(t, 1, strings.Count(body, "<title"))
	assert.Equal(t, 1, strings.Count(body, `name="description"`))
	assert.NotContains(t, body, "Zero Ads")

	// Everything else of the app's page is untouched.
	head := func(s string) string { return s[strings.Index(s, `<link rel="preload"`):] }
	assert.Equal(t, head(f.page), head(body))

	assert.Equal(t, http.StatusOK, f.get("/i/share123/").Code)
	req := httptest.NewRequest(http.MethodHead, "/i/share123", nil)
	rr = httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestPreviewEscapesOrganizerText(t *testing.T) {
	f := setup(t)
	f.event(func(ev *event.Event) {
		ev.Title = `"/><script>alert(1)</script> $1 ${0} & 'co'` + "\n\x07</title>"
		ev.Location = `<img src=x onerror=alert(2)>"`
	})
	body := f.get("/i/share123").Body.String()
	assert.NotContains(t, body, "<script>alert")
	assert.NotContains(t, body, "<img")
	assert.Contains(t, body, `<meta property="og:title" content="&#34;/&gt;&lt;script&gt;alert(1)&lt;/script&gt; $1 ${0} &amp; &#39;co&#39; &lt;/title&gt;" />`)
	assert.Equal(t, 1, strings.Count(body, "</title>"))
}

func TestUnpublishedEventsRevealNothing(t *testing.T) {
	for _, status := range []string{"draft", "cancelled", "archived"} {
		t.Run(status, func(t *testing.T) {
			f := setup(t)
			ev := f.event(func(ev *event.Event) { ev.Status = status })
			f.guest(ev)

			invitation := f.get("/i/share123")
			assert.Equal(t, http.StatusNotFound, invitation.Code)
			assert.Equal(t, f.get("/i/unknown1").Body.String(), invitation.Body.String(), "same answer as an unknown token")
			assert.Equal(t, http.StatusNotFound, f.get("/i/share123/card.png").Code)

			// The guest's own page still works, so it is no 404.
			own := f.get("/r/guesttoken12")
			assert.Equal(t, http.StatusOK, own.Code)
			for _, body := range []string{invitation.Body.String(), own.Body.String()} {
				assert.NotContains(t, body, "Mia")
				assert.NotContains(t, body, "Dolores")
				assert.NotContains(t, body, "og:")
				assert.Contains(t, body, noIndex)
			}
		})
	}
}

func TestUnknownTokens(t *testing.T) {
	f := setup(t)
	for _, path := range []string{"/i/nope", "/r/nope", "/i/%00", "/r/a%00b", "/r/%FF"} {
		rr := f.get(path)
		assert.Equal(t, http.StatusNotFound, rr.Code, path)
		body := rr.Body.String()
		assert.Contains(t, body, "<title>OpenRSVP — Beautiful Invitations, Zero Ads</title>")
		assert.Equal(t, 1, strings.Count(body, `name="description"`))
		assert.Contains(t, body, "%sveltekit.body%", "the app still starts")
		assert.Contains(t, body, noIndex)
	}
	assert.Equal(t, http.StatusNotFound, f.get("/i/nope/card.png").Code)
}

func TestRSVPPreviewHasNoGuestData(t *testing.T) {
	f := setup(t)
	f.guest(f.event(nil))
	rr := f.get("/r/guesttoken12")
	require.Equal(t, http.StatusOK, rr.Code)
	body := rr.Body.String()
	assert.Contains(t, body, `<meta property="og:title" content="Mia&#39;s 6th Birthday" />`)
	assert.Contains(t, body, `<meta property="og:url" content="https://party.example/r/guesttoken12" />`)
	assert.Contains(t, body, noIndex)
	// The picture is the event's own, so its address holds no guest token.
	assert.Contains(t, body, "/i/share123/card.png")
	for _, private := range []string{"Wilhelmina", "Guestname", "secret.guest", "4155550123", "declined", "peanut"} {
		assert.NotContains(t, body, private)
	}
}

type brokenStore struct{ *event.Store }

func (brokenStore) FindByShareToken(context.Context, string) (*event.Event, error) {
	return nil, errors.New("database is gone")
}

func (brokenStore) FindByID(context.Context, string) (*event.Event, error) {
	return nil, errors.New("database is gone")
}

func TestFailedLookupServesPlainPage(t *testing.T) {
	f := setup(t)
	f.guest(f.event(nil))
	f.h.events = brokenStore{f.events}
	for _, path := range []string{"/i/share123", "/r/guesttoken12"} {
		rr := f.get(path)
		assert.Equal(t, http.StatusOK, rr.Code, path)
		assert.Contains(t, rr.Body.String(), "Beautiful Invitations")
		assert.NotContains(t, rr.Body.String(), "og:")
	}
	assert.Equal(t, http.StatusServiceUnavailable, f.get("/i/share123/card.png").Code)
}

func TestFormatWhen(t *testing.T) {
	winter := time.Date(2027, 2, 13, 22, 0, 0, 0, time.UTC)
	summer := time.Date(2027, 7, 2, 1, 30, 0, 0, time.UTC)
	for _, tt := range []struct {
		at       time.Time
		zone, is string
	}{
		{winter, "America/Los_Angeles", "Saturday, February 13, 2027 at 2:00 PM PST"},
		{summer, "America/Los_Angeles", "Thursday, July 1, 2027 at 6:30 PM PDT"},
		{winter, "Asia/Tokyo", "Sunday, February 14, 2027 at 7:00 AM JST"},
		{winter, "America/Sao_Paulo", "Saturday, February 13, 2027 at 7:00 PM GMT-3"},
		{winter, "Asia/Kathmandu", "Sunday, February 14, 2027 at 3:45 AM GMT+5:45"},
		{winter, "", "Saturday, February 13, 2027 at 10:00 PM UTC"},
		{winter, "Not/AZone", "Saturday, February 13, 2027 at 10:00 PM UTC"},
	} {
		assert.Equal(t, tt.is, formatWhen(tt.at, tt.zone))
	}
}

func TestPageWithoutHead(t *testing.T) {
	// CI builds the server with an empty placeholder page.
	assert.Empty(t, newShell(nil).plain())
	assert.Equal(t, "hello", string(newShell([]byte("hello")).with([]byte("x"))))
	assert.Equal(t, "<head>x</head>", string(newShell([]byte("<head></head>")).with([]byte("x"))))
}

func checkPicture(t *testing.T, data []byte) image.Image {
	t.Helper()
	assert.LessOrEqual(t, len(data), MaxBytes)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1200, 630), img.Bounds())
	return img
}

func TestPicture(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ev := f.event(nil)
	first := f.imageURL("/i/share123")
	rr := f.get(first)
	require.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "image/png", rr.Header().Get("Content-Type"))
	assert.Equal(t, "public, max-age=86400", rr.Header().Get("Cache-Control"))
	checkPicture(t, rr.Body.Bytes())

	etag := rr.Header().Get("ETag")
	again := f.get(first, "If-None-Match", etag)
	assert.Equal(t, http.StatusNotModified, again.Code)
	assert.Empty(t, again.Body.Bytes())

	w := httptest.NewRecorder()
	w.Header().Set("Set-Cookie", "csrf_token=x")
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, first, nil))
	assert.Empty(t, w.Header().Get("Set-Cookie"), "shared caches keep this response")

	// Made-up versions neither draw again nor stay in shared caches.
	for _, v := range []string{"?v=1", "?v=2", ""} {
		odd := f.get("/i/share123/card.png" + v)
		assert.Equal(t, rr.Body.Bytes(), odd.Body.Bytes())
		assert.Equal(t, "no-cache", odd.Header().Get("Cache-Control"))
	}
	assert.Equal(t, 1, f.h.pictures.drawn)

	// Every visible change gives a new address.
	seen := map[string]bool{first: true}
	fresh := func(what string) {
		t.Helper()
		u := f.imageURL("/i/share123")
		assert.False(t, seen[u], what)
		seen[u] = true
	}
	ctx := context.Background()
	card := &invite.InviteCard{ID: "c1", EventID: ev.ID, TemplateID: "chalkboard", Heading: "Hi", PrimaryColor: "#112233", SecondaryColor: "#445566", CustomData: "{}"}
	require.NoError(t, f.cards.Upsert(ctx, card))
	fresh("card")
	ev.Location = "Elsewhere"
	require.NoError(t, f.events.Update(ctx, ev))
	fresh("place")
	writeJPEG(t, filepath.Join(f.uploads, "bg.jpg"), 400, 300)
	card.CustomData = `{"backgroundImage":"/api/v1/uploads/bg.jpg"}`
	require.NoError(t, f.cards.Upsert(ctx, card))
	fresh("background")
	card.CustomData = `{"backgroundImage":"/api/v1/uploads/bg.jpg","decorations":false}`
	require.NoError(t, f.cards.Upsert(ctx, card))
	fresh("decorations")
	checkPicture(t, f.get(f.imageURL("/i/share123")).Body.Bytes())
}

func writeJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(i*i>>3 ^ i)
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
}

func TestTemplatesAndAwkwardText(t *testing.T) {
	t.Parallel()
	require.Len(t, themes, 10)
	for _, tpl := range invite.NewService(nil, "").ListTemplates() {
		assert.True(t, themes[tpl.ID].background != nil || designs.Find(tpl.ID) != nil, tpl.ID)
	}
	texts := [][2]string{
		{"You're Invited!", "Mia's 6th Birthday"},
		{"", "🎉🎂"},
		{"", ""},
		{strings.Repeat("W", 200), strings.Repeat("Mississippi ", 16)},
	}
	for id := range themes {
		for i, text := range texts {
			if i > 0 && id != "superhero" {
				continue // Slow with the race detector: one template is enough.
			}
			data, err := render(Card{Template: id, Heading: text[0], Title: text[1], Date: "Wednesday, September 22, 2027 at 12:30 PM GMT+5:45", Place: strings.Repeat("Long Street ", 16)}, nil)
			require.NoError(t, err, "%s %d", id, i)
			checkPicture(t, data)
		}
	}
	// A template from a newer version, with broken colours.
	data, err := render(Card{Template: "unknown", Primary: "#12345", Secondary: "#zzzzzz", Title: "x"}, nil)
	require.NoError(t, err)
	checkPicture(t, data)
}

func TestTextStaysInItsArea(t *testing.T) {
	t.Parallel()
	texts := []string{"Party", strings.Repeat("W", 200), strings.Repeat("Grand Ball ", 18), "A " + strings.Repeat("Donaudampfschiff", 8)}
	for id, th := range themes {
		for _, text := range texts {
			c := newCanvas()
			empty := c.img.RGBAAt(0, 0)
			th.text(c, Card{Heading: text, Title: "The " + text, Date: strings.Repeat("Saturday ", 8), Place: strings.Repeat("Long Street ", 40)}, rgb(0x4F46E5), rgb(0xEC4899))
			const slack = 8 // Shadows and overhanging letters.
			for y := range Height {
				for x := range Width {
					fx, fy := float64(x), float64(y)
					inside := fx >= th.area.x0-slack && fx <= th.area.x1+slack && fy >= th.area.y0-slack && fy <= th.area.y1+slack
					if !inside && c.img.RGBAAt(x, y) != empty {
						t.Fatalf("%s: text at %d,%d outside its area for %.20q", id, x, y, text)
					}
				}
			}
		}
	}
}

func TestDrawable(t *testing.T) {
	for in, want := range map[string]string{
		"Mia's 6th Birthday 🎉":         "Mia's 6th Birthday",
		"🎉 Party 🎂 Time 👨‍👩‍👧":         "Party Time",
		"生日快乐":                         "",
		"عيد ميلاد":                    "",
		"🎂 – !":                        "",
		"李雷's Party":                   "Party",
		"Łukasz & Žofie":               "Łukasz & Žofie",
		"День рождения":                "День рождения",
		"Zoe\u0308":                    "Zoë",
		"Tiệc sinh nhật":               "Tiec sinh nhat",
		"a\u202Eb\u200b\xff c\n\td":    "ab c d",
		"𝓕𝓪𝓷𝓬𝔂 night":                  "Fancy night",
		"Café “Olé” – Straße, 5 €":     "Café “Olé” – Straße, 5 €",
		"\U0010FFFF\uFFFD\uE000 Hello": "Hello",
	} {
		got := drawable(in)
		assert.Equal(t, want, got, "%q", in)
		glyphs, _ := typeface{weight: bold}.covering(got).layout(got)
		assert.Len(t, glyphs, len([]rune(got)))
		for _, g := range glyphs {
			assert.NotZero(t, g.index, "a box in %q", got)
		}
	}
}

func TestWithoutDecorations(t *testing.T) {
	for in, want := range map[string]bool{
		`{}`: false, ``: false, `not json`: false, `null`: false,
		`{"decorations":true}`: false, `{"decorations":"no"}`: false,
		`{"decorations":false}`: true,
	} {
		assert.Equal(t, want, withoutDecorations(in), in)
	}
	// Turning them off changes what is drawn; the text stays.
	card := Card{Template: "garden-picnic", Title: "Party"}
	full := paintCard(card, nil)
	card.Plain = true
	plain := paintCard(card, nil)
	assert.NotEqual(t, full.Pix, plain.Pix)
	// A card with decorations is described as before, so its address is too.
	data, err := json.Marshal(Card{})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "Plain")
}

func TestUploadName(t *testing.T) {
	for in, want := range map[string]string{
		`{"backgroundImage":"/api/v1/uploads/ev_1.jpg"}`:               "ev_1.jpg",
		`{"backgroundImage":"https://evil.example/x.jpg"}`:             "",
		`{"backgroundImage":"http://169.254.169.254/latest"}`:          "",
		`{"backgroundImage":"/api/v1/uploads/../openrsvp.db"}`:         "",
		`{"backgroundImage":"/api/v1/uploads/%2e%2e%2fopenrsvp.db"}`:   "",
		`{"backgroundImage":"/api/v1/uploads/.."}`:                     "",
		`{"backgroundImage":"/api/v1/uploads/"}`:                       "",
		`{"backgroundImage":"//evil.example/api/v1/uploads/ev_1.jpg"}`: "",
		`{"backgroundImage":7}`:                                        "",
		`{}`:                                                           "",
		`not json`:                                                     "",
	} {
		assert.Equal(t, want, uploadName(in), in)
	}
}

func TestLoadUploadLimits(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	writeJPEG(t, filepath.Join(outside, "secret.jpg"), 20, 20)
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.jpg"), filepath.Join(dir, "link.jpg")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "text.jpg"), []byte("not an image"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.jpg"), make([]byte, maxPhotoBytes+1), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))

	// A tiny file that unpacks to 64 megapixels.
	var bomb bytes.Buffer
	require.NoError(t, png.Encode(&bomb, image.NewPaletted(image.Rect(0, 0, 8000, 8000), color.Palette{color.Black})))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bomb.png"), bomb.Bytes(), 0o600))

	for _, name := range []string{"link.jpg", "text.jpg", "big.jpg", "sub", "bomb.png", "missing.jpg"} {
		_, err := loadUpload(dir, name)
		assert.Error(t, err, name)
	}

	// A card whose upload cannot be used still gets its picture.
	h := NewHandler(nil, nil, nil, "", dir, zerolog.Nop())
	data, err := h.drawCard(Card{Template: "confetti", Title: "Party"}, "bomb.png")
	require.NoError(t, err)
	checkPicture(t, data)
}

func TestNoisyPhotoStaysLight(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	v := uint32(1)
	for i := range img.Pix {
		v ^= v << 13
		v ^= v >> 17
		v ^= v << 5
		img.Pix[i] = uint8(v)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	for _, id := range []string{"clean-minimal", "chalkboard"} {
		data, err := render(Card{Template: id, Title: "Party"}, img)
		require.NoError(t, err)
		checkPicture(t, data)
	}
}

func TestExifOrientation(t *testing.T) {
	t.Parallel()
	// A camera held on its side: the stored left half is the upright top.
	stored := image.NewRGBA(image.Rect(0, 0, 630, 1200))
	for y := range 1200 {
		for x := range 630 {
			c := color.RGBA{0, 0, 255, 255}
			if x < 315 {
				c = color.RGBA{255, 0, 0, 255}
			}
			stored.SetRGBA(x, y, c)
		}
	}
	turned := cover(stored, 6)
	assert.Equal(t, image.Rect(0, 0, Width, Height), turned.Bounds())
	assert.Equal(t, color.RGBA{255, 0, 0, 255}, turned.RGBAAt(600, 50))
	assert.Equal(t, color.RGBA{0, 0, 255, 255}, turned.RGBAAt(600, 580))
	for o := 0; o <= 8; o++ {
		assert.Equal(t, image.Rect(0, 0, Width, Height), cover(stored, o).Bounds())
	}

	exif := append([]byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00"),
		0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0)
	assert.Equal(t, 6, exifOrientation(exif))
	for n := range exif {
		exifOrientation(exif[:n]) // Must not panic on a cut-off file.
	}
}

func TestPicturesDrawOnceForManyVisitors(t *testing.T) {
	p := newPictures()
	release := make(chan struct{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			got, err := p.get(context.Background(), "a", func() ([]byte, error) { <-release; return []byte("png"), nil })
			assert.NoError(t, err)
			assert.Equal(t, "png", string(got))
		})
	}
	time.Sleep(20 * time.Millisecond)

	// A visitor who leaves does not wait, and stops nothing.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.get(gone, "a", nil)
	assert.ErrorIs(t, err, context.Canceled)

	close(release)
	wg.Wait()
	assert.Equal(t, 1, p.drawn)
}

func TestPicturesStayBounded(t *testing.T) {
	p := newPictures()
	ctx := context.Background()
	draw := func(n int) func() ([]byte, error) {
		return func() ([]byte, error) { return make([]byte, n), nil }
	}
	for i := range maxPictures * 2 {
		_, err := p.get(ctx, string(rune('A'+i)), draw(10))
		require.NoError(t, err)
	}
	assert.Equal(t, maxPictures, p.recent.Len())
	assert.Len(t, p.items, maxPictures)
	for _, v := range []string{"x1", "x2", "x3"} {
		_, err := p.get(ctx, v, draw(maxPictureBytes/2))
		require.NoError(t, err)
	}
	assert.LessOrEqual(t, p.bytes, maxPictureBytes)

	_, err := p.get(ctx, "broken", func() ([]byte, error) { panic("bad upload") })
	assert.ErrorContains(t, err, "bad upload")
	_, err = p.get(ctx, "broken", draw(1))
	assert.NoError(t, err, "a failure is not kept")
}
