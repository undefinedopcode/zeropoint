package icon

import (
	"math"
)

// Affine is a 2D affine transform [a b c d e f]: (x, y) goes to
// (a x + c y + e, b x + d y + f).
type Affine [6]float64

// Identity is the transform that changes nothing.
var Identity = Affine{1, 0, 0, 1, 0, 0}

// Apply maps p.
func (m Affine) Apply(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y + m[4], m[1]*p.X + m[3]*p.Y + m[5]}
}

// Mul is m after n: (m.Mul(n)).Apply(p) == m.Apply(n.Apply(p)).
func (m Affine) Mul(n Affine) Affine {
	return Affine{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

// Invert is m's inverse (the identity if m has none).
func (m Affine) Invert() Affine {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 {
		return Identity
	}
	a, b, c, d := m[3]/det, -m[1]/det, -m[2]/det, m[0]/det
	return Affine{a, b, c, d, -(a*m[4] + c*m[5]), -(b*m[4] + d*m[5])}
}

// Scale is how much m scales lengths, on average.
func (m Affine) Scale() float64 {
	return math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
}

// RGBA is a premultiplied colour, components 0..1.
type RGBA struct{ R, G, B, A float32 }

// Paint is what a shape is filled with: a colour, or one per pixel (a
// gradient: At is called with the pixel's centre, in canvas pixels).
type Paint struct {
	Color RGBA
	At    func(x, y float64) RGBA
}

// Join is how a stroke's segments meet.
type Join uint8

const (
	JoinMiter Join = iota
	JoinRound
	JoinBevel
)

// StrokeStyle is how a path is stroked.
type StrokeStyle struct {
	Width      float64
	Cap        Cap
	Join       Join
	MiterLimit float64
	Dashes     []float64 // on, off, ... (in path units)
	DashOffset float64
}

// Canvas is premultiplied RGBA pixels shapes are drawn onto, with a stack
// of clip masks.
type Canvas struct {
	W, H  int
	Pix   []float32 // 4 per pixel
	clips [][]float32
	cov   []float32 // scratch
	// win is the part drawn in (SetWindow): nothing outside it is (its
	// pixels, and clips' and scratch coverage there, are left as they are).
	win    rect
	winSet bool
	masks  [][]float32 // made and done with (Mask, Release)
}

// Mask is a W×H coverage mask, 0 in the window (and anything outside it),
// to give PushMask or Release.
func (c *Canvas) Mask() []float32 {
	if n := len(c.masks); n > 0 {
		m := c.masks[n-1]
		c.masks = c.masks[:n-1]
		win := c.window()
		for y := win.y0; y < win.y1; y++ {
			clear(m[y*c.W+win.x0 : y*c.W+win.x1])
		}
		return m
	}
	return make([]float32, c.W*c.H)
}

// Release is done with a mask from Mask.
func (c *Canvas) Release(m []float32) {
	if len(m) == c.W*c.H {
		c.masks = append(c.masks, m)
	}
}

// CoverageInto adds a path's coverage (as Coverage's) to cov, in the
// window.
func (c *Canvas) CoverageInto(cov []float32, segs []Seg, m Affine, evenOdd bool) {
	if !c.misses(segs, m, 1) {
		c.fillInto(cov, segs, m, evenOdd)
	}
}

// UnionInto makes dst the union of its coverage and src's (as of shapes
// both cover parts of), in the window.
func (c *Canvas) UnionInto(dst, src []float32) {
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		for i := y*c.W + win.x0; i < y*c.W+win.x1; i++ {
			dst[i] += src[i] * (1 - dst[i])
		}
	}
}

// SetWindow draws only in [x0, x1) × [y0, y1) from now on: shapes
// elsewhere are passed over, and pixels outside it left as they are.
func (c *Canvas) SetWindow(x0, y0, x1, y1 int) {
	c.win = rect{max(0, x0), max(0, y0), min(c.W, x1), min(c.H, y1)}
	c.win.x1, c.win.y1 = max(c.win.x0, c.win.x1), max(c.win.y0, c.win.y1)
	c.winSet = true
}

// Window is the part drawn in: [x0, x1) × [y0, y1).
func (c *Canvas) Window() (x0, y0, x1, y1 int) {
	w := c.window()
	return w.x0, w.y0, w.x1, w.y1
}

func (c *Canvas) window() rect {
	if !c.winSet {
		return rect{0, 0, c.W, c.H}
	}
	return c.win
}

// ClearWindow makes the window's pixels transparent again (and ends
// any clips), to draw in it anew.
func (c *Canvas) ClearWindow() {
	for len(c.clips) > 0 {
		c.PopClip()
	}
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		clear(c.Pix[4*(y*c.W+win.x0) : 4*(y*c.W+win.x1)])
	}
}

