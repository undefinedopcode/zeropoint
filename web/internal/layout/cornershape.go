package layout

import (
	"fmt"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// corner-shape: boxes whose corners aren't round are drawn on the CPU, from
// what each corner cuts out of a rectangle, and what's in them through a
// mask of that.

// contour is a w×h border box with corners cut out along curves k (as
// style.CornerShapes has them).
type contour struct {
	c    corners
	k    [4]float64
	w, h float32
}

// contourOf is b's, w×h big, or nil if its corners are round or square.
func contourOf(b *Box, w, h float32) *contour {
	if b.Style == nil {
		return nil
	}
	k, ok := b.Style.CornerShapes()
	if !ok {
		return nil
	}
	c := cornersOf(b, w, h)
	for i, r := range c {
		if r[0] > 0 && k[i] != 1 {
			return &contour{c, k, w, h}
		}
	}
	return nil
}

// curved makes c, scaled already so that corners of a side don't meet,
// those of curves k: square ones have none, and ones opposite each other
// that would overlap get smaller together till they don't (CSS Borders 4 §
// 3.9.5; Chrome's come out up to a few per cent smaller still).
func (c *corners) curved(k [4]float64, w, h float32) {
	for i := range c {
		if math.IsInf(k[i], 1) {
			c[i] = [2]float32{}
		}
	}
	f := float32(1)
	for i := range 2 {
		a, b := c[i], c[i+2]
		if a[0] <= 0 || a[1] <= 0 || b[0] <= 0 || b[1] <= 0 {
			continue
		}
		// (What's round each curve, drawn close: they're apart if they
		// are along one of its edges.)
		far := func(r [2]float32, k float64, x, y float32) float32 { // how far in from its corner it goes, that way
			d := max(r[0]*x, r[1]*y)
			if k < 0 {
				q := float32(1 - 2*style.CornerHalf(k))
				d = max(r[0]*x+r[1]*y*q, r[0]*x*q+r[1]*y)
			}
			return d
		}
		room := float32(0)
		for _, n := range [4][2]float32{{1, 0}, {0, 1}, {1 / a[0], 1 / a[1]}, {1 / b[0], 1 / b[1]}} {
			room = max(room, (w*n[0]+h*n[1])/(far(a, k[i], n[0], n[1])+far(b, k[i+2], n[0], n[1])))
		}
		f = min(f, room)
	}
	if f < 1 {
		for i := range c {
			c[i][0], c[i][1] = c[i][0]*f, c[i][1]*f
		}
	}
}

// curveAt is a point of the curve k between its middle's (1, 0) and
// (0, 1), u of the way (0 to 1), the corner being (1, 1).
func curveAt(k, u float64) (x, y float64) {
	if k < 0 {
		x, y = curveAt(-k, 1-u)
		return 1 - x, 1 - y
	}
	if math.IsInf(k, 1) {
		return min(1, 2-2*u), min(1, 2*u)
	}
	n := math.Pow(2, k)
	half := math.Pow(0.5, 1/n)
	if u < 0.5 {
		y = half * 2 * u
		return math.Pow(1-math.Pow(y, n), 1/n), y
	}
	x = half * 2 * (1 - u)
	return x, math.Pow(1-math.Pow(x, n), 1/n)
}

// inCorners says whether (x, y) of b's w×h border box is inside its
// corners.
func inCorners(b *Box, x, y, w, h float32) bool {
	if r := ringOf(b, w, h); r != nil {
		return r.outer.has(x, y, r.out())
	}
	ct := contourOf(b, w, h)
	if ct == nil {
		return cornersOf(b, w, h).has(x, y, w, h)
	}
	return ct.has(x, y, [4]float32{})
}

// has says whether (x, y), from ct's top left, is in it, moved in by in.
func (ct *contour) has(x, y float32, in [4]float32) bool {
	if x < in[3] || y < in[0] || x > ct.w-in[1] || y > ct.h-in[2] {
		return false
	}
	for i := range 4 {
		if cut := ct.cut(i, in, 0, false); cut != nil && icon.Inside([][]icon.Point{cut}, float64(x), float64(y), false) {
			return false
		}
	}
	return true
}

type vec = icon.Point

func plus(a, b vec, k float64) vec { return vec{X: a.X + b.X*k, Y: a.Y + b.Y*k} }

// meetAt is where the lines through a, along u, and b, along v, meet.
func meetAt(a, u, b, v vec) (vec, bool) {
	d := u.X*v.Y - u.Y*v.X
	if math.Abs(d) < 1e-9 {
		return a, false
	}
	return plus(a, u, ((b.X-a.X)*v.Y-(b.Y-a.Y)*v.X)/d), true
}

// cut is what corner i cuts out of ct's box moved in by in (top, right,
// bottom, left; out, if they're less than 0): its curve, then round the
// box's corner, over (CSS px) further out. bare is only the curve. The
// curve keeps its distance from the border box's (CSS Borders 4 §
// "corner-shape rendering", as its tests draw it).
func (ct *contour) cut(i int, in [4]float32, over float64, bare bool) []vec {
	k, r := ct.k[i], ct.c[i]
	if r[0] <= 0 || r[1] <= 0 || math.IsInf(k, 1) {
		return nil
	}
	// What the radii are, that far in or out.
	ix, iy := in[1], in[0]
	if i == 0 || i == 3 {
		ix = in[3]
	}
	if i >= 2 {
		iy = in[2]
	}
	cover := min(2*r[0]/ct.w, 2*r[1]/ct.h)
	moved := func(r, in float32) float64 {
		if by := -in; by > 0 && r <= by && cover <= 1 {
			u := 1 - r/by
			return -float64(by * (1 - u*u*u*(1-cover*cover*cover)))
		}
		return float64(in)
	}
	dx, dy := moved(r[0], ix), moved(r[1], iy)
	// Going round clockwise: the curve starts on one side, v3 along from
	// the corner, and ends v2 along the other.
	var o, v3, v2 vec
	var rs, re, is, ie float64
	switch i {
	case 0:
		o, v3, v2 = vec{X: float64(in[3]), Y: float64(in[0])}, vec{Y: 1}, vec{X: 1}
		rs, re, is, ie = float64(r[0]), float64(r[1]), dx, dy
	case 1:
		o, v3, v2 = vec{X: float64(ct.w - in[1]), Y: float64(in[0])}, vec{X: -1}, vec{Y: 1}
		rs, re, is, ie = float64(r[1]), float64(r[0]), dy, dx
	case 2:
		o, v3, v2 = vec{X: float64(ct.w - in[1]), Y: float64(ct.h - in[2])}, vec{Y: -1}, vec{X: -1}
		rs, re, is, ie = float64(r[0]), float64(r[1]), dx, dy
	case 3:
		o, v3, v2 = vec{X: float64(in[3]), Y: float64(ct.h - in[2])}, vec{X: 1}, vec{Y: -1}
		rs, re, is, ie = float64(r[1]), float64(r[0]), dy, dx
	}
	mix := func(a, b float64) vec { return vec{X: v3.X*a + v2.X*b, Y: v3.Y*a + v2.Y*b} }
	oo := plus(o, mix(-ie, -is), 1)
	start, end := plus(oo, v3, re), plus(oo, v2, rs)
	clamp := func(l, v, u float64) float64 { return max(l, min(v, u)) }
	cp := clamp(0, style.CornerHalf(k)/(math.Sqrt2-1)-1/math.Sqrt2, 1)
	diff := clamp(-rs, ie-is, re)
	if k <= 0 && (diff == -rs || diff == re) {
		return nil
	}
	sp, ep := cp, cp
	if diff != 0 {
		d := math.Sqrt(max(0, rs*rs+re*re-diff*diff))
		nx, ny := re*diff+rs*d, -rs*diff+re*d
		bp := rs * ny / (rs*ny + re*nx)
		if k < 0 {
			sp = bp * 2 * cp
		} else {
			sp = 1 - (1-bp)*2*(1-cp)
		}
		ep = 2*cp - sp
	}
	unit := func(a, b float64) vec {
		if l := math.Hypot(a, b); l > 0 {
			return mix(a/l, b/l)
		}
		return mix(a, b)
	}
	ns, ne := unit((1-sp)*rs, sp*re), unit(ep*rs, (1-ep)*re)
	a, e := plus(start, ns, is), plus(end, ne, ie)
	ts, te := vec{X: ns.Y, Y: -ns.X}, vec{X: -ne.Y, Y: ne.X}
	ma, me := a, e
	if is < 0 {
		if ma, _ = meetAt(a, ts, o, v3); k >= 0 {
			a = ma
		}
	}
	if ie < 0 {
		if me, _ = meetAt(e, te, o, v2); k >= 0 {
			e = me
		}
	}
	tall := (e.X-a.X)*v2.X + (e.Y-a.Y)*v2.Y
	outer, middle := plus(e, v2, -tall), plus(a, v2, tall)
	put := func(x, y float64, c vec) vec {
		return vec{X: c.X + (e.X-c.X)*x + (a.X-c.X)*y, Y: c.Y + (e.Y-c.Y)*x + (a.Y-c.Y)*y}
	}
	out := []vec{ma}
	self := false
	if k < 0 && is < 0 && ie < 0 && (-ie >= rs || -is >= re) {
		// (The straight ends cross before the curve's reached.)
		u, v := vec{X: a.X - ma.X, Y: a.Y - ma.Y}, vec{X: e.X - me.X, Y: e.Y - me.Y}
		if p, ok := meetAt(ma, u, me, v); ok {
			on := func(p, from, by vec) bool {
				l := by.X*by.X + by.Y*by.Y
				t := (p.X-from.X)*by.X + (p.Y-from.Y)*by.Y
				return l > 0 && t >= 0 && t <= l
			}
			if on(p, ma, u) || on(p, me, v) {
				out, self = append(out, p), true
			}
		}
	}
	n := int(clamp(16, math.Hypot(rs, re), 96))
	switch {
	case self:
	case math.IsInf(k, -1):
		out = append(out, a, middle, e)
	case k == 0:
		out = append(out, a, e)
	case k > 0 || k <= -1:
		c := middle
		if k < 0 {
			c = outer
		}
		for j := range n + 1 {
			y, x := curveAt(math.Abs(k), float64(j)/float64(n))
			out = append(out, put(x, y, c))
		}
	default: // (a little in: as a parabola's, near enough)
		c, ok := meetAt(a, ts, e, te)
		if !ok {
			c = a
		}
		for j := range n + 1 {
			y, x := curveAt(1, float64(j)/float64(n))
			out = append(out, put(1-y, 1-x, c))
		}
	}
	out = append(out, me)
	if bare {
		return out
	}
	return append(out, plus(me, v3, -over), plus(o, mix(-1, -1), over), plus(ma, v2, -over))
}

// outline goes once round ct moved in by in, from the end of its top left
// corner.
func (ct *contour) outline(in [4]float32) []icon.Seg { return polygon(ct.round(in)) }

func (ct *contour) round(in [4]float32) []vec {
	box := [4]vec{{X: float64(in[3]), Y: float64(in[0])}, {X: float64(ct.w - in[1]), Y: float64(in[0])},
		{X: float64(ct.w - in[1]), Y: float64(ct.h - in[2])}, {X: float64(in[3]), Y: float64(ct.h - in[2])}}
	var ps []vec
	for i := range 5 {
		c := ct.cut(i%4, in, 0, true)
		if c == nil {
			c = box[i%4 : i%4+1]
		}
		if i == 0 {
			c = c[len(c)-1:]
		}
		ps = append(ps, c...)
	}
	return ps
}

// cutTo is what of a polygon is in a rectangle.
func cutTo(ps []vec, x0, y0, x1, y1 float64) []vec {
	for _, e := range [4][3]float64{{1, 0, x0}, {-1, 0, -x1}, {0, 1, y0}, {0, -1, -y1}} {
		in := func(p vec) float64 { return p.X*e[0] + p.Y*e[1] - e[2] }
		var out []vec
		for i, p := range ps {
			q := ps[(i+1)%len(ps)]
			a, b := in(p), in(q)
			if a >= 0 {
				out = append(out, p)
			}
			if a >= 0 != (b >= 0) {
				out = append(out, plus(p, vec{X: q.X - p.X, Y: q.Y - p.Y}, a/(a-b)))
			}
		}
		if ps = out; len(ps) == 0 {
			return nil
		}
	}
	return ps
}

// dashing is how a border style's dashes or dots, wd wide, go round a
// closed line, k device px to a CSS one: as many as fit, as Chrome has
// them.
func dashing(line []icon.Seg, kind string, wd, k float64) icon.StrokeStyle {
	st := icon.StrokeStyle{Width: wd, Cap: icon.CapButt, Join: icon.JoinMiter}
	on, off := 2*wd, wd
	if wd < 3*k {
		on, off = 3*wd, 2*wd
	}
	if kind == "dotted" {
		on, off = wd, wd
	}
	all := style.NewTrack(line).Length()
	if n := math.Floor(all / (on + off)); n >= 1 {
		few, many := (all-n*on)/n, (all-(n+1)*on)/(n+1)
		if many <= 0 || math.Abs(few-off) < math.Abs(many-off) {
			off = few
		} else {
			off = many
		}
	}
	st.Dashes = []float64{on, off}
	if kind == "dotted" {
		st.Cap, st.Dashes = icon.CapRound, []float64{0, on + off}
	}
	return st
}

func polygon(ps []vec) []icon.Seg {
	out := make([]icon.Seg, 0, len(ps)+1)
	for i, p := range ps {
		s := icon.Seg{Op: icon.LineTo, P: [3]vec{p}}
		if i == 0 {
			s.Op = icon.MoveTo
		}
		out = append(out, s)
	}
	return append(out, icon.Seg{Op: icon.Close})
}

// cover is how much of each pixel of cv is in ct moved in by in, drawn
// by m (to be released).
func (ct *contour) cover(cv *icon.Canvas, in [4]float32, m icon.Affine) []float32 {
	cov := cv.Mask()
	x0, y0, x1, y1 := float64(in[3]), float64(in[0]), float64(ct.w-in[1]), float64(ct.h-in[2])
	if x1 <= x0 || y1 <= y0 {
		return cov
	}
	cv.CoverageInto(cov, polygon([]vec{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1}}), m, false)
	for i := range 4 {
		cut := ct.cut(i, in, 2/m[0], false)
		if cut == nil {
			continue
		}
		out := cv.Mask()
		cv.CoverageInto(out, polygon(cut), m, false)
		without(cov, out)
		cv.Release(out)
	}
	return cov
}

