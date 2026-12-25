package preview

import (
	_ "embed"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomediumitalic"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// Plus Jakarta Sans, the web app's own text font (SIL Open Font License, see
// fonts/OFL.txt). It covers Western European text only. The Go fonts step in
// for the rest of Latin, Greek and Cyrillic.
var (
	//go:embed fonts/PlusJakartaSans-Medium.ttf
	jakartaMedium []byte
	//go:embed fonts/PlusJakartaSans-Bold.ttf
	jakartaBold []byte
	//go:embed fonts/PlusJakartaSans-ExtraBold.ttf
	jakartaExtraBold []byte
	//go:embed fonts/PlusJakartaSans-MediumItalic.ttf
	jakartaItalic []byte
)

type weight int

const (
	medium weight = iota
	bold
	extraBold
	italic
)

// charset has the glyphs of one font. Every line is measured many times to find
// its size, and looking a glyph up in the font file is slow.
type charset struct {
	font   *sfnt.Font
	glyphs map[rune]outline
}

type outline struct {
	index   sfnt.GlyphIndex
	advance float64 // For size 1.
}

func (c charset) has(r rune) bool { _, ok := c.glyphs[r]; return ok }

// lastRune ends the part of Unicode to look for: the fonts have only a few
// ligatures and private symbols after it.
const lastRune = 0x2FFF

// family is a font with the ones that fill its gaps, in order. A font can come
// in several files that each have some of its letters.
type family [][]charset

func (f family) has(r rune) bool {
	return slices.ContainsFunc(f, func(sets []charset) bool { return hasRune(sets, r) })
}

func hasRune(sets []charset, r rune) bool {
	return slices.ContainsFunc(sets, func(c charset) bool { return c.has(r) })
}

func parse(b []byte) charset {
	f, err := sfnt.Parse(b)
	if err != nil {
		panic("preview: embedded font: " + err.Error())
	}
	c := charset{f, map[rune]outline{}}
	var buf sfnt.Buffer
	upm := fixed.I(int(f.UnitsPerEm()))
	for r := ' '; r <= lastRune; r++ {
		i, err := f.GlyphIndex(&buf, r)
		if err != nil || i == 0 {
			continue
		}
		if adv, err := f.GlyphAdvance(&buf, i, upm, font.HintingNone); err == nil {
			c.glyphs[r] = outline{i, float64(adv) / float64(upm)}
		}
	}
	return c
}

var families = sync.OnceValue(func() map[weight]family {
	one := func(b []byte) []charset { return []charset{parse(b)} }
	goBold := one(gobold.TTF)
	return map[weight]family{
		medium:    {one(jakartaMedium), one(gomedium.TTF)},
		bold:      {one(jakartaBold), goBold},
		extraBold: {one(jakartaExtraBold), goBold},
		italic:    {one(jakartaItalic), one(gomediumitalic.TTF)},
	}
})

// drawable returns the part of s the fonts can draw, on one line. Emoji and
// symbols without a glyph vanish. An accented letter without a glyph loses its
// accent. A word with a letter of another script vanishes as a whole, because
// half a word misleads. The result is empty when no letter or digit is left.
func drawable(s string) string {
	fam := families()[bold]
	covered := fam.has
	var words []string
	for _, word := range strings.Fields(norm.NFC.String(strings.ToValidUTF8(s, ""))) {
		var b strings.Builder
		for _, r := range word {
			if unicode.In(r, unicode.Mn, unicode.Me, unicode.C) {
				continue // Accents without a base, joiners, controls.
			}
			if covered(r) {
				b.WriteRune(r)
				continue
			}
			found := false
			for _, d := range norm.NFKD.String(string(r)) {
				if !unicode.Is(unicode.Mn, d) && covered(d) {
					b.WriteRune(d)
					found = true
				}
			}
			if !found && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				b.Reset()
				break
			}
		}
		if b.Len() > 0 {
			words = append(words, b.String())
		}
	}
	out := strings.Join(words, " ")
	if !strings.ContainsFunc(out, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return strings.Trim(out, " -–—·|,")
}

// typeface is one way to set text. Tracking is extra space between letters, as
// a part of the size.
type typeface struct {
	weight   weight
	tracking float64
	design   family // The font of an illustrated design, instead of the weight's.
	first    int    // The font of the family to set the text in.
}

func (t typeface) family() family {
	if t.design != nil {
		return t.design
	}
	return families()[t.weight]
}

// covering returns the typeface to set all of s in. Letters from two fonts in
// one text look broken, so one missing letter moves the whole text to the next
// font. A missing symbol moves only itself.
func (t typeface) covering(s string) typeface {
	fam := t.family()
	for t.first = 0; t.first < len(fam)-1; t.first++ {
		if !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) && !hasRune(fam[t.first], r) }) {
			break
		}
	}
	return t
}

type glyph struct {
	font  *sfnt.Font
	index sfnt.GlyphIndex
	x     float64 // For size 1.
}

