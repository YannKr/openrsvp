package preview

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// The picture size every large link preview uses.
const (
	Width  = 1200
	Height = 630
)

type pt struct{ x, y float64 }

// rgba is a straight-alpha colour with channels from 0 to 1.
type rgba struct{ r, g, b, a float64 }

func rgb(v uint32) rgba {
	return rgba{float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255, 1}
}

var (
	white = rgba{1, 1, 1, 1}
	black = rgba{0, 0, 0, 1}
)

func (c rgba) alpha(a float64) rgba { c.a = a; return c }

// mix returns c moved towards o by t (0 keeps c, 1 gives o).
func (c rgba) mix(o rgba, t float64) rgba {
	return rgba{c.r + (o.r-c.r)*t, c.g + (o.g-c.g)*t, c.b + (o.b-c.b)*t, c.a + (o.a-c.a)*t}
}

func (c rgba) luminance() float64 {
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b)
}

func contrast(a, b rgba) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// readable moves c towards black (or white, on a dark background) until it
// stands out from bg by at least the given contrast ratio. Organizers may pick
// any colour, a pale yellow heading included.
func (c rgba) readable(bg rgba, ratio float64) rgba {
	target := black
	if bg.luminance() < 0.2 {
		target = white
	}
	for i := 0; i <= 20; i++ {
		if o := c.mix(target, float64(i)/20); contrast(o, bg) >= ratio {
			return o
		}
	}
	return target
}

// paint gives the colour at a point.
type paint func(x, y float64) rgba

func solid(c rgba) paint { return func(_, _ float64) rgba { return c } }

func ramp(t float64, stops []rgba) rgba {
	t = min(max(t, 0), 1) * float64(len(stops)-1)
	i := min(int(t), len(stops)-2)
	return stops[i].mix(stops[i+1], t-float64(i))
}

// linear is a gradient from a to b with evenly spaced stops (two or more).
func linear(a, b pt, stops ...rgba) paint {
	dx, dy := b.x-a.x, b.y-a.y
	n := max(dx*dx+dy*dy, 1e-9)
	return func(x, y float64) rgba { return ramp(((x-a.x)*dx+(y-a.y)*dy)/n, stops) }
}

// radial is a gradient from the centre out to radius r.
func radial(c pt, r float64, stops ...rgba) paint {
	return func(x, y float64) rgba { return ramp(math.Hypot(x-c.x, y-c.y)/r, stops) }
}

// path is a set of closed or open polylines. Curves are flattened as they are
// added, which keeps transforms, strokes and dashes simple.
type path [][]pt

func (p *path) moveTo(x, y float64) { *p = append(*p, []pt{{x, y}}) }

func (p *path) lineTo(x, y float64) {
	i := len(*p) - 1
	(*p)[i] = append((*p)[i], pt{x, y})
}

func (p *path) pen() pt {
	s := (*p)[len(*p)-1]
	return s[len(s)-1]
}

func (p *path) quadTo(bx, by, cx, cy float64) {
	a := p.pen()
	p.cubeTo(a.x+(bx-a.x)*2/3, a.y+(by-a.y)*2/3, cx+(bx-cx)*2/3, cy+(by-cy)*2/3, cx, cy)
}

func (p *path) cubeTo(bx, by, cx, cy, dx, dy float64) {
	a := p.pen()
	length := math.Hypot(bx-a.x, by-a.y) + math.Hypot(cx-bx, cy-by) + math.Hypot(dx-cx, dy-cy)
	n := min(max(int(math.Sqrt(length)*1.6), 4), 64)
	if length < 8 {
		n = 32 // A shape in unit size, to be scaled up later.
	}
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		k0, k1, k2, k3 := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		p.lineTo(k0*a.x+k1*bx+k2*cx+k3*dx, k0*a.y+k1*by+k2*cy+k3*dy)
	}
}

func (p path) mapped(f func(pt) pt) path {
	out := make(path, len(p))
	for i, s := range p {
		out[i] = make([]pt, len(s))
		for j, q := range s {
			out[i][j] = f(q)
		}
	}
	return out
}

// place scales, rotates (radians) and then moves a path.
func (p path) place(x, y, scale, angle float64) path {
	sin, cos := math.Sincos(angle)
	return p.mapped(func(q pt) pt {
		return pt{x + scale*(q.x*cos-q.y*sin), y + scale*(q.x*sin+q.y*cos)}
	})
}

// mirrored flips a path left to right across the middle of the picture.
func (p path) mirrored() path {
	return p.mapped(func(q pt) pt { return pt{Width - q.x, q.y} })
}

func (p path) bounds() (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range p {
		for _, q := range s {
			x0, y0 = min(x0, q.x), min(y0, q.y)
			x1, y1 = max(x1, q.x), max(y1, q.y)
		}
	}
	return
}

func polygon(pts ...pt) path { return path{pts} }

