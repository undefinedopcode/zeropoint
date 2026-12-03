package icon

import (
	"math"
	"slices"
)

// polygon is a closed outline in pixel coordinates.
type polygon []Point

// Rasterize draws the icon into a w×h coverage mask (one byte per pixel,
// row-major), fitted into the box and centred.
func Rasterize(ic *Icon, w, h int) []byte {
	vb := ic.ViewBox
	k := math.Min(float64(w)/vb[2], float64(h)/vb[3])
	ox := (float64(w)-vb[2]*k)/2 - vb[0]*k
	oy := (float64(h)-vb[3]*k)/2 - vb[1]*k
	tx := func(p Point) Point { return Point{p.X*k + ox, p.Y*k + oy} }

	acc := make([]float32, w*h)
	cov := make([]float32, w*h)
	for _, sh := range ic.Shapes {
		subs := flatten(sh.Path, tx)
		if sh.Fill {
			polys := make([]polygon, len(subs))
			for i, s := range subs {
				polys[i] = s.pts
			}
			clear(cov)
			fill(cov, w, h, polys, sh.EvenOdd)
			over(acc, cov)
		}
		if sh.Stroke > 0 {
			clear(cov)
			fill(cov, w, h, stroke(subs, sh.Stroke*k/2, sh.Cap), false)
			over(acc, cov)
		}
	}
	out := make([]byte, w*h)
	for i, a := range acc {
		out[i] = uint8(min(1, a)*255 + 0.5)
	}
	return out
}

// over composites coverage b onto a (union).
func over(a, b []float32) {
	for i := range a {
		a[i] += b[i] * (1 - a[i])
	}
}

type subpath struct {
	pts    polygon
	closed bool
}

// flatten turns a path into polylines, transformed by tx.
func flatten(segs []Seg, tx func(Point) Point) []subpath {
	var out []subpath
	var cur subpath
	var pen, start Point
	flush := func() {
		if len(cur.pts) > 0 {
			out = append(out, cur)
		}
		cur = subpath{}
	}
	for _, s := range segs {
		switch s.Op {
		case MoveTo:
			flush()
			pen = tx(s.P[0])
			start = pen
			cur.pts = polygon{pen}
		case LineTo:
			if len(cur.pts) == 0 {
				cur.pts = polygon{pen}
			}
			pen = tx(s.P[0])
			cur.pts = append(cur.pts, pen)
		case CubeTo:
			if len(cur.pts) == 0 {
				cur.pts = polygon{pen}
			}
			c1, c2, end := tx(s.P[0]), tx(s.P[1]), tx(s.P[2])
			l := c1.sub(pen).len() + c2.sub(c1).len() + end.sub(c2).len()
			n := int(math.Min(64, math.Max(2, math.Ceil(l))))
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				a, b, c := pen.lerp(c1, t), c1.lerp(c2, t), c2.lerp(end, t)
				d, e := a.lerp(b, t), b.lerp(c, t)
				cur.pts = append(cur.pts, d.lerp(e, t))
			}
			pen = end
		case Close:
			if len(cur.pts) > 0 {
				cur.closed = true
				flush()
				pen = start
			}
		}
	}
	flush()
	return out
}

// area is twice the polygon's signed area.
func (p polygon) area() float64 {
	var a float64
	for i := range p {
		q, r := p[i], p[(i+1)%len(p)]
		a += q.X*r.Y - r.X*q.Y
	}
	return a
}

// oriented returns p wound positively, so pieces of a stroke add up
// under the nonzero rule rather than cancelling.
func oriented(p polygon) polygon {
	if p.area() < 0 {
		slices.Reverse(p)
	}
	return p
}

func disc(c Point, r float64) polygon {
	n := int(math.Max(8, math.Ceil(2*math.Pi*r/0.5)))
	p := make(polygon, n)
	for i := range p {
		a := 2 * math.Pi * float64(i) / float64(n)
		p[i] = Point{c.X + r*math.Cos(a), c.Y + r*math.Sin(a)}
	}
	return p
}

// stroke outlines polylines hw (half the width) to either side: a quad
// per segment, a disc at each join (round joins) and the chosen caps.
func stroke(subs []subpath, hw float64, cp Cap) []polygon {
	var out []polygon
	for _, s := range subs {
		pts := s.pts
		if s.closed && len(pts) > 1 && pts[0] != pts[len(pts)-1] {
			pts = append(slices.Clone(pts), pts[0])
		}
		n := len(pts)
		for i := 0; i+1 < n; i++ {
			a, b := pts[i], pts[i+1]
			d := b.sub(a)
			l := d.len()
			if l == 0 {
				continue
			}
			u := d.mul(1 / l)
			if !s.closed && cp == CapSquare {
				if i == 0 {
					a = a.sub(u.mul(hw))
				}
				if i == n-2 {
					b = b.add(u.mul(hw))
				}
			}
			nv := Point{-u.Y * hw, u.X * hw}
			out = append(out, oriented(polygon{a.add(nv), b.add(nv), b.sub(nv), a.sub(nv)}))
		}
		for i, p := range pts {
			end := i == 0 || i == n-1
			if end && !s.closed && cp != CapRound {
				continue
			}
			if i == n-1 && s.closed {
				continue // same as the first
			}
			out = append(out, oriented(disc(p, hw)))
		}
	}
	return out
}

// subRows is how many sample rows each pixel row is split into; coverage
// along a row is exact.
const subRows = 16

type crossing struct {
	x   float64
	dir int
}

// fill adds the polygons' coverage to cov (w×h), by the nonzero or
// even-odd rule.
func fill(cov []float32, w, h int, polys []polygon, evenOdd bool) {
	var xs []crossing
	const weight = 1.0 / subRows
	for py := range h {
		for sr := range subRows {
			y := float64(py) + (float64(sr)+0.5)/subRows
			xs = xs[:0]
			for _, p := range polys {
				for i := range p {
					a, b := p[i], p[(i+1)%len(p)]
					if (a.Y <= y) == (b.Y <= y) {
						continue
					}
					dir := 1
					if b.Y < a.Y {
						dir = -1
					}
					x := a.X + (y-a.Y)/(b.Y-a.Y)*(b.X-a.X)
					if math.IsNaN(x) || math.IsInf(x, 0) {
						continue
					}
					xs = append(xs, crossing{x, dir})
				}
			}
			slices.SortFunc(xs, func(a, b crossing) int {
				switch {
				case a.x < b.x:
					return -1
				case a.x > b.x:
					return 1
				}
				return 0
			})
			wind := 0
			for i := 0; i+1 < len(xs); i++ {
				wind += xs[i].dir
				inside := wind != 0
				if evenOdd {
					inside = wind%2 != 0
				}
				if inside {
					span(cov[py*w:(py+1)*w], xs[i].x, xs[i+1].x, weight)
				}
			}
		}
	}
}

// span adds weight × the covered fraction of each pixel in [x0, x1).
func span(row []float32, x0, x1 float64, weight float32) {
	x0, x1 = math.Max(0, x0), math.Min(float64(len(row)), x1)
	if x1 <= x0 {
		return
	}
	i0, i1 := int(x0), int(x1)
	if i0 == i1 {
		row[i0] += weight * float32(x1-x0)
		return
	}
	row[i0] += weight * float32(float64(i0+1)-x0)
	for i := i0 + 1; i < i1; i++ {
		row[i] += weight
	}
	if i1 < len(row) {
		row[i1] += weight * float32(x1-float64(i1))
	}
}
