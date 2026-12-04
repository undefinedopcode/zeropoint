package canvas2d

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Pattern is a canvas pattern: an image, how it repeats, and its own
// transform (setTransform).
type Pattern struct {
	Img              Image
	RepeatX, RepeatY bool
	M                icon.Affine
}

// Style is a fill or stroke style: a colour (Text is how it reads back),
// or a gradient or a pattern.
type Style struct {
	Color Color
	Text  string
	Grad  *Gradient
	Pat   *Pattern
	Obj   any // the bindings' object for a gradient or pattern
}

// State is what save and restore keep.
type State struct {
	M           icon.Affine
	Clip        []float32 // never changed in place: a new one per clip
	Fill        Style
	Stroke      Style
	Alpha       float32
	Op          Op
	OpName      string
	Line        icon.StrokeStyle
	Smoothing   bool
	SmoothingQ  string
	ShadowX     float64
	ShadowY     float64
	ShadowBlur  float64
	ShadowColor Style
	// Text and other state the bindings keep (font, alignment,
	// baseline, direction, spacing, kerning…).
	Text map[string]string
	Font any // the bindings' parsed font
}

// Context is a 2D context drawing onto a bitmap.
type Context struct {
	B     *Bitmap
	S     State
	stack []State
	path  []icon.Seg // in device space
	// The current subpath: whether there is one, its start and the last
	// point (device space).
	open       bool
	start, pen icon.Point
}

// New is a context on b, in its initial state.
func New(b *Bitmap) *Context {
	c := &Context{B: b}
	c.Reset()
	return c
}

// DefaultState is a context's initial state.
func DefaultState() State {
	black := Style{Color: Color{0, 0, 0, 1}, Text: "#000000"}
	return State{
		M: icon.Identity, Fill: black, Stroke: black, Alpha: 1, Op: SourceOver, OpName: "source-over",
		Line:      icon.StrokeStyle{Width: 1, Cap: icon.CapButt, Join: icon.JoinMiter, MiterLimit: 10},
		Smoothing: true, SmoothingQ: "low",
		ShadowColor: Style{Color: Color{}, Text: "rgba(0, 0, 0, 0)"},
		Text:        map[string]string{},
	}
}

// Reset puts the context back to its initial state, with no path (its
// bitmap isn't cleared: the caller does that when it should be).
func (c *Context) Reset() {
	c.S = DefaultState()
	c.stack = nil
	c.BeginPath()
}

// Save pushes the state; Restore pops it (nothing if there's none).
func (c *Context) Save() {
	s := c.S
	s.Line.Dashes = append([]float64(nil), s.Line.Dashes...)
	s.Text = clone(c.S.Text)
	c.stack = append(c.stack, s)
}

func (c *Context) Restore() {
	if n := len(c.stack); n > 0 {
		c.S = c.stack[n-1]
		c.stack = c.stack[:n-1]
	}
}

func clone(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Finite says whether all of vs are finite numbers.
func Finite(vs ...float64) bool { return finite(vs...) }

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// ------------------------------------------------------------ transforms

// Transform multiplies the transform by [a b c d e f].
func (c *Context) Transform(a, b, cc, d, e, f float64) {
	if finite(a, b, cc, d, e, f) {
		c.S.M = c.S.M.Mul(icon.Affine{a, b, cc, d, e, f})
	}
}

func (c *Context) SetTransform(a, b, cc, d, e, f float64) {
	if finite(a, b, cc, d, e, f) {
		c.S.M = icon.Affine{a, b, cc, d, e, f}
	}
}

func (c *Context) Translate(x, y float64) { c.Transform(1, 0, 0, 1, x, y) }
func (c *Context) Scale(x, y float64)     { c.Transform(x, 0, 0, y, 0, 0) }
func (c *Context) Rotate(a float64) {
	if finite(a) {
		s, co := math.Sincos(a)
		c.Transform(co, s, -s, co, 0, 0)
	}
}

// ----------------------------------------------------------------- paths

func (c *Context) dev(x, y float64) icon.Point { return c.S.M.Apply(icon.Point{X: x, Y: y}) }

// BeginPath empties the path.
func (c *Context) BeginPath() {
	c.path = c.path[:0]
	c.open = false
}

// Path is the current path (device space), to keep as it is.
func (c *Context) Path() []icon.Seg { return append([]icon.Seg(nil), c.path...) }

func (c *Context) moveDev(p icon.Point) {
	c.path = append(c.path, icon.Seg{Op: icon.MoveTo, P: [3]icon.Point{p}})
	c.open, c.start, c.pen = true, p, p
}

func (c *Context) MoveTo(x, y float64) {
	if finite(x, y) {
		c.moveDev(c.dev(x, y))
	}
}

// ensure starts a subpath at (x, y) if there's none.
func (c *Context) ensure(x, y float64) {
	if !c.open {
		c.moveDev(c.dev(x, y))
	}
}

func (c *Context) LineTo(x, y float64) {
	if !finite(x, y) {
		return
	}
	if !c.open {
		c.moveDev(c.dev(x, y))
		return
	}
	c.lineDev(c.dev(x, y))
}

func (c *Context) lineDev(p icon.Point) {
	c.path = append(c.path, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{p}})
	c.pen = p
}

