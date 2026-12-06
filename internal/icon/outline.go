package icon

import (
	"math"
	"slices"
)

// outline outlines polylines hw (half the width) to either side as st
// asks, as polygons to fill by the nonzero rule: each subpath one outline
// (two for a closed one), its left side forward and its right side back,
// with the join on the outside of each corner and the corner's point on
// the inside. Filled, that's the union of a quad per segment and its
// joins (strokeJoined's polygons), with an edge or two a segment rather
// than a polygon each.
//
// (Each segment's quad, the wedges of its joins and its caps are closed
// chains turning the same way; the outline is their sum, the edges they
// share inside cancelling, so its winding is positive exactly where one
// of them covers.)
func outline(subs []subpath, hw float64, st StrokeStyle) []polygon {
	limit := st.MiterLimit
	if limit <= 0 {
		limit = 4
	}
	var out, discs []polygon
	for _, s := range subs {
		pts := dedupe(s.pts)
		if s.closed && len(pts) > 1 && pts[0].sub(pts[len(pts)-1]).len() <= 1e-9 {
			pts = pts[:len(pts)-1]
		}
		if len(pts) < 2 {
			for _, d := range strokeJoined([]subpath{{pts: pts}}, hw, st) { // a dot, or nothing
				out = append(out, sameWay(d))
			}
			continue
		}
		closed := s.closed // (two points: there and back, joins at both, no caps)
		n := len(pts)
		segs := n - 1
		if closed {
			segs = n
		}
		dir := make([]Point, segs) // unit directions
		for i := range segs {
			d := pts[(i+1)%n].sub(pts[i])
			dir[i] = d.mul(1 / d.len())
		}
		left := func(d Point) Point { return Point{-d.Y * hw, d.X * hw} }
		// join adds what goes on a side (1: left, going forward; -1: right,
		// going back) at corner p, between segment i and the next, j: a
		// join if it's the outside, the corner's point if it's the inside.
		join := func(poly polygon, p Point, i, j int, side float64) polygon {
			d0, d1 := dir[i], dir[j]
			cross := d0.X*d1.Y - d0.Y*d1.X
			if math.Abs(cross) < 1e-9 {
				if st.Join == JoinRound && side > 0 && d0.X*d1.X+d0.Y*d1.Y < 0 {
					discs = append(discs, sameWay(disc(p, hw))) // turning back: no outside
				}
				return poly
			}
			if st.Join == JoinRound && side > 0 && sharpShort(pts[i], p, pts[(j+1)%n], d0, d1, hw) {
				discs = append(discs, sameWay(disc(p, hw))) // (once a corner: the forward side's)
			}
			if (cross < 0) != (side > 0) {
				return append(poly, p) // the inside
			}
			n0, n1 := left(d0).mul(side), left(d1).mul(side)
			if side < 0 {
				n0, n1 = n1, n0 // (going back: from j's side to i's)
			}
			switch st.Join {
			case JoinRound:
				return arc(poly, p, n0, n1, hw, Point{})
			case JoinMiter:
				cosT := d0.X*d1.X + d0.Y*d1.Y
				if ratio := 1 / math.Sqrt(math.Max(1e-12, (1+cosT)/2)); ratio <= limit {
					if mv := n0.add(n1); mv.len() > 0 {
						return append(poly, p.add(mv.mul(hw*ratio/mv.len())))
					}
				}
			}
			return poly // a bevel: straight across
		}
		if closed {
			l := make(polygon, 0, 2*n+8)
			for i := range n {
				a, b := pts[i], pts[(i+1)%n]
				l = append(l, a.add(left(dir[i])), b.add(left(dir[i])))
				l = join(l, b, i, (i+1)%n, 1)
			}
			r := make(polygon, 0, 2*n+8)
			for i := n - 1; i >= 0; i-- {
				a, b := pts[i], pts[(i+1)%n]
				r = append(r, b.sub(left(dir[i])), a.sub(left(dir[i])))
				r = join(r, a, (i-1+n)%n, i, -1)
			}
			out = append(out, l, r)
			continue
		}
		start, end := pts[0], pts[n-1]
		if st.Cap == CapRound {
			// (A whole disc at an end by a short segment: as at joins.)
			if pts[1].sub(start).len() < 2*hw {
				discs = append(discs, sameWay(disc(start, hw)))
			}
			if end.sub(pts[n-2]).len() < 2*hw {
				discs = append(discs, sameWay(disc(end, hw)))
			}
		}
		if st.Cap == CapSquare {
			start, end = start.sub(dir[0].mul(hw)), end.add(dir[segs-1].mul(hw))
		}
		at := func(i int) Point { // the segment's start, its end (with caps)
			if i == 0 {
				return start
			}
			if i == n-1 {
				return end
			}
			return pts[i]
		}
		o := make(polygon, 0, 4*n+16)
		for i := range segs {
			nv := left(dir[i])
			o = append(o, at(i).add(nv), at(i+1).add(nv))
			if i+1 < segs {
				o = join(o, pts[i+1], i, i+1, 1)
			}
		}
		if st.Cap == CapRound {
			nv := left(dir[segs-1])
			o = arc(o, end, nv, nv.mul(-1), hw, dir[segs-1])
		}
		for i := segs - 1; i >= 0; i-- {
			nv := left(dir[i])
			o = append(o, at(i+1).sub(nv), at(i).sub(nv))
			if i > 0 {
				o = join(o, pts[i], i-1, i, -1)
			}
		}
		if st.Cap == CapRound {
			nv := left(dir[0])
			o = arc(o, start, nv.mul(-1), nv, hw, dir[0].mul(-1))
		}
		out = append(out, o)
	}
	return append(out, discs...)
}

// sameWay turns a convex polygon the way outlines' segments do (their
// left side forward, right side back), to add to their winding, not
// cancel it.
func sameWay(p polygon) polygon {
	if (p.area() < 0) != (polygon{{0, 1}, {1, 1}, {1, -1}, {0, -1}}.area() < 0) {
		slices.Reverse(p)
	}
	return p
}

// sharpShort says whether a round join at p (from a, on to b, directions
// d0 and d1) needs its whole disc: a disc reaches in past the inside of a
// corner beyond the segments' quads if one is shorter than the width and
// it turns enough to matter (a curve's many short segments turn little).
func sharpShort(a, p, b, d0, d1 Point, hw float64) bool {
	if p.sub(a).len() >= 2*hw && b.sub(p).len() >= 2*hw {
		return false
	}
	return d0.X*d1.X+d0.Y*d1.Y < math.Cos(0.3)
}

// arc adds the points of a circle about c of radius r strictly between
// offsets from and to: the short way round, or the way through offset
// via if it's not zero (a cap's half circle), at disc's spacing.
func arc(poly polygon, c, from, to Point, r float64, via Point) polygon {
	a0 := math.Atan2(from.Y, from.X)
	sweep := math.Remainder(math.Atan2(to.Y, to.X)-a0, 2*math.Pi) // (-π, π]
	if via != (Point{}) {
		v := math.Remainder(math.Atan2(via.Y, via.X)-a0, 2*math.Pi)
		if v*sweep < 0 || math.Abs(v) > math.Abs(sweep) {
			sweep -= math.Copysign(2*math.Pi, sweep)
		}
	}
	steps := int(math.Max(8, math.Ceil(2*math.Pi*r/0.5)))
	step := 2 * math.Pi / float64(steps)
	for t := step; t < math.Abs(sweep)-1e-9; t += step {
		a := a0 + math.Copysign(t, sweep)
		poly = append(poly, Point{c.X + r*math.Cos(a), c.Y + r*math.Sin(a)})
	}
	return poly
}
