// Package preview gives invitation links a preview in messaging apps: the
// party's name, date and place in the page's <head>, and a picture of its card.
package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/yannkr/openrsvp/internal/designs"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/invite"
	"github.com/yannkr/openrsvp/internal/notification/templates"
	"github.com/yannkr/openrsvp/internal/rsvp"
)

// look changes when the drawing code changes, so apps fetch new pictures.
const look = "1"

const (
	lookupTimeout = 3 * time.Second
	noSearch      = "noindex"
)

// The stores answer nil without an error when nothing matches. The services
// report a failed lookup and an unknown token alike, and a preview must tell
// them apart.
type (
	eventStore interface {
		FindByShareToken(ctx context.Context, token string) (*event.Event, error)
		FindByID(ctx context.Context, id string) (*event.Event, error)
	}
	rsvpStore interface {
		FindByRSVPToken(ctx context.Context, token string) (*rsvp.Attendee, error)
	}
	cardStore interface {
		FindByEventID(ctx context.Context, eventID string) (*invite.InviteCard, error)
	}
)

// Handler serves the invitation pages and their pictures.
type Handler struct {
	events     eventStore
	rsvps      rsvpStore
	cards      cardStore
	baseURL    string
	uploadsDir string
	logger     zerolog.Logger
	pictures   *pictures
}

// NewHandler creates a preview Handler.
func NewHandler(events eventStore, rsvps rsvpStore, cards cardStore, baseURL, uploadsDir string, logger zerolog.Logger) *Handler {
	return &Handler{
		events: events, rsvps: rsvps, cards: cards,
		baseURL: strings.TrimRight(baseURL, "/"), uploadsDir: uploadsDir,
		logger: logger, pictures: newPictures(),
	}
}

// Mount adds the routes to r. page is the app's own HTML page, and limit wraps
// the picture route.
func (h *Handler) Mount(r chi.Router, page []byte, limit func(http.Handler) http.Handler) {
	s := newShell(page)
	both := func(r chi.Router, pattern string, fn http.HandlerFunc) {
		r.Get(pattern, fn)
		r.Head(pattern, fn)
	}
	for _, end := range []string{"", "/"} {
		both(r, "/i/{shareToken}"+end, h.invitePage(s))
		both(r, "/r/{rsvpToken}"+end, h.rsvpPage(s))
	}
	both(r.With(limit), "/i/{shareToken}/card.png", h.picture)
	both(r.With(limit), "/i/{shareToken}/card.jpg", h.picture)
}

// party is what a preview shows of a published event. It holds nothing about
// guests.
type party struct {
	shareToken string
	title      string
	when       string
	place      string
	card       Card
	upload     string // File name of the background image.
	version    string // Identifies the picture's content.
}

// file returns the name and type of the card's picture. A painted scene is
// much smaller as a JPEG.
func (p *party) file() (name, mime string) {
	if designs.Find(p.card.Template) != nil {
		return "card.jpg", "image/jpeg"
	}
	return "card.png", "image/png"
}

// load collects the public facts of an event. It returns nil for an event the
// public invitation page does not show.
func (h *Handler) load(ctx context.Context, ev *event.Event) (*party, error) {
	if ev == nil || ev.Status != "published" {
		return nil, nil
	}
	design, err := h.cards.FindByEventID(ctx, ev.ID)
	if err != nil {
		return nil, err
	}
	if design == nil {
		// The public page's default card.
		design = &invite.InviteCard{TemplateID: "balloon-party", Heading: "You're Invited!", PrimaryColor: "#6366f1", SecondaryColor: "#f0abfc"}
	}
	p := &party{
		shareToken: ev.ShareToken,
		title:      oneLine(ev.Title, 200),
		when:       formatWhen(ev.EventDate, ev.Timezone),
		place:      oneLine(ev.Location, 200),
	}
	p.card = Card{
		Template: design.TemplateID, Primary: design.PrimaryColor, Secondary: design.SecondaryColor,
		Heading: oneLine(design.Heading, 200), Title: p.title, Date: p.when, Place: p.place,
		Plain: withoutDecorations(design.CustomData),
	}
	stamp := ""
	if d := designs.Find(design.TemplateID); d != nil {
		// It has colours of its own, and a title that may differ from the event's.
		stamp = d.Source
		p.card.Primary, p.card.Secondary, p.card.Plain = "", "", false
		var title string
		p.card.Colorway, title = designChoices(design.CustomData)
		if title = oneLine(title, 200); title != "" {
			p.card.Title = title
		}
	} else if name := uploadName(design.CustomData); name != "" {
		if stamp = statUpload(h.uploadsDir, name); stamp != "" {
			p.upload = name
		}
	}
	key, err := json.Marshal([]any{look, p.card, stamp})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(key)
	p.version = hex.EncodeToString(sum[:8])
	return p, nil
}

