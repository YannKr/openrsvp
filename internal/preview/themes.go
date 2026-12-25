package preview

import (
	"math"
	"math/rand/v2"
)

// The motifs below are drawn in picture pixels. Every template keeps its text
// area free, and uses a fixed random seed so the same card always gives the
// same picture.

func newRand(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, 7)) }

func between(r *rand.Rand, lo, hi float64) float64 { return lo + r.Float64()*(hi-lo) }

// wash is a soft diagonal gradient of the two colours over white.
func wash(a, b float64) func(*canvas, rgba, rgba) {
	return func(c *canvas, p, s rgba) {
		c.fillAll(linear(pt{0, 0}, pt{Width, Height}, white.mix(p, a), white.mix(s, b)))
	}
}

func frame(inset, radius float64) path {
	return roundRect(inset, inset, Width-inset, Height-inset, radius).closed()
}

var (
	ink      = rgb(0x292524)
	inkSoft  = rgb(0x44403C)
	paleBase = rgb(0xFBF3F0)
	festive  = []rgba{rgb(0xE54666), rgb(0xF472B6), rgb(0xF59E0B), rgb(0x10B981), rgb(0x3B82F6), rgb(0xEF4444)}
)

var fallbackTheme = theme{
	primary: 0xE54666, secondary: 0xF472B6,
	background: wash(0.16, 0.20),
	motifs:     func(c *canvas, p, _ rgba) { c.stroke(frame(26, 34), 4, solid(p)) },
	area:       rect{130, 80, 1070, 550},
	heading:    typeface{weight: extraBold, tracking: -0.02}, headSize: 84, headPaint: plain,
	base: paleBase, title: inkSoft, detail: inkSoft,
}

var themes = map[string]theme{
	"balloon-party": {
		primary: 0xEA580C, secondary: 0xD97706,
		background: wash(0.13, 0.19), motifs: balloonParty,
		area:    rect{250, 72, 950, 558},
		heading: typeface{weight: extraBold, tracking: -0.025}, headSize: 82, headPaint: plain,
		base: paleBase, title: inkSoft, detail: inkSoft,
	},
	"confetti": {
		primary: 0xE54666, secondary: 0xF472B6,
		background: wash(0.07, 0.10), motifs: confetti,
		area:    rect{205, 100, 995, 530},
		heading: typeface{weight: extraBold, tracking: -0.02}, headSize: 84,
		headPaint: func(p, s rgba, b rect) paint { return linear(pt{b.x0, b.y0}, pt{b.x1, b.y1}, p, s) },
		base:      rgb(0xFFF7F8), title: inkSoft, detail: inkSoft,
	},
	"unicorn-magic": {
		primary: 0xA855F7, secondary: 0xEC4899,
		background: func(c *canvas, _, _ rgba) {
			c.fillAll(linear(pt{0, 0}, pt{Width, Height}, rgb(0xE4D3FD), rgb(0xFBE3F3), rgb(0xFFE9F2), rgb(0xE9DBFE)))
		},
		motifs: unicornMagic,
		area:   rect{225, 74, 975, 508},
		// The page paints this heading in fixed colours, whatever was chosen.
		heading: typeface{weight: extraBold, tracking: -0.02}, headSize: 84,
		headPaint: func(_, _ rgba, b rect) paint {
			return linear(pt{b.x0, b.y0}, pt{b.x1, b.y1}, rgb(0x9333EA), rgb(0xDB2777), rgb(0xA855F7))
		},
		base: rgb(0xFBE9F8), title: rgb(0x4A3560), detail: rgb(0x4A3560),
	},
	"superhero": {
		primary: 0xEF4444, secondary: 0x3B82F6,
		background: superheroRays, motifs: superhero,
		area:    rect{258, 82, 942, 548},
		heading: typeface{weight: extraBold, tracking: 0.03}, upper: true, headSize: 80, headPaint: plain, shadow: true,
		base: rgb(0xFFF6E0), title: ink, detail: ink,
	},
	"garden-picnic": {
		primary: 0x22C55E, secondary: 0xA3E635,
		background: func(c *canvas, _, _ rgba) {
			c.fillAll(linear(pt{0, 0}, pt{0, Height}, rgb(0xE6F7E6), rgb(0xF8FCEB), rgb(0xE3F6E4)))
		},
		motifs:  gardenPicnic,
		area:    rect{245, 78, 955, 552},
		heading: typeface{weight: bold, tracking: -0.01}, headSize: 80,
		headPaint: func(_, _ rgba, _ rect) paint { return solid(rgb(0x166534)) },
		base:      rgb(0xF4FBEC), title: rgb(0x3F4A3A), detail: rgb(0x3F4A3A),
	},
	"elegant-affair": {
		primary: 0xE54666, secondary: 0xD4A574,
		background: func(c *canvas, p, s rgba) {
			paper := rgb(0xFFFDFA)
			c.fillAll(radial(pt{Width / 2, Height / 2}, 720, paper, paper.mix(s, 0.05), paper.mix(p, 0.13)))
		},
		motifs:  elegantAffair,
		area:    rect{190, 92, 1010, 538},
		heading: typeface{weight: italic, tracking: 0.015}, headSize: 82, headPaint: plain, divider: flourish,
		base: rgb(0xFFFCF8), title: inkSoft, detail: rgb(0x57534E),
	},
	"clean-minimal": {
		primary: 0xE7E5E4, secondary: 0xE54666,
		background: func(*canvas, rgba, rgba) {}, motifs: cleanMinimal,
		area:    rect{150, 90, 1050, 540},
		heading: typeface{weight: bold, tracking: -0.025}, headSize: 84,
		headPaint: func(_, _ rgba, _ rect) paint { return solid(rgb(0x1C1917)) },
		divider: func(c *canvas, x, y float64, _, s rgba) {
			c.stroke(path{{{x - 30, y}, {x + 30, y}}}, 5, solid(s))
		},
		base: white, title: inkSoft, detail: rgb(0x65605B),
	},
	"tropical-vibes": {
		primary: 0xF97316, secondary: 0xFBBF24,
		background: tropicalSky, motifs: tropicalVibes,
		area:    rect{235, 58, 965, 470},
		heading: typeface{weight: extraBold, tracking: -0.02}, headSize: 82, headPaint: plain,
		base: rgb(0xFFF3DD), title: rgb(0x4A3728), detail: rgb(0x4A3728),
	},
	"vintage-retro": {
		primary: 0x92400E, secondary: 0xD97706,
		background: vintagePaper, motifs: vintageRetro,
		area:    rect{234, 92, 966, 538},
		heading: typeface{weight: extraBold, tracking: 0.06}, upper: true, headSize: 72, headPaint: plain, divider: starRule,
		base: rgb(0xF8ECD2), title: rgb(0x78350F), detail: rgb(0x7C3A10),
	},
	"chalkboard": {
		primary: 0x44403C, secondary: 0xA8A29E,
		background: slate, motifs: chalkboard,
		area:    rect{225, 134, 975, 556},
		heading: typeface{weight: bold, tracking: 0}, headSize: 82,
		headPaint: func(_, _ rgba, _ rect) paint { return solid(rgb(0xF5F5F4)) },
		base:      rgb(0x23211F), title: rgb(0xDEDAD7), detail: rgb(0xC3BDB8), dark: true, chalk: true,
	},
}