// without takes what cut covers out of cov.
func without(cov, cut []float32) {
	for i, v := range cut {
		if v != 0 {
			cov[i] *= 1 - min(1, max(0, v))
		}
	}
}

func (ct *contour) key(in [4]float32) string { return fmt.Sprintf("%v|%v|%v", ct.c, ct.k, in) }

// onto is what draws CSS px from (x, y) of the document, in cpuShape's
// terms.
func onto(x, y float32, k, ox, oy float64) icon.Affine {
	return icon.Affine{k, 0, 0, k, float64(x)*k - ox, float64(y)*k - oy}
}

// flood paints all of cv that cov covers (it's released).
func flood(cv *icon.Canvas, cov []float32, col style.Color) {
	cv.PushMask(cov)
	W, H := float64(cv.W), float64(cv.H)
	cv.Fill(polygon([]vec{{}, {X: W}, {X: W, Y: H}, {Y: H}}), icon.Identity, false, icon.Paint{Color: rgba(col)})
	cv.PopClip()
}

// fillContour fills ct, its border box's top left at (x, y), moved in by
// in.
func (pt *painter) fillContour(x, y float32, ct *contour, in [4]float32, col style.Color) {
	if col.A <= 0 {
		return
	}
	pt.cpuShape(x, y, ct.w, ct.h, fmt.Sprintf("contour|%s|%v", ct.key(in), col), func(cv *icon.Canvas, k, ox, oy float64) {
		flood(cv, ct.cover(cv, in, onto(x, y, k, ox, oy)), col)
	})
}

