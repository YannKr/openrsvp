package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/designs"
	"github.com/yannkr/openrsvp/internal/invite"
)

func TestDesignPicture(t *testing.T) {
	f := setup(t)
	ev := f.event(nil)
	ctx := context.Background()
	d := designs.All()[0]
	card := &invite.InviteCard{ID: "c1", EventID: ev.ID, TemplateID: d.ID, Heading: "Hi", PrimaryColor: "#112233", SecondaryColor: "#445566", CustomData: "{}"}
	save := func(customData string) string {
		card.CustomData = customData
		require.NoError(t, f.cards.Upsert(ctx, card))
		return f.imageURL("/i/share123")
	}

	first := save("{}")
	assert.Contains(t, first, "/i/share123/card.jpg?v=")
	assert.Contains(t, f.get("/i/share123").Body.String(), `<meta property="og:image:type" content="image/jpeg" />`)
	// Also at the address an app may still know from an earlier card.
	for _, path := range []string{first, "/i/share123/card.png?v=old"} {
		rr := f.get(path)
		assert.Equal(t, "image/jpeg", rr.Header().Get("Content-Type"))
		img, err := jpeg.Decode(bytes.NewReader(rr.Body.Bytes()))
		require.NoError(t, err)
		assert.Equal(t, Width, img.Bounds().Dx())
		assert.Equal(t, Height, img.Bounds().Dy())
		assert.LessOrEqual(t, rr.Body.Len(), MaxBytes)
	}

	colors, err := json.Marshal(map[string]string{"colorway": d.Colorways[1].Name})
	require.NoError(t, err)
	second := save(string(colors))
	assert.NotEqual(t, first, second, "other colours")
	third := save(`{"title":"Mia is turning 6"}`)
	assert.NotEqual(t, first, third, "other title")
	// The page still names the event itself.
	assert.Contains(t, f.get("/i/share123").Body.String(), `property="og:title" content="Mia&#39;s 6th Birthday"`)
	// What only the other templates use changes nothing, and nonsense is no error.
	assert.Equal(t, first, save(`{"decorations":false,"backgroundImage":"/api/v1/uploads/x.png","colorway":7,"title":[]}`))
	assert.Equal(t, 200, f.get(save(`{"colorway":"no such colours"}`)).Code)
}

func TestClassicCardsKeepTheirAddress(t *testing.T) {
	key, err := json.Marshal(Card{Template: "confetti"})
	require.NoError(t, err)
	assert.NotContains(t, string(key), "Colorway")
}

func TestDesignTextStaysInItsBox(t *testing.T) {
	t.Parallel()
	cards := []Card{
		{Heading: "You’re invited!", Title: "Party", Date: "Saturday, February 13, 2027 at 2:00 PM PST", Place: "12 Garden Lane"},
		{Heading: strings.Repeat("Grand Ball ", 18), Title: strings.Repeat("W", 200), Date: "Wednesday, September 22, 2027 at 12:30 PM GMT+5:45", Place: strings.Repeat("Long Street ", 16)},
		{Title: "День рождения Александры Константиновны Преображенской, шесть лет"},
		{Title: "🎉"},
	}
	for i := range designs.All() {
		d := &designs.All()[i]
		for n, card := range cards {
			c := newCanvas()
			empty := c.img.RGBAAt(0, 0)
			colors := designs.Colorway{Ink: "#000000", Accent: "#c00000", Paper: "#ffffff"}
			require.NoError(t, designText(c, card, d, colors))
			const slack = 9 // Overhanging letters and accents.
			drawn := false
			for y := range Height {
				for x := range Width {
					if c.img.RGBAAt(x, y) == empty {
						continue
					}
					drawn = true
					fx, fy := float64(x), float64(y)
					if fx < d.Box[0]-slack || fx > d.Box[0]+d.Box[2]+slack || fy < d.Box[1]-slack || fy > d.Box[1]+d.Box[3]+slack {
						t.Fatalf("%s: text %d at %d,%d outside its box %v", d.ID, n, x, y, d.Box)
					}
				}
			}
			assert.Equal(t, n < 3, drawn, "%s: text %d", d.ID, n)
		}
	}
}

func TestLinesBreakWhereAPersonWould(t *testing.T) {
	show := func(s string) string { return strings.ReplaceAll(s, "\u00a0", "_") }
	assert.Equal(t, "Saturday, February_13,_2027 at_2:00_PM_PST", show(bindDate("Saturday, February 13, 2027 at 2:00 PM PST")))
	assert.Equal(t, "soon", show(bindDate("soon")))
	assert.Equal(t, "The_Fern_House, 18_Alder_Lane, Maplewood", show(bindPlace("The Fern House, 18 Alder Lane, Maplewood")))
	assert.Equal(t, "Community Hall of Springfield, 7_Long Street of the Old Harbour", show(bindPlace("Community Hall of Springfield, 7 Long Street of the Old Harbour")))
}