// layout places the glyphs of one line at size 1 and returns its width.
func (t typeface) layout(s string) ([]glyph, float64) {
	fam := t.family()
	sets := slices.Concat(append(slices.Clone(fam[t.first:]), fam[:t.first]...)...)
	var buf sfnt.Buffer
	var out []glyph
	x := 0.0
	for _, r := range s {
		i := slices.IndexFunc(sets, func(c charset) bool { return c.has(r) })
		if i < 0 {
			continue
		}
		set := sets[i]
		g := set.glyphs[r]
		if n := len(out); n > 0 && out[n-1].font == set.font {
			upm := fixed.I(int(set.font.UnitsPerEm()))
			if k, err := set.font.Kern(&buf, out[n-1].index, g.index, upm, font.HintingNone); err == nil {
				x += float64(k) / float64(upm)
			}
		}
		out = append(out, glyph{set.font, g.index, x})
		x += g.advance + t.tracking
	}
	if len(out) > 0 {
		x -= t.tracking
	}
	return out, x
}

func (t typeface) width(s string) float64 {
	_, w := t.layout(s)
	return w
}

// path returns the outlines of a line, with its baseline starting at x, y.
func (t typeface) path(s string, x, y, size float64) path {
	glyphs, _ := t.layout(s)
	var buf sfnt.Buffer
	var p path
	for _, g := range glyphs {
		upm := fixed.I(int(g.font.UnitsPerEm()))
		segs, err := g.font.LoadGlyph(&buf, g.index, upm, nil)
		if err != nil {
			continue
		}
		at := func(q fixed.Point26_6) (float64, float64) {
			return x + size*(g.x+float64(q.X)/float64(upm)), y + size*float64(q.Y)/float64(upm)
		}
		for _, seg := range segs {
			ax, ay := at(seg.Args[0])
			bx, by := at(seg.Args[1])
			cx, cy := at(seg.Args[2])
			switch seg.Op {
			case sfnt.SegmentOpMoveTo:
				p.moveTo(ax, ay)
			case sfnt.SegmentOpLineTo:
				p.lineTo(ax, ay)
			case sfnt.SegmentOpQuadTo:
				p.quadTo(ax, ay, bx, by)
			case sfnt.SegmentOpCubeTo:
				p.cubeTo(ax, ay, bx, by, cx, cy)
			}
		}
	}
	return p
}

// words splits text at its spaces. No-break spaces hold words together.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' })
}

// phrase is a text with its words measured at size 1.
type phrase struct {
	face   typeface
	words  []string
	widths []float64
	space  float64
}

func (t typeface) measure(s string) phrase {
	p := phrase{face: t, words: words(s), space: t.width("n n") - 2*t.width("n")}
	for _, w := range p.words {
		p.widths = append(p.widths, t.width(w))
	}
	return p
}

// wrap breaks the text into lines no wider than width (at size 1). It reports
// whether every word fits. A word that does not fit is cut into pieces.
func (p phrase) wrap(width float64) (lines []string, whole bool) {
	whole = true
	line, used := "", 0.0
	for i, word := range p.words {
		w := p.widths[i]
		if line != "" && used+p.space+w <= width {
			line += " " + word
			used += p.space + w
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		for w > width {
			whole = false
			runes := []rune(word)
			n := 1
			for n < len(runes) && p.face.width(string(runes[:n+1])) <= width {
				n++
			}
			if n == len(runes) {
				break
			}
			lines = append(lines, string(runes[:n]))
			word = string(runes[n:])
			w = p.face.width(word)
		}
		line, used = word, w
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines, whole
}

// fits reports whether the text takes at most maxLines lines without cutting
// a word.
func (p phrase) fits(width float64, maxLines int) bool {
	lines, used := 1, 0.0
	for i, w := range p.widths {
		if w > width {
			return false
		}
		if i > 0 && used+p.space+w <= width {
			used += p.space + w
			continue
		}
		if i > 0 {
			lines++
		}
		used = w
	}
	return lines <= maxLines
}

// balance wraps the text into as few lines as wrap does, but as even as
// possible, so no single word hangs on the last line.
func (p phrase) balance(width float64) []string {
	lines, whole := p.wrap(width)
	if len(lines) < 2 || !whole {
		return lines
	}
	lo, hi := 0.0, width
	for range 10 {
		if mid := (lo + hi) / 2; p.fits(mid, len(lines)) {
			hi = mid
		} else {
			lo = mid
		}
	}
	lines, _ = p.wrap(hi)
	return lines
}

// fit finds the largest size between smallest and largest at which s takes at
// most maxLines lines. Text too long even for the smallest size ends in "…".
func (t typeface) fit(s string, width, smallest, largest float64, maxLines int) ([]string, float64) {
	p := t.measure(s)
	for size := largest; size >= smallest; size = math.Floor(size) - 1 {
		if p.fits(width/size, maxLines) {
			return p.balance(width / size), size
		}
	}
	lines, _ := p.wrap(width / smallest)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		for len(last) > 0 && t.width(string(last)+"…") > width/smallest {
			last = last[:len(last)-1]
		}
		lines[maxLines-1] = strings.TrimRight(string(last), " ,.-") + "…"
	}
	return lines, smallest
}