// contourMask is a mask of ct, moved in by in (its Src nil if it can't be
// had, or there's nothing in it).
func (pt *painter) contourMask(x, y float32, ct *contour, in [4]float32) render.Image {
	w, h := ct.w-in[1]-in[3], ct.h-in[0]-in[2]
	return pt.maskImage(x+in[3], y+in[0], w, h, ct.key(in), w > 0 && h > 0, func(cv *icon.Canvas, k, ox, oy float64) []float32 {
		return ct.cover(cv, in, onto(x, y, k, ox, oy))
	})
}

// maskImage is a mask over a rectangle of the document, of what cover
// gives (key says what that is); its Src is nil if there's nothing (!any)
// or too much.
func (pt *painter) maskImage(x, y, w, h float32, key string, any bool, cover func(cv *icon.Canvas, k, ox, oy float64) []float32) render.Image {
	ox, oy, pw, ph := pt.pixelBox(x, y, w, h, 1)
	area := render.Rect{X: float32(ox), Y: float32(oy), W: float32(pw), H: float32(ph)}
	var src *render.ImageSource
	if any && !tooBig(pw, ph) {
		k := float64(pt.t.Scale)
		dx, dy := ox-float64(pt.t.X)-float64(pt.dx)*k, oy-float64(pt.t.Y)-float64(pt.dy)*k
		src = pt.raster(fmt.Sprintf("mask|%s|%.3f|%.3f|%dx%d|%g|%.2f|%.2f", key, w, h, pw, ph, k, float64(x)*k-dx, float64(y)*k-dy), pw, ph, func() []byte {
			cv := icon.NewCanvas(pw, ph)
			flood(cv, cover(cv, k, dx, dy), style.Color{R: 1, G: 1, B: 1, A: 1})
			return cv.Bytes()
		})
	}
	return render.Image{Rect: area, Src: src, Opacity: 1, Clip: render.NoClip}
}

