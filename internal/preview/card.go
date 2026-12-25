package preview

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strings"

	"github.com/yannkr/openrsvp/internal/designs"
)

// MaxBytes is the most a picture may weigh. Messaging apps skip heavier ones.
const MaxBytes = 600 * 1000

// Card is everything the picture shows.
type Card struct {
	Template  string
	Primary   string // CSS hex colours, empty for the template's own.
	Secondary string
	Heading   string
	Title     string
	Date      string
	Place     string
	// Plain leaves out the template's motifs. Empty for most cards, so that
	// their pictures keep their address.
	Plain bool `json:",omitempty"`
	// Colorway is the choice of colours of an illustrated design.
	Colorway string `json:",omitempty"`
}

type rect struct{ x0, y0, x1, y1 float64 }

// theme is the look of one template, matching InviteCardPreview.svelte.
type theme struct {
	primary, secondary uint32 // Used when the card has no colour of its own.

	background func(c *canvas, p, s rgba)
	motifs     func(c *canvas, p, s rgba)
	area       rect // Free of motifs, for the text.

	heading   typeface
	upper     bool
	headSize  float64
	headPaint func(p, s rgba, box rect) paint
	shadow    bool // A hard comic-book shadow in the secondary colour.
	divider   func(c *canvas, x, y float64, p, s rgba)

	base   rgba // The colour behind the text, for contrast.
	title  rgba
	detail rgba
	dark   bool
	chalk  bool
}

// plain paints the heading in the primary colour.
func plain(p, _ rgba, _ rect) paint { return solid(p) }

func parseColor(s string, fallback uint32) rgba {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 || len(s) == 4 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 && len(s) != 8 {
		return rgb(fallback)
	}
	var v uint32
	for _, d := range []byte(s[:6]) {
		switch {
		case d >= '0' && d <= '9':
			d -= '0'
		case d|0x20 >= 'a' && d|0x20 <= 'f':
			d = d | 0x20 - 'a' + 10
		default:
			return rgb(fallback)
		}
		v = v<<4 | uint32(d)
	}
	return rgb(v)
}

// render draws the card, an illustrated design as a JPEG and any other as a
// PNG. backdrop may be nil.
func render(card Card, backdrop image.Image) ([]byte, error) {
	if d := designs.Find(card.Template); d != nil {
		return renderDesign(card, d)
	}
	if backdrop != nil {
		// A sharp photo can weigh more than a megabyte as a PNG. Soften it
		// until the picture is light enough.
		for _, blur := range []int{2, 4, 8, 24} {
			out, err := encode(paintCard(card, soften(backdrop, blur)))
			if err != nil {
				return nil, err
			}
			if len(out) <= MaxBytes {
				return out, nil
			}
		}
	}
	return encode(paintCard(card, nil))
}

func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func paintCard(card Card, backdrop *image.RGBA) *image.RGBA {
	th, ok := themes[card.Template]
	if !ok {
		th = fallbackTheme
	}
	p, s := parseColor(card.Primary, th.primary), parseColor(card.Secondary, th.secondary)

	c := newCanvas()
	if backdrop != nil {
		c.photo(backdrop, th)
	} else {
		th.background(c, p, s)
	}
	motifs := th.motifs
	if card.Plain {
		motifs = fallbackTheme.motifs // Just a frame.
	}
	motifs(c, p, s)
	th.text(c, card, p, s)
	return c.img
}

// photo lays the organizer's image under a veil that is densest behind the
// text, as the page does with its overlay.
func (c *canvas) photo(img *image.RGBA, th theme) {
	copy(c.img.Pix, img.Pix)
	veil, edge, middle := white, 0.42, 0.90
	if th.dark {
		veil, edge, middle = rgb(0x1C1917), 0.50, 0.88
	}
	a := th.area
	cx, cy := (a.x0+a.x1)/2, (a.y0+a.y1)/2
	rx, ry := (a.x1-a.x0)/2, (a.y1-a.y0)/2
	c.fillAll(func(x, y float64) rgba {
		dx := max(math.Abs(x-cx)-rx*0.94, 0) / (Width / 2 * 0.36)
		dy := max(math.Abs(y-cy)-ry*0.90, 0) / (Height / 2 * 0.46)
		t := min(math.Hypot(dx, dy), 1)
		t = t * t * (3 - 2*t)
		return veil.alpha(middle + (edge-middle)*t)
	})
}

// block is a piece of text with its final size.
type block struct {
	face   typeface
	lines  []string
	size   float64
	height float64 // Line height as a part of the size.
	before float64 // Space above.
	draw   func(b block, y float64)
}

func (b block) total() float64 { return b.before + float64(len(b.lines))*b.size*b.height }

