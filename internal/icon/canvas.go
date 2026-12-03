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
	}
	clear(c.cov)
	return c.cov
}

// Coverage is a path's coverage (0..1 per pixel) as filled, transformed by
// m.
func (c *Canvas) Coverage(segs []Seg, m Affine, evenOdd bool) []float32 {
	cov := make([]float32, c.W*c.H)
	c.fillInto(cov, segs, m, evenOdd)
	return cov
}

func (c *Canvas) fillInto(cov []float32, segs []Seg, m Affine, evenOdd bool) {
	subs := flatten(segs, m.Apply)
	polys := make([]polygon, 0, len(subs))
	for _, s := range subs {
		if len(s.pts) > 2 {
			polys = append(polys, s.pts)
		}
	}
	fill(cov, c.W, c.H, polys, evenOdd)
	for i := range cov {
		cov[i] = min(cov[i], 1)
	}
}

// PushClip narrows drawing to a path (filled, transformed by m), until
// PopClip.
func (c *Canvas) PushClip(segs []Seg, m Affine, evenOdd bool) {
	cov := c.Coverage(segs, m, evenOdd)
	c.PushMask(cov)
}

// PushMask narrows drawing by a coverage mask (W×H).
func (c *Canvas) PushMask(cov []float32) {
	if n := len(c.clips); n > 0 {
		prev := c.clips[n-1]
		for i := range cov {
			cov[i] *= prev[i]
		}
	}
	c.clips = append(c.clips, cov)
}

// PopClip ends the innermost clip.
func (c *Canvas) PopClip() { c.clips = c.clips[:len(c.clips)-1] }

// Fill fills a path, transformed by m.
func (c *Canvas) Fill(segs []Seg, m Affine, evenOdd bool, p Paint) {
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
	subs := flatten(segs, m.Apply)
	if len(st.Dashes) > 0 {
		subs = dash(subs, st.Dashes, st.DashOffset, k)
	}
	cov := c.scratch()
	fill(cov, c.W, c.H, strokeJoined(subs, st.Width*k/2, st), false)
	for i := range cov {
		cov[i] = min(cov[i], 1)
	}
	c.composite(cov, p)
}

// composite draws paint through coverage (and the clips), source over.
func (c *Canvas) composite(cov []float32, p Paint) {
	var clip []float32
	if n := len(c.clips); n > 0 {
		clip = c.clips[n-1]
	}
	for i, a := range cov {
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
	for i := 0; i < c.W*c.H; i++ {
		a := opacity
		if clip != nil {
			a *= clip[i]
		}
		s := o.Pix[4*i : 4*i+4]
		if a <= 0 || s[3] <= 0 {
			continue
		}
		px := c.Pix[4*i : 4*i+4]
		k := 1 - s[3]*a
		for j := range 4 {
			px[j] = s[j]*a + px[j]*k
		}
	}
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
		closed := s.closed && len(pts) > 2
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
