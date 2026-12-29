package layout

import (
	"fmt"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Outlines: a box's goes round its border box, and an inline box's round
// all its pieces, as one where they meet.

// outlineLater has b's outline round rects (its pieces' border boxes)
// painted after the stacking context it's in, s being b's style as it's
// painted.
func (pt *painter) outlineLater(rects [][4]float32, b *Box, s *style.Style) {
	dx, dy, tx, ty, clip := pt.dx, pt.dy, pt.tx, pt.ty, pt.t.List.Clip()
	pt.outlines = append(pt.outlines, func() {
		odx, ody, otx, oty := pt.dx, pt.dy, pt.tx, pt.ty
		pt.dx, pt.dy, pt.tx, pt.ty = dx, dy, tx, ty
		pt.t.List.ResetClip(clip) // (what b's in clips it still)
		pt.outline(rects, b, s)
		pt.t.List.PopClip()
		pt.dx, pt.dy, pt.tx, pt.ty = odx, ody, otx, oty
	})
}

// placed is a box painted somewhere (one in columns may be in several).
type placed struct {
	b      *Box
	dx, dy float32
}

// inlineOutline has the outline of the inline box f is a piece of
// painted, once, whichever of its pieces are seen.
func (pt *painter) inlineOutline(f *Frag) {
	b, s := f.Box, f.drawn().Style
	at := func(b *Box) placed { return placed{b, pt.dx, pt.dy} }
	if !s.Outlined() || pt.outlined[at(b)] {
		return
	}
	if pt.outlined == nil {
		pt.outlined = map[placed]bool{}
	}
	in := b.Parent
	for in != nil && len(in.Lines) == 0 {
		in = in.Parent
	}
	if in == nil {
		return
	}
	auto := s.Outline.Style == "auto"
	var rects [][4]float32
	pieces := func(in *Box) {
		for _, ln := range in.Lines {
			for i := range ln.Frags {
				g := &ln.Frags[i]
				p := pieceOf(g.Box, b)
				// (and what's in it that's a box of its own)
				if p == nil || g.hidden || g.Kind == FragText || g.Kind == FragBox && g.Box != p && !auto {
					continue
				}
				pt.outlined[at(p)] = true
				x, y, w, h := pt.snap(g.X, g.Y, g.W, g.H)
				rects = append(rects, [4]float32{x, y, w, h})
			}
		}
	}
	if (b.NoStart || b.NoEnd) && in.Anonymous && in.Parent != nil && b.Node != nil {
		// It's split around blocks in it.
		for _, c := range in.Parent.Children {
			switch {
			case c.Anonymous:
				pieces(c)
			case auto && slices.Contains(c.inInline, b.Node) && !isAbs(c):
				rects = pt.within(rects, c)
			}
		}
	} else {
		pieces(in)
	}
	pt.outlined[at(b)] = true
	if auto {
		rects = pt.apartIn(rects, b)
	}
	// (An empty piece is one only if there's nothing else.)
	if some := func(r [4]float32) bool { return r[2] > 0 && r[3] > 0 }; slices.ContainsFunc(rects, some) {
		rects = slices.DeleteFunc(rects, func(r [4]float32) bool { return !some(r) })
	}
	if len(rects) > 0 {
		pt.outlineLater(rects, b, s)
	}
}

// pieceOf is the piece of inline box in (or itself) that b's in or is.
func pieceOf(b, in *Box) *Box {
	for ; b != nil; b = b.Parent {
		if b == in || b.Kind == Inline && b.Node != nil && b.Node == in.Node && b.Anonymous == in.Anonymous {
			return b
		}
		if b.Kind != Inline && len(b.Lines) > 0 {
			break
		}
	}
	return nil
}

// within adds to rects those of b and what's in it that sticks out of
// them: what the browser's own outline goes round.
func (pt *painter) within(rects [][4]float32, b *Box) [][4]float32 {
	s := b.Style
	add := func(x, y, w, h float32) {
		x, y, w, h = pt.snap(x, y, w, h)
		if w <= 0 || h <= 0 || slices.ContainsFunc(rects, func(r [4]float32) bool {
			return x >= r[0] && y >= r[1] && x+w <= r[0]+r[2] && y+h <= r[1]+r[3]
		}) {
			return
		}
		rects = append(rects, [4]float32{x, y, w, h})
	}
	if b.Kind != Inline { // (that's in its lines)
		add(b.X, b.Y, b.W, b.H)
		if b.Replaced != nil || s.OverflowX != "visible" || s.OverflowY != "visible" {
			return rects
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if f := &ln.Frags[i]; !f.hidden && f.Kind != FragBox {
					add(f.X, f.Y, f.W, f.H)
				}
			}
		}
	}
	return pt.apartIn(rects, b)
}