// Layer is a transparent canvas of c's size and window, to draw a group
// in and Draw over c.
func (c *Canvas) Layer() *Canvas {
	l := NewCanvas(c.W, c.H)
	l.win, l.winSet = c.win, c.winSet
	return l
}

// each calls f with the index of each pixel in c's window.
func (c *Canvas) each(f func(i int)) {
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		for i := y*c.W + win.x0; i < y*c.W+win.x1; i++ {
			f(i)
		}
	}
}

// atMost1 makes coverage over 1 (shapes overlapping) 1, in the window.
func (c *Canvas) atMost1(cov []float32) {
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		row := cov[y*c.W+win.x0 : y*c.W+win.x1]
		for i, v := range row {
			row[i] = min(v, 1)
		}
	}
}

// BytesInto puts the window's pixels, as Bytes has them, in out (W×H×4
// bytes).
func (c *Canvas) BytesInto(out []byte) {
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		for i := 4 * (y*c.W + win.x0); i < 4*(y*c.W+win.x1); i++ {
			out[i] = uint8(math.Min(1, math.Max(0, float64(c.Pix[i])))*255 + 0.5)
		}
	}
}

// near is the window and margin pixels about it, or nil if it's all
// the canvas (for flattenNear).
func (c *Canvas) near(margin float64) *[4]float64 {
	if !c.winSet {
		return nil
	}
	w := c.win
	return &[4]float64{float64(w.x0) - margin, float64(w.y0) - margin, float64(w.x1) + margin, float64(w.y1) + margin}
}

