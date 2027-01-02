package layout

// 3D scenes: what's in a box with transform-style: preserve-3d is placed
// in the space the box is in, not drawn into the box: each part of it is
// a plane, and the planes are drawn from the back to the front, one that
// cuts through another in two halves.

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// preserves says whether b's children are placed in the space it's in:
// transform-style is preserve-3d, and nothing has it drawn as a group.
func preserves(b *Box) bool {
	s := b.Style
	return s != nil && s.Preserve3D && b.Kind != Inline && b.Kind != Text && b.Replaced == nil &&
		s.OverflowX == "visible" && s.OverflowY == "visible" && s.ClipRect == nil && s.Isolation != "isolate" &&
		!rootsBackdrop(s) && !holdsPaint(s)
}

// inScene says whether b is placed in the space its parent is in: it's
// transformed itself, or has a back or children that may be. (Not in
// vertical text or columns, which move what's in them too.)
func inScene(b *Box) bool {
	s := b.Style
	if s == nil || b.Kind == Inline || b.Kind == Text || len(b.inPieces) > 0 || len(s.Transforms) == 0 && !s.BackfaceHidden && !s.Preserve3D && !willChange(s, "transform") {
		return false
	}
	p := b.Parent
	for p != nil && p.Anonymous && !p.vwrap {
		p = p.Parent
	}
	if p == nil || !preserves(p) || p.cols != nil || p.vwrap {
		return false
	}
	if isAbs(b) {
		if way, _ := turnedIn(b); way != 0 {
			return false
		}
	}
	return len(s.Transforms) > 0 || s.BackfaceHidden || preserves(b) || willChange(s, "transform")
}

// placedOf is transformOf for painting: what's in a scene isn't drawn in
// the box it's in, so it's all of its transform, but for the moves
// (shift) that frame counts already.
func (pt *painter) placedOf(b *Box) (m homog, translate, ok bool) {
	if !inScene(b) || b == pt.pg.Root {
		return transformOf(b)
	}
	m4, ok := space3D(b)
	if !ok {
		return identityH, false, false
	}
	m = flatten(m4)
	if c := pt.cap; c != nil {
		for a := b; a != nil; a = a.Parent {
			if a == c { // (b's as it is in the captured one)
				if in, ok := space3D(c); ok {
					m = flatten(in).inv().mul(m).norm()
				}
				break
			}
		}
	}
	var dx, dy float32
	for a := b; a != nil; a = parentElement(a) {
		if a != pt.cap {
			x, y := shift(a)
			dx, dy = dx+x, dy+y
		}
		if a == pt.cap || !inScene(a) {
			break
		}
	}
	m = homog{1, 0, -float64(dx), 0, 1, -float64(dy), 0, 0, 1}.mul(m).norm()
	still := m.affine()
	for i, v := range identityH {
		still = still && math.Abs(m[i]-v) < 1e-6
	}
	return m, still, true
}

// plane is a part of a scene.
type plane struct {
	b     *Box
	whole bool     // b and all that's in it, or
	draw  []func() // what's of b itself
	n     int      // its place in the drawing order
	m     style.Mat4
	box   [][2]float64 // its box, or what's left of it, in the document
	cut   [][2]float64 // what's drawn of it (nil: all), if it's been cut
	at    [][3]float64 // box, in the scene's space
	mid   [3]float64
	norm  [3]float64
	off   float64 // norm·p is off for p on it
	void  bool    // it's seen from its edge, or not at all
}

// scene paints b, whose children are placed in the space it's in.
func (pt *painter) scene(b *Box) {
	b.settleAll() // (planes are worked out all together)
	if l := pt.t.List; l != nil {
		gray := l.Gray
		l.Gray = true
		defer func() { l.Gray = gray }()
	}
	culls := pt.culls
	pt.culls = false // (extents are worked out box in box)
	defer func() { pt.culls = culls }()
	var ps []*plane
	pt.planes(b, &ps)
	for i, p := range ps {
		p.n = i
		p.place()
	}
	outlines := pt.outlines
	room := 3 * len(ps)
	for _, p := range backToFront(ps, &room) {
		if p.cut != nil {
			pt.cut, pt.cutOf = p.cut, p.b
		}
		if p.whole {
			pt.stacking(p.b)
			pt.cutOf = nil
			continue
		}
		pt.outlines = nil
		end := pt.effects(p.b)
		pt.cutOf = nil
		for _, f := range p.draw {
			f()
		}
		for _, f := range pt.outlines {
			f()
		}
		end()
	}
	pt.outlines = outlines
}

// planes adds b's parts, in the order they'd paint in were they all in
// one plane.
func (pt *painter) planes(b *Box, ps *[]*plane) {
	own := func(f func()) {
		if n := len(*ps); n > 0 && (*ps)[n-1].b == b && !(*ps)[n-1].whole {
			(*ps)[n-1].draw = append((*ps)[n-1].draw, f)
			return
		}
		*ps = append(*ps, &plane{b: b, draw: []func(){f}})
	}
	ls := pt.layersOf(b)
	layer := func(c *Box, whole bool) {
		switch {
		case ls.splits[c] != nil:
			own(func() { pt.layerIn(ls, c) })
		case !whole:
			own(func() { pt.frame(c, func() { pt.atomic(c) }) })
		case !inScene(c):
			own(func() { pt.stacking(c) })
		case preserves(c):
			pt.planes(c, ps)
		default:
			*ps = append(*ps, &plane{b: c, whole: true})
		}
	}
	defer pt.began(&layers{})()
	own(func() { pt.frame(b, func() { pt.own(b) }) })
	for _, c := range ls.neg {
		layer(c, true)
	}
	own(func() {
		pt.frame(b, func() {
			pt.inside(b, func() { pt.flow(b) })
			pt.scrollbar(b)
		})
	})
	for i, c := range ls.mid {
		layer(c, ls.whole[i] || c.Kind == Inline)
	}
	for _, c := range ls.pos {
		layer(c, true)
	}
}