func (c *Context) cubicDev(p1, p2, p3 icon.Point) {
	c.path = append(c.path, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{p1, p2, p3}})
	c.pen = p3
}

func (c *Context) BezierCurveTo(x1, y1, x2, y2, x, y float64) {
	if !finite(x1, y1, x2, y2, x, y) {
		return
	}
	c.ensure(x1, y1)
	c.cubicDev(c.dev(x1, y1), c.dev(x2, y2), c.dev(x, y))
}

func (c *Context) QuadraticCurveTo(cx, cy, x, y float64) {
	if !finite(cx, cy, x, y) {
		return
	}
	c.ensure(cx, cy)
	p0, q, p := c.pen, c.dev(cx, cy), c.dev(x, y)
	c.cubicDev(icon.Point{X: p0.X + 2.0/3*(q.X-p0.X), Y: p0.Y + 2.0/3*(q.Y-p0.Y)},
		icon.Point{X: p.X + 2.0/3*(q.X-p.X), Y: p.Y + 2.0/3*(q.Y-p.Y)}, p)
}

// ClosePath closes the subpath; the next starts where it started.
func (c *Context) ClosePath() {
	if !c.open {
		return
	}
	c.path = append(c.path, icon.Seg{Op: icon.Close})
	c.moveDev(c.start)
}

func (c *Context) Rect(x, y, w, h float64) {
	if !finite(x, y, w, h) {
		return
	}
	c.moveDev(c.dev(x, y))
	c.lineDev(c.dev(x+w, y))
	c.lineDev(c.dev(x+w, y+h))
	c.lineDev(c.dev(x, y+h))
	c.ClosePath()
}

// RoundRect adds a rectangle with corners rounded by radii (each an x
// and y radius: top left, top right, bottom right, bottom left), scaled
// down to fit as the spec says.
func (c *Context) RoundRect(x, y, w, h float64, r [4][2]float64) {
	if !finite(x, y, w, h) {
		return
	}
	if w < 0 { // the spec flips the rectangle and its corners
		x, w = x+w, -w
		r[0], r[1], r[2], r[3] = r[1], r[0], r[3], r[2]
	}
	if h < 0 {
		y, h = y+h, -h
		r[0], r[1], r[2], r[3] = r[3], r[2], r[1], r[0]
	}
	scale := 1.0
	for _, s := range [][3]float64{{r[0][0], r[1][0], w}, {r[3][0], r[2][0], w}, {r[0][1], r[3][1], h}, {r[1][1], r[2][1], h}} {
		if sum := s[0] + s[1]; sum > s[2] && sum > 0 {
			scale = math.Min(scale, s[2]/sum)
		}
	}
	for i := range r {
		r[i][0] *= scale
		r[i][1] *= scale
	}
	c.MoveTo(x+r[0][0], y)
	c.LineTo(x+w-r[1][0], y)
	c.Ellipse(x+w-r[1][0], y+r[1][1], r[1][0], r[1][1], 0, -math.Pi/2, 0, false)
	c.LineTo(x+w, y+h-r[2][1])
	c.Ellipse(x+w-r[2][0], y+h-r[2][1], r[2][0], r[2][1], 0, 0, math.Pi/2, false)
	c.LineTo(x+r[3][0], y+h)
	c.Ellipse(x+r[3][0], y+h-r[3][1], r[3][0], r[3][1], 0, math.Pi/2, math.Pi, false)
	c.LineTo(x, y+r[0][1])
	c.Ellipse(x+r[0][0], y+r[0][1], r[0][0], r[0][1], 0, math.Pi, 3*math.Pi/2, false)
	c.ClosePath()
}

