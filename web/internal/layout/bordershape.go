package layout

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// border-shape: a box's border goes along a shape, or is what's between
// two, and its background, shadows, outline and clip go by that (measured
// in Chrome 159). All of it's drawn on the CPU.

// ring is a box's border-shape, in CSS px from its border box's top left.
type ring struct {
	outer, inner shapeLine
	one          bool // the border's a line along the shape
	line         side // the border, as the side it goes by is
}

type shapeLine struct {
	segs    []icon.Seg
	evenOdd bool
	round   bool        // its corners are, drawn wide
	ell     *[4]float32 // a circle's or ellipse's middle and radii
}

// grow is l moved out by by, as an outline or a shadow's spread moves it:
// a circle or an ellipse gets bigger radii, and others are left to their
// lines (moved out by rest).
func (l shapeLine) grow(by float32) (_ shapeLine, rest float32) {
	if l.ell == nil || by == 0 {
		return l, by
	}
	e := *l.ell
	e[2], e[3] = e[2]+by, e[3]+by
	if e[2] <= 0 || e[3] <= 0 {
		return shapeLine{}, 0
	}
	segs, err := icon.ParsePath(fmt.Sprintf("M%f %fa%f %f 0 0 1 %f 0a%[3]f %[4]f 0 0 1 %[6]f 0z", e[0]-e[2], e[1], e[2], e[3], 2*e[2], -2*e[2]))
	if err != nil {
		return shapeLine{}, 0
	}
	return shapeLine{segs: segs, ell: &e}, 0
}

// miter is how far l's corners stick out before they're cut, in half
// widths: hardly ever, unless there are curves.
func (l shapeLine) miter() float64 {
	for _, s := range l.segs {
		if s.Op == icon.CubeTo {
			return 4
		}
	}
	return 1000
}

// ringOf is the border-shape of b, with a w×h border box, if it has one.
func ringOf(b *Box, w, h float32) *ring {
	if b.Style == nil || b.Style.BorderShape == nil || b.Kind == Inline {
		return nil
	}
	s := b.Style
	bs := s.BorderShape
	r := &ring{one: bs.One}
	line := func(sh *style.Shape, box string) shapeLine {
		x, y, bw, bh := float32(0), float32(0), w, h
		switch box {
		case "half-border-box":
			x, y = b.B[3]/2, b.B[0]/2
			bw, bh = w-x-b.B[1]/2, h-y-b.B[2]/2
		case "margin-box":
			x, y, bw, bh = -b.M[3], -b.M[0], w+b.M[1]+b.M[3], h+b.M[0]+b.M[2]
		default:
			x, y, bw, bh = edgeBox(b, 0, 0, w, h, box)
		}
		way, _ := turnedShape(b)
		if way != 0 {
			bw, bh = bh, bw
		}
		segs, err := icon.ParsePath(sh.Path(bw, bh, float64(s.EffectiveZoom())))
		if err != nil {
			return shapeLine{}
		}
		for i := range segs {
			for j, p := range segs[i].P {
				px, py := unturned(way, false, float32(p.X), float32(p.Y), bw, bh)
				segs[i].P[j] = vec{X: float64(x + px), Y: float64(y + py)}
			}
		}
		l := shapeLine{segs: segs, evenOdd: sh.EvenOdd}
		if (sh.Kind == "circle" || sh.Kind == "ellipse") && len(segs) > 0 {
			rx, ry := sh.Radii(float64(bw), float64(bh))
			cx, cy := unturned(way, false, sh.At.X.Resolve(bw), sh.At.Y.Resolve(bh), bw, bh)
			if way != 0 {
				rx, ry = ry, rx
			}
			l.ell = &[4]float32{x + cx, y + cy, float32(rx), float32(ry)}
		}
		return l
	}
	r.outer = line(bs.Outer, bs.OuterBox)
	if r.inner = r.outer; !r.one {
		r.inner = line(bs.Inner, bs.InnerBox)
	}
	as := s
	if b.vorig != nil {
		as = b.vorig
	}
	at := as.BorderSides()
	i := at[0]
	for _, k := range at {
		if e := as.Border[k].Style; e != "" && e != "none" {
			i = k
			break
		}
	}
	e := as.Border[i]
	r.line = side{w: e.Width, c: e.Color, style: "solid"}
	if e.Style == "none" || e.Style == "hidden" || e.Style == "" {
		r.line.w = 0
	}
	return r
}

