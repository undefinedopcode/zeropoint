package layout

// 3D scenes: what's in a box with transform-style: preserve-3d is placed
// in the space the box is in, not drawn into the box: each part of it is
// a plane, and the planes are drawn from the back to the front. (Two that
// cut through each other aren't cut up: the one whose middle is further
// goes first.)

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
	if s == nil || b.Kind == Inline || b.Kind == Text || len(b.inPieces) > 0 || len(s.Transforms) == 0 && !s.BackfaceHidden && !s.Preserve3D {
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
	return len(s.Transforms) > 0 || s.BackfaceHidden || preserves(b)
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
	at    [4][3]float64
	mid   [3]float64
	norm  [3]float64
	off   float64 // norm·p is off for p on it
	void  bool    // it's seen from its edge, or not at all
}

// scene paints b, whose children are placed in the space it's in.
func (pt *painter) scene(b *Box) {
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
	for _, p := range backToFront(ps) {
		if p.whole {
			pt.stacking(p.b)
			continue
		}
		pt.outlines = nil
		end := pt.effects(p.b)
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
	layer := func(c *Box, whole bool) {
		switch {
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
	ls := pt.layersOf(b)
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

// place works out where the plane is, as it's seen.
func (p *plane) place() {
	m, ok := space3D(p.b)
	if !ok {
		m = style.Identity4
	}
	x, y, w, h := float64(p.b.X), float64(p.b.Y), max(1, float64(p.b.W)), max(1, float64(p.b.H))
	for i, c := range [4][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}} {
		d := max(m[12]*c[0]+m[13]*c[1]+m[15], 1e-3) // (behind the eye: at it)
		for r := range 3 {
			p.at[i][r] = (m[r*4]*c[0] + m[r*4+1]*c[1] + m[r*4+3]) / d
			p.mid[r] += p.at[i][r] / 4
		}
	}
	// Its normal, by Newell: right though a corner's lost.
	for i := range 4 {
		a, b := p.at[i], p.at[(i+1)%4]
		p.norm[0] += (a[1] - b[1]) * (a[2] + b[2])
		p.norm[1] += (a[2] - b[2]) * (a[0] + b[0])
		p.norm[2] += (a[0] - b[0]) * (a[1] + b[1])
	}
	l := math.Sqrt(dot3(p.norm, p.norm))
	if p.void = l < 1e-9 || math.IsNaN(l) || math.IsInf(l, 0); p.void {
		return
	}
	for r := range 3 {
		p.norm[r] /= l
	}
	p.off = dot3(p.norm, p.mid)
}

func dot3(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// backToFront orders a scene's planes as they're to be drawn: by a tree
// of them, each splitting the space into what's before it and behind.
func backToFront(ps []*plane) []*plane {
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
		case mid < 0:
			behind = append(behind, p)
		default:
			before = append(before, p)
		}
	}
	if node.norm[2] < 0 { // (its back's to the eye)
		behind, before = before, behind
	}
	out := append(backToFront(behind), on...)
	return append(out, backToFront(before)...)
}