// Arc adds a circular arc (a line to its start first, if there's a
// subpath).
func (c *Context) Arc(x, y, r, a0, a1 float64, ccw bool) bool {
	return c.Ellipse(x, y, r, r, 0, a0, a1, ccw)
}

// Ellipse adds an elliptical arc; false (an IndexSizeError) for a
// negative radius.
func (c *Context) Ellipse(x, y, rx, ry, rot, a0, a1 float64, ccw bool) bool {
	if !finite(x, y, rx, ry, rot, a0, a1) {
		return true
	}
	if rx < 0 || ry < 0 {
		return false
	}
	// The sweep, as the spec has it: a full turn at most.
	sweep := a1 - a0
	switch {
	case !ccw && sweep >= 2*math.Pi, ccw && -sweep >= 2*math.Pi:
		if ccw {
			sweep = -2 * math.Pi
		} else {
			sweep = 2 * math.Pi
		}
	default:
		sweep = math.Mod(sweep, 2*math.Pi)
		if !ccw && sweep < 0 {
			sweep += 2 * math.Pi
		} else if ccw && sweep > 0 {
			sweep -= 2 * math.Pi
		}
	}
	sr, cr := math.Sincos(rot)
	at := func(a float64) (float64, float64) {
		s, co := math.Sincos(a)
		px, py := rx*co, ry*s
		return x + px*cr - py*sr, y + px*sr + py*cr
	}
	sx, sy := at(a0)
	if c.open {
		c.LineTo(sx, sy)
	} else {
		c.MoveTo(sx, sy)
	}
	n := int(math.Ceil(math.Abs(sweep) / (math.Pi / 2)))
	if n == 0 {
		return true
	}
	step := sweep / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	for i := range n {
		t0 := a0 + float64(i)*step
		t1 := t0 + step
		s0, c0 := math.Sincos(t0)
		s1, c1 := math.Sincos(t1)
		// The control points on the unrotated ellipse, then rotated.
		pts := [3][2]float64{
			{rx * (c0 - k*s0), ry * (s0 + k*c0)},
			{rx * (c1 + k*s1), ry * (s1 - k*c1)},
			{rx * c1, ry * s1},
		}
		var dev [3]icon.Point
		for j, p := range pts {
			dev[j] = c.dev(x+p[0]*cr-p[1]*sr, y+p[0]*sr+p[1]*cr)
		}
		c.cubicDev(dev[0], dev[1], dev[2])
	}
	return true
}

// ArcTo adds an arc of radius r tangent to the lines from the last point
// to (x1, y1) and from there to (x2, y2); false for a negative radius.
func (c *Context) ArcTo(x1, y1, x2, y2, r float64) bool {
	if !finite(x1, y1, x2, y2, r) {
		return true
	}
	if r < 0 {
		return false
	}
	c.ensure(x1, y1)
	inv := c.S.M.Invert()
	p0 := inv.Apply(c.pen)
	switch {
	case p0.X == x1 && p0.Y == y1, x1 == x2 && y1 == y2, r == 0:
		c.LineTo(x1, y1)
		return true
	}
	ax, ay := p0.X-x1, p0.Y-y1
	bx, by := x2-x1, y2-y1
	la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
	cross := ax*by - ay*bx
	if math.Abs(cross) < 1e-9*la*lb { // collinear
		c.LineTo(x1, y1)
		return true
	}
	cos := (ax*bx + ay*by) / (la * lb)
	theta := math.Acos(math.Max(-1, math.Min(1, cos)))
	d := r / math.Tan(theta/2) // from (x1, y1) to the tangent points
	t0x, t0y := x1+ax/la*d, y1+ay/la*d
	t1x, t1y := x1+bx/lb*d, y1+by/lb*d
	// The centre: along the bisector, r / sin(θ/2) from the corner.
	mx, my := ax/la+bx/lb, ay/la+by/lb
	ml := math.Hypot(mx, my)
	h := r / math.Sin(theta/2)
	cx, cy := x1+mx/ml*h, y1+my/ml*h
	a0 := math.Atan2(t0y-cy, t0x-cx)
	a1 := math.Atan2(t1y-cy, t1x-cx)
	c.LineTo(t0x, t0y)
	c.Ellipse(cx, cy, r, r, 0, a0, a1, cross > 0)
	return true
}

// ------------------------------------------------------------- drawing

