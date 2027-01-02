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
	return b.Style != nil && b.Style.Position == "sticky"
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
		if (b.Kind == Inline || b.Kind == Atomic) && a.Anonymous && a.Kind == Block && !a.vwrap && a.Parent != nil {
			continue // (what holds its lines, among blocks)
		}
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
	if way, _ := turnedIn(b); way != 0 {
		axis = 1 - axis // (as it's seen)
	}
	for sc = Holder(b); sc != nil; sc = Holder(sc) {
		if pg.cutsOff(sc) {
			s := seenStyle(sc)
			o := s.OverflowX
			if axis == 1 {
				o = s.OverflowY
			}
			// (clip beside auto computes as hidden here, but isn't a scroller
			// that way)
			if o != "clip" && o != "visible" && s.OverflowClip&(1<<axis) == 0 {
				return sc, false
			}
		}
		if viewFixed(sc) {
			return nil, true
		}
	}
	return nil, false
}

// sticky is how far b is moved now, if it sticks (or follows an anchor).
func (pt *painter) sticky(b *Box) (dx, dy float32) {
	if b.follow != nil {
		return pt.follow(b)
	}
	if b.Style.Position != "sticky" || pt.pg.Paged != nil {
		return 0, 0
	}
	cb := stickyIn(b)
	if cb == nil {
		return 0, 0
	}
	in := b.Style.Inset
	if b.lr {
		in[0], in[2] = in[2], in[0] // (its flow's been turned over)
	}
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
		at := [4]float32{pt.sx, pt.sy, pt.vw, pt.vh}
		if at[2] == 0 {
			at[2] = pg.W
		}
		if fixed {
			at[0], at[1] = 0, 0 // (in a fixed box, which doesn't scroll)
		}
		at = turnedInto(b, nil, at)
		lo, hi = at[axis], at[axis]+at[2+axis]
	} else {
		x, y, w, h := sc.ContentBox()
		at := turnedInto(b, sc, [4]float32{x, y, w, h})
		var by [2]float32
		by[0], by[1] = pg.scrollOf(sc)
		by[0], by[1] = ofFlow(b, by[0], by[1])
		lo, hi = at[axis]+by[axis], at[axis]+by[axis]+at[2+axis]
	}
	size := max(0, hi-lo)

	// Where it is, and how far it may go: the room its containing block
	// has for its margin box (for its scroller, all that scrolls there).
	bx, by, bw, bh := b.X, b.Y, b.W, b.H
	if b.Kind == Inline {
		r, ok := piecesRound(b)
		if !ok {
			return 0
		}
		bx, by, bw, bh = r[0], r[1], r[2], r[3]
	}
	at, to := bx, bx+bw
	x, y, w, h := cb.ContentBox()
	if cb.vwrap {
		w, h = h, w // (what's in it is there before it's turned)
	}
	c0, c1, m0, m1 := x, x+w, b.M[3], b.M[1]
	if axis == 1 {
		at, to = by, by+bh
		if c0, c1, m0, m1 = y, y+h, b.M[0], b.M[2]; b.Kind == Inline {
			m0, m1 = 0, 0
		}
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
	if cb == sc || cb.vwrap && cb.Parent == sc && sc != nil {
		rx, ry := Reach(sc)
		rx, ry = ofFlow(b, rx, ry)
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

// piecesRound is the rectangle round inline box b's pieces on its lines, where
// it was laid out.
func piecesRound(b *Box) (r [4]float32, ok bool) {
	in := b.Parent
	for in != nil && in.Kind == Inline {
		in = in.Parent
	}
	if in == nil {
		return
	}
	for _, ln := range in.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind != FragBox || f.Box != b {
				continue
			}
			if !ok {
				r, ok = [4]float32{f.X, f.Y, f.X + f.W, f.Y + f.H}, true
				continue
			}
			r = [4]float32{min(r[0], f.X), min(r[1], f.Y), max(r[2], f.X+f.W), max(r[3], f.Y+f.H)}
		}
	}
	r[2], r[3] = r[2]-r[0], r[3]-r[1]
	return r, ok
}

// stuckInline is how far what's in inline box b (nil: none) on the lines
// is moved by it, and the inline boxes it's in, sticking.
func (pt *painter) stuckInline(b *Box) (dx, dy float32) {
	for ; b != nil && b.Kind == Inline; b = b.Parent {
		if isSticky(b) {
			x, y := pt.sticky(b)
			dx, dy = dx+x, dy+y
		}
	}
	return dx, dy
}

// turnedInto is rectangle r, in the flow box from is in (nil: the page's),
// in the flow b, in it, is in: before the turned blocks between are turned.
func turnedInto(b, from *Box, r [4]float32) [4]float32 {
	for a := b.Parent; a != nil && a != from; a = a.Parent {
		if !a.vwrap {
			continue
		}
		r = turnedInto(a, from, r)
		o := a.Style.TransformOriginX.Resolve(0)
		x, y := r[0]-a.X-o, r[1]-a.Y-o
		if a.clockwise() {
			return [4]float32{a.X + o + y, a.Y + o - x - r[2], r[3], r[2]}
		}
		return [4]float32{a.X + o - y - r[3], a.Y + o + x, r[3], r[2]}
	}
	return r
}

// Stuck is how far n's box is moved in the view because it sticks.
func (v *View) Stuck(n *dom.Node) (dx, dy float32) {
	v.on.settled()
	b := v.on.BoxOf(n)
	if b == nil || !isSticky(b) {
		return 0, 0
	}
	return v.pt.sticky(b)
}
