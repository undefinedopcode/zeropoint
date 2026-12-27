package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll snapping, and scrolling an element into view: where a scroll
// container (or the viewport) comes to rest, given its descendants'
// scroll-snap-align and scroll-margin and its own scroll-padding.
// Boxes are where they are with nothing scrolled, so a container's
// offset s shows what's at p (in the page) at p - s.

// port is a scroll container's snapport, in the page as it is unscrolled:
// its padding box (or the viewport) less its scroll-padding.
type port struct{ x, y, w, h float32 }

// rootStyle is the root element's style (the viewport's scroll-snap-type
// and scroll-padding are its), or nil.
func (pg *Page) rootStyle() *style.Style {
	for _, b := range []*Box{pg.Root} {
		if b != nil && b.Node != nil && b.Node.Parent != nil && b.Node.Parent.Type == dom.DocumentNode {
			return b.Style
		}
		if b != nil {
			for _, c := range b.Children {
				if c.Node != nil && c.Node.Parent != nil && c.Node.Parent.Type == dom.DocumentNode {
					return c.Style
				}
			}
		}
	}
	return nil
}

// portOf is container c's snapport (c nil: the viewport's).
func (pg *Page) portOf(c *Box) port {
	var p port
	var s *style.Style
	if c == nil {
		p, s = port{0, 0, pg.W, pg.H}, pg.rootStyle()
	} else {
		p.x, p.y, p.w, p.h = paddingBox(c)
		s = c.Style
	}
	if s == nil {
		return p
	}
	pad := func(i int, of float32) float32 {
		l := s.ScrollPadding[i]
		if l.Kind == style.Auto {
			return 0
		}
		return max(0, l.Resolve(of))
	}
	t, r, b, l := pad(0, p.h), pad(1, p.w), pad(2, p.h), pad(3, p.w)
	return port{p.x + l, p.y + t, max(0, p.w-l-r), max(0, p.h-t-b)}
}

// scroller is the scroll container b scrolls in (nil: the viewport).
func (pg *Page) scroller(b *Box) *Box {
	for c := b.Parent; c != nil; c = c.Parent {
		if c == pg.Root || c.Node == nil {
			continue
		}
		if mx, my := pg.ScrollRange(c); mx != 0 || my > 0 || c.Style.OverflowX != "visible" && c.Style.OverflowY != "visible" &&
			c.Style.OverflowX != "clip" && c.Style.OverflowY != "clip" {
			return c
		}
	}
	return nil
}

// area is a box's scroll snap area: its border box grown by its
// scroll-margin.
func area(b *Box) (x, y, w, h float32) {
	m := b.Style.ScrollMargin
	return b.X - m[3], b.Y - m[0], b.W + m[1] + m[3], b.H + m[0] + m[2]
}

// align is the offset that puts [at, at+size) where mode says in a port
// [p, p+pw) (nearest: the least move from cur that shows it; needed:
// that, or its centre if none of it shows).
func align(at, size, p, pw float32, mode string, cur float32) float32 {
	switch mode {
	case "end":
		return at + size - (p + pw)
	case "center":
		return at + size/2 - (p + pw/2)
	case "needed": // (as scrollIntoViewIfNeeded has it: nearest, but centred if it's out of sight)
		if at >= p+pw+cur || at+size <= p+cur {
			return at + size/2 - (p + pw/2)
		}
		return align(at, size, p, pw, "nearest", cur)
	case "nearest":
		switch {
		case at >= p+cur && at+size <= p+pw+cur:
			return cur // in view already
		case (at < p+cur) == (size <= pw):
			return at - p
		}
		return at + size - (p + pw)
	}
	return at - p
}

// across is an alignment across in container c (nil: the viewport), start
// and end by its direction, as one from the left.
func (pg *Page) across(c *Box, mode string) string {
	if c == nil && !pg.Rtl() || c != nil && !rtl(c) {
		return mode
	}
	switch mode {
	case "start":
		return "end"
	case "end":
		return "start"
	}
	return mode
}

// snapPoint is a place a container may come to rest on one axis.
type snapPoint struct {
	at   float32
	node *dom.Node // whose area it is
	stop bool      // scroll-snap-stop: always
	// covers: the area's larger than the port, which may rest anywhere
	// from lo to hi in it.
	covers bool
	lo, hi float32
}

// pointsFor are the snap positions of n's area [at, at+size) aligned by a
// in a port [p, p+pw).
func pointsFor(n *dom.Node, at, size, p, pw float32, a string, stop bool) []snapPoint {
	if size > pw {
		s, e := at-p, at+size-(p+pw)
		return []snapPoint{{at: align(at, size, p, pw, a, 0), node: n, stop: stop, covers: true, lo: s, hi: e}, {at: s, node: n, stop: stop}, {at: e, node: n, stop: stop}}
	}
	return []snapPoint{{at: align(at, size, p, pw, a, 0), node: n, stop: stop}}
}

// snapPoints are container c's snap positions (c nil: the viewport's), on
// each axis it snaps on.
func (pg *Page) snapPoints(c *Box, t style.SnapType) (xs, ys []snapPoint) {
	sx, sy := t.Snaps()
	p := pg.portOf(c)
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.Node != nil && b.Pseudo == "" && (b.Style.SnapAlign[0] != "" || b.Style.SnapAlign[1] != "") && pg.scroller(b) == c {
			x, y, w, h := area(b)
			if a := b.Style.SnapAlign[1]; sx && a != "" {
				xs = append(xs, pointsFor(b.Node, x, w, p.x, p.w, pg.across(c, a), b.Style.SnapStop)...)
			}
			if a := b.Style.SnapAlign[0]; sy && a != "" {
				ys = append(ys, pointsFor(b.Node, y, h, p.y, p.h, a, b.Style.SnapStop)...)
			}
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if f := &ln.Frags[i]; f.Kind == FragAtomic {
					walk(f.Box)
				}
			}
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
	if c == nil {
		walk(pg.Root)
	} else {
		for _, k := range c.Children {
			walk(k)
		}
	}
	return xs, ys
}

