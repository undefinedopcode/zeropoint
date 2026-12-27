package icon

import "math"

// Polygons for other rasterisers (the web engine's canvas): a path's
// outline to fill, and a stroke's, in device space.

// FillPolygons is the path transformed by m and flattened: one polygon
// per subpath with at least three points, each implicitly closed.
func FillPolygons(segs []Seg, m Affine) [][]Point {
	subs := flatten(segs, m.Apply)
	out := make([][]Point, 0, len(subs))
	for _, s := range subs {
		if len(s.pts) > 2 {
			out = append(out, s.pts)
		}
	}
	return out
}

// Polylines is the path transformed by m and flattened: its subpaths'
// points, and whether each is closed (its last point joined to its first).
func Polylines(segs []Seg, m Affine) ([][]Point, []bool) {
	subs := flatten(segs, m.Apply)
	pts, closed := make([][]Point, len(subs)), make([]bool, len(subs))
	for i, s := range subs {
		pts[i], closed[i] = s.pts, s.closed
	}
	return pts, closed
}

// StrokePolygons is the outline of the path stroked with st in its own
// units, transformed by m, as polygons to fill by the nonzero rule. The
// stroke is made in the path's space (scaled to device resolution, so
// curves are flattened finely enough) and then transformed, so a
// non-uniform m makes the stroke's width vary as it should.
func StrokePolygons(segs []Seg, m Affine, st StrokeStyle) [][]Point {
	k := m.Scale()
	if st.Width <= 0 || k == 0 {
		return nil
	}
	scale := func(p Point) Point { return Point{p.X * k, p.Y * k} }
	subs := flatten(segs, scale)
	if len(st.Dashes) > 0 {
		subs = dash(subs, st.Dashes, st.DashOffset, k)
	}
	polys := strokeJoined(subs, st.Width*k/2, st)
	back := m.Mul(Affine{1 / k, 0, 0, 1 / k, 0, 0})
	out := make([][]Point, len(polys))
	for i, p := range polys {
		q := make([]Point, len(p))
		for j, pt := range p {
			q[j] = back.Apply(pt)
		}
		out[i] = q
	}
	return out
}

// onEdge is how close to an edge a point is on it.
const onEdge = 1e-6

// Inside says whether a point's in polygons (each closed), by the nonzero
// rule or the even-odd one (on an edge: it is, as in Chrome).
func Inside(polys [][]Point, x, y float64, even bool) bool {
	wind := 0
	for _, p := range polys {
		for i, a := range p {
			b := p[(i+1)%len(p)]
			if min(a.X, b.X)-onEdge <= x && x <= max(a.X, b.X)+onEdge && min(a.Y, b.Y)-onEdge <= y && y <= max(a.Y, b.Y)+onEdge &&
				math.Abs((b.X-a.X)*(y-a.Y)-(b.Y-a.Y)*(x-a.X)) <= onEdge*math.Hypot(b.X-a.X, b.Y-a.Y) {
				return true
			}
			if (a.Y <= y) == (b.Y <= y) {
				continue
			}
			if at := a.X + (y-a.Y)/(b.Y-a.Y)*(b.X-a.X); at > x {
				if a.Y < b.Y {
					wind++
				} else {
					wind--
				}
			}
		}
	}
	if even {
		return wind%2 != 0
	}
	return wind != 0
}