// pushContour shows what's drawn till end only in ct, moved in by in.
func (pt *painter) pushContour(x, y float32, ct *contour, in [4]float32) (end func()) {
	return pt.throughMask(pt.contourMask(x, y, ct, in))
}

func (pt *painter) pushMask(x, y, w, h float32, key string, any bool, cover func(cv *icon.Canvas, k, ox, oy float64) []float32) (end func()) {
	return pt.throughMask(pt.maskImage(x, y, w, h, key, any, cover))
}

func (pt *painter) throughMask(mask render.Image) (end func()) {
	l := pt.t.List
	r := mask.Rect
	if mask.Src == nil {
		l.PushClip(render.Clip{Rect: r})
		return l.PopClip
	}
	if c := l.Clip().Rect; !c.Empty() {
		if in := r.Intersect(c); !in.Empty() {
			x1, y1 := float32(math.Ceil(float64(in.X+in.W))), float32(math.Ceil(float64(in.Y+in.H)))
			r = render.Rect{X: float32(math.Floor(float64(in.X))), Y: float32(math.Floor(float64(in.Y)))}
			r.W, r.H = x1-r.X, y1-r.Y
		}
	}
	ly := l.BeginLayer(r)
	l.PushClip(render.Clip{Rect: r})
	return func() {
		l.PopClip()
		l.Layers[ly].Mask = []render.Image{mask}
		l.EndLayer(ly, 1)
	}
}

