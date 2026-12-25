package designs

import (
	"image"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/sfnt"
)

func TestDesignsAreComplete(t *testing.T) {
	require.NotEmpty(t, All())
	id := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	hex := regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	total := 0
	for i := range All() {
		d := &All()[i]
		assert.Regexp(t, id, d.ID)
		assert.Same(t, d, Find(d.ID))
		assert.NotEmpty(t, d.Name)
		assert.NotEmpty(t, d.Look)
		require.NotEmpty(t, d.Colorways, d.ID)
		x, y, w, h := d.Box[0], d.Box[1], d.Box[2], d.Box[3]
		assert.True(t, x >= 0 && y >= 0 && w >= 200 && h >= 150 && x+w <= 1200 && y+h <= 630, "%s: box %v", d.ID, d.Box)
		for i, c := range d.Colorways {
			assert.Equal(t, i, d.Colorway(c.Name), d.ID)
			for _, color := range []string{c.Ink, c.Accent, c.Paper} {
				assert.Regexp(t, hex, color, d.ID)
			}
			img, err := d.Picture(i)
			require.NoError(t, err, d.ID)
			assert.Equal(t, 1200, img.Bounds().Dx())
			assert.Equal(t, 630, img.Bounds().Dy())
			info, err := files.ReadFile("art/" + d.ID + "." + string(rune('0'+i)) + ".webp")
			require.NoError(t, err)
			assert.LessOrEqual(t, len(info), 40<<10, d.ID)
			total += len(info)
		}
		for _, s := range []Style{d.Heading, d.Title, d.Details} {
			fonts, err := Font(s.Font, s.Weight)
			require.NoError(t, err)
			if s.Font == "jakarta" || s.Font == "satoshi" {
				assert.Empty(t, fonts)
				continue
			}
			assert.NotEmpty(t, fonts, "%s: no font %s %d", d.ID, s.Font, s.Weight)
			for _, f := range fonts {
				_, err := sfnt.Parse(f)
				assert.NoError(t, err, "%s: font %s", d.ID, s.Font)
			}
		}
	}
	t.Logf("%d designs, %d KB of pictures", len(All()), total>>10)
	assert.Equal(t, 0, All()[0].Colorway("no such colourway"))
	assert.Nil(t, Find("no-such-design"))
}

func TestFullRange(t *testing.T) {
	img := image.NewYCbCr(image.Rect(0, 0, 2, 2), image.YCbCrSubsampleRatio420)
	for i, want := range []struct {
		y, cb, cr uint8
		rgb       [3]uint8
	}{
		{16, 128, 128, [3]uint8{0, 0, 0}},
		{235, 128, 128, [3]uint8{255, 255, 255}},
		{81, 90, 240, [3]uint8{254, 0, 0}},
	} {
		for j := range img.Y {
			img.Y[j] = want.y
		}
		img.Cb[0], img.Cr[0] = want.cb, want.cr
		got := fullRange(img).RGBAAt(1, 1)
		assert.InDelta(t, want.rgb[0], got.R, 1, "%d", i)
		assert.InDelta(t, want.rgb[1], got.G, 1, "%d", i)
		assert.InDelta(t, want.rgb[2], got.B, 1, "%d", i)
	}
}