// --- Balloon party ---

func balloon(c *canvas, x, y, r, tilt float64, col rgba, end pt) {
	knot := polygon(pt{0, 1.08}, pt{-0.13, 1.27}, pt{0.13, 1.27}).place(x, y, r, tilt)
	from := knot[0]
	sx, sy := (from[1].x+from[2].x)/2, (from[1].y+from[2].y)/2
	var str path
	str.moveTo(sx, sy)
	str.cubeTo(sx+r*0.35, sy+(end.y-sy)*0.35, end.x-r*0.45, sy+(end.y-sy)*0.65, end.x, end.y)
	c.stroke(str, 2.4, solid(col.mix(black, 0.25).alpha(0.55)))

	var half path
	half.moveTo(0, -1)
	half.cubeTo(0.52, -1, 0.88, -0.62, 0.88, -0.10)
	half.cubeTo(0.88, 0.50, 0.36, 0.92, 0, 1.14)
	half.cubeTo(-0.36, 0.92, -0.88, 0.50, -0.88, -0.10)
	half.cubeTo(-0.88, -0.62, -0.52, -1, 0, -1)
	body := half.place(x, y, r, tilt)
	c.glow(body.place(6, 12, 1, 0), 16, solid(col.mix(black, 0.5).alpha(0.22)))
	shade := radial(pt{x - r*0.32, y - r*0.42}, r*1.65, col.mix(white, 0.42), col.mix(white, 0.10), col, col.mix(black, 0.20))
	c.fill(knot, solid(col.mix(black, 0.12)))
	c.fill(body, shade)
	c.fill(ellipse(-0.40, -0.50, 0.13, 0.25).place(x, y, r, tilt+0.55), solid(white.alpha(0.55)))
}