// out and in are how far out of its lines the border's edges are.
func (r *ring) out() float32 {
	if r.one {
		return r.line.w / 2
	}
	return 0
}

func (r *ring) in() float32 { return -r.out() }

// cover is how much of each pixel of cv l encloses, moved out by by (in, if
// it's less than 0), drawn by m.
func (l shapeLine) cover(cv *icon.Canvas, by float32, m icon.Affine) []float32 {
	cov := cv.Mask()
	cv.CoverageInto(cov, l.segs, m, l.evenOdd)
	if abs(by) < 1e-3 {
		return cov
	}
	// (The line's drawn by itself, to have its coverage.)
	join := icon.JoinMiter
	if l.round {
		join = icon.JoinRound
	}
	tmp := icon.NewCanvas(cv.W, cv.H)
	tmp.Stroke(l.segs, m, icon.StrokeStyle{Width: 2 * math.Abs(float64(by)), Cap: icon.CapButt, Join: join, MiterLimit: l.miter()},
		icon.Paint{Color: icon.RGBA{R: 1, G: 1, B: 1, A: 1}})
	pix := tmp.Bytes()
	for i := range cov {
		v := float32(pix[4*i+3]) / 255
		if v == 0 {
			continue
		}
		if by > 0 {
			cov[i] = max(cov[i], v)
		} else {
			cov[i] *= 1 - v
		}
	}
	return cov
}

// bounds is what l takes up moved out by by, its corners and all.
func (l shapeLine) bounds(by float32) (x, y, w, h float32) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	sharp := 1.0 // how much further than by its corners go
	limit := l.miter()
	var from, last, way, first vec
	turn := func(to vec) {
		d := vec{X: to.X - last.X, Y: to.Y - last.Y}
		n := math.Hypot(d.X, d.Y)
		if n < 1e-6 {
			return
		}
		d.X, d.Y = d.X/n, d.Y/n
		if way != (vec{}) {
			// (1 / sin of half the angle between them)
			if s := math.Sqrt(max(0, (1+d.X*way.X+d.Y*way.Y)/2)); s*limit >= 1 {
				sharp = max(sharp, 1/s)
			}
		} else {
			first = d
		}
		way, last = d, to
	}
	for _, s := range l.segs {
		n := 1
		switch s.Op {
		case icon.CubeTo:
			n = 3
		case icon.Close:
			n = 0
			turn(from)
			if first != (vec{}) { // (and on into the first line again)
				turn(vec{X: from.X + first.X, Y: from.Y + first.Y})
			}
		case icon.MoveTo:
			from, last, way, first = s.P[0], s.P[0], vec{}, vec{}
		}
		for i, p := range s.P[:n] {
			x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
			if s.Op != icon.MoveTo && (n == 1 || i < 3) {
				turn(p)
			}
		}
	}
	if x1 < x0 {
		return 0, 0, 0, 0
	}
	if by > 0 {
		d := float64(by) * min(sharp, 1000)
		x0, y0, x1, y1 = x0-d, y0-d, x1+d, y1+d
	}
	return float32(x0), float32(y0), float32(x1 - x0), float32(y1 - y0)
}

// has says whether (x, y) is in l, moved out by by.
func (l shapeLine) has(x, y, by float32) bool {
	in := icon.Inside(icon.FillPolygons(l.segs, icon.Identity), float64(x), float64(y), l.evenOdd)
	if by == 0 {
		return in
	}
	near := math.Inf(1)
	for _, e := range straight(l.segs) {
		dx, dy := e[1].X-e[0].X, e[1].Y-e[0].Y
		t := 0.0
		if n := dx*dx + dy*dy; n > 0 {
			t = min(1, max(0, ((float64(x)-e[0].X)*dx+(float64(y)-e[0].Y)*dy)/n))
		}
		near = min(near, math.Hypot(float64(x)-e[0].X-t*dx, float64(y)-e[0].Y-t*dy))
	}
	if by > 0 {
		return in || near <= float64(by)
	}
	return in && near >= float64(-by)
}