// apartIn is within for b's children, but those placed apart.
func (pt *painter) apartIn(rects [][4]float32, b *Box) [][4]float32 {
	for _, c := range b.Children {
		if len(rects) > 64 {
			break
		}
		if isAbs(c) || viewFixed(c) {
			continue
		}
		m, _, ok := transformOf(c)
		if !ok {
			rects = pt.within(rects, c)
			continue
		}
		if !m.affine() {
			continue
		}
		for _, r := range pt.within(nil, c) { // (what goes round it, moved)
			w, h := float64(r[2]), float64(r[3])
			x, y := m[0]*float64(r[0])+m[1]*float64(r[1])+m[2], m[3]*float64(r[0])+m[4]*float64(r[1])+m[5]
			rects = append(rects, [4]float32{
				float32(x + min(0, m[0]*w) + min(0, m[1]*h)), float32(y + min(0, m[3]*w) + min(0, m[4]*h)),
				float32(math.Abs(m[0]*w) + math.Abs(m[1]*h)), float32(math.Abs(m[3]*w) + math.Abs(m[4]*h))})
		}
	}
	return rects
}

// outline draws b's outline round rects.
func (pt *painter) outline(rects [][4]float32, b *Box, s *style.Style) {
	o := s.Outline
	if !s.Outlined() {
		return
	}
	// How far out its outer edge is.
	auto := o.Style == "auto"
	sd := side{o.Style, o.Width, o.Color}
	off := s.OutlineOffset
	if auto { // (the browser's own look: the width's its own)
		sd.style, sd.w = "solid", 2
		off--
	}
	outer := make([][4]float32, len(rects))
	for i, r := range rects {
		// (It's never less than its two sides.)
		dx, dy := max(off, -float32(int(r[2]/2))), max(off, -float32(int(r[3]/2)))
		outer[i] = [4]float32{r[0] - dx - sd.w, r[1] - dy - sd.w, r[2] + 2*(dx+sd.w), r[3] + 2*(dy+sd.w)}
	}
	near := outer
	if auto { // (those whose rings only just meet stay apart)
		near = make([][4]float32, len(rects))
		for i, r := range outer {
			near[i] = [4]float32{r[0] + 1, r[1] + 1, r[2] - 2, r[3] - 2}
		}
	}
	for _, g := range meeting(near) {
		if len(g) == 1 {
			i := g[0]
			c := grown(cornersOf(b, rects[i][2], rects[i][3]), off+sd.w, auto)
			r := outer[i]
			// (Chrome draws the other styles round the plain box.)
			if rg := ringOf(b, rects[i][2], rects[i][3]); rg != nil && (sd.style == "solid" || sd.style == "double") {
				x, y := rects[i][0], rects[i][1]
				if auto {
					pt.ringOutline(x, y, rg, off+sd.w, off+sd.w+1, style.Color{R: 1, G: 1, B: 1, A: 1})
				}
				if third := float32(math.Ceil(float64(sd.w / 3))); sd.style == "double" && sd.w >= 3 {
					pt.ringOutline(x, y, rg, off, off+third, sd.c)
					pt.ringOutline(x, y, rg, off+sd.w-third, off+sd.w, sd.c)
				} else {
					pt.ringOutline(x, y, rg, off, off+sd.w, sd.c)
				}
				continue
			}
			if ct := contourOf(b, rects[i][2], rects[i][3]); ct != nil {
				ring := func(by float32, s side) {
					pt.contourBorder(rects[i][0], rects[i][1], ct, [4]float32{-by, -by, -by, -by}, [4]side{s, s, s, s})
				}
				if auto {
					ring(off+sd.w+1, side{"solid", 1, style.Color{R: 1, G: 1, B: 1, A: 1}})
				}
				ring(off+sd.w, sd)
				continue
			}
			if auto {
				// (in a light line, to be seen on anything)
				hc := c
				for k := range hc {
					hc[k] = [2]float32{hc[k][0] + 1, hc[k][1] + 1}
				}
				w := side{"solid", 1, style.Color{R: 1, G: 1, B: 1, A: 1}}
				pt.drawBorder(r[0]-1, r[1]-1, r[2]+2, r[3]+2, [4]side{w, w, w, w}, hc)
			}
			pt.drawBorder(r[0], r[1], r[2], r[3], [4]side{sd, sd, sd, sd}, c)
			continue
		}
		rs := make([][4]float32, len(g))
		for k, i := range g {
			rs[k] = outer[i]
		}
		r := bend{out: cornersOf(b, rects[g[0]][2], rects[g[0]][3])[0][0]}
		loops := unionOf(rs)
		if len(loops) == 0 {
			continue
		}
		if auto {
			r = bend{max(r.out, 2) + 1, max(r.out, 2) - 1}
			pt.ring(loops, r, -1, 0, style.Color{R: 1, G: 1, B: 1, A: 1})
			pt.ring(loops, r, 0, 2, sd.c)
			continue
		}
		if by := off + sd.w; r.out > 0 {
			r = bend{max(0, r.out+by), r.out}
		}
		switch w := sd.w; sd.style {
		case "dashed", "dotted":
			for _, l := range loops {
				pt.edges(l, sd)
			}
		case "double":
			th := max(1, round(w/3))
			if w < 3 {
				pt.ring(loops, r, 0, w, sd.c)
				break
			}
			pt.ring(loops, r, 0, th, sd.c)
			pt.ring(loops, r, w-th, w, sd.c)
		case "groove", "ridge", "inset", "outset":
			pt.shaded(loops, r, 0, w/2, sd, true)
			pt.shaded(loops, r, w/2, w, sd, false)
		default:
			pt.ring(loops, r, 0, w, sd.c)
		}
	}
}

