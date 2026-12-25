package preview

import (
	"bytes"
	"image/draw"
	"image/jpeg"
	"regexp"
	"strings"
	"sync"

	"github.com/yannkr/openrsvp/internal/designs"
)

// designFonts keeps the fonts that were used, by name and weight.
var designFonts sync.Map

// face returns the font of a design's style. The server's own font steps in
// for letters it lacks, and is the font of styles without a file.
func face(s designs.Style) (typeface, error) {
	t := typeface{weight: medium}
	if s.Weight >= 650 {
		t.weight = bold
	}
	if s.Weight >= 750 {
		t.weight = extraBold
	}
	key := designs.Style{Font: s.Font, Weight: s.Weight}
	if fam, ok := designFonts.Load(key); ok {
		t.design = fam.(family)
		return t, nil
	}
	fonts, err := designs.Font(s.Font, s.Weight)
	if err != nil {
		return t, err
	}
	fam := families()[t.weight]
	if len(fonts) > 0 {
		var sets []charset
		for _, f := range fonts {
			sets = append(sets, parse(f))
		}
		fam = append(family{sets}, fam...)
	}
	designFonts.Store(key, fam)
	t.design = fam
	return t, nil
}

// renderDesign writes a card's text into the picture of its design.
func renderDesign(card Card, d *designs.Design) ([]byte, error) {
	n := d.Colorway(card.Colorway)
	art, err := d.Picture(n)
	if err != nil {
		return nil, err
	}
	c := newCanvas()
	draw.Draw(c.img, c.img.Rect, art, art.Bounds().Min, draw.Src)
	if err := designText(c, card, d, d.Colorways[n]); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, c.img, &jpeg.Options{Quality: 88})
	return buf.Bytes(), err
}

// houseNumber finds numbers that belong to the next word: "18 Alder Lane".
var houseNumber = regexp.MustCompile(`\b(\d{1,5}) `)

// bindPlace lets an address break after its commas, as far as that is possible.
func bindPlace(s string) string {
	parts := strings.Split(s, ", ")
	for i, p := range parts {
		if len([]rune(p)) <= 22 {
			parts[i] = strings.ReplaceAll(p, " ", "\u00a0")
		} else {
			parts[i] = houseNumber.ReplaceAllString(p, "$1\u00a0")
		}
	}
	return strings.Join(parts, ", ")
}

// bindDate lets a date break only after the weekday and before the time.
func bindDate(s string) string {
	weekday, rest, ok := strings.Cut(s, ", ")
	if !ok {
		return s
	}
	day, clock, _ := strings.Cut(rest, " at ")
	out := weekday + ", " + strings.ReplaceAll(day, " ", "\u00a0")
	if clock != "" {
		out += " at\u00a0" + strings.ReplaceAll(clock, " ", "\u00a0")
	}
	return out
}

// designText fits heading, title, date and place into the design's box, as
// large as they go.
func designText(c *canvas, card Card, d *designs.Design, colors designs.Colorway) error {
	heading, title := drawable(card.Heading), drawable(card.Title)
	if strings.EqualFold(heading, title) {
		heading = ""
	}
	if title == "" {
		heading, title = "", heading
	}
	paper, ink := parseColor(colors.Paper, 0xFFFFFF), parseColor(colors.Ink, 0x1C1917)
	accent := parseColor(colors.Accent, 0x1C1917).readable(paper, 3)
	x, y, width, height := d.Box[0], d.Box[1], d.Box[2], d.Box[3]

	type part struct {
		text         string
		style        designs.Style
		color        rgba
		size, before float64 // At scale 1.
		lines        int
		lineHeight   float64
	}
	// A preview is small on a phone: the small print grows more than the title.
	details := max(d.Details.Max*1.9, 32)
	gap := 26.0
	if card.Date == "" {
		gap = 12
	}
	parts := []part{
		{heading, d.Heading, ink, max(d.Heading.Max*1.8, 34), 0, 3, 1.2},
		{title, d.Title, accent, d.Title.Max * 2, 10, 5, 1.1},
		{bindDate(drawable(card.Date)), d.Details, ink, details, gap, 3, 1.28},
		{bindPlace(drawable(card.Place)), d.Details, ink, details, 12, 4, 1.28},
	}

	var blocks []block
	var total float64
	for k := 1.3; k >= 0.3; k -= 0.05 {
		blocks, total = blocks[:0], 0
		whole := true
		for _, p := range parts {
			if p.text == "" {
				continue
			}
			t, err := face(p.style)
			if err != nil {
				return err
			}
			if p.style.Upper {
				p.text = strings.ToUpper(p.text)
			}
			t = t.covering(p.text)
			lines, size := t.fit(p.text, width, p.size*k*0.6, p.size*k, p.lines)
			// Shortened or broken words: rather everything smaller.
			whole = whole && strings.Join(lines, " ") == strings.Join(words(p.text), " ")
			before := p.before * k
			if len(blocks) == 0 {
				before = 0
			}
			color := p.color
			b := block{face: t, lines: lines, size: size, height: p.lineHeight, before: before, draw: func(b block, y float64) {
				for i, line := range b.lines {
					left := x
					if d.Align != "left" {
						left += (width - b.face.width(line)*b.size) / 2
					}
					base := y + (float64(i)+0.5)*b.size*b.height + b.size*0.33
					c.fill(b.face.path(line, left, base, b.size), solid(color))
				}
			}}
			blocks = append(blocks, b)
			total += b.total()
		}
		if whole && total <= height {
			break
		}
	}
	y += max(height-total, 0) / 2
	for _, b := range blocks {
		b.draw(b, y+b.before)
		y += b.total()
	}
	return nil
}
