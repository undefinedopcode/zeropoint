package layout

import (
	"math"
	"sort"
)

// kidSpans is where a box's many children are, down it, so that painting
// comes to those that may be in view without asking of each.
type kidSpans struct {
	// down[i] is the furthest down that any of the children up to i goes,
	// up[i] the furthest up that any from i on does: from the box's top.
	down, up []float32
	ctls     []int // those with controls in them (inkBox.ctl)
	split    bool  // some were split out of inline boxes (splitRuns)
}

// manyKids is how many children are worth a kidSpans.
var manyKids = 32

// plain says that there's nothing in s's box split out of inline boxes.
func (s *kidSpans) plain() bool { return s != nil && !s.split }

// spansOf is b's kidSpans, or nil if it has none: few children, or ones
// that aren't painted in their order.
func (b *Box) spansOf(pg *Page) *kidSpans {
	if b.kidsAt != nil || len(b.Children) < manyKids || isFlex(b) || isGrid(b) {
		return b.kidsAt
	}
	n := len(b.Children)
	at := make([]float32, 2*n)
	s := &kidSpans{down: at[:n], up: at[n:]}
	inf := float32(math.Inf(1))
	for i, c := range b.Children {
		y0, y1 := inf, -inf
		switch c.Kind {
		case Block:
			y0, y1 = c.Y-b.Y, c.Y+c.H-b.Y
			e := pg.inkOf(c)
			if e.ctl {
				s.ctls = append(s.ctls, i)
			}
			if e.all {
				y0, y1 = -inf, inf
			} else if e.any {
				y0, y1 = min(y0, e.y0-b.Y), max(y1, e.y1-b.Y)
			}
			s.split = s.split || len(c.inInline) > 0
		case Inline:
			y0, y1 = -inf, inf
			s.split = true
		}
		s.up[i], s.down[i] = y0, y1
	}
	for i := 1; i < n; i++ {
		s.down[i] = max(s.down[i], s.down[i-1])
	}
	for i := n - 2; i >= 0; i-- {
		s.up[i] = min(s.up[i], s.up[i+1])
	}
	b.kidsAt = s
	return s
}

// nearKids is eachBlock, perhaps without some children that aren't near
// (near).
func (pt *painter) nearKids(b *Box, f func(*Box)) {
	y0, y1, ok := pt.viewDown()
	if !ok || skips(b) {
		eachBlock(b, f)
		return
	}
	s := b.spansOf(pt.pg)
	if s == nil {
		eachBlock(b, f)
		return
	}
	const by = 1 // (rounding)
	y0, y1 = y0-b.Y-by, y1-b.Y+by
	n := len(b.Children)
	lo := sort.Search(n, func(i int) bool { return s.down[i] >= y0 })
	hi := sort.Search(n, func(i int) bool { return s.up[i] > y1 })
	one := func(c *Box) {
		if c.Kind == Block {
			f(c)
		} else if c.Kind == Inline {
			eachBlock(c, f)
		}
	}
	ctls := s.ctls
	if pt.hit != nil {
		ctls = nil
	}
	for ; len(ctls) > 0 && ctls[0] < lo; ctls = ctls[1:] {
		one(b.Children[ctls[0]])
	}
	for i := lo; i < hi; i++ {
		one(b.Children[i])
	}
	for _, i := range ctls {
		if i >= max(lo, hi) {
			one(b.Children[i])
		}
	}
}

// viewDown is what visible goes by, down the document; false if that's
// everything.
func (pt *painter) viewDown() (y0, y1 float32, ok bool) {
	switch {
	case !pt.culls || pt.hit != nil && pt.hit.all:
		return 0, 0, false
	case pt.hit != nil:
		y0, y1 = pt.hit.y-pt.hit.near, pt.hit.y+pt.hit.near
	case pt.cull != nil:
		y0, y1 = pt.cull[1], pt.cull[3]
	default:
		y0, y1 = -1, pt.vh+1
	}
	return y0 - pt.dy, y1 - pt.dy, true
}