// contourClip is a clip to a contour, at (x, y) in the view.
type contourClip struct {
	x, y float32
	ct   *contour
	in   [4]float32
	end  func()
}

func (c *contourClip) done() { c.end() }

// cornerClip is a clip that isn't a rounded rectangle.
type cornerClip interface {
	has(x, y float32) bool
	done()
}

func (c *contourClip) has(x, y float32) bool { return c.ct.has(x-c.x, y-c.y, c.in) }

// contourBorder draws border sides sd round ct, their outer edge moved in
// by in.
func (pt *painter) contourBorder(x, y float32, ct *contour, in [4]float32, sd [4]side) {
	w := [4]float32{sd[0].w, sd[1].w, sd[2].w, sd[3].w}
	at := func(f func(i int) float32) (o [4]float32) {
		for i := range o {
			o[i] = in[i] + f(i)
		}
		return o
	}
	same, first := true, slices.IndexFunc(sd[:], func(s side) bool { return s.w > 0 }) // (all one colour)
	for i := range sd {
		if first < 0 || sd[i].w <= 0 {
			continue
		}
		o := sd[first]
		same = same && sd[i].style == o.style && sd[i].c == o.c && (sd[i].w == o.w || o.style == "solid")
	}
	bx, by, bw, bh := x+in[3], y+in[0], ct.w-in[1]-in[3], ct.h-in[0]-in[2]
	if bw <= 0 || bh <= 0 {
		return
	}
	pt.cpuShape(bx, by, bw, bh, fmt.Sprintf("contourborder|%s|%v", ct.key(in), sd), func(cv *icon.Canvas, k, ox, oy float64) {
		m := onto(x, y, k, ox, oy)
		px := float32(1 / k)
		inner := at(func(i int) float32 { return w[i] })
		between := func(a, b [4]float32) []float32 {
			cov, cut := ct.cover(cv, a, m), ct.cover(cv, b, m)
			without(cov, cut)
			cv.Release(cut)
			return cov
		}
		wedges := borderWedges(float64(bx)*k-ox, float64(by)*k-oy, float64(bw)*k, float64(bh)*k,
			float64(w[0])*k, float64(w[1])*k, float64(w[2])*k, float64(w[3])*k)
		for i, s := range sd {
			if s.w <= 0 || s.style == "" {
				continue
			}
			whole := same && !slices.Contains([]string{"inset", "outset", "groove", "ridge"}, s.style)
			if whole && i != first {
				continue
			}
			if !whole {
				cv.PushClip(wedges[i], icon.Identity, false)
			}
			switch s.style {
			case "double":
				th := at(func(i int) float32 { return min(w[i], doubled(w[i], px)) })
				far := at(func(i int) float32 { return w[i] - min(w[i], doubled(w[i], px)) })
				flood(cv, between(in, th), s.c)
				flood(cv, between(far, inner), s.c)
			case "groove", "ridge":
				half := at(func(i int) float32 {
					if i == 1 || i == 2 {
						return w[i] - ceilTo(w[i]/2, px)
					}
					return ceilTo(w[i]/2, px)
				})
				flood(cv, between(in, half), shade(s, i, true))
				flood(cv, between(half, inner), shade(s, i, false))
			case "dashed", "dotted":
				wd := float64(s.w)
				mid := ct.outline(at(func(i int) float32 { return w[i] / 2 }))
				cv.PushMask(between(in, inner))
				cv.Stroke(mid, m, dashing(mid, s.style, wd, 1), icon.Paint{Color: rgba(s.c)})
				cv.PopClip()
			default:
				flood(cv, between(in, inner), shade(s, i, true))
			}
			if !whole {
				cv.PopClip()
			}
		}
	})
}

