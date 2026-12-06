package icon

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
