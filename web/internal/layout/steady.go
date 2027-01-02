package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll anchoring: what's read in a scroll container stays where it is as
// what's before it grows or shrinks. Before the page is laid out again, the
// engine asks which box in view is to stay (Steady); after, how far it has
// moved (SteadyAt), and scrolls by that.

// Steady is the element or text in scroll container c (nil: the viewport),
// scrolled to at, that's to stay where it shows: the first in view, and the
// innermost if it's only partly so; or first, if it's in view. nil: there's
// none.
func (pg *Page) Steady(c *dom.Node, at [2]float32, first *dom.Node) *dom.Node {
	pg.settled()
	if pg.Root == nil {
		return nil
	}
	s := steadier{pg: pg, v: pg.document()}
	if c != nil {
		if s.c = pg.BoxOf(c); s.c == nil {
			return nil
		}
	}
	p := pg.portOf(s.c)
	var to where
	if s.c != nil {
		to = s.v.pt.where(s.c, false, s.c.Y)
	}
	r := to.rect(p.x+at[0], p.y+at[1], p.w, p.h)
	s.see = extents{r[0], r[1], r[0] + r[2], r[1] + r[3]}
	for a := s.c; a != nil && !s.turned; a = a.Parent {
		s.turned = turnsIn(a)
	}
	if first != nil && s.first(first) {
		return s.found
	}
	b := pg.Root
	if s.c != nil {
		b = s.c
	}
	s.walk(b, s.turned)
	return s.found
}

// SteadyAt is where element or text n starts, down the lines' way, in
// scroll container c (nil: the viewport), scrolled or not: only how far it
// moves means something.
func (pg *Page) SteadyAt(c, n *dom.Node) (at float32, ok bool) {
	pg.settled()
	v := pg.document()
	r, ok := v.bounds(n)
	if !ok {
		return 0, false
	}
	var o [4]float32
	if c != nil {
		if o, ok = v.Rect(c); !ok {
			return 0, false
		}
	} else if pg.RightOrigin() {
		o = [4]float32{0, 0, pg.Width, pg.Height}
	}
	switch pg.LinesRun(c) {
	case "right":
		return r[0] + r[2] - o[0] - o[2], true
	case "left":
		return r[0] - o[0], true
	}
	return r[1] - o[1], true
}

// LinesRun says which side of scroll container c (nil: the viewport) its
// lines start at: top, or left or right if they're vertical.
func (pg *Page) LinesRun(c *dom.Node) string {
	b := pg.Root
	if c != nil {
		b = pg.BoxOf(c)
	}
	if b == nil || b.Style == nil {
		return "top"
	}
	switch flowOf(b) {
	case "vertical-rl", "sideways-rl":
		return "right"
	case "vertical-lr", "sideways-lr":
		return "left"
	}
	return "top"
}

// bounds is the box round all of element or text n.
func (v *View) bounds(n *dom.Node) (r [4]float32, ok bool) {
	if n.Type == dom.ElementNode {
		return v.Rect(n)
	}
	var a extents
	for _, p := range v.on.piecesOf(n) {
		q := v.at(&p)
		if k := (extents{q[0], q[1], q[0] + q[2], q[1] + q[3]}); !ok {
			a, ok = k, true
		} else {
			a = a.with(k)
		}
	}
	return [4]float32{a.l, a.t, a.r - a.l, a.b - a.t}, ok
}

// steadier looks for the box that stays.
type steadier struct {
	pg     *Page
	c      *Box
	v      *View
	see    extents // what's in view of what c holds, in the document
	turned bool    // c's in what's moved or turned
	found  *dom.Node
}

// How it goes on from a box.
type steadyStep uint8

const (
	steadyOn   steadyStep = iota // with what's in it, and what's after
	steadyPast                   // with what's after
	steadyIn                     // with what's in it, and no more
	steadyDone                   // it's found
)

// turnsIn says whether what's in b shows elsewhere than it's laid out.
func turnsIn(b *Box) bool {
	if b.vwrap || b.cols != nil {
		return true
	}
	_, _, ok := transformOf(b)
	return ok
}

// noSteady says whether element n, with all in it, isn't to be stayed at.
func noSteady(n *dom.Node) bool {
	c := style.Of(n)
	return c != nil && c.SaidValue("overflow-anchor") == "none"
}