func ellipse(cx, cy, rx, ry float64) path {
	n := min(max(int(math.Sqrt(max(rx, ry))*7), 12), 160)
	if max(rx, ry) < 1.5 {
		n = 48 // As in cubeTo.
	}
	s := make([]pt, n)
	for i := range s {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		s[i] = pt{cx + rx*cos, cy + ry*sin}
	}
	return path{s}
}

func circle(cx, cy, r float64) path { return ellipse(cx, cy, r, r) }

// arc is an open part of a circle, from angle a0 to a1.
func arc(cx, cy, r, a0, a1 float64) path {
	n := max(int(math.Abs(a1-a0)*math.Sqrt(r)*2), 8)
	s := make([]pt, n+1)
	for i := range s {
		sin, cos := math.Sincos(a0 + (a1-a0)*float64(i)/float64(n))
		s[i] = pt{cx + r*cos, cy + r*sin}
	}
	return path{s}
}

// roundRect is a closed rectangle with round corners. A negative radius cuts
// the corners inwards, like an old ticket.
func roundRect(x0, y0, x1, y1, r float64) path {
	var s []pt
	inward := r < 0
	r = math.Abs(r)
	corner := func(cx, cy, a float64) {
		if inward {
			s = append(s, arc(cx, cy, r, a, a-math.Pi/2)[0]...)
			return
		}
		s = append(s, arc(cx, cy, r, a, a+math.Pi/2)[0]...)
	}
	if inward {
		corner(x0, y0, math.Pi/2)
		corner(x1, y0, math.Pi)
		corner(x1, y1, 3*math.Pi/2)
		corner(x0, y1, 2*math.Pi)
	} else {
		corner(x0+r, y0+r, math.Pi)
		corner(x1-r, y0+r, 3*math.Pi/2)
		corner(x1-r, y1-r, 0)
		corner(x0+r, y1-r, math.Pi/2)
	}
	return path{s}
}

// closed repeats the first point of every polyline, so a stroke goes all the
// way round.
func (p path) closed() path {
	out := make(path, len(p))
	for i, s := range p {
		out[i] = append(append([]pt{}, s...), s[0])
	}
	return out
}

// dashed cuts polylines into dashes.
func (p path) dashed(on, off float64) path {
	var out path
	for _, s := range p {
		var cur []pt
		drawing, left := true, on
		for i := 0; i+1 < len(s); i++ {
			a, b := s[i], s[i+1]
			for {
				d := math.Hypot(b.x-a.x, b.y-a.y)
				if drawing && len(cur) == 0 {
					cur = append(cur, a)
				}
				if d <= left {
					left -= d
					if drawing {
						cur = append(cur, b)
					}
					break
				}
				t := left / d
				a = pt{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t}
				if drawing {
					out = append(out, append(cur, a))
					cur = nil
					left = off
				} else {
					left = on
				}
				drawing = !drawing
			}
		}
		if len(cur) > 1 {
			out = append(out, cur)
		}
	}
	return out
}

// outline turns polylines into the filled shape of a stroke with round caps
// and joins. width gives the stroke width at a fraction of each line's length.
func (p path) outline(width func(t float64) float64) path {
	var out path
	add := func(s []pt) {
		// One winding direction everywhere: overlapping parts add up instead
		// of cancelling out.
		area := 0.0
		for i := range s {
			a, b := s[i], s[(i+1)%len(s)]
			area += a.x*b.y - b.x*a.y
		}
		if area < 0 {
			for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
				s[i], s[j] = s[j], s[i]
			}
		}
		out = append(out, s)
	}
	for _, s := range p {
		// Drop repeated points, which have no direction.
		line := make([]pt, 0, len(s))
		for _, q := range s {
			if len(line) == 0 || math.Hypot(q.x-line[len(line)-1].x, q.y-line[len(line)-1].y) > 1e-6 {
				line = append(line, q)
			}
		}
		last := len(line) - 1
		if last < 1 {
			for _, q := range line {
				add(circle(q.x, q.y, width(0)/2)[0])
			}
			continue
		}
		loop := last > 1 && math.Hypot(line[0].x-line[last].x, line[0].y-line[last].y) < 1e-3
		dir := func(i int) float64 { return math.Atan2(line[i+1].y-line[i].y, line[i+1].x-line[i].x) }
		// Neighbouring pieces share their edge where the line bends gently, so
		// no seam shows. Sharp corners get a round join.
		side := func(i int, ahead bool) float64 {
			before, after := i-1, i
			if i == 0 {
				before = last - 1
			}
			if i == last {
				after = 0
			}
			own := before
			if ahead {
				own = after
			}
			if (i == 0 || i == last) && !loop {
				return dir(own)
			}
			turn := math.Remainder(dir(after)-dir(before), 2*math.Pi)
			if math.Abs(turn) > 0.6 {
				if ahead {
					r := width(float64(i)/float64(last)) / 2
					add(circle(line[i].x, line[i].y, r)[0])
				}
				return dir(own)
			}
			return dir(before) + turn/2
		}
		for i := range last {
			a, b := line[i], line[i+1]
			ra, rb := width(float64(i)/float64(last))/2, width(float64(i+1)/float64(last))/2
			as, ac := math.Sincos(side(i, true))
			bs, bc := math.Sincos(side(i+1, false))
			add([]pt{{a.x - as*ra, a.y + ac*ra}, {b.x - bs*rb, b.y + bc*rb}, {b.x + bs*rb, b.y - bc*rb}, {a.x + as*ra, a.y - ac*ra}})
		}
		if !loop {
			d0, d1 := dir(0), dir(last-1)
			add(arc(line[0].x, line[0].y, width(0)/2, d0+math.Pi/2, d0+3*math.Pi/2)[0])
			add(arc(line[last].x, line[last].y, width(1)/2, d1-math.Pi/2, d1+math.Pi/2)[0])
		}
	}
	return out
}