func balloonParty(c *canvas, p, s rgba) {
	c.stroke(frame(24, 40).dashed(22, 15), 5, solid(p.alpha(0.75)))
	r := newRand(11)
	bits := []rgba{p, s, rgb(0xF59E0B), rgb(0xF472B6), rgb(0x38BDF8)}
	for i := range 34 {
		x, y := between(r, 60, Width-60), between(r, 52, Height-52)
		if x > 240 && x < 960 && y > 76 && y < 554 {
			continue
		}
		c.fill(circle(x, y, between(r, 3.5, 7)), solid(bits[i%len(bits)].alpha(0.6)))
	}
	left, right := pt{128, 640}, pt{1072, 640}
	balloon(c, 196, 300, 58, 0.16, rgb(0xFBBF24), left)
	balloon(c, 72, 268, 62, -0.12, s, left)
	balloon(c, 138, 150, 76, 0.02, p, left)
	balloon(c, 106, 408, 50, -0.10, rgb(0x38BDF8), left)

	balloon(c, 1000, 262, 56, -0.14, rgb(0x38BDF8), right)
	balloon(c, 1130, 310, 62, 0.14, p, right)
	balloon(c, 1070, 148, 76, 0.03, s, right)
	balloon(c, 1056, 416, 50, -0.04, rgb(0xF472B6), right)
}

// --- Confetti ---

func confetti(c *canvas, p, s rgba) {
	cols := append([]rgba{p, s}, festive...)
	r := newRand(5)
	type spot struct{ x, y, r float64 }
	var taken []spot
	for tries := 0; tries < 4000 && len(taken) < 150; tries++ {
		x, y := between(r, 26, Width-26), between(r, 26, Height-26)
		// Distance from the text, so the pieces thin out towards it.
		d := max(math.Abs(x-Width/2)-400, math.Abs(y-Height/2)-222)
		if d < 12 || r.Float64() > 0.25+d/110 {
			continue
		}
		size := between(r, 9, 19)
		free := true
		for _, t := range taken {
			if math.Hypot(t.x-x, t.y-y) < t.r+size+5 {
				free = false
				break
			}
		}
		if !free {
			continue
		}
		taken = append(taken, spot{x, y, size})
		col := solid(cols[r.IntN(len(cols))].alpha(between(r, 0.72, 0.95)))
		turn := between(r, 0, 2*math.Pi)
		switch r.IntN(6) {
		case 0, 1:
			c.fill(circle(x, y, size*0.48), col)
		case 2, 3:
			c.fill(roundRect(-1, -0.42, 1, 0.42, 0.14).place(x, y, size*0.85, turn), col)
		case 4:
			c.fill(polygon(pt{0, -0.9}, pt{0.8, 0.5}, pt{-0.8, 0.5}).place(x, y, size*0.8, turn), col)
		default:
			var w path
			w.moveTo(-1.3, 0)
			w.cubeTo(-0.9, -1.1, -0.5, -1.1, 0, 0)
			w.cubeTo(0.5, 1.1, 0.9, 1.1, 1.3, 0)
			c.stroke(w.place(x, y, size*0.95, turn), 5, col)
		}
	}
	border := linear(pt{0, 0}, pt{Width, Height}, festive[0], festive[1], festive[2], festive[3])
	c.stroke(polygon(pt{0, 0}, pt{Width, 0}, pt{Width, Height}, pt{0, Height}).closed(), 24, border)
}

// --- Unicorn magic ---

// sparkle is a four-pointed star.
func sparkle(x, y, r float64) path {
	var p path
	const w = 0.13
	p.moveTo(0, -1)
	p.quadTo(w, -w, 1, 0)
	p.quadTo(w, w, 0, 1)
	p.quadTo(-w, w, -1, 0)
	p.quadTo(-w, -w, 0, -1)
	return p.place(x, y, r, 0)
}

func star(points int, inner float64) path {
	s := make([]pt, 0, points*2)
	for i := range points * 2 {
		r := 1.0
		if i%2 == 1 {
			r = inner
		}
		sin, cos := math.Sincos(math.Pi*float64(i)/float64(points) - math.Pi/2)
		s = append(s, pt{r * cos, r * sin})
	}
	return path{s}
}

func cloud(c *canvas, x, y, k float64, tint rgba) {
	puffs := [][3]float64{{-1.5, 0.12, 0.62}, {-0.75, -0.38, 0.85}, {0.25, -0.62, 1.02}, {1.15, -0.18, 0.80}, {1.8, 0.2, 0.55}, {0, 0.2, 0.9}, {0.8, 0.2, 0.75}, {-0.8, 0.2, 0.7}}
	var p path
	for _, f := range puffs {
		p = append(p, circle(x+f[0]*k, y+f[1]*k, f[2]*k)...)
	}
	c.glow(p, 14, solid(tint.alpha(0.35)))
	c.fill(p, linear(pt{0, y - 1.6*k}, pt{0, y + 1.1*k}, white, white.mix(tint, 0.22)))
}

func rainbow(c *canvas, x, y, r, a0, a1 float64) {
	for i, col := range []rgba{rgb(0xF9A8D4), rgb(0xFDBA74), rgb(0xFDE68A), rgb(0xA7F3D0), rgb(0xA5C8FD), rgb(0xD8B4FE)} {
		c.stroke(arc(x, y, r-float64(i)*17, a0, a1), 17.6, solid(col))
	}
}