// stays says whether b doesn't scroll as what's in c does.
func (s *steadier) stays(b *Box) bool {
	if b.Style == nil || b.Kind == Text {
		return false
	}
	if b.Style.Position == "sticky" || b.Kind != Inline && isAbs(b) && (topmost(b) || viewFixed(b) || s.pg.ScrollParent(b) != s.c) {
		return true
	}
	return false
}

func (s *steadier) examine(b *Box, turned bool) steadyStep {
	if b == s.c {
		return steadyOn
	}
	n := b.Node
	if n != nil && (!n.Connected() || n.Type == dom.ElementNode && noSteady(n)) {
		return steadyPast
	}
	if s.stays(b) {
		return steadyPast
	}
	if b.Anonymous || b.Pseudo != "" || n == nil || b.Kind == Inline {
		return steadyOn
	}
	var a extents
	switch {
	case b.Kind == Text:
		r, ok := s.v.bounds(n)
		if !ok {
			return steadyPast
		}
		a = extents{r[0], r[1], r[0] + r[2], r[1] + r[3]}
	default:
		a = extents{b.X, b.Y, b.X + b.W, b.Y + b.H}
		if x, y, _ := Clips(b); !x && !y && b.Replaced == nil {
			a = a.with(new(overflow).whole(b)) // (what sticks out of it's in view too)
		}
		if turned || turnsIn(b) {
			r := s.v.pt.where(b, false, b.Y).rect(a.l, a.t, a.r-a.l, a.b-a.t)
			a = extents{r[0], r[1], r[0] + r[2], r[1] + r[3]}
		}
	}
	if a.r <= a.l || a.b <= a.t || a.r <= s.see.l || a.l >= s.see.r || a.b <= s.see.t || a.t >= s.see.b {
		if b.Kind != Text && (b.abs || b.sig == 0) {
			return steadyOn // (what's placed further out may be)
		}
		return steadyPast
	}
	s.found = n
	if a.l >= s.see.l && a.r <= s.see.r && a.t >= s.see.t && a.b <= s.see.b {
		return steadyDone
	}
	return steadyIn
}

func (s *steadier) walk(b *Box, turned bool) steadyStep {
	st := s.examine(b, turned)
	if st == steadyPast || st == steadyDone {
		return st
	}
	if b != s.c && b != s.pg.Root && b.Node != nil && scrolls(b) {
		if o := b.Style; o.OverflowX != "hidden" || o.OverflowY != "hidden" || s.pg.Scroll[b.scrollNode()] != [2]float32{} {
			return st // (what's in it, it keeps itself)
		}
		if turned = turned || turnsIn(b); !turned {
			// (what it cuts off isn't in view)
			see := s.see
			defer func() { s.see = see }()
			x, y, w, h := paddingBox(b)
			s.see = extents{max(see.l, x), max(see.t, y), min(see.r, x+w), min(see.b, y+h)}
		}
	}
	turned = turned || turnsIn(b)
	for _, k := range b.Children {
		if r := s.walk(k, turned); r == steadyIn || r == steadyDone {
			return r
		}
	}
	return st
}

// first says whether n, or what it's in, can be what stays before all else
// (what's typed in): it's in c, and in view.
func (s *steadier) first(n *dom.Node) bool {
	b := s.pg.BoxOf(n)
	for b != nil && (b.Kind == Inline || b.Anonymous || b.Node == nil) {
		b = b.Parent
	}
	if b == nil || b == s.pg.Root || s.pg.ScrollParent(b) != s.c {
		return false
	}
	for a := b; a != nil && a != s.c; a = Holder(a) {
		if s.stays(a) {
			return false
		}
	}
	for m := n; m != nil; m = dom.FlatParent(m) {
		if m.Type == dom.ElementNode && noSteady(m) {
			return false
		}
	}
	if st := s.examine(b, true); st == steadyIn || st == steadyDone {
		return true
	}
	s.found = nil
	return false
}

// Scrolls says whether element n is a scroll container.
func (pg *Page) Scrolls(n *dom.Node) bool {
	b := pg.BoxOf(n)
	if b == nil || b.Kind == Inline || b.Replaced != nil {
		return false
	}
	for _, o := range []string{seenStyle(b).OverflowX, seenStyle(b).OverflowY} {
		if o == "auto" || o == "scroll" || o == "hidden" {
			return true
		}
	}
	return false
}
