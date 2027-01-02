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
		if d := legendLead(c); d > 0 { // (it's under a fieldset's legend)
			p.y, p.h = p.y+d, max(0, p.h-d)
		}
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

// scroller is the scroll container b scrolls in (nil: the viewport), and
// whether it's scrolled at all (what's fixed isn't).
func (pg *Page) scroller(b *Box) (*Box, bool) {
	for ; b != nil && !viewFixed(b); b = Holder(b) {
		c := Holder(b)
		if c == nil || c == pg.Root {
			return nil, true
		}
		if _, _, scrolls := Clips(c); scrolls && !noScroller(c) && pg.cutsOff(c) {
			return c, true
		}
	}
	return nil, false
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
		case at >= p+cur && at+size <= p+pw+cur, at <= p+cur && at+size >= p+pw+cur:
			return cur // in view already, or all that's in view
		case (at < p+cur) == (size <= pw):
			return at - p
		}
		return at + size - (p + pw)
	}
	return at - p
}

// Aim is where in what it scrolls in something's to be shown: start, end,
// center or nearest, down and across (as scrollIntoView takes them).
// Nearest: only in the nearest scroll container.
type Aim struct {
	Block, Inline string
	Nearest       bool
	Here          bool      // nor what the page is in
	Upto          *dom.Node // what's outside this scroll container stays where it is (nil: nothing does)
}

// physical is the aim across and down for an element styled s: block and
// inline go by its writing mode and direction.
func (a Aim) physical(s *style.Style) (x, y string) {
	over := func(m string) string {
		switch m {
		case "start":
			return "end"
		case "end":
			return "start"
		}
		return m
	}
	x, y = a.Inline, a.Block
	if s == nil {
		return x, y
	}
	wm, rtl := s.WritingMode, s.Direction == "rtl"
	if turn(wm) == 0 {
		if rtl {
			x = over(x)
		}
		return x, y
	}
	x, y = a.Block, a.Inline
	if wm == "vertical-rl" || wm == "sideways-rl" {
		x = over(x)
	}
	if rtl != (wm == "sideways-lr") {
		y = over(y)
	}
	return x, y
}

// IntoView scrolls the scroll containers round element n's box to show
// it, with its scroll-margin and their scroll-padding, and gives where
// the viewport, scrolled to at now, should be scrolled to, and the area
// shown, in the document.
func (pg *Page) IntoView(n *dom.Node, aim Aim, at [2]float32) (to [2]float32, shown [4]float32, ok bool) {
	pg.settled()
	b := pg.BoxOf(n)
	if b == nil {
		return at, shown, false
	}
	m := b.Style.ScrollMargin
	if b.vorig != nil {
		m = b.vorig.ScrollMargin
	}
	return pg.areaIntoView(b, Holder(b), n, aim, at, func(v *View) ([4]float32, bool) {
		r, ok := v.Rect(n)
		return [4]float32{r[0] - m[3], r[1] - m[0], r[2] + m[1] + m[3], r[3] + m[0] + m[2]}, ok
	})
}

// TextIntoView is IntoView for the first line of text n's from a to b.
func (pg *Page) TextIntoView(n *dom.Node, a, b int, aim Aim, at [2]float32) (to [2]float32, shown [4]float32, ok bool) {
	pg.settled()
	for _, t := range pg.piecesOf(n) {
		if f := t.f; f != nil && int32(b) > f.Src[0] && int32(a) < f.SrcEnd {
			return pg.areaIntoView(t.b, t.b, n.Parent, aim, at, func(v *View) (r [4]float32, ok bool) {
				if rs := v.Text(n, a, b); len(rs) > 0 {
					return rs[0], true
				}
				return r, false
			})
		}
	}
	return at, shown, false
}

// InnerIntoView is IntoView for r in element n's content box (what a
// frame, or an <svg>, shows).
func (pg *Page) InnerIntoView(n *dom.Node, r [4]float32, aim Aim, at [2]float32) (to [2]float32, shown [4]float32, ok bool) {
	pg.settled()
	b := pg.BoxOf(n)
	if b == nil {
		return at, shown, false
	}
	return pg.areaIntoView(b, Holder(b), n, aim, at, func(v *View) ([4]float32, bool) {
		x, y, _, _ := b.ContentBox()
		return v.pt.where(b, true, b.Y).rect(x+r[0], y+r[1], r[2], r[3]), true
	})
}

// areaIntoView scrolls c, and what it's in, to show the area rect gives,
// which is of element n, in box b.
func (pg *Page) areaIntoView(b, c *Box, n *dom.Node, aim Aim, at [2]float32, rect func(*View) ([4]float32, bool)) (to [2]float32, shown [4]float32, ok bool) {
	v := pg.View(pg, at[0], at[1], pg.H)
	r, ok := rect(v)
	if !ok {
		return at, shown, false
	}
	inDoc := func() [4]float32 { return [4]float32{r[0] + at[0], r[1] + at[1], r[2], r[3]} }
	for a := b; a != nil && a != pg.Root; a = a.Parent {
		if a.Style != nil && a.Style.Position == "sticky" {
			return at, inDoc(), true // (in what's stuck where it shows, as browsers leave it)
		}
	}
	var s *style.Style
	if e := style.Of(n); e != nil {
		s = e.Style
	}
	ax, ay := aim.physical(s)
	fixed := viewFixed(b)
	for ; c != nil && c != pg.Root; c = Holder(c) {
		if c.Style != nil && c.Kind != Inline && !noScroller(c) {
			if _, _, scrolls := Clips(c); scrolls && pg.cutsOff(c) {
				p := pg.portOf(c)
				o := v.pt.where(c, false, c.Y).rect(p.x, p.y, p.w, p.h)
				dx, dy := align(r[0], r[2], o[0], o[2], ax, 0), align(r[1], r[3], o[1], o[3], ay, 0)
				cx, cy := pg.scrollOf(c)
				put := [2]float32{cx + dx, cy + dy}
				if s := pg.SnapOf(c.scrollNode()); s != nil {
					put, _ = s.To(put, put, false, [2]bool{true, true})
				}
				pg.ScrollPut(c.scrollNode(), put, true)
				r, _ = rect(v)
				if aim.Nearest || aim.Upto != nil && aim.Upto == c.Node {
					return at, inDoc(), true
				}
			}
		}
		fixed = fixed || viewFixed(c)
	}
	d := inDoc()
	if fixed {
		return at, d, true // (scrolling the page doesn't move it)
	}
	p := pg.portOf(nil)
	to = [2]float32{
		align(d[0], d[2], p.x, p.w, ax, at[0]), // (kept in the page by who scrolls it)
		max(0, min(align(d[1], d[3], p.y, p.h, ay, at[1]), pg.Height-pg.H)),
	}
	if s := pg.SnapOf(nil); s != nil {
		to, _ = s.To(to, to, false, [2]bool{true, true})
	}
	return to, d, true
}