func unicornMagic(c *canvas, _, _ rgba) {
	purple, pink := rgb(0xA855F7), rgb(0xEC4899)
	c.stroke(frame(22, 34), 4, linear(pt{0, 0}, pt{Width, Height}, purple.alpha(0.8), pink.alpha(0.8), purple.alpha(0.8)))
	rainbow(c, 40, 640, 235, -math.Pi, 0)
	rainbow(c, Width-40, 640, 235, -math.Pi, 0)
	for _, x := range []float64{-20, 236} {
		cloud(c, x, 590, 48, purple)
		cloud(c, Width-x, 590, 48, purple)
	}

	gold := rgb(0xFBBF24)
	for _, f := range [][3]float64{{122, 130, 50}, {196, 232, 20}, {78, 250, 26}, {150, 330, 15}, {212, 92, 15}, {300, 58, 12}, {1086, 124, 48}, {1012, 214, 18}, {1128, 250, 28}, {1052, 322, 15}, {990, 80, 17}, {880, 56, 10}, {600, 566, 11}, {420, 576, 14}, {786, 574, 14}} {
		s := sparkle(f[0], f[1], f[2])
		c.glow(circle(f[0], f[1], f[2]*0.55), int(f[2]*0.6)+2, solid(white.alpha(0.95)))
		c.fill(s, radial(pt{f[0], f[1]}, f[2], white.mix(gold, 0.55), gold, rgb(0xF59E0B)))
	}
	for _, f := range [][3]float64{{168, 178, 5}, {92, 186, 6}, {58, 118, 5}, {226, 300, 5}, {1030, 152, 6}, {1140, 176, 5}, {1080, 210, 5}, {980, 286, 5}, {520, 52, 4}, {700, 50, 5}} {
		c.fill(circle(f[0], f[1], f[2]), solid(pink.mix(white, 0.35)))
	}
}

// --- Superhero ---

func superheroRays(c *canvas, p, _ rgba) {
	cream := rgb(0xFFF7E3)
	near, far := rgb(0xFDE7A6), rgb(0xFCD98A).mix(p, 0.14)
	cx, cy := Width/2.0, Height/2.0
	c.fillAll(func(x, y float64) rgba {
		a := math.Atan2(y-cy, x-cx) / (2 * math.Pi) * 28
		// A soft edge instead of a jagged one.
		d := math.Hypot(x-cx, y-cy)
		f := math.Abs(a-math.Floor(a)-0.5)*2 - 0.5
		t := min(max(f*d*math.Pi/28+0.5, 0), 1)
		ray := near.mix(far, min(d/700, 1))
		return cream.mix(ray, t*min(d/300, 1))
	})
}

func superhero(c *canvas, p, s rgba) {
	// Halftone dots grow towards two corners.
	for iy := range 26 {
		for ix := range 48 {
			x, y := float64(ix)*26+float64(iy%2)*13, float64(iy)*26
			for _, k := range []struct {
				d   float64
				col rgba
			}{{math.Hypot(x, Height-y), s}, {math.Hypot(Width-x, y), p}} {
				if r := 11.5 * (1 - k.d/330); r > 1 {
					c.fill(circle(x, y, r), solid(k.col.alpha(0.62)))
				}
			}
		}
	}

	bolt := polygon(pt{0.18, -1}, pt{-0.52, 0.12}, pt{-0.06, 0.12}, pt{-0.24, 1}, pt{0.54, -0.22}, pt{0.08, -0.22}, pt{0.44, -1})
	comic := func(shape path, col paint, line float64) {
		c.fill(shape.place(8, 9, 1, 0), solid(ink))
		c.stroke(shape.closed(), line, solid(ink))
		c.fill(shape, col)
	}
	burst := star(12, 0.66)
	yellow := linear(pt{0, 60}, pt{0, 420}, rgb(0xFEF08A), rgb(0xFACC15), rgb(0xF59E0B))
	comic(burst.place(138, 168, 98, 0.12), solid(s), 9)
	comic(bolt.place(138, 168, 96, 0.14), yellow, 8)
	comic(burst.place(1062, 462, 98, -0.1), solid(p), 9)
	comic(bolt.place(1062, 462, 96, 0.14), linear(pt{0, 360}, pt{0, 560}, rgb(0xFEF08A), rgb(0xFACC15), rgb(0xF59E0B)), 8)
	hero := star(5, 0.42)
	comic(hero.place(120, 476, 46, -0.2), linear(pt{0, 430}, pt{0, 520}, rgb(0xFEF08A), rgb(0xF59E0B)), 7)
	comic(hero.place(1084, 158, 46, 0.2), linear(pt{0, 112}, pt{0, 204}, rgb(0xFEF08A), rgb(0xF59E0B)), 7)

	edge := polygon(pt{0, 0}, pt{Width, 0}, pt{Width, Height}, pt{0, Height}).closed()
	c.stroke(edge, 36, solid(p))
	c.stroke(roundRect(20, 20, Width-20, Height-20, 3).closed(), 5, solid(ink))
}