func (l shapeLine) key() string {
	var b strings.Builder
	fmt.Fprint(&b, l.evenOdd)
	for _, s := range l.segs {
		fmt.Fprintf(&b, " %d", s.Op)
		n := 1
		if s.Op == icon.CubeTo {
			n = 3
		} else if s.Op == icon.Close {
			n = 0
		}
		for _, p := range s.P[:n] {
			fmt.Fprintf(&b, " %.2f,%.2f", p.X, p.Y)
		}
	}
	return b.String()
}

// lineArea is where l moved out by by is, for a border box at (x, y).
func lineArea(x, y float32, l shapeLine, by float32) (ax, ay, aw, ah float32) {
	lx, ly, lw, lh := l.bounds(by)
	return x + lx - 1, y + ly - 1, lw + 2, lh + 2
}

// ringBand draws what's in outer moved out by a and not in inner moved out
// by c.
func (pt *painter) ringBand(x, y float32, outer shapeLine, a float32, inner shapeLine, c float32, col style.Color) {
	if col.A <= 0 || len(outer.segs) == 0 {
		return
	}
	ax, ay, aw, ah := lineArea(x, y, outer, a)
	pt.cpuShape(ax, ay, aw, ah, fmt.Sprintf("ring|%s|%v|%s|%v|%v", outer.key(), a, inner.key(), c, col), func(cv *icon.Canvas, k, ox, oy float64) {
		flood(cv, bandCover(cv, outer, a, inner, c, onto(x, y, k, ox, oy)), col)
	})
}

// ringBorder draws r's border.
func (pt *painter) ringBorder(x, y float32, r *ring) {
	if r.one && r.line.w <= 0 {
		return
	}
	pt.ringBand(x, y, r.outer, r.out(), r.inner, r.in(), r.line.c)
}

// ringOutline draws an outline from from to to outside r.
func (pt *painter) ringOutline(x, y float32, r *ring, from, to float32, col style.Color) {
	o, a := r.outer.grow(r.out() + to)
	i, c := r.outer.grow(r.out() + from)
	pt.ringBand(x, y, o, a, i, c, col)
}

// ringBackground paints b's background, w×h at (x, y): it's all in the
// shape, or in the inner one, however far that goes, but for what's clipped
// to the border or the text.
func (pt *painter) ringBackground(x, y, w, h float32, b *Box, r *ring, text func()) {
	bg := b.Style.Background
	part := func(clip string, draw func(area [4]float32)) {
		if strings.Contains(clip, "text") {
			pt.clipped(x, y, w, h, b, "text", text, func() { draw([4]float32{x, y, w, h}) })
			return
		}
		var end func()
		ax, ay, aw, ah := lineArea(x, y, r.inner, 0)
		if strings.Contains(clip, "border-area") {
			if r.one && r.line.w <= 0 {
				return
			}
			ax, ay, aw, ah = lineArea(x, y, r.outer, r.out())
			end = pt.pushMask(ax, ay, aw, ah, fmt.Sprintf("band|%s|%s|%v", r.outer.key(), r.inner.key(), r.out()), len(r.outer.segs) > 0, func(cv *icon.Canvas, k, ox, oy float64) []float32 {
				return bandCover(cv, r.outer, r.out(), r.inner, r.in(), onto(x, y, k, ox, oy))
			})
		} else {
			end = pt.pushLine(x, y, r.inner, 0)
		}
		draw([4]float32{ax, ay, aw, ah})
		end()
	}
	if bg.Color.A > 0 {
		part(bg.Clip, func(a [4]float32) { pt.fillShape(a[0], a[1], a[2], a[3], corners{}, bg.Color) })
	}
	for i := len(bg.Layers) - 1; i >= 0; i-- {
		part(bg.Layers[i].Clip, func(a [4]float32) { pt.bgLayerArea(&bg.Layers[i], b, x, y, w, h, corners{}, a) })
	}
}

// bandCover is how much of each pixel is in outer moved out by a and not in
// inner moved out by c.
func bandCover(cv *icon.Canvas, outer shapeLine, a float32, inner shapeLine, c float32, m icon.Affine) []float32 {
	cov := outer.cover(cv, a, m)
	if len(inner.segs) > 0 {
		cut := inner.cover(cv, c, m)
		without(cov, cut)
		cv.Release(cut)
	}
	return cov
}