// contourShadow draws one of the box-shadows of ct, bw its borders'
// widths.
func (pt *painter) contourShadow(x, y float32, ct *contour, bw [4]float32, s *style.Shadow) {
	in, out := bw, [4]float32{-s.Spread, -s.Spread, -s.Spread, -s.Spread}
	ax, ay, aw, ah := x, y, ct.w, ct.h
	if s.Inset {
		for i := range out {
			out[i] = bw[i] + s.Spread
		}
	} else {
		in = [4]float32{}
		by := s.Spread + 1.5*s.Blur
		ax, ay, aw, ah = x+s.X-by, y+s.Y-by, ct.w+2*by, ct.h+2*by
	}
	if aw <= 0 || ah <= 0 {
		return
	}
	pt.cpuShape(ax, ay, aw, ah, fmt.Sprintf("contourshadow|%s|%v|%v", ct.key(in), ct.w, *s), func(cv *icon.Canvas, k, ox, oy float64) {
		cast := ct.cover(cv, out, onto(x+s.X, y+s.Y, k, ox, oy))
		box := ct.cover(cv, in, onto(x, y, k, ox, oy))
		blurMask(cast, cv.W, cv.H, float64(s.Blur)*k/2)
		if s.Inset {
			cast, box = box, cast
		}
		without(cast, box)
		cv.Release(box)
		flood(cv, cast, s.Color)
	})
}

// blurMask blurs a w×h mask by a Gaussian of standard deviation sigma,
// as three averages do.
func blurMask(m []float32, w, h int, sigma float64) {
	if sigma <= 0.01 {
		return
	}
	d := int(sigma*3*math.Sqrt(2*math.Pi)/4 + 0.5)
	if d < 1 {
		d = 1
	}
	line := make([]float32, max(w, h))
	sum := make([]float64, max(w, h)+1)
	pass := func(at, step, n, from, to int) { // each is the average of from to to round it
		for i := range n {
			line[i] = m[at+i*step]
			sum[i+1] = sum[i] + float64(line[i])
		}
		for i := range n {
			a, b := max(0, i+from), min(n, i+to+1)
			v := 0.0
			if b > a {
				v = sum[b] - sum[a]
			}
			m[at+i*step] = float32(v / float64(to-from+1))
		}
	}
	all := func(at, step, n int) {
		r := d / 2
		if d%2 == 1 {
			for range 3 {
				pass(at, step, n, -r, r)
			}
			return
		}
		pass(at, step, n, -r, r-1)
		pass(at, step, n, -r+1, r)
		pass(at, step, n, -r, r)
	}
	for y := range h {
		all(y*w, 1, w)
	}
	for x := range w {
		all(x, w, h)
	}
}

// contourInset is how far in from b's w×h border box the box clip of its
// background is.
func (pt *painter) contourInset(b *Box, w, h float32, clip string) [4]float32 {
	x, y, cw, ch := edgeBox(b, 0, 0, w, h, clip)
	in := [4]float32{y, w - x - cw, h - y - ch, x}
	if clip != "" && clip != "border-box" || b.Style.BorderImage != nil {
		return in
	}
	// (Not showing round the edge of opaque borders over it.)
	for i := range in {
		if e := b.Style.Border[i]; e.Style != "solid" || e.Color.A < 1 || b.B[i]*pt.t.Scale < 2 {
			return in
		}
	}
	for i := range in {
		in[i] += 1 / pt.t.Scale
	}
	return in
}