// grown are c's corners by more out (auto: rounded a little if they
// aren't).
func grown(c corners, by float32, auto bool) corners {
	var out corners
	for i := range c {
		if c[i] != [2]float32{} {
			out[i] = [2]float32{max(0, c[i][0]+by), max(0, c[i][1]+by)}
		}
		if auto {
			out[i] = [2]float32{max(3, out[i][0]), max(3, out[i][1])}
		}
	}
	return out
}

// meeting groups rects by which touch, along more than a point (by their
// indices, each group in order).
func meeting(rs [][4]float32) [][]int {
	if len(rs) > 64 { // (too many to be worth it)
		out := make([][]int, len(rs))
		for i := range rs {
			out[i] = []int{i}
		}
		return out
	}
	of := make([]int, len(rs))
	for i := range rs {
		of[i] = i
		for j := range i {
			a, b := rs[i], rs[j]
			w := min(a[0]+a[2], b[0]+b[2]) - max(a[0], b[0])
			h := min(a[1]+a[3], b[1]+b[3]) - max(a[1], b[1])
			if w < -eps || h < -eps || w < eps && h < eps {
				continue
			}
			if from, to := of[j], of[i]; from != to {
				for k := range i + 1 {
					if of[k] == from {
						of[k] = to
					}
				}
			}
		}
	}
	var out [][]int
	for i := range rs {
		k := slices.IndexFunc(out, func(g []int) bool { return of[g[0]] == of[i] })
		if k < 0 {
			out = append(out, nil)
			k = len(out) - 1
		}
		out[k] = append(out[k], i)
	}
	return out
}