// place works out where the plane is.
func (p *plane) place() {
	m, ok := space3D(p.b)
	if !ok {
		m = style.Identity4
	}
	x, y, w, h := float64(p.b.X), float64(p.b.Y), max(1, float64(p.b.W)), max(1, float64(p.b.H))
	p.m, p.box = m, [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	p.seen()
}

// seen works out where its box is, as it's seen.
func (p *plane) seen() {
	m := p.m
	p.at, p.mid, p.norm = nil, [3]float64{}, [3]float64{}
	for _, c := range p.box {
		d := max(m[12]*c[0]+m[13]*c[1]+m[15], 1e-3) // (behind the eye: at it)
		var at [3]float64
		for r := range 3 {
			at[r] = (m[r*4]*c[0] + m[r*4+1]*c[1] + m[r*4+3]) / d
			p.mid[r] += at[r] / float64(len(p.box))
		}
		p.at = append(p.at, at)
	}
	// Its normal, by Newell: right though a corner's lost.
	for i, a := range p.at {
		b := p.at[(i+1)%len(p.at)]
		p.norm[0] += (a[1] - b[1]) * (a[2] + b[2])
		p.norm[1] += (a[2] - b[2]) * (a[0] + b[0])
		p.norm[2] += (a[0] - b[0]) * (a[1] + b[1])
	}
	l := math.Sqrt(dot3(p.norm, p.norm))
	if p.void = !(l > 1e-9) || math.IsInf(l, 0); p.void {
		return
	}
	for r := range 3 {
		p.norm[r] /= l
	}
	p.off = dot3(p.norm, p.mid)
}

// split cuts p along the plane by goes in: what's of it behind that, and
// what's before; nil if that leaves nothing of one.
func (p *plane) split(by *plane) (behind, before *plane) {
	// How far a point of its is before by, times its w: linear in x and y.
	line := [3]float64{}
	for i, c := range [3]int{0, 1, 3} {
		line[i] = by.norm[0]*p.m[c] + by.norm[1]*p.m[4+c] + by.norm[2]*p.m[8+c] - by.off*p.m[12+c]
	}
	all := p.cut
	if all == nil { // (what's in its box may be drawn past it)
		const far = 4000
		x0, y0, x1, y1 := p.box[0][0]-far, p.box[0][1]-far, p.box[2][0]+far, p.box[2][1]+far
		all = [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	half := func(sign float64) *plane {
		q := *p
		q.box, q.cut = cutAlong(p.box, line, sign), cutAlong(all, line, sign)
		if len(q.box) < 3 || len(q.cut) < 3 {
			return nil
		}
		q.seen()
		q.norm, q.off, q.void = p.norm, p.off, p.void
		return &q
	}
	behind, before = half(-1), half(1)
	if behind == nil || before == nil {
		return nil, nil
	}
	return behind, before
}

// cutAlong is what's of a convex polygon where the line's times sign is
// above 0.
func cutAlong(ps [][2]float64, line [3]float64, sign float64) [][2]float64 {
	side := func(p [2]float64) float64 { return sign * (line[0]*p[0] + line[1]*p[1] + line[2]) }
	var out [][2]float64
	for i, a := range ps {
		b := ps[(i+1)%len(ps)]
		da, db := side(a), side(b)
		if da >= 0 {
			out = append(out, a)
		}
		if da > 0 && db < 0 || da < 0 && db > 0 {
			k := da / (da - db)
			out = append(out, [2]float64{a[0] + (b[0]-a[0])*k, a[1] + (b[1]-a[1])*k})
		}
	}
	return out
}

// inPolygon says whether (x, y) is in a convex polygon.
func inPolygon(ps [][2]float64, x, y float64) bool {
	pos, neg := false, false
	for i, a := range ps {
		b := ps[(i+1)%len(ps)]
		c := (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
		pos, neg = pos || c > 0, neg || c < 0
	}
	return !pos || !neg
}

func dot3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// backToFront orders a scene's planes as they're to be drawn: by a tree
// of them, each splitting the space into what's before it and behind
// (room: how many more there may be, cut up).
func backToFront(ps []*plane, room *int) []*plane {
	if len(ps) < 2 {
		return ps
	}
	at := 0
	for at < len(ps)-1 && ps[at].void {
		at++
	}
	node := ps[at]
	if node.void {
		return ps
	}
	const eps = .05 // (as Chrome's)
	var behind, on, before []*plane
	for i, p := range ps {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, c := range p.at {
			d := dot3(node.norm, c) - node.off
			lo, hi = min(lo, d), max(hi, d)
		}
		mid := dot3(node.norm, p.mid) - node.off
		switch {
		case i == at || lo > -eps && hi < eps:
			on = append(on, p)
		case lo < -eps && hi > eps && *room > 0 && !p.void:
			a, b := p.split(node)
			if a != nil {
				*room--
				behind, before = append(behind, a), append(before, b)
				continue
			}
			fallthrough
		default:
			if mid < 0 {
				behind = append(behind, p)
			} else {
				before = append(before, p)
			}
		}
	}
	if node.norm[2] < 0 { // (its back's to the eye)
		behind, before = before, behind
	}
	out := append(backToFront(behind, room), on...)
	return append(out, backToFront(before, room)...)
}