// --- Garden picnic ---

func leaf(length, width float64) path {
	var p path
	p.moveTo(0, 0)
	p.cubeTo(length*0.25, -width, length*0.7, -width*0.9, length, 0)
	p.cubeTo(length*0.7, width*0.75, length*0.25, width*0.85, 0, 0)
	return p
}

// sprig is a curved stem with leaves on both sides.
func sprig(c *canvas, stem path, n int, size float64, col rgba) {
	line := stem[0]
	c.stroke(stem, 4, solid(col.mix(black, 0.22)))
	for i := range n {
		t := (float64(i) + 0.8) / float64(n)
		at := min(int(t*float64(len(line)-1)), len(line)-2)
		a, b := line[at], line[at+1]
		dir := math.Atan2(b.y-a.y, b.x-a.x)
		k := size * (1.1 - 0.5*t)
		side := 0.85
		if i%2 == 1 {
			side = -0.85
		}
		tone := col.mix(white, 0.10+0.22*float64(i%3)/2)
		if i == n-1 {
			side = 0
		}
		l := leaf(k, k*0.36).place(a.x, a.y, 1, dir+side)
		tip := pt{a.x + k*math.Cos(dir+side), a.y + k*math.Sin(dir+side)}
		c.fill(l, linear(a, tip, tone.mix(black, 0.16), tone, tone.mix(white, 0.18)))
		c.stroke(path{{a, {a.x + (tip.x-a.x)*0.82, a.y + (tip.y-a.y)*0.82}}}, 1.6, solid(white.alpha(0.5)))
	}
}

func flower(c *canvas, x, y, r, turn float64, petal, heart rgba) {
	c.glow(circle(x+3, y+6, r*0.8), int(r/4)+2, solid(petal.mix(black, 0.6).alpha(0.25)))
	const n = 6
	for i := range n {
		a := turn + 2*math.Pi*float64(i)/n
		var one path
		one.moveTo(0.12, 0)
		one.cubeTo(0.3, -0.46, 0.85, -0.44, 1, -0.06)
		one.cubeTo(1.02, 0.36, 0.4, 0.5, 0.12, 0)
		c.fill(one.place(x, y, r, a), radial(pt{x, y}, r, petal.mix(black, 0.16), petal, petal.mix(white, 0.35)))
	}
	c.fill(circle(x, y, r*0.27), radial(pt{x - r*0.08, y - r*0.08}, r*0.34, heart.mix(white, 0.35), heart, heart.mix(black, 0.2)))
}

func gardenPicnic(c *canvas, p, s rgba) {
	c.stroke(frame(24, 40), 4, solid(p.alpha(0.8)))
	green := p.mix(rgb(0x2F9E54), 0.8)
	lime := s.mix(rgb(0x7CB342), 0.8)
	corner := func(right bool) {
		flip := func(q path) path {
			if right {
				return q.mirrored()
			}
			return q
		}
		stem := func(x0, y0, x1, y1, x2, y2, x3, y3 float64) path {
			var q path
			q.moveTo(x0, y0)
			q.cubeTo(x1, y1, x2, y2, x3, y3)
			return flip(q)
		}
		sprig(c, stem(10, 330, 70, 440, 60, 520, 330, 604), 11, 74, green)
		sprig(c, stem(-10, 560, 40, 470, 90, 380, 74, 262), 9, 70, lime)
		sprig(c, stem(-10, 60, 80, 70, 150, 40, 262, 62), 8, 60, green)
		sprig(c, stem(40, -10, 60, 70, 60, 130, 98, 206), 7, 58, lime)
		at := func(x, y, r, turn float64, petal, heart rgba) {
			if right {
				x = Width - x
			}
			flower(c, x, y, r, turn, petal, heart)
		}
		pink, sun, daisy := rgb(0xF9A8C9), rgb(0xFACC15), rgb(0xFFFDF5)
		if right {
			pink, daisy = daisy, pink
		}
		at(104, 496, 62, 0.3, pink, sun)
		at(212, 556, 42, 0.1, daisy, rgb(0xF59E0B))
		at(54, 392, 34, 0.5, rgb(0xFDE68A), rgb(0xD97706))
		at(70, 70, 46, 0.2, daisy, rgb(0xF59E0B))
		at(168, 58, 28, 0.4, pink, sun)
	}
	corner(false)
	corner(true)
}

// --- Elegant affair ---