// unionOf is the outline of all of rects: loops of corners, each with
// what's in it on its right (clockwise; a hole's the other way), whose
// edges are across and down by turns.
func unionOf(rs [][4]float32) [][][2]float32 {
	var xs, ys []float32
	for _, r := range rs {
		xs, ys = append(xs, r[0], r[0]+r[2]), append(ys, r[1], r[1]+r[3])
	}
	tidy := func(v []float32) []float32 {
		slices.Sort(v)
		return slices.CompactFunc(v, func(a, b float32) bool { return abs32(b-a) < eps })
	}
	xs, ys = tidy(xs), tidy(ys)
	at := func(v []float32, x float32) int {
		i, _ := slices.BinarySearch(v, x-eps)
		return i
	}
	nx, ny := len(xs)-1, len(ys)-1
	if nx < 1 || ny < 1 {
		return nil
	}
	in := make([]bool, nx*ny)
	for _, r := range rs {
		for j := at(ys, r[1]); j < at(ys, r[1]+r[3]); j++ {
			for i := at(xs, r[0]); i < at(xs, r[0]+r[2]); i++ {
				in[j*nx+i] = true
			}
		}
	}
	has := func(i, j int) bool { return i >= 0 && j >= 0 && i < nx && j < ny && in[j*nx+i] }
	// The edges from each corner of the grid: right, down, left, up.
	type corner struct{ i, j int }
	from := map[corner]uint8{}
	var starts []corner
	add := func(c corner, d uint8) {
		if from[c] == 0 {
			starts = append(starts, c)
		}
		from[c] |= 1 << d
	}
	for j := range ny {
		for i := range nx {
			if !has(i, j) {
				continue
			}
			if !has(i, j-1) {
				add(corner{i, j}, 0)
			}
			if !has(i+1, j) {
				add(corner{i + 1, j}, 1)
			}
			if !has(i, j+1) {
				add(corner{i + 1, j + 1}, 2)
			}
			if !has(i-1, j) {
				add(corner{i, j + 1}, 3)
			}
		}
	}
	step := [4]corner{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	var out [][][2]float32
	for _, c0 := range starts {
		for d := uint8(0); d < 4; d++ {
			if from[c0]&(1<<d) == 0 {
				continue
			}
			var loop [][2]float32
			c, way := c0, d
			first := d
			for from[c]&(1<<way) != 0 {
				from[c] &^= 1 << way
				c = corner{c.i + step[way].i, c.j + step[way].j}
				// Where two meet at a corner, they stay two.
				next := way
				for _, t := range [3]uint8{(way + 1) % 4, way, (way + 3) % 4} {
					if from[c]&(1<<t) != 0 || c == c0 && t == first {
						next = t
						break
					}
				}
				if next != way {
					loop = append(loop, [2]float32{xs[c.i], ys[c.j]})
				}
				if c == c0 && next == first {
					break
				}
				way = next
			}
			if len(loop) >= 4 {
				out = append(out, loop)
			}
		}
	}
	return out
}

// moved is loop with its edges d further in.
func moved(loop [][2]float32, d float32) [][2]float32 {
	n := len(loop)
	out := make([][2]float32, n)
	for i, p := range loop {
		a, b := loop[(i+n-1)%n], loop[(i+1)%n]
		x1, y1 := way(a, p)
		x2, y2 := way(p, b)
		// (what's in it is on the right of each edge)
		out[i] = [2]float32{p[0] + d*(-y1-y2), p[1] + d*(x1+x2)}
	}
	return out
}

func way(a, b [2]float32) (x, y float32) {
	sign := func(v float32) float32 {
		switch {
		case v > 0:
			return 1
		case v < 0:
			return -1
		}
		return 0
	}
	return sign(b[0] - a[0]), sign(b[1] - a[1])
}

// bend is how round a loop's corners are: those that turn out, and in.
type bend struct{ out, in float32 }

// roundedLoop is loop, d further in, with its corners rounded: r, and as
// much less or more as that makes them.
func roundedLoop(loop [][2]float32, r bend, d float32, k, ox, oy float64) []icon.Seg {
	ps := moved(loop, d)
	n := len(ps)
	at := func(x, y float32) icon.Point { return icon.Point{X: float64(x)*k - ox, Y: float64(y)*k - oy} }
	length := func(i int) float32 {
		a, b := ps[i], ps[(i+1)%n]
		return max(b[0]-a[0], a[0]-b[0], b[1]-a[1], a[1]-b[1])
	}
	const m = 1 - 0.5522847498
	var out []icon.Seg
	for i, p := range ps {
		a, b := ps[(i+n-1)%n], ps[(i+1)%n]
		x1, y1 := way(a, p)
		x2, y2 := way(p, b)
		var rr float32
		if r.out > 0 {
			if x1*y2-y1*x2 > 0 { // a corner out
				rr = max(0, r.out-d)
			} else {
				rr = max(0, r.in+d)
			}
			rr = min(rr, length((i+n-1)%n)/2, length(i)/2)
		}
		op := icon.LineTo
		if i == 0 {
			op = icon.MoveTo
		}
		out = append(out, icon.Seg{Op: op, P: [3]icon.Point{at(p[0]-x1*rr, p[1]-y1*rr)}})
		if rr > 0 {
			out = append(out, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{
				at(p[0]-x1*rr*m, p[1]-y1*rr*m), at(p[0]+x2*rr*m, p[1]+y2*rr*m), at(p[0]+x2*rr, p[1]+y2*rr)}})
		}
	}
	return append(out, icon.Seg{Op: icon.Close})
}