// formatWhen writes the start in the event's own time zone.
func formatWhen(t time.Time, timezone string) string {
	return templates.FormatEventDate(t, timezone, "Monday, January 2, 2006 at 3:04 PM MST")
}

// validToken reports whether a token can exist. PostgreSQL answers a lookup of
// anything that is not valid text with an error, not with "nothing found".
func validToken(token string) bool {
	return token != "" && !strings.ContainsFunc(token, func(r rune) bool {
		return !strings.ContainsRune("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_", r)
	})
}

func (h *Handler) meta(p *party, pageURL, pageTitle string) meta {
	file, mime := p.file()
	desc := p.when
	if p.place != "" {
		desc += " · " + p.place
	}
	return meta{
		pageTitle:   pageTitle,
		title:       p.title,
		description: desc,
		url:         h.baseURL + pageURL,
		image:       h.baseURL + "/i/" + url.PathEscape(p.shareToken) + "/" + file + "?v=" + p.version,
		imageType:   mime,
		imageAlt:    "Invitation card for " + p.title,
	}
}

func (h *Handler) invitePage(s shell) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()

		token := chi.URLParam(r, "shareToken")
		if !validToken(token) {
			writePage(w, http.StatusNotFound, s.plain())
			return
		}
		ev, err := h.events.FindByShareToken(ctx, token)
		var p *party
		if err == nil {
			p, err = h.load(ctx, ev)
		}
		switch {
		case err != nil:
			h.failed(err)
			writePage(w, http.StatusOK, s.plain())
		case p == nil:
			// The same answer for an unknown token and an unpublished event.
			writePage(w, http.StatusNotFound, s.plain())
		default:
			m := h.meta(p, "/i/"+url.PathEscape(token), p.title+" — You're Invited — OpenRSVP")
			writePage(w, http.StatusOK, s.with(m.tags()))
		}
	}
}

// rsvpPage serves a guest's personal link. The preview shows the event only:
// people forward these links, and the app that builds the preview is no guest.
func (h *Handler) rsvpPage(s shell) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
		defer cancel()

		token := chi.URLParam(r, "rsvpToken")
		if !validToken(token) {
			writePage(w, http.StatusNotFound, s.plain())
			return
		}
		guest, err := h.rsvps.FindByRSVPToken(ctx, token)
		if err == nil && guest == nil {
			writePage(w, http.StatusNotFound, s.plain())
			return
		}
		var p *party
		if err == nil {
			var ev *event.Event
			if ev, err = h.events.FindByID(ctx, guest.EventID); err == nil {
				p, err = h.load(ctx, ev)
			}
		}
		if err != nil {
			h.failed(err)
		}
		if err != nil || p == nil {
			// The page itself still works for a guest of a cancelled event.
			writePage(w, http.StatusOK, s.plain())
			return
		}
		m := h.meta(p, "/r/"+url.PathEscape(token), "Manage Your RSVP — "+p.title+" — OpenRSVP")
		writePage(w, http.StatusOK, s.with(m.tags()))
	}
}

func (h *Handler) failed(err error) {
	if !errors.Is(err, context.Canceled) {
		h.logger.Error().Err(err).Msg("link preview: lookup failed")
	}
}

func writePage(w http.ResponseWriter, status int, page []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Robots-Tag", noSearch)
	w.WriteHeader(status)
	_, _ = w.Write(page)
}

// picture serves the card. The version in the URL only makes a changed card a
// new address: the picture always comes from the event as it is now.
func (h *Handler) picture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", noSearch)
	// The CSRF middleware gives every visitor a cookie. Shared caches keep the
	// picture, and must not hand one visitor's cookie to the next.
	w.Header().Del("Set-Cookie")
	fail := func(status int) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, http.StatusText(status), status)
	}

	token := chi.URLParam(r, "shareToken")
	if !validToken(token) {
		fail(http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
	defer cancel()
	ev, err := h.events.FindByShareToken(ctx, token)
	var p *party
	if err == nil {
		p, err = h.load(ctx, ev)
	}
	if err != nil {
		h.failed(err)
		fail(http.StatusServiceUnavailable)
		return
	}
	if p == nil {
		fail(http.StatusNotFound)
		return
	}

	// An app that already has this picture needs no drawing.
	etag := `"` + p.version + `"`
	var data []byte
	if !strings.Contains(r.Header.Get("If-None-Match"), etag) {
		data, err = h.pictures.get(r.Context(), p.version, func() ([]byte, error) { return h.drawCard(p.card, p.upload) })
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			h.logger.Error().Err(err).Msg("link preview: picture failed")
			w.Header().Set("Retry-After", "30")
			fail(http.StatusServiceUnavailable)
			return
		}
	}
	// The type of the card as it is now, also at the address of an older one.
	_, mime := p.file()
	w.Header().Set("Content-Type", mime)
	w.Header().Set("ETag", etag)
	if r.URL.Query().Get("v") == p.version {
		// A day, not forever: an organizer may cancel or delete the event.
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
