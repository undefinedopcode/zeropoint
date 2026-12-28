package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Sticky positioning: a stuck box is laid out in flow, and moved when
// it's painted (or asked where it is) as far as it takes to keep it in its
// scroller's view by its insets, and no further than its containing block.

// isSticky says whether b sticks.
func isSticky(b *Box) bool {
	return b.Kind != Inline && b.Style != nil && b.Style.Position == "sticky"
}

// stickyIn is the box b is kept in: the block it's in, and for a part of a
// table, the table.
func stickyIn(b *Box) *Box {
	part := false
	switch dk(b) {
	case style.DisplayTableCell, style.DisplayTableRow, style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
		part = true
	}
	for a := b.Parent; a != nil; a = a.Parent {
		if a.Kind != Inline && (!part || isTable(a)) {
			return a
		}
	}
	return nil
}

// rtlIn says whether the block (or table) b is in goes right to left.
func rtlIn(b *Box) bool {
	in := stickyIn(b)
	return in != nil && rtl(in)
}

// stickyScroller is what b sticks to the view of across (axis 0) or down,
// and whether it's the viewport, with b in a box fixed in it.
func (pg *Page) stickyScroller(b *Box, axis int) (sc *Box, fixed bool) {
	for sc = Holder(b); sc != nil; sc = Holder(sc) {
		if pg.cutsOff(sc) {
			o := sc.Style.OverflowX
			if axis == 1 {
				o = sc.Style.OverflowY
			}
			// (clip beside auto computes as hidden here, but isn't a scroller
			// that way)
			if o != "clip" && o != "visible" && sc.Style.OverflowClip&(1<<axis) == 0 {
				return sc, false
			}
		}
		if viewFixed(sc) {
			return nil, true
		}
	}
	return nil, false
}

// sticky is how far b is moved now, if it sticks.
func (pt *painter) sticky(b *Box) (dx, dy float32) {
	if b.Kind == Inline || b.Style.Position != "sticky" || pt.pg.Paged != nil {
		return 0, 0
	}
	cb := stickyIn(b)
	if cb == nil {
		return 0, 0
	}
	in := b.Style.Inset
	if !in[1].IsAuto() || !in[3].IsAuto() {
		dx = pt.stuck(b, cb, 0, in[3], in[1])
	}
	if !in[0].IsAuto() || !in[2].IsAuto() {
		dy = pt.stuck(b, cb, 1, in[0], in[2])
	}
	return dx, dy
}

// stuck is how far b, kept in cb, is moved across or down to stay in view
// by its insets near (left or top) and far.
func (pt *painter) stuck(b, cb *Box, axis int, near, far style.Length) float32 {
	pg := pt.pg
	// lo and hi are what's in view of its scroller's content, in the
	// document's (unscrolled) coordinates.
	var lo, hi float32
	sc, fixed := pg.stickyScroller(b, axis)
	if sc == nil {
		view, at := pt.vw, pt.sx
		if view == 0 {
			view = pg.W
		}
		if axis == 1 {
			view, at = pt.vh, pt.sy
		}
		if fixed {
			at = 0 // (in a fixed box, which doesn't scroll)
		}
		lo, hi = at, at+view
	} else {
		x, y, w, h := paddingBox(sc)
		ox, oy := pg.scrollOf(sc)
		if axis == 0 {
			lo, hi = x+ox+sc.P[3], x+ox+w-sc.P[1]
		} else {
			lo, hi = y+oy+sc.P[0], y+oy+h-sc.P[2]
		}
	}
	size := max(0, hi-lo)

	// Where it is, and how far it may go: the room its containing block
	// has for its margin box (for its scroller, all that scrolls there).
	at, to := b.X, b.X+b.W
	x, y, w, h := cb.ContentBox()
	c0, c1, m0, m1 := x, x+w, b.M[3], b.M[1]
	if axis == 1 {
		at, to = b.Y, b.Y+b.H
		c0, c1, m0, m1 = y, y+h, b.M[0], b.M[2]
	}
	if axis == 0 {
		// (what's left over, right to left, isn't a margin, nor what auto
		// ones take)
		if l := b.Style.Margin[3]; l.IsAuto() {
			m0 = 0
		} else {
			m0 = l.Resolve(w)
		}
		if b.Style.Margin[1].IsAuto() {
			m1 = 0
		}
	}
	if cb == sc {
		rx, ry := Reach(cb)
		if axis == 1 && ry < 0 {
			c0 += ry
		} else if axis == 1 {
			c1 += ry
		} else if rx < 0 {
			c0 += rx
		} else {
			c1 += rx
		}
	}
	c0, c1 = c0+m0, c1-m1

	// What it's in may be stuck too, and moved.
	for a, out := b.Parent, false; a != nil && a != sc; a = Holder(a) {
		out = out || a == cb
		if !isSticky(a) {
			continue
		}
		d, e := pt.sticky(a)
		if axis == 1 {
			d = e
		}
		at, to = at+d, to+d
		if out {
			c0, c1 = c0+d, c1+d
		}
	}

	n, f := float32(0), float32(0)
	hasN, hasF := !near.IsAuto(), !far.IsAuto()
	if hasN {
		n = near.Resolve(size)
	}
	if hasF {
		f = far.Resolve(size)
	}
	if hasN && hasF {
		// Too big for both: the start edge's wins.
		if over := n + f + (to - at) - size; over > 0 {
			if axis == 0 && cb.Style.Direction == "rtl" {
				n -= over
			} else {
				f -= over
			}
		}
	}
	d := float32(0)
	if hasF {
		if want := hi - f - to; want < 0 {
			d = max(want, min(0, c0-at))
		}
	}
	if hasN {
		if want := lo + n - (at + d); want > 0 {
			d += min(want, max(0, c1-(to+d)))
		}
	}
	return d
}

// Stuck is how far n's box is moved in the view because it sticks.
func (v *View) Stuck(n *dom.Node) (dx, dy float32) {
	b := v.on.BoxOf(n)
	if b == nil || !isSticky(b) {
		return 0, 0
	}
	return v.pt.sticky(b)
}