// bounds are what loops go round, and by more each way.
func bounds(loops [][][2]float32, by float32) (x, y, w, h float32) {
	x0, y0, x1, y1 := loops[0][0][0], loops[0][0][1], loops[0][0][0], loops[0][0][1]
	for _, l := range loops {
		for _, p := range l {
			x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
		}
	}
	return x0 - by, y0 - by, x1 - x0 + 2*by, y1 - y0 + 2*by
}

// ring fills between loops a further in and b further in.
func (pt *painter) ring(loops [][][2]float32, r bend, a, b float32, c style.Color) {
	if r.out <= 0 {
		pt.squareRing(loops, a, b, func(int) style.Color { return c })
		return
	}
	x, y, w, h := bounds(loops, max(0, -a))
	pt.cpuShape(x, y, w, h, fmt.Sprintf("ring|%v|%v|%v|%v|%v", shape(loops, x, y), r, a, b, c), func(cv *icon.Canvas, k, ox, oy float64) {
		cv.Fill(ringPath(loops, r, a, b, k, ox, oy), icon.Identity, true, icon.Paint{Color: rgba(c)})
	})
}

func ringPath(loops [][][2]float32, r bend, a, b float32, k, ox, oy float64) []icon.Seg {
	var path []icon.Seg
	for _, l := range loops {
		path = append(path, roundedLoop(l, r, a, k, ox, oy)...)
		path = append(path, roundedLoop(l, r, b, k, ox, oy)...)
	}
	return path
}

// shape is loops from x, y.
func shape(loops [][][2]float32, x, y float32) [][][2]float32 {
	out := make([][][2]float32, len(loops))
	for i, l := range loops {
		out[i] = make([][2]float32, len(l))
		for k, p := range l {
			out[i][k] = [2]float32{p[0] - x, p[1] - y}
		}
	}
	return out
}