// paint is a style as a paint, now.
func (c *Context) paint(s Style) Paint {
	switch {
	case s.Grad != nil:
		return s.Grad.Paint(c.S.M)
	case s.Pat != nil:
		return &ImagePaint{Img: s.Pat.Img, Inv: c.S.M.Mul(s.Pat.M).Invert(), Smooth: c.S.Smoothing,
			RepeatX: s.Pat.RepeatX, RepeatY: s.Pat.RepeatY}
	}
	return Solid(s.Color)
}

func (c *Context) draw(polys [][]icon.Point, evenOdd bool, p Paint) {
	c.B.Fill(Draw{Polys: polys, EvenOdd: evenOdd, Paint: p, Alpha: c.S.Alpha, Op: c.S.Op, Clip: c.S.Clip})
}

func (c *Context) strokeStyle() icon.StrokeStyle {
	st := c.S.Line
	if len(st.Dashes) == 0 {
		st.Dashes = nil
	}
	return st
}

// Fill fills the current path.
func (c *Context) Fill(evenOdd bool) { c.FillDevice(c.path, evenOdd) }

// FillDevice fills a device-space path with the fill style.
func (c *Context) FillDevice(path []icon.Seg, evenOdd bool) {
	c.draw(icon.FillPolygons(path, icon.Identity), evenOdd, c.paint(c.S.Fill))
}

// FillUser fills a path in user space (Path2D, text) with the fill style.
func (c *Context) FillUser(path []icon.Seg, evenOdd bool) {
	c.draw(icon.FillPolygons(path, c.S.M), evenOdd, c.paint(c.S.Fill))
}

// Stroke strokes the current path.
func (c *Context) Stroke() { c.StrokeUser(toUser(c.path, c.S.M.Invert())) }

// StrokeUser strokes a path in user space with the stroke style.
func (c *Context) StrokeUser(path []icon.Seg) {
	c.draw(icon.StrokePolygons(path, c.S.M, c.strokeStyle()), false, c.paint(c.S.Stroke))
}

func toUser(path []icon.Seg, inv icon.Affine) []icon.Seg {
	out := make([]icon.Seg, len(path))
	for i, s := range path {
		out[i].Op = s.Op
		for j := range s.P {
			out[i].P[j] = inv.Apply(s.P[j])
		}
	}
	return out
}

// Clip narrows the clip by the current path.
func (c *Context) Clip(evenOdd bool) { c.ClipDevice(c.path, evenOdd) }

// ClipDevice narrows the clip by a device-space path.
func (c *Context) ClipDevice(path []icon.Seg, evenOdd bool) {
	cov := c.B.Coverage(icon.FillPolygons(path, icon.Identity), evenOdd)
	if old := c.S.Clip; old != nil {
		for i := range cov {
			cov[i] *= old[i]
		}
	}
	c.S.Clip = cov
}

// ClipUser narrows the clip by a user-space path (Path2D).
func (c *Context) ClipUser(path []icon.Seg, evenOdd bool) {
	c.ClipDevice(toDevice(path, c.S.M), evenOdd)
}

func toDevice(path []icon.Seg, m icon.Affine) []icon.Seg { return toUser(path, m) }

func (c *Context) rectPoly(x, y, w, h float64) [][]icon.Point {
	return [][]icon.Point{{c.dev(x, y), c.dev(x+w, y), c.dev(x+w, y+h), c.dev(x, y+h)}}
}

func (c *Context) FillRect(x, y, w, h float64) {
	if finite(x, y, w, h) && w != 0 && h != 0 {
		c.draw(c.rectPoly(x, y, w, h), false, c.paint(c.S.Fill))
	}
}

func (c *Context) StrokeRect(x, y, w, h float64) {
	if !finite(x, y, w, h) {
		return
	}
	var p []icon.Seg
	add := func(op icon.Op, x, y float64) { p = append(p, icon.Seg{Op: op, P: [3]icon.Point{{X: x, Y: y}}}) }
	switch {
	case w == 0 && h == 0:
		return
	case w == 0 || h == 0: // a line
		add(icon.MoveTo, x, y)
		add(icon.LineTo, x+w, y+h)
	default:
		add(icon.MoveTo, x, y)
		add(icon.LineTo, x+w, y)
		add(icon.LineTo, x+w, y+h)
		add(icon.LineTo, x, y+h)
		p = append(p, icon.Seg{Op: icon.Close})
	}
	c.StrokeUser(p)
}