func (p path) stroked(width float64) path {
	return p.outline(func(float64) float64 { return width })
}

// canvas is an opaque picture with anti-aliased vector drawing.
type canvas struct {
	img  *image.RGBA
	rast vector.Rasterizer
}

func newCanvas() *canvas {
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, Width, Height))}
	for i := range c.img.Pix {
		c.img.Pix[i] = 0xFF
	}
	return c
}

func (c *canvas) blend(x, y int, col rgba, cover float64) {
	a := col.a * cover
	if a <= 0 {
		return
	}
	i := c.img.PixOffset(x, y)
	px := c.img.Pix[i : i+4 : i+4]
	mixIn := func(dst uint8, src float64) uint8 {
		v := float64(dst)*(1-a) + src*255*a
		return uint8(min(max(v, 0), 255) + 0.5)
	}
	px[0], px[1], px[2], px[3] = mixIn(px[0], col.r), mixIn(px[1], col.g), mixIn(px[2], col.b), 255
}

func (c *canvas) fillAll(p paint) {
	for y := range Height {
		for x := range Width {
			c.blend(x, y, p(float64(x)+0.5, float64(y)+0.5), 1)
		}
	}
}

// mask rasterizes a shape. pad leaves room around it for a blur.
func (c *canvas) mask(p path, pad int) (*image.Alpha, bool) {
	x0, y0, x1, y1 := p.bounds()
	r := image.Rectangle{}
	if x0 <= x1 && y0 <= y1 {
		// Limit before converting: far-away points must not overflow an int.
		lim := func(v float64) int { return int(min(max(v, -4000), 4000)) }
		r = image.Rect(lim(math.Floor(x0))-pad, lim(math.Floor(y0))-pad, lim(math.Ceil(x1))+pad, lim(math.Ceil(y1))+pad)
	}
	r = r.Intersect(image.Rect(-pad, -pad, Width+pad, Height+pad))
	if r.Empty() {
		return nil, false
	}
	c.rast.Reset(r.Dx(), r.Dy())
	c.rast.DrawOp = draw.Src
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, s := range p {
		if len(s) < 3 {
			continue
		}
		c.rast.MoveTo(float32(s[0].x-ox), float32(s[0].y-oy))
		for _, q := range s[1:] {
			c.rast.LineTo(float32(q.x-ox), float32(q.y-oy))
		}
		c.rast.ClosePath()
	}
	m := image.NewAlpha(r)
	c.rast.Draw(m, r, image.Opaque, image.Point{})
	return m, true
}

func (c *canvas) paintMask(m *image.Alpha, p paint) {
	r := m.Rect.Intersect(c.img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if a := m.Pix[m.PixOffset(x, y)]; a != 0 {
				c.blend(x, y, p(float64(x)+0.5, float64(y)+0.5), float64(a)/255)
			}
		}
	}
}

func (c *canvas) fill(p path, with paint) {
	if m, ok := c.mask(p, 0); ok {
		c.paintMask(m, with)
	}
}

func (c *canvas) stroke(p path, width float64, with paint) { c.fill(p.stroked(width), with) }

// glow fills a blurred copy of a shape: a soft shadow or a halo.
func (c *canvas) glow(p path, radius int, with paint) {
	m, ok := c.mask(p, radius*2)
	if !ok {
		return
	}
	for range 3 {
		boxBlur(m, max(radius/2, 1))
	}
	c.paintMask(m, with)
}

func boxBlur(m *image.Alpha, r int) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	line := make([]int, max(w, h))
	pass := func(n, count, step, next int) {
		for i := range count {
			at := func(k int) *uint8 { return &m.Pix[i*next+k*step] }
			sum := 0
			for k := range n {
				line[k] = int(*at(k))
				if k <= r {
					sum += line[k]
				}
			}
			for k := range n {
				*at(k) = uint8(sum / (2*r + 1))
				if k+r+1 < n {
					sum += line[k+r+1]
				}
				if k-r >= 0 {
					sum -= line[k-r]
				}
			}
		}
	}
	pass(w, h, 1, m.Stride)
	pass(h, w, m.Stride, 1)
}
