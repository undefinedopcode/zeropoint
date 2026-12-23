package layout

import "github.com/undefinedopcode/zeropoint/web/internal/dom"

// Scroll containers: boxes with overflow other than visible show what's
// in them scrolled by an offset the engine keeps (by element, so it
// survives relayout), within the range their content gives.

// An offset, and how far a box scrolls, is from where its content
// starts: across, right to left's go left from there, below 0, as pages
// see them.

// Within is offset v kept in its range: from 0 to most, or most to 0.
func Within(v, most float32) float32 {
	return max(min(0, most), min(v, max(0, most)))
}

// scrollOf is a box's scroll offset, kept in its range.
func (pg *Page) scrollOf(b *Box) (x, y float32) {
	if pg.Scroll == nil || b.Node == nil {
		return 0, 0
	}
	o, ok := pg.Scroll[b.Node]
	if !ok || o == [2]float32{} {
		return 0, 0
	}
	mx, my := pg.ScrollRange(b)
	// (What's hidden isn't scrolled by the user, but is by scripts.)
	hx, hy := o[0] != Within(o[0], mx) && b.Style.OverflowX == "hidden", o[1] > my && b.Style.OverflowY == "hidden"
	if (hx || hy) && b.Kind != Inline && b.Replaced == nil {
		r, ok := pg.reaches[b]
		if !ok {
			r[0], r[1] = Reach(b)
			if pg.reaches == nil {
				pg.reaches = map[*Box][2]float32{}
			}
			pg.reaches[b] = r
		}
		if hx {
			mx = r[0]
		}
		if hy {
			my = r[1]
		}
	}
	return Within(o[0], mx), Within(o[1], my)
}

// ScrollRange is how far a box's content can scroll across and down: how
// far it reaches past the padding box (0 if it doesn't scroll; across
// below 0 if that's to the left).
func (pg *Page) ScrollRange(b *Box) (x, y float32) {
	if r, ok := pg.ranges[b]; ok {
		return r[0], r[1]
	}
	s := b.Style
	if b.Kind == Inline || b.Replaced != nil || s.OverflowX == "visible" && s.OverflowY == "visible" {
		return 0, 0
	}
	x, y = Reach(b)
	if s.OverflowX == "hidden" || s.OverflowX == "clip" || s.OverflowX == "visible" {
		x = 0 // scrolled only by script (and clip: not at all)
	}
	if s.OverflowY == "hidden" || s.OverflowY == "clip" || s.OverflowY == "visible" {
		y = 0
	}
	if pg.ranges == nil {
		pg.ranges = map[*Box][2]float32{}
	}
	pg.ranges[b] = [2]float32{x, y}
	return x, y
}

// Reach is how far a box's content reaches past its padding box, across
// (below 0: to the left, for one whose content starts at the right) and
// down, whatever its overflow. (Of a box in a turned flow, in that flow's
// own directions.)
func Reach(b *Box) (x, y float32) {
	if orthogonal(b) {
		// Its content is turned: how far it reaches down is along its
		// lines, and across, how far they go on (to the right for
		// vertical-lr, else to the left).
		wr := b.Children[0]
		top, right, bottom, _ := reach(b, wr)
		if b.Style.WritingMode == "vertical-lr" {
			return top, right
		}
		return -bottom, right
	}
	_, right, bottom, left := reach(b, b)
	if rtl(b) {
		return -left, bottom
	}
	return right, bottom
}

// Extent is the size of what's in b, scrolled to or not, and Client that
// of its padding box: scrollWidth and scrollHeight, clientWidth and
// clientHeight.
func Extent(b *Box) (w, h float32) {
	w, h = Client(b)
	if orthogonal(b) {
		top, right, bottom, _ := reach(b, b.Children[0])
		if b.Style.WritingMode == "vertical-lr" {
			return w + top, h + right
		}
		return w + bottom, h + right
	}
	top, right, bottom, left := reach(b, b)
	if rtl(b) {
		right = left
	}
	switch in, lr := turnedIn(b); {
	case in == 0:
		return w + right, h + bottom
	case lr:
		return w + top, h + right
	}
	return w + bottom, h + right
}