// ClearRect clears to transparent black (through the clip; with no
// style, alpha or operation).
func (c *Context) ClearRect(x, y, w, h float64) {
	if finite(x, y, w, h) && w != 0 && h != 0 {
		c.B.Fill(Draw{Polys: c.rectPoly(x, y, w, h), Paint: Solid{0, 0, 0, 1}, Alpha: 1, Op: DestinationOut, Clip: c.S.Clip})
	}
}

// DrawImage draws the part (sx, sy, sw, sh) of img into the rectangle
// (dx, dy, dw, dh).
func (c *Context) DrawImage(img Image, sx, sy, sw, sh, dx, dy, dw, dh float64) {
	if !finite(sx, sy, sw, sh, dx, dy, dw, dh) || img.W == 0 || img.H == 0 {
		return
	}
	if sw < 0 {
		sx, sw = sx+sw, -sw
	}
	if sh < 0 {
		sy, sh = sy+sh, -sh
	}
	if dw < 0 {
		dx, dw = dx+dw, -dw
	}
	if dh < 0 {
		dy, dh = dy+dh, -dh
	}
	if sw == 0 || sh == 0 || dw == 0 || dh == 0 {
		return
	}
	// Clip the source to the image, and the destination with it.
	kx, ky := dw/sw, dh/sh
	if sx < 0 {
		dx, dw, sw, sx = dx-sx*kx, dw+sx*kx, sw+sx, 0
	}
	if sy < 0 {
		dy, dh, sh, sy = dy-sy*ky, dh+sy*ky, sh+sy, 0
	}
	if over := sx + sw - float64(img.W); over > 0 {
		sw, dw = sw-over, dw-over*kx
	}
	if over := sy + sh - float64(img.H); over > 0 {
		sh, dh = sh-over, dh-over*ky
	}
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}
	// Device → user → image pixels.
	toImg := icon.Affine{sw / dw, 0, 0, sh / dh, sx - dx*sw/dw, sy - dy*sh/dh}
	p := &ImagePaint{Img: img, Inv: toImg.Mul(c.S.M.Invert()), Smooth: c.S.Smoothing, Clamp: true}
	c.draw(c.rectPoly(dx, dy, dw, dh), false, p)
}

// IsPointInPath says whether the device point (x, y) is in the current
// path, or a user-space path given.
func (c *Context) IsPointInPath(path []icon.Seg, user bool, x, y float64, evenOdd bool) bool {
	m := icon.Identity
	if user {
		m = c.S.M
	} else {
		path = c.path
	}
	return inside(icon.FillPolygons(path, m), x, y, evenOdd)
}

// IsPointInStroke says whether the device point (x, y) is in the
// stroke of the current path, or a user-space path given.
func (c *Context) IsPointInStroke(path []icon.Seg, user bool, x, y float64) bool {
	if !user {
		path = toUser(c.path, c.S.M.Invert())
	}
	return inside(icon.StrokePolygons(path, c.S.M, c.strokeStyle()), x, y, false)
}

func inside(polys [][]icon.Point, x, y float64, evenOdd bool) bool {
	wind := 0
	for _, p := range polys {
		for i := range p {
			a, b := p[i], p[(i+1)%len(p)]
			if (a.Y <= y) == (b.Y <= y) {
				continue
			}
			if xi := a.X + (y-a.Y)/(b.Y-a.Y)*(b.X-a.X); xi > x {
				if b.Y > a.Y {
					wind++
				} else {
					wind--
				}
			}
		}
	}
	if evenOdd {
		return wind%2 != 0
	}
	return wind != 0
}

// AppendPath adds path (in user space) to the current path, transformed
// by m and then the current transform (Path2D's addPath; a Path2D's
// context has the identity).
func (c *Context) AppendPath(path []icon.Seg, m icon.Affine) {
	t := c.S.M.Mul(m)
	for _, s := range path {
		switch s.Op {
		case icon.MoveTo:
			c.moveDev(t.Apply(s.P[0]))
		case icon.LineTo:
			if !c.open {
				c.moveDev(t.Apply(s.P[0]))
				continue
			}
			c.lineDev(t.Apply(s.P[0]))
		case icon.CubeTo:
			if !c.open {
				c.moveDev(t.Apply(s.P[0]))
			}
			c.cubicDev(t.Apply(s.P[0]), t.Apply(s.P[1]), t.Apply(s.P[2]))
		case icon.Close:
			c.ClosePath()
		}
	}
}