// squareRing is ring with square corners, each edge (0 to 3: its top,
// right, bottom or left) in its colour; edges across have the corners.
func (pt *painter) squareRing(loops [][][2]float32, a, b float32, col func(int) style.Color) {
	for _, l := range loops {
		out, in := moved(l, a), moved(l, b)
		n := len(l)
		for i := range l {
			j := (i + 1) % n
			dx, dy := way(l[i], l[j])
			c := col(edgeSide(dx, dy))
			if c.A <= 0 {
				continue
			}
			if dx != 0 {
				x0 := min(out[i][0], out[j][0], in[i][0], in[j][0])
				x1 := max(out[i][0], out[j][0], in[i][0], in[j][0])
				y0, y1 := min(out[i][1], in[i][1]), max(out[i][1], in[i][1])
				pt.p.Rect(x0+pt.dx, y0+pt.dy, x1-x0, y1-y0, zc(c))
				continue
			}
			// (down: between those, however its corners turn)
			lo, hi := i, j
			if dy < 0 {
				lo, hi = j, i
			}
			y0, y1 := max(out[lo][1], in[lo][1]), min(out[hi][1], in[hi][1])
			x0, x1 := min(out[i][0], in[i][0]), max(out[i][0], in[i][0])
			if y1 > y0 {
				pt.p.Rect(x0+pt.dx, y0+pt.dy, x1-x0, y1-y0, zc(c))
			}
		}
	}
}

// edgeSide is which side an edge going that way is.
func edgeSide(dx, dy float32) int {
	switch {
	case dx > 0:
		return 0
	case dy > 0:
		return 1
	case dx < 0:
		return 2
	}
	return 3
}

// shaded is ring for half the width of the styles that look raised or
// sunk: each edge in its shade.
func (pt *painter) shaded(loops [][][2]float32, r bend, a, b float32, sd side, outer bool) {
	x, y, w, h := bounds(loops, 0)
	pt.cpuShape(x, y, w, h, fmt.Sprintf("shaded|%v|%v|%v|%v|%v|%v", shape(loops, x, y), r, a, b, sd, outer), func(cv *icon.Canvas, k, ox, oy float64) {
		cv.PushClip(ringPath(loops, r, a, b, k, ox, oy), icon.Identity, true)
		defer cv.PopClip()
		cv.Fill(ringPath(loops, r, a, b, k, ox, oy), icon.Identity, true, icon.Paint{Color: rgba(sd.c)}) // (between them)
		for _, l := range loops {
			out, in := moved(l, a-1-r.in), moved(l, b+r.out)
			n := len(l)
			for i := range l {
				j := (i + 1) % n
				dx, dy := way(l[i], l[j])
				var path []icon.Seg
				for q, p := range [4][2]float32{out[i], out[j], in[j], in[i]} {
					op := icon.LineTo
					if q == 0 {
						op = icon.MoveTo
					}
					path = append(path, icon.Seg{Op: op, P: [3]icon.Point{{X: float64(p[0])*k - ox, Y: float64(p[1])*k - oy}}})
				}
				path = append(path, icon.Seg{Op: icon.Close})
				c := shade(sd, edgeSide(dx, dy), outer)
				if c != darken(sd.c) { // (its own colour, where a box's side is lighter)
					c = sd.c
				}
				cv.Fill(path, icon.Identity, false, icon.Paint{Color: rgba(c)})
			}
		}
	})
}

// edges draws loop's edges dashed or dotted, each as a box's side is.
func (pt *painter) edges(loop [][2]float32, sd side) {
	n := len(loop)
	in := moved(loop, sd.w)
	for i := range loop {
		j := (i + 1) % n
		x0, x1 := min(loop[i][0], loop[j][0], in[i][0], in[j][0]), max(loop[i][0], loop[j][0], in[i][0], in[j][0])
		y0, y1 := min(loop[i][1], loop[j][1], in[i][1], in[j][1]), max(loop[i][1], loop[j][1], in[i][1], in[j][1])
		dx, dy := way(loop[i], loop[j])
		var s [4]side
		s[edgeSide(dx, dy)] = sd
		pt.drawBorder(x0, y0, x1-x0, y1-y0, s, corners{})
	}
}