// rtl says whether b's content starts at the right.
func rtl(b *Box) bool { return b.Style != nil && b.Style.Direction == "rtl" }

func Client(b *Box) (w, h float32) {
	w, h = max(0, b.W-b.B[1]-b.B[3]), max(0, b.H-b.B[0]-b.B[2])
	if in, _ := turnedIn(b); in != 0 {
		return h, w
	}
	return w, h
}

// ContentSize is the size of b's content box, as it's seen.
func ContentSize(b *Box) (w, h float32) {
	w = max(0, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3])
	h = max(0, b.H-b.B[0]-b.B[2]-b.P[0]-b.P[2])
	if in, _ := turnedIn(b); in != 0 {
		return h, w
	}
	return w, h
}

// Borders are b's border widths as they're seen: top, right, bottom,
// left.
func Borders(b *Box) [4]float32 {
	switch in, _ := turnedIn(b); in {
	case 1:
		return [4]float32{b.B[3], b.B[0], b.B[1], b.B[2]}
	case -1:
		return [4]float32{b.B[1], b.B[2], b.B[3], b.B[0]}
	}
	return b.B
}

// turnedIn says how the flow b is in is turned (turn: 0, it isn't), and
// whether it was turned over, for vertical-lr.
func turnedIn(b *Box) (way int, lr bool) {
	abs := isAbs(b)
	for q := b.Parent; q != nil; q = q.Parent {
		if q.vwrap {
			if q.Parent == nil || q.Parent.Style == nil {
				return 1, false
			}
			wm := q.Parent.Style.WritingMode
			return turn(wm), wm == "vertical-lr" && !abs
		}
		abs = abs || isAbs(q)
	}
	return 0, false
}

// reach is how far what's in from (b, or its turned block) reaches past
// each side of b's padding box, in from's own directions: top, right,
// bottom, left.
func reach(b, from *Box) (top, right, bottom, left float32) {
	x0, y0, w, h := paddingBox(b)
	pad := b.P
	if from != b {
		// The turned block is b's content box, its lines b's height long.
		// What's past the end of that has the padding after it.
		x0, y0, w, h = from.X, from.Y, from.H, from.W
		pad = [4]float32{}
	}
	x1, y1 := x0+w, y0+h
	l, t, r, bt := x0, y0, x1, y1
	take := func(tt, rr, bb, ll float32) {
		t, r, bt, l = min(t, tt-pad[0]), max(r, rr+pad[1]), max(bt, bb+pad[2]), min(l, ll-pad[3])
	}
	var walk func(x *Box, top bool)
	walk = func(x *Box, top bool) {
		if !top {
			take(x.Y-x.M[0], x.X+x.W+x.M[1], x.Y+x.H+x.M[2], x.X-max(0, x.M[3])) // (sticking out on the left: a margin below 0)
			cs := x.Style
			if cs.OverflowX != "visible" || cs.OverflowY != "visible" || x.cols != nil {
				return
			}
		}
		for _, ln := range x.Lines {
			take(ln.Y, r-pad[1], ln.Y+ln.H, l+pad[3])
			for i := range ln.Frags {
				f := &ln.Frags[i]
				l, r = min(l, f.X-pad[3]), max(r, f.X+f.W+pad[1])
				if f.Kind == FragAtomic {
					walk(f.Box, false)
				}
			}
		}
		for _, c := range x.Children {
			switch {
			case c.Kind == Block && !viewFixed(c):
				walk(c, false)
			case c.Kind == Inline:
				for _, k := range c.Children {
					if k.Kind == Block && !viewFixed(k) {
						walk(k, false)
					}
				}
			}
		}
	}
	walk(from, true)
	return y0 - t, r - x1, bt - y1, x0 - l
}

// ScrollBy scrolls the innermost scroll container round box b that can
// move by (dx, dy), and reports whether one did (if not, the page
// scrolls).
func (pg *Page) ScrollBy(b *Box, dx, dy float32) bool {
	n := pg.ScrollFor(b, dx, dy)
	if n == nil {
		return false
	}
	at := pg.ScrollAt(n)
	pg.ScrollPut(n, [2]float32{at[0] + dx, at[1] + dy})
	return true
}