func (th theme) text(c *canvas, card Card, p, s rgba) {
	heading, title := drawable(card.Heading), drawable(card.Title)
	if strings.EqualFold(heading, title) {
		heading = ""
	}
	headSize := th.headSize
	if heading == "" {
		heading, title = title, ""
		headSize *= 1.12
	}
	bodyFace := typeface{weight: bold}.covering(title)
	a := th.area
	cx, width := (a.x0+a.x1)/2, a.x1-a.x0
	titleLines := 3
	if bodyFace.width(title)*30 > 2*width {
		// A very long title needs the room more than the heading does.
		titleLines, headSize = 6, headSize*0.62
	}
	if th.upper {
		heading = strings.ToUpper(heading)
	}
	headFace := th.heading.covering(heading)

	headColor := p.readable(th.base, 3.6)
	second := s.readable(th.base, 3)
	accent := s.readable(th.base, 2.2)
	finish := func(col paint) paint {
		if th.chalk {
			return chalky(col)
		}
		return col
	}

	build := func(k float64) (blocks []block) {
		if heading != "" {
			// One line looks best, unless that makes it much smaller.
			lines, size := []string{heading}, min(headSize*k, width/headFace.width(heading))
			if size < headSize*k*0.72 {
				lines, size = headFace.fit(heading, width, 30*k, headSize*k, 4)
			}
			blocks = append(blocks, block{face: headFace, lines: lines, size: size, height: 1.14, draw: func(b block, y float64) {
				for i, line := range b.lines {
					w := b.face.width(line) * b.size
					base := y + (float64(i)+0.84)*b.size*b.height
					shape := b.face.path(line, cx-w/2, base, b.size)
					if th.shadow {
						off := max(b.size*0.055, 2)
						c.fill(shape.place(off, off, 1, 0), solid(second))
					}
					c.fill(shape, finish(th.headPaint(headColor, second, rect{cx - w/2, base - b.size*0.8, cx + w/2, base})))
				}
			}})
		}
		if title != "" {
			lines, size := bodyFace.fit(title, width, 27*k, 50*k, titleLines)
			blocks = append(blocks, block{face: bodyFace, lines: lines, size: size, height: 1.22, before: 12 * k, draw: func(b block, y float64) {
				for i, line := range b.lines {
					w := b.face.width(line) * b.size
					c.fill(b.face.path(line, cx-w/2, y+(float64(i)+0.80)*b.size*b.height, b.size), finish(solid(th.title)))
				}
			}})
		}
		if th.divider != nil && len(blocks) > 0 {
			blocks = append(blocks, block{lines: []string{""}, size: 26 * k, height: 1, before: 20 * k, draw: func(b block, y float64) {
				th.divider(c, cx, y+b.size/2, p.readable(th.base, 1.8), accent)
			}})
		}
		const iconRoom = 1.45 // Icon and gap, as a part of the size.
		before, largest := 24*k, 36*k
		for _, d := range []struct {
			text string
			icon func(*canvas, float64, float64, float64, paint)
		}{{drawable(card.Date), calendarIcon}, {drawable(card.Place), pinIcon}} {
			if d.text == "" {
				continue
			}
			f := typeface{weight: medium}.covering(d.text)
			// One line reads best, unless that makes it small.
			smallest, count := 27*k, 1
			if (f.width(d.text)+iconRoom)*smallest > width {
				smallest, count = 22*k, 3
			}
			lines, size := f.fit(d.text, width-iconRoom*largest, smallest, largest, count)
			if count == 1 {
				lines, size = []string{d.text}, min(largest, width/(f.width(d.text)+iconRoom))
			}
			largest = size // The place is never larger than the date.
			blocks = append(blocks, block{face: f, lines: lines, size: size, height: 1.3, before: before, draw: func(b block, y float64) {
				for i, line := range b.lines {
					w := b.face.width(line) * b.size
					x := cx - w/2
					base := y + (float64(i)+0.76)*b.size*b.height
					if i == 0 {
						x += iconRoom * b.size / 2
						d.icon(c, x-iconRoom*b.size, base-b.size*0.86, b.size, finish(solid(accent)))
					}
					c.fill(b.face.path(line, x, base, b.size), finish(solid(th.detail)))
				}
			}})
			before = 10 * k
		}
		return blocks
	}

	var blocks []block
	total := 0.0
	for k := 1.0; k >= 0.5; k -= 0.04 {
		blocks, total = build(k), 0
		for _, b := range blocks {
			total += b.total()
		}
		if total <= a.y1-a.y0 {
			break
		}
	}
	y := (a.y0+a.y1)/2 - total/2
	for _, b := range blocks {
		b.draw(b, y+b.before)
		y += b.total()
	}
}

// calendarIcon and pinIcon are the page's own line icons, drawn on a 24-unit
// grid.
func calendarIcon(c *canvas, x, y, size float64, col paint) {
	u := size / 24
	p := append(roundRect(3, 5, 21, 21, 2.2).closed(), []pt{{8, 3}, {8, 7}}, []pt{{16, 3}, {16, 7}}, []pt{{7, 11}, {17, 11}})
	c.stroke(p.place(x, y, u, 0), 2.1*u, col)
}

func pinIcon(c *canvas, x, y, size float64, col paint) {
	u := size / 24
	var drop path
	drop.moveTo(17.66, 16.66)
	drop.lineTo(13.41, 20.9)
	drop.quadTo(12, 22, 10.59, 20.9)
	drop.lineTo(6.34, 16.66)
	drop[0] = append(drop[0], arc(12, 11, 8, 3*math.Pi/4, 9*math.Pi/4)[0]...)
	p := append(drop.closed(), circle(12, 11, 3).closed()...)
	c.stroke(p.place(x, y, u, 0), 2.1*u, col)
}