// ringShadow draws one of the box-shadows.
func (pt *painter) ringShadow(x, y float32, r *ring, s *style.Shadow) {
	box, at := r.outer, r.out()
	cast, by := r.outer.grow(r.out() + s.Spread)
	ax, ay, aw, ah := lineArea(x+s.X, y+s.Y, cast, by)
	if s.Inset {
		box, at = r.inner, r.in()
		cast, by = r.inner.grow(r.in() - s.Spread)
		ax, ay, aw, ah = lineArea(x, y, box, at)
	} else {
		b := 1.5 * s.Blur
		ax, ay, aw, ah = ax-b, ay-b, aw+2*b, ah+2*b
	}
	pt.cpuShape(ax, ay, aw, ah, fmt.Sprintf("ringshadow|%s|%s|%v|%v", cast.key(), box.key(), at, *s), func(cv *icon.Canvas, k, ox, oy float64) {
		c := cast.cover(cv, by, onto(x+s.X, y+s.Y, k, ox, oy))
		b := box.cover(cv, at, onto(x, y, k, ox, oy))
		blurMask(c, cv.W, cv.H, float64(s.Blur)*k/2)
		if s.Inset {
			c, b = b, c
		}
		without(c, b)
		cv.Release(b)
		flood(cv, c, s.Color)
	})
}

// pushLine shows what's drawn till end only in l, moved out by by.
func (pt *painter) pushLine(x, y float32, l shapeLine, by float32) (end func()) {
	ax, ay, aw, ah := lineArea(x, y, l, by)
	return pt.pushMask(ax, ay, aw, ah, fmt.Sprintf("line|%s|%v", l.key(), by), len(l.segs) > 0, func(cv *icon.Canvas, k, ox, oy float64) []float32 {
		return l.cover(cv, by, onto(x, y, k, ox, oy))
	})
}

// ringRoom is how far past its w×h border box b's border-shape reaches.
func ringRoom(b *Box) float32 {
	r := ringOf(b, b.W, b.H)
	if r == nil {
		return 0
	}
	x, y, w, h := r.outer.bounds(r.out() + inkRoom(b.Style))
	return max(0, -x, -y, x+w-b.W, y+h-b.H)
}

// ringClip is a clip to a border-shape's inside, for hits.
type ringClip struct {
	x, y float32
	l    shapeLine
	by   float32
	end  func()
}

func (c *ringClip) has(x, y float32) bool { return c.l.has(x-c.x, y-c.y, c.by) }
func (c *ringClip) done()                 { c.end() }

// areaFocus draws the focus ring of the area of image b's map that has it.
func (pt *painter) areaFocus(b *Box) {
	m := b.Node.ImageMap()
	if m == nil {
		return
	}
	var on *dom.Node
	m.Walk(func(a *dom.Node) bool {
		if a.State&dom.FocusVisible != 0 && a.Is(atom.Area) {
			on = a
		}
		return on == nil
	})
	if on == nil {
		return
	}
	k := float64(b.Style.EffectiveZoom())
	kind, c := on.AreaShape()
	var path string
	switch {
	case kind == "default":
		path = fmt.Sprintf("M0 0H%fV%fH0Z", b.W, b.H)
	case c == nil:
		return
	case kind == "circle":
		x, y, r := c[0]*k, c[1]*k, c[2]*k
		path = fmt.Sprintf("M%f %fa%f %[3]f 0 0 1 %f 0a%[3]f %[3]f 0 0 1 %[5]f 0Z", x-r, y, r, 2*r, -2*r)
	case kind == "rect":
		path = fmt.Sprintf("M%f %fH%fV%fH%fZ", c[0]*k, c[1]*k, c[2]*k, c[3]*k, c[0]*k)
	default:
		for i := 0; i < len(c); i += 2 {
			path += fmt.Sprintf("%c%f %f", "ML"[min(i, 1)], c[i]*k, c[i+1]*k)
		}
		path += "Z"
	}
	segs, err := icon.ParsePath(path)
	if err != nil {
		return
	}
	col := style.Color{R: 0.0627, G: 0.0627, B: 0.0627, A: 1}
	if s := style.Of(on); s != nil && s.Outline.Color.A > 0 {
		col = s.Outline.Color
	}
	l := shapeLine{segs: segs, round: true}
	pt.pushClip(b.X, b.Y, b.W, b.H)
	pt.ringBand(b.X, b.Y, l, 1.5, l, -1.5, col)
	pt.popClip()
}