// ScrollFor is the element whose box a scroll by (dx, dy) over box b is
// for: the innermost round it that can go that way, or that's at its end
// but keeps it (overscroll-behavior). nil: the page.
func (pg *Page) ScrollFor(b *Box, dx, dy float32) *dom.Node {
	for ; b != nil; b = b.Parent {
		if b.Node == nil || b == pg.Root {
			continue
		}
		mx, my := pg.ScrollRange(b)
		if mx == 0 && my <= 0 {
			continue
		}
		x, y := pg.scrollOf(b)
		if Within(x+dx, mx) != x || Within(y+dy, my) != y ||
			dy != 0 && my > 0 && b.Style.Contains(1) || dx != 0 && mx != 0 && b.Style.Contains(0) {
			return b.Node
		}
	}
	return nil
}

// ScrollAt is how far element n's box is scrolled, across and down.
func (pg *Page) ScrollAt(n *dom.Node) [2]float32 {
	b := pg.BoxOf(n)
	if b == nil {
		return [2]float32{}
	}
	x, y := pg.scrollOf(b)
	return [2]float32{x, y}
}

// ScrollIn is offset o kept to how far the user can scroll element n's
// box.
func (pg *Page) ScrollIn(n *dom.Node, o [2]float32) [2]float32 {
	b := pg.BoxOf(n)
	if b == nil {
		return [2]float32{}
	}
	mx, my := pg.ScrollRange(b)
	return [2]float32{Within(o[0], mx), Within(o[1], my)}
}

// ScrollPut scrolls element n's box to o; it reports whether that moved
// it.
func (pg *Page) ScrollPut(n *dom.Node, o [2]float32) bool {
	was := pg.ScrollAt(n)
	if o = pg.ScrollIn(n, o); o == was {
		return false
	}
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	pg.Scroll[n] = o
	return true
}

// SetScrollY scrolls an element's box down to y (0 at least; its range
// keeps it from going further when it's used), and reports whether it
// moved.
func (pg *Page) SetScrollY(n *dom.Node, y float32) bool {
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	o := pg.Scroll[n]
	y = max(0, y)
	if y == o[1] {
		return false
	}
	pg.Scroll[n] = [2]float32{o[0], y}
	return true
}

// Holder is the box whose clipping b's next in for: its containing block
// (nil: the viewport).
func Holder(b *Box) *Box {
	if isAbs(b) {
		return containingBlock(b)
	}
	return b.Parent
}

// Clips says whether b clips what overflows it, across and down, and
// whether it scrolls it (by the user or by scripts).
func Clips(b *Box) (x, y, scrolls bool) {
	if b.Style == nil || b.Kind == Inline {
		return false, false, false
	}
	clip := func(v string) bool { return v != "" && v != "visible" }
	ox, oy := b.Style.OverflowX, b.Style.OverflowY
	return clip(ox), clip(oy), clip(ox) && ox != "clip" || clip(oy) && oy != "clip"
}

// Moved is how far b is drawn from its place in the document as laid out
// (Rects), with the page scrolled to (sx, sy) in a view vh tall: by the
// scrolled boxes it's in, and by it or them being stuck or fixed. inside
// says it's for what's in b, which b's own scrolling moves too.
func (pg *Page) Moved(b *Box, inside bool, sx, sy, vh float32) (dx, dy float32) {
	pt := painter{pg: pg, sx: sx, sy: sy, vh: vh}
	for ; b != nil; b, inside = Holder(b), true {
		if b.Style == nil {
			continue
		}
		if inside && pt.clips(b) {
			ox, oy := pg.scrollOf(b)
			dx, dy = dx-ox, dy-oy
		}
		if dx != 0 || dy != 0 {
			if m, moves, ok := transformOf(b); ok && !moves {
				dx, dy = float32(m[0])*dx+float32(m[1])*dy, float32(m[3])*dx+float32(m[4])*dy
			}
		}
		x, y := pt.sticky(b)
		dx, dy = dx+x, dy+y
		if viewFixed(b) {
			return dx + sx, dy + sy
		}
	}
	return dx, dy
}