func elegantAffair(c *canvas, p, s rgba) {
	gold := s.readable(rgb(0xFFFDFA), 1.9)
	c.stroke(frame(30, 26), 2, solid(p.alpha(0.75)))
	// The inner line stops short of each corner for a scroll.
	const in, gap = 50.0, 92.0
	lines := path{
		{{in + gap, in}, {Width - in - gap, in}}, {{in + gap, Height - in}, {Width - in - gap, Height - in}},
		{{in, in + gap}, {in, Height - in - gap}}, {{Width - in, in + gap}, {Width - in, Height - in - gap}},
	}
	c.stroke(lines, 1.8, solid(gold))
	for _, k := range []struct{ x, y, sx, sy float64 }{{in, in, 1, 1}, {Width - in, in, -1, 1}, {in, Height - in, 1, -1}, {Width - in, Height - in, -1, -1}} {
		put := func(q path) path {
			return q.mapped(func(a pt) pt { return pt{k.x + k.sx*a.x, k.y + k.sy*a.y} })
		}
		var scroll path
		scroll.moveTo(gap, 0)
		scroll.cubeTo(58, 0, 40, 16, 44, 34)
		scroll.cubeTo(47, 48, 66, 46, 64, 32)
		scroll.cubeTo(62, 24, 54, 25, 54, 31)
		scroll.moveTo(0, gap)
		scroll.cubeTo(0, 58, 16, 40, 34, 44)
		scroll.cubeTo(48, 47, 46, 66, 32, 64)
		scroll.cubeTo(24, 62, 25, 54, 31, 54)
		scroll.moveTo(44, 34)
		scroll.cubeTo(40, 22, 28, 12, 12, 12)
		scroll.moveTo(34, 44)
		scroll.cubeTo(22, 40, 12, 28, 12, 12)
		c.fill(put(scroll).outline(func(t float64) float64 { return 1.4 + 1.8*math.Sin(math.Pi*t) }), solid(gold))
		c.fill(put(diamond(12, 12, 7)), solid(p))
	}
	for _, y := range []float64{in, Height - in} {
		c.fill(diamond(Width/2, y, 9), solid(p))
		c.fill(append(diamond(Width/2-22, y, 4), diamond(Width/2+22, y, 4)...), solid(gold))
	}
}

func diamond(x, y, r float64) path {
	return polygon(pt{x, y - r}, pt{x + r*0.8, y}, pt{x, y + r}, pt{x - r*0.8, y})
}

func flourish(c *canvas, x, y float64, p, s rgba) {
	for _, d := range []float64{-1, 1} {
		var q path
		q.moveTo(x+d*18, y)
		q.cubeTo(x+d*60, y-9, x+d*90, y+9, x+d*150, y)
		c.fill(q.outline(func(t float64) float64 { return 0.6 + 2.6*(1-t) }), solid(s))
	}
	c.fill(diamond(x, y, 8), solid(p))
}

// --- Clean minimal ---

func cleanMinimal(c *canvas, p, _ rgba) {
	c.stroke(frame(34, 22), 2.5, solid(p.readable(white, 1.25)))
}

// --- Tropical vibes ---

func tropicalSky(c *canvas, p, s rgba) {
	c.fillAll(linear(pt{0, 0}, pt{0, Height}, white.mix(s, 0.30), white.mix(s, 0.18), white.mix(p, 0.26), white.mix(p, 0.42)))
}

func frond(c *canvas, x, y, length, angle, droop float64, col rgba) {
	var rib path
	rib.moveTo(0, 0)
	rib.cubeTo(length*0.35, -length*0.10, length*0.75, droop*0.35, length, droop)
	rib = rib.place(x, y, 1, angle)
	line := rib[0]
	const n = 17
	for i := range n {
		t := (float64(i) + 1) / n
		at := min(int(t*float64(len(line)-1)), len(line)-2)
		a, b := line[at], line[at+1]
		dir := math.Atan2(b.y-a.y, b.x-a.x)
		k := length * 0.42 * math.Sin(math.Pi*(0.16+0.78*t))
		for _, side := range []float64{-1, 1} {
			tone := col
			if side < 0 {
				tone = col.mix(white, 0.14)
			}
			ang := dir + side*(1.05-0.55*t)
			c.fill(leaf(k, k*0.11).place(a.x, a.y, 1, ang), linear(a, pt{a.x + k*math.Cos(ang), a.y + k*math.Sin(ang)}, tone.mix(black, 0.18), tone))
		}
	}
	c.fill(rib.outline(func(t float64) float64 { return 5 - 3.5*t }), solid(col.mix(black, 0.3)))
}