// choose is where to rest on an axis, from from on the way to to (in
// its range, to most): the snap position nearest to, past from the way it moved if
// directional (as a wheel or a key moves it), unless one that must stop
// it is on the way. Proximity snapping snaps only near one (within a
// third of the port).
func choose(pts []snapPoint, from, to, most, near float32, directional, mandatory bool) (float32, bool) {
	if len(pts) == 0 {
		return to, false
	}
	for _, p := range pts {
		if p.covers && to >= p.lo-0.5 && to <= p.hi+0.5 {
			return to, true // (an area larger than the port that covers it where it is)
		}
	}
	dir := float32(0)
	if directional {
		dir = to - from
	}
	best, found := to, false
	pick := func(onWay bool) {
		for _, p := range pts {
			at := Within(p.at, most)
			if onWay && dir != 0 && ((at-from)*dir <= 0 || abs(at-from) < 0.5) {
				continue // (not past where it was, the way it went)
			}
			if !found || abs(at-to) < abs(best-to) {
				best, found = at, true
			}
		}
	}
	pick(true)
	if !found {
		pick(false)
	}
	if directional && dir != 0 {
		// A stop on the way stops it.
		for _, p := range pts {
			at := Within(p.at, most)
			if p.stop && (at-from)*dir > 0 && (best-at)*dir > 0 {
				best = at
			}
		}
	}
	if !mandatory && abs(best-to) > near {
		return to, false
	}
	return best, true
}

// SnapType is how the scroll container of element n's box (nil: the
// viewport) snaps: its scroll-snap-type, or none.
func (pg *Page) SnapType(n *dom.Node) style.SnapType {
	if n == nil {
		if s := pg.rootStyle(); s != nil {
			return s.SnapType
		}
		return style.SnapType{}
	}
	if b := pg.BoxOf(n); b != nil {
		return b.Style.SnapType
	}
	return style.SnapType{}
}

// SnapScroll snaps element n's scroll container, scrolled from from to
// where it is now (directional: by a wheel or a key, to the next snap
// position that way); it reports whether that moved it.
func (pg *Page) SnapScroll(n *dom.Node, from [2]float32, directional bool) bool {
	c := pg.BoxOf(n)
	if c == nil || c.Style.SnapType.Axis == "" {
		return false
	}
	t := c.Style.SnapType
	mx, my := pg.ScrollRange(c)
	x, y := pg.scrollOf(c)
	xs, ys := pg.snapPoints(c, t)
	p := pg.portOf(c)
	nx, okx := choose(xs, from[0], x, mx, p.w/3, directional, t.Mandatory)
	ny, oky := choose(ys, from[1], y, my, p.h/3, directional, t.Mandatory)
	if !okx && !oky || nx == x && ny == y {
		return false
	}
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	pg.Scroll[n] = [2]float32{nx, ny}
	return true
}

// SnapViewport is where the viewport rests, scrolled down from from to
// to (most: as far as it goes), if it snaps.
func (pg *Page) SnapViewport(from, to, most float32, directional bool) (float32, bool) {
	s := pg.rootStyle()
	if s == nil || s.SnapType.Axis == "" {
		return to, false
	}
	_, ys := pg.snapPoints(nil, s.SnapType)
	return choose(ys, from, to, most, pg.portOf(nil).h/3, directional, s.SnapType.Mandatory)
}

// IntoView scrolls the scroll containers round element n's box to show
// it (block and inline: start, end, center or nearest, as
// scrollIntoView takes them), with its scroll-margin and their
// scroll-padding, and gives where the viewport, scrolled to scrollY now,
// should be scrolled to.
func (pg *Page) IntoView(n *dom.Node, block, inline string, scrollY float32) (float32, bool) {
	b := pg.BoxOf(n)
	if b == nil {
		return 0, false
	}
	for a := b; a != nil && a != pg.Root; a = a.Parent {
		if a.Style != nil && a.Style.Position == "sticky" {
			return scrollY, true // (in what's stuck where it shows, as browsers leave it)
		}
	}
	x, y, w, h := area(b)
	if b.Kind == Inline {
		// (its lines' extent)
		r, ok := pg.RectOf(n)
		if !ok {
			return 0, false
		}
		m := b.Style.ScrollMargin
		x, y, w, h = r[0]-m[3], r[1]-m[0], r[2]+m[1]+m[3], r[3]+m[0]+m[2]
	}
	for c := b.Parent; c != nil; c = c.Parent {
		if c == pg.Root || c.Node == nil {
			continue
		}
		mx, my := pg.ScrollRange(c)
		if mx == 0 && my <= 0 {
			continue
		}
		p := pg.portOf(c)
		cx, cy := pg.scrollOf(c)
		nx, ny := cx, cy
		if mx != 0 {
			nx = Within(align(x, w, p.x, p.w, pg.across(c, inline), cx), mx)
		}
		if my > 0 {
			ny = max(0, min(align(y, h, p.y, p.h, block, cy), my))
		}
		if pg.Scroll == nil {
			pg.Scroll = map[*dom.Node][2]float32{}
		}
		pg.Scroll[c.Node] = [2]float32{nx, ny}
		x, y = x-nx, y-ny // where it shows, in what's round c
	}
	p := pg.portOf(nil)
	return max(0, min(align(y, h, p.y, p.h, block, scrollY), pg.Height-pg.H)), true
}