// misses says whether a path transformed by m, and margin pixels about
// it, is all outside the window (its control points' box is).
func (c *Canvas) misses(segs []Seg, m Affine, margin float64) bool {
	if !c.winSet {
		return false
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range segs {
		n := 1
		if s.Op == CubeTo {
			n = 3
		} else if s.Op == Close {
			n = 0
		}
		for _, p := range s.P[:n] {
			q := m.Apply(p)
			if math.IsNaN(q.X) || math.IsNaN(q.Y) {
				return false
			}
			x0, y0, x1, y1 = math.Min(x0, q.X), math.Min(y0, q.Y), math.Max(x1, q.X), math.Max(y1, q.Y)
		}
	}
	w := c.win
	return x1+margin < float64(w.x0) || x0-margin > float64(w.x1) || y1+margin < float64(w.y0) || y0-margin > float64(w.y1)
}

// NewCanvas makes a transparent w×h canvas.
func NewCanvas(w, h int) *Canvas {
	return &Canvas{W: w, H: h, Pix: make([]float32, 4*w*h)}
}

// Bytes is the pixels as premultiplied RGBA bytes.
func (c *Canvas) Bytes() []byte {
	out := make([]byte, len(c.Pix))
	for i, v := range c.Pix {
		out[i] = uint8(math.Min(1, math.Max(0, float64(v)))*255 + 0.5)
	}
	return out
}

func (c *Canvas) scratch() []float32 {
	if len(c.cov) != c.W*c.H {
		c.cov = make([]float32, c.W*c.H)
		return c.cov
	}
	win := c.window() // (only it's drawn in)
	for y := win.y0; y < win.y1; y++ {
		clear(c.cov[y*c.W+win.x0 : y*c.W+win.x1])
	}
	return c.cov
}

// Coverage is a path's coverage (0..1 per pixel) as filled, transformed by
// m.
func (c *Canvas) Coverage(segs []Seg, m Affine, evenOdd bool) []float32 {
	cov := make([]float32, c.W*c.H)
	if !c.misses(segs, m, 1) {
		c.fillInto(cov, segs, m, evenOdd)
	}
	return cov
}

func (c *Canvas) fillInto(cov []float32, segs []Seg, m Affine, evenOdd bool) {
	subs := flattenNear(segs, m.Apply, c.near(1))
	polys := make([]polygon, 0, len(subs))
	for _, s := range subs {
		if len(s.pts) > 2 {
			polys = append(polys, s.pts)
		}
	}
	fillIn(cov, c.W, c.H, polys, evenOdd, c.window())
	c.atMost1(cov)
}

// PushClip narrows drawing to a path (filled, transformed by m), until
// PopClip.
func (c *Canvas) PushClip(segs []Seg, m Affine, evenOdd bool) {
	cov := c.Mask()
	c.CoverageInto(cov, segs, m, evenOdd)
	c.PushMask(cov)
}

// PushMask narrows drawing by a coverage mask (W×H).
func (c *Canvas) PushMask(cov []float32) {
	if n := len(c.clips); n > 0 {
		prev := c.clips[n-1]
		c.each(func(i int) { cov[i] *= prev[i] })
	}
	c.clips = append(c.clips, cov)
}

// PopClip ends the innermost clip (its mask is done with).
func (c *Canvas) PopClip() {
	n := len(c.clips) - 1
	c.Release(c.clips[n])
	c.clips = c.clips[:n]
}

// Fill fills a path, transformed by m.
func (c *Canvas) Fill(segs []Seg, m Affine, evenOdd bool, p Paint) {
	if c.misses(segs, m, 1) {
		return
	}
	cov := c.scratch()
	c.fillInto(cov, segs, m, evenOdd)
	c.composite(cov, p)
}

// Stroke strokes a path, transformed by m (the width is in path units,
// scaled by m).
func (c *Canvas) Stroke(segs []Seg, m Affine, st StrokeStyle, p Paint) {
	if st.Width <= 0 {
		return
	}
	k := m.Scale()
	reach := 1.5 // past the line, in half widths: a square cap's corner
	if st.Join == JoinMiter {
		reach = max(reach, st.MiterLimit, 4)
	}
	if c.misses(segs, m, st.Width*k/2*reach+1) {
		return
	}
	var subs []subpath
	if len(st.Dashes) > 0 {
		subs = dash(flatten(segs, m.Apply), st.Dashes, st.DashOffset, k)
	} else {
		subs = flattenNear(segs, m.Apply, c.near(st.Width*k/2*reach+1))
	}
	cov := c.scratch()
	fillIn(cov, c.W, c.H, outline(subs, st.Width*k/2, st), false, c.window())
	c.atMost1(cov)
	c.composite(cov, p)
}

// composite draws paint through coverage (and the clips), source over.
func (c *Canvas) composite(cov []float32, p Paint) {
	var clip []float32
	if n := len(c.clips); n > 0 {
		clip = c.clips[n-1]
	}
	win := c.window()
	for y := win.y0; y < win.y1; y++ {
		for i := y*c.W + win.x0; i < y*c.W+win.x1; i++ {
			a := cov[i]
			if a <= 0 {
				continue
			}
			if clip != nil {
				a *= clip[i]
				if a <= 0 {
					continue
				}
			}
			col := p.Color
			if p.At != nil {
				col = p.At(float64(i%c.W)+0.5, float64(i/c.W)+0.5)
			}
			c.blend(i, col, a)
		}
	}
}

func (c *Canvas) blend(i int, col RGBA, a float32) {
	px := c.Pix[4*i : 4*i+4]
	sa := col.A * a
	k := 1 - sa
	px[0] = col.R*a + px[0]*k
	px[1] = col.G*a + px[1]*k
	px[2] = col.B*a + px[2]*k
	px[3] = sa + px[3]*k
}

// Draw composites another canvas of the same size over this one, at
// opacity, through the clips.
func (c *Canvas) Draw(o *Canvas, opacity float32) {
	var clip []float32
	if n := len(c.clips); n > 0 {
		clip = c.clips[n-1]
	}
	c.each(func(i int) {
		a := opacity
		if clip != nil {
			a *= clip[i]
		}
		s := o.Pix[4*i : 4*i+4]
		if a <= 0 || s[3] <= 0 {
			return
		}
		px := c.Pix[4*i : 4*i+4]
		k := 1 - s[3]*a
		for j := range 4 {
			px[j] = s[j]*a + px[j]*k
		}
	})
}

// dash splits polylines into dashes (lengths in path units; k converts
// them to pixels).
func dash(subs []subpath, pattern []float64, offset, k float64) []subpath {
	total := 0.0
	for _, d := range pattern {
		total += d
	}
	if total <= 0 {
		return subs
	}
	if len(pattern)%2 == 1 {
		pattern = append(append([]float64(nil), pattern...), pattern...)
		total *= 2
	}
	var out []subpath
	for _, s := range subs {
		pts := s.pts
		if s.closed && len(pts) > 1 {
			pts = append(append(polygon(nil), pts...), pts[0])
		}
		// Where in the pattern the subpath starts.
		pos := math.Mod(offset*k, total*k)
		if pos < 0 {
			pos += total * k
		}
		idx := 0
		for pos >= pattern[idx]*k {
			pos -= pattern[idx] * k
			idx = (idx + 1) % len(pattern)
		}
		left := pattern[idx]*k - pos
		on := idx%2 == 0
		var cur polygon
		if on && len(pts) > 0 {
			cur = polygon{pts[0]}
		}
		for i := 0; i+1 < len(pts); i++ {
			a, b := pts[i], pts[i+1]
			seg := b.sub(a).len()
			t := 0.0
			for seg-t > left {
				t += left
				p := a.lerp(b, t/seg)
				if on {
					cur = append(cur, p)
					out = append(out, subpath{pts: cur})
					cur = nil
				} else {
					cur = polygon{p}
				}
				on = !on
				idx = (idx + 1) % len(pattern)
				left = pattern[idx] * k
			}
			left -= seg - t
			if on {
				cur = append(cur, b)
			}
		}
		if on && len(cur) > 1 {
			out = append(out, subpath{pts: cur})
		}
	}
	return out
}

// strokeJoined outlines polylines like stroke, with the joins st asks
// for (stroke's round joins, or miters or bevels).
func strokeJoined(subs []subpath, hw float64, st StrokeStyle) []polygon {
	if st.Join == JoinRound {
		return stroke(subs, hw, st.Cap)
	}
	limit := st.MiterLimit
	if limit <= 0 {
		limit = 4
	}
	var out []polygon
	for _, s := range subs {
		pts := dedupe(s.pts)
		if s.closed && len(pts) > 1 && pts[0].sub(pts[len(pts)-1]).len() <= 1e-9 {
			pts = pts[:len(pts)-1] // closing back to the start: no segment
		}
		closed := s.closed && len(pts) > 1 // (two: there and back, joined)
		n := len(pts)
		if n == 1 {
			switch st.Cap {
			case CapRound:
				out = append(out, oriented(disc(pts[0], hw)))
			case CapSquare:
				p := pts[0]
				out = append(out, polygon{{p.X - hw, p.Y - hw}, {p.X + hw, p.Y - hw}, {p.X + hw, p.Y + hw}, {p.X - hw, p.Y + hw}})
			}
			continue
		}
		segs := n - 1
		if closed {
			segs = n
		}
		for i := range segs {
			a, b := pts[i], pts[(i+1)%n]
			u := b.sub(a).mul(1 / b.sub(a).len())
			if !closed && st.Cap == CapSquare {
				if i == 0 {
					a = a.sub(u.mul(hw))
				}
				if i == segs-1 {
					b = b.add(u.mul(hw))
				}
			}
			nv := Point{-u.Y * hw, u.X * hw}
			out = append(out, oriented(polygon{a.add(nv), b.add(nv), b.sub(nv), a.sub(nv)}))
		}
		if !closed && st.Cap == CapRound {
			out = append(out, oriented(disc(pts[0], hw)), oriented(disc(pts[n-1], hw)))
		}
		// Joins: the gap on the outside of each corner.
		for i := range n {
			if !closed && (i == 0 || i == n-1) {
				continue
			}
			p, prev, next := pts[i], pts[(i-1+n)%n], pts[(i+1)%n]
			d0 := p.sub(prev).mul(1 / p.sub(prev).len())
			d1 := next.sub(p).mul(1 / next.sub(p).len())
			cross := d0.X*d1.Y - d0.Y*d1.X
			if math.Abs(cross) < 1e-9 {
				continue
			}
			side := 1.0
			if cross > 0 {
				side = -1
			}
			n0 := Point{-d0.Y * hw * side, d0.X * hw * side}
			n1 := Point{-d1.Y * hw * side, d1.X * hw * side}
			a, b := p.add(n0), p.add(n1)
			if st.Join == JoinMiter {
				cosT := d0.X*d1.X + d0.Y*d1.Y
				// Miter length over the width: 1/sin(θ/2), θ the corner's
				// angle (π less the turn).
				ratio := 1 / math.Sqrt(math.Max(1e-12, (1+cosT)/2))
				if ratio <= limit {
					mv := n0.add(n1)
					ml := mv.len()
					if ml > 0 {
						tip := p.add(mv.mul(hw * ratio / ml))
						out = append(out, oriented(polygon{p, a, tip, b}))
						continue
					}
				}
			}
			out = append(out, oriented(polygon{p, a, b}))
		}
	}
	return out
}

func dedupe(p polygon) polygon {
	out := make(polygon, 0, len(p))
	for _, q := range p {
		if len(out) == 0 || q.sub(out[len(out)-1]).len() > 1e-9 {
			out = append(out, q)
		}
	}
	return out
}