func tropicalVibes(c *canvas, p, s rgba) {
	c.stroke(frame(20, 30).dashed(20, 14), 3.5, solid(p.alpha(0.55)))
	// A sun sets behind the sea.
	sun := pt{Width / 2, 566}
	c.glow(circle(sun.x, sun.y, 130), 60, solid(s.mix(white, 0.2).alpha(0.55)))
	c.fill(circle(sun.x, sun.y, 92), linear(pt{0, 470}, pt{0, 600}, s.mix(white, 0.25), s.mix(p, 0.55)))

	wave := func(y, height, length, shift float64) path {
		var s []pt
		for x := -10.0; x <= Width+10; x += 4 {
			a := (x + shift) / length * 2 * math.Pi
			s = append(s, pt{x, y - height*(math.Sin(a)+0.28*math.Sin(2*a+0.6))})
		}
		return path{append(s, pt{Width + 10, Height + 10}, pt{-10, Height + 10})}
	}
	for i, w := range []struct {
		y, h, l, s float64
		col        rgba
	}{{536, 11, 300, 40, rgb(0x7DD3D8)}, {562, 12, 260, 150, rgb(0x38B6C4)}, {592, 11, 320, 20, rgb(0x0E8FA3)}} {
		q := wave(w.y, w.h, w.l, w.s)
		c.fill(q, linear(pt{0, w.y - 14}, pt{0, w.y + 60}, w.col.mix(white, 0.12), w.col))
		crest := path{q[0][:len(q[0])-2]}
		c.stroke(crest, 4-float64(i)*0.5, solid(white.alpha(0.75)))
	}

	green, deep := rgb(0x2E9E6B), rgb(0x177A56)
	for _, right := range []bool{false, true} {
		at := func(x, y, length, angle, droop float64, col rgba) {
			if right {
				x, angle, droop = Width-x, math.Pi-angle, -droop
			}
			frond(c, x, y, length, angle, droop, col)
		}
		at(-18, -8, 250, 1.28, -22, deep)
		at(-18, -8, 285, 0.12, 60, deep)
		at(-18, -8, 265, 0.86, 10, green)
		at(-18, -8, 290, 0.46, 40, green)
	}
	// Hibiscus where the fronds meet.
	for _, x := range []float64{44, Width - 44} {
		flower(c, x, 42, 50, 0.35, p.mix(rgb(0xF43F5E), 0.5), rgb(0xFDE047))
	}
}

// --- Vintage retro ---

func vintagePaper(c *canvas, p, s rgba) {
	mid, edge := rgb(0xFAF0DA).mix(s, 0.03), rgb(0xEBD5A8).mix(p, 0.06)
	c.fillAll(radial(pt{Width / 2, Height / 2}, 740, mid, mid.mix(edge, 0.25), edge))
}

func vintageRetro(c *canvas, p, s rgba) {
	c.stroke(roundRect(24, 24, Width-24, Height-24, 4).closed(), 7, solid(p))
	c.stroke(roundRect(42, 42, Width-42, Height-42, -46).closed(), 3.5, solid(p))
	// Retro stripes sweep through two corners, inside the frame.
	stripes := []rgba{p, p.mix(s, 0.5), s, s.mix(rgb(0xF2D08A), 0.55)}
	for i, col := range stripes {
		r := 172 - float64(i)*17
		c.stroke(arc(46, Height-46, r, -math.Pi/2+0.02, -0.02), 11, solid(col))
		c.stroke(arc(Width-46, 46, r, math.Pi/2+0.02, math.Pi-0.02), 11, solid(col))
	}
	rays := func(x, y float64, a0 float64) {
		for i := range 9 {
			a := a0 + math.Pi/2*(float64(i)+0.5)/9
			sin, cos := math.Sincos(a)
			r1 := 168.0
			if i%2 == 1 {
				r1 = 146
			}
			c.stroke(path{{{x + 82*cos, y + 82*sin}, {x + r1*cos, y + r1*sin}}}, 4.5, solid(s.mix(p, 0.2)))
		}
		c.stroke(arc(x, y, 66, a0+0.03, a0+math.Pi/2-0.03), 5, solid(p))
	}
	rays(46, 46, 0)
	rays(Width-46, Height-46, math.Pi)
	for _, q := range []pt{{24, 24}, {Width - 24, 24}, {24, Height - 24}, {Width - 24, Height - 24}} {
		c.fill(circle(q.x+math.Copysign(20, Width/2-q.x), q.y+math.Copysign(20, Height/2-q.y), 6), solid(p))
	}
}

func starRule(c *canvas, x, y float64, p, _ rgba) {
	c.fill(star(5, 0.42).place(x, y, 13, 0), solid(p))
	for _, d := range []float64{-1, 1} {
		c.stroke(path{{{x + d*28, y - 3}, {x + d*150, y - 3}}}, 2.6, solid(p))
		c.stroke(path{{{x + d*28, y + 4}, {x + d*150, y + 4}}}, 1.4, solid(p))
	}
}

// --- Chalkboard ---

// grain is steady noise from 0 to 1 for a pixel.
func grain(x, y float64) float64 {
	h := uint32(int(x))*374761393 + uint32(int(y))*668265263
	h = (h ^ h>>13) * 1274126177
	return float64((h^h>>16)&0xFFFF) / 0xFFFF
}

