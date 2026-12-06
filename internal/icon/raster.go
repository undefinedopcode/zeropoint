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
			fill(cov, w, h, outline(subs, sh.Stroke*k/2, StrokeStyle{Join: JoinRound, Cap: sh.Cap}), false)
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
	return flattenNear(segs, tx, nil)
}

// flattenNear is flatten, but for the area near (x0, y0, x1, y1), if
// not nil: where the path stays beyond one of its sides, it's made a line
// from point to point, curves not followed and points between passed
// over. Filled, that's the same within it: the line and the path it's in
// place of make loops all beyond the side, which wind round no point in
// it. Stroked, too, if near reaches past it as far as the stroke can
// (its joins there are beyond it), and it isn't dashed (dashes are
// measured along the path).
func flattenNear(segs []Seg, tx func(Point) Point, near *[4]float64) []subpath {
	side := func(p Point) uint8 { // the sides of near p's beyond
		if near == nil {
			return 0
		}
		var b uint8
		if p.X < near[0] {
			b |= 1
		}
		if p.Y < near[1] {
			b |= 2
		}
		if p.X > near[2] {
			b |= 4
		}
		if p.Y > near[3] {
			b |= 8
		}
		return b
	}
	var out []subpath
	var cur subpath
	var pen, start Point
	// add adds a point (in place of the last, if it and the one before
	// and this are all beyond a side).
	add := func(p Point) {
		if n := len(cur.pts); near != nil && n >= 2 && side(cur.pts[n-2])&side(cur.pts[n-1])&side(p) != 0 {
			cur.pts[n-1] = p
			return
		}
		cur.pts = append(cur.pts, p)
	}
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
			add(pen)
		case CubeTo:
			if len(cur.pts) == 0 {
				cur.pts = polygon{pen}
			}
			c1, c2, end := tx(s.P[0]), tx(s.P[1]), tx(s.P[2])
			if side(pen)&side(c1)&side(c2)&side(end) != 0 {
				add(end) // (all of it beyond a side)
				pen = end
				continue
			}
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

// An edge of a polygon being filled.
type edge struct {
	a, b   Point
	lo, hi float64 // its ys: it crosses a sample y with lo <= y < hi
	dir    int
	x      float64 // where it crosses this sample row (+Inf: nowhere)
	none   bool    // it doesn't (a NaN or infinite x)
}

// cross sets where e crosses sample row y.
func (e *edge) cross(y float64) {
	a, b := e.a, e.b
	e.x = a.X + (y-a.Y)/(b.Y-a.Y)*(b.X-a.X)
	if e.none = math.IsNaN(e.x) || math.IsInf(e.x, 0); e.none {
		e.x = math.Inf(1)
	}
}

// fill adds the polygons' coverage to cov (w×h), by the nonzero or
// even-odd rule.
//
// Each sample row's crossings are those of the edges spanning it: edges
// sorted by their tops, an active list of those begun and not yet ended
// (a stroked chart line is thousands of polygons, most rows crossing a
// few of them), kept in order of where they cross: from one sample row to
// the next that hardly changes, so sorting them again is about a pass.)
func fill(cov []float32, w, h int, polys []polygon, evenOdd bool) {
	fillIn(cov, w, h, polys, evenOdd, rect{0, 0, w, h})
}

// rect is a part of a canvas, [x0, x1) × [y0, y1).
type rect struct{ x0, y0, x1, y1 int }

// fillIn is fill in win only: the rows and columns of cov outside it
// aren't touched.
func fillIn(cov []float32, w, h int, polys []polygon, evenOdd bool, win rect) {
	total := 0
	for _, p := range polys {
		total += len(p)
	}
	// Rows are sample rows, r = py*subRows + sr; firstRow(y) is the
	// first at or below y.
	rows := h * subRows
	sampleY := func(r int) float64 { return float64(r/subRows) + (float64(r%subRows)+0.5)/subRows }
	firstRow := func(y float64) int {
		if !(y < float64(h)) {
			return rows
		}
		r := max(0, int(math.Ceil(max(y, -1)*subRows-0.5)))
		for r < rows && sampleY(r) < y {
			r++
		}
		for r > 0 && sampleY(r-1) >= y {
			r--
		}
		return r
	}
	// Edges all left of the window count only as winding (leftWind, by
	// row: its changes, then summed), and those all right of it only as
	// there being something more on the row (rightN); those reaching into
	// it are crossed.
	var leftWind, rightN []int32
	edges := make([]edge, 0, min(total, 1024)) // (in a window, few may be)
	for _, p := range polys {
		for i := range p {
			a, b := p[i], p[(i+1)%len(p)]
			if a.Y == b.Y || math.IsNaN(a.Y) || math.IsNaN(b.Y) {
				continue // never crosses one (or never with a number for x)
			}
			e := edge{a: a, b: b, lo: a.Y, hi: b.Y, dir: 1}
			if b.Y < a.Y {
				e.lo, e.hi, e.dir = b.Y, a.Y, -1
			}
			if e.hi <= float64(win.y0) || e.lo >= float64(win.y1) {
				continue
			}
			// (Where an end's infinite, a crossing's x can be NaN, not
			// crossed: those stay, to be passed over.)
			finite := !math.IsInf(a.X, 0) && !math.IsInf(b.X, 0) && !math.IsInf(a.Y, 0) && !math.IsInf(b.Y, 0)
			left := finite && max(a.X, b.X) < float64(win.x0)-1e-6
			right := finite && min(a.X, b.X) > float64(win.x1)+1e-6
			if left || right {
				r0, r1 := firstRow(e.lo), firstRow(e.hi)
				if r0 >= r1 {
					continue
				}
				if leftWind == nil {
					leftWind, rightN = make([]int32, rows+1), make([]int32, rows+1)
				}
				if left {
					leftWind[r0] += int32(e.dir)
					leftWind[r1] -= int32(e.dir)
				} else {
					rightN[r0]++
					rightN[r1]--
				}
				continue
			}
			edges = append(edges, e)
		}
	}
	if len(edges) == 0 && leftWind == nil {
		return
	}
	for r := 1; r < len(leftWind); r++ {
		leftWind[r] += leftWind[r-1]
		rightN[r] += rightN[r-1]
	}
	// Each edge in the bucket of the first sample row it crosses (a
	// counting sort).
	first := make([]int32, len(edges))
	starts := make([]int32, rows+2)
	for i := range edges {
		e := &edges[i]
		r := firstRow(e.lo)
		if r < rows && e.hi <= sampleY(r) {
			r = rows // crosses none
		}
		first[i] = int32(r)
		starts[r+1]++
	}
	for r := 1; r < len(starts); r++ {
		starts[r] += starts[r-1]
	}
	order := make([]int32, len(edges))
	at := slices.Clone(starts[:rows+1])
	for i, r := range first {
		order[at[r]] = int32(i)
		at[r]++
	}
	var xs []crossing
	var active, merged []int32
	const weight = 1.0 / subRows
	// A pixel row's spans' whole pixels go in diff (+weight where a run of
	// them starts, -weight where it ends), added up once the row's sample
	// rows are done: a span's a few additions, however long.
	diff := make([]float32, w+1)
	lo, hi := w, 0          // diff's used part
	flush := func(py int) { // diff into pixel row py
		if lo < hi {
			row, run := cov[py*w:(py+1)*w], float32(0)
			for x := lo; x < hi; x++ {
				run += diff[x]
				row[x] += run
			}
			clear(diff[lo : hi+1])
			lo, hi = w, 0
		}
	}
	last := win.y0
	defer func() { flush(last) }() // (the last row's, if not done)
	for py := win.y0; py < win.y1; py++ {
		if py > win.y0 {
			flush(py - 1)
		}
		last = py
		if py > win.y0 && len(active) == 0 && starts[py*subRows] == starts[rows] && leftWind == nil {
			break // none to come
		}
		for sr := range subRows {
			r := py*subRows + sr
			y := float64(py) + (float64(sr)+0.5)/subRows
			// Those going on, where they cross now (still about in order),
			k := 0
			for _, i := range active {
				e := &edges[i]
				if e.hi <= y {
					continue // ended
				}
				active[k] = i
				k++
				e.cross(y)
			}
			active = active[:k]
			for i := 1; i < len(active); i++ { // (insertion: nearly in order)
				j, v := i, active[i]
				for x := edges[v].x; j > 0 && edges[active[j-1]].x > x; j-- {
					active[j] = active[j-1]
				}
				active[j] = v
			}
			// and those beginning, sorted, merged in.
			add := order[starts[r]:starts[r+1]]
			if r == win.y0*subRows {
				// The window's first: those begun above it too, if not ended.
				add = order[:starts[r+1]]
				k := 0
				for _, i := range add {
					if edges[i].hi > y {
						add[k] = i
						k++
					}
				}
				add = add[:k]
			}
			if len(add) > 0 {
				for _, i := range add {
					edges[i].cross(y)
				}
				slices.SortFunc(add, func(i, j int32) int {
					if xi, xj := edges[i].x, edges[j].x; xi < xj {
						return -1
					} else if xi > xj {
						return 1
					}
					return 0
				})
				merged = merged[:0]
				a := 0
				for _, i := range add {
					for a < len(active) && edges[active[a]].x <= edges[i].x {
						merged = append(merged, active[a])
						a++
					}
					merged = append(merged, i)
				}
				merged = append(merged, active[a:]...)
				active, merged = merged, active
			}
			xs = xs[:0]
			for _, i := range active {
				if e := &edges[i]; !e.none {
					xs = append(xs, crossing{e.x, e.dir})
				}
			}
			// Spans between crossings (from the window's left edge, wound as
			// the edges left of it have it; to its right, if there's more).
			wind, more := 0, false
			if leftWind != nil {
				wind, more = int(leftWind[r]), rightN[r] > 0
			}
			if len(xs) == 0 && wind == 0 {
				continue
			}
			from := float64(win.x0)
			for i := 0; i <= len(xs); i++ {
				to := float64(win.x1)
				if i < len(xs) {
					to = xs[i].x
				} else if !more {
					break
				}
				inside := wind != 0
				if evenOdd {
					inside = wind%2 != 0
				}
				if inside {
					x0, x1 := max(from, float64(win.x0)), min(to, float64(win.x1))
					if a, b := span(cov[py*w:(py+1)*w], diff, x0, x1, weight); a < b {
						lo, hi = min(lo, a), max(hi, b)
					}
				}
				if i < len(xs) {
					wind += xs[i].dir
					from = to
				}
			}
		}
	}
}

// span adds weight × the covered fraction of each pixel in [x0, x1): its
// part-covered end pixels' to row, its whole ones' to diff (from, to:
// diff[a] += weight, diff[b] -= weight, a < b if any).
func span(row, diff []float32, x0, x1 float64, weight float32) (a, b int) {
	x0, x1 = math.Max(0, x0), math.Min(float64(len(row)), x1)
	if x1 <= x0 {
		return 0, 0
	}
	i0, i1 := int(x0), int(x1)
	if i0 == i1 {
		row[i0] += weight * float32(x1-x0)
		return 0, 0
	}
	row[i0] += weight * float32(float64(i0+1)-x0)
	if i1 < len(row) {
		row[i1] += weight * float32(x1-float64(i1))
	}
	if i0+1 < i1 {
		diff[i0+1] += weight
		diff[i1] -= weight
		return i0 + 1, i1
	}
	return 0, 0
}