// chalky breaks a colour up as a stick of chalk on a board does.
func chalky(col paint) paint {
	return func(x, y float64) rgba {
		k := col(x, y)
		g := grain(x, y)*0.6 + grain(math.Floor(x/2)+91, math.Floor(y/2)+17)*0.4
		k.a *= 1 - 0.50*g*g
		return k
	}
}

func slate(c *canvas, _, _ rgba) {
	c.fillAll(radial(pt{Width * 0.42, Height * 0.4}, 860, rgb(0x2C2A27), rgb(0x23211F), rgb(0x191715)))
	// Smears of a sponge.
	r := newRand(21)
	for range 7 {
		x, y := between(r, 100, 1100), between(r, 90, 540)
		var s path
		s.moveTo(x-between(r, 120, 260), y+between(r, -30, 30))
		s.quadTo(x, y-between(r, 20, 70), x+between(r, 120, 260), y+between(r, -30, 30))
		c.glow(s.stroked(between(r, 30, 60)), 34, solid(white.alpha(0.028)))
	}
}

func chalkboard(c *canvas, p, s rgba) {
	board := rgb(0x23211F)
	line := p.readable(board, 3)
	soft := s.readable(board, 4.5)
	chalk := func(q path, w float64, col rgba) { c.stroke(q, w, chalky(solid(col))) }

	chalk(frame(26, 14).dashed(24, 13), 4.5, line)
	r := newRand(9)
	for range 46 {
		c.fill(circle(between(r, 40, Width-40), between(r, 40, Height-40), between(r, 0.8, 2.4)), solid(white.alpha(between(r, 0.12, 0.35))))
	}

	// Bunting along the top, in two swags.
	flags := []rgba{rgb(0xF6C9D3), rgb(0xF8E3A6), rgb(0xBFE3D0), rgb(0xBCD9F2)}
	n := 0
	for _, x0 := range []float64{56, 600} {
		x1 := x0 + 544
		sag := func(x float64) float64 { t := (x - x0) / (x1 - x0); return 48 + 4*36*t*(1-t) }
		var rope []pt
		for x := x0; x <= x1; x += 8 {
			rope = append(rope, pt{x, sag(x)})
		}
		chalk(path{rope}, 3, soft)
		for i := range 9 {
			a := x0 + 22 + float64(i)*58
			if x0+22 > a || a+36 > x1 {
				continue
			}
			tri := polygon(pt{a, sag(a) + 2}, pt{a + 36, sag(a+36) + 2}, pt{a + 18, sag(a+18) + 42})
			col := flags[n%len(flags)]
			n++
			c.fill(tri, chalky(solid(col.alpha(0.30))))
			chalk(tri.closed(), 3, col)
		}
	}

	doodle := func(q path, x, y, k, turn, w float64, col rgba) { chalk(q.place(x, y, k, turn), w, col) }
	fiveStar := star(5, 0.45).closed()
	doodle(fiveStar, 118, 236, 34, -0.2, 4, flags[1])
	doodle(fiveStar, 1086, 520, 32, 0.25, 4, flags[1])
	doodle(fiveStar, 176, 330, 15, 0.3, 3, soft)
	doodle(fiveStar, 1034, 330, 15, -0.3, 3, soft)

	var heart path
	heart.moveTo(0, 0.9)
	heart.cubeTo(-1.5, -0.1, -0.8, -1.2, 0, -0.45)
	heart.cubeTo(0.8, -1.2, 1.5, -0.1, 0, 0.9)
	doodle(heart, 1090, 236, 32, 0.2, 4, flags[0])
	doodle(heart, 92, 414, 18, -0.2, 3.4, flags[0])

	// A cupcake at the bottom left, a gift in the right margin.
	cake := func(q path, w float64, col rgba) { doodle(q, 128, 532, 1, 0, w, col) }
	cake(path{{{-34, 0}, {-24, 44}, {24, 44}, {34, 0}, {-34, 0}}, {{-14, 4}, {-9, 42}}, {{14, 4}, {9, 42}}, {{0, 4}, {0, 42}}}, 3.6, flags[3])
	var icing path
	icing.moveTo(-38, 0)
	icing.cubeTo(-46, -22, -26, -26, -24, -24)
	icing.cubeTo(-26, -46, -4, -46, 0, -44)
	icing.cubeTo(6, -46, 26, -44, 24, -24)
	icing.cubeTo(28, -26, 46, -20, 38, 0)
	icing.lineTo(-38, 0)
	cake(icing, 3.8, flags[0])
	cake(circle(0, -54, 8).closed(), 3.6, flags[1])

	var curl path
	for a := 0.0; a < 4.6*math.Pi; a += 0.2 {
		if a == 0 {
			curl.moveTo(0, 0)
			continue
		}
		curl.lineTo(a/14*math.Cos(a), a/14*math.Sin(a))
	}
	doodle(curl, 1112, 414, 22, 0.6, 3.4, flags[2])
}
