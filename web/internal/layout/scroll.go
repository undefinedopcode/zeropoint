package layout

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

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
	o, ok := pg.Scroll[b.scrollNode()]
	if !ok || o == [2]float32{} {
		return 0, 0
	}
	mx, my := pg.ScrollRange(b)
	// (What's hidden isn't scrolled by the user, but is by scripts.)
	hx, hy := o[0] != Within(o[0], mx) && byScript(b, true), o[1] != Within(o[1], my) && byScript(b, false)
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

// byScript says whether b's scrolled across, or down, by scripts alone: it's
// hidden (not clipped) there.
func byScript(b *Box, across bool) bool {
	s := seenStyle(b)
	if across {
		return s.OverflowX == "hidden" && s.OverflowClip&1 == 0
	}
	return s.OverflowY == "hidden" && s.OverflowClip&2 == 0
}

// ScrollRange is how far a box's content can scroll across and down: how
// far it reaches past the padding box (0 if it doesn't scroll; across
// below 0 if that's to the left).
func (pg *Page) ScrollRange(b *Box) (x, y float32) {
	if r, ok := pg.ranges[b]; ok {
		return r[0], r[1]
	}
	s := seenStyle(b)
	if b.Kind == Inline || b.Replaced != nil || s.OverflowX == "visible" && s.OverflowY == "visible" || rowish(s.Display.Kind) {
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
// down (below 0: up), whatever its overflow, as it's seen on the page.
func Reach(b *Box) (x, y float32) {
	right, bottom := originIn(b)
	return reachFrom(b, right, bottom)
}

// reachFrom is Reach for content that starts at the right, or the bottom,
// of b in the directions it's laid out in.
func reachFrom(b *Box, fromRight, fromBottom bool) (x, y float32) {
	if orthogonal(b) {
		// Its content is turned: how far it reaches down is along its
		// lines, and across, how far they go on.
		wr := b.Children[0]
		top, right, bottom, left := reach(b, wr)
		if fromRight {
			right = -left
		}
		if fromBottom {
			bottom = -top
		}
		switch wm := flowOf(b); {
		case turn(wm) == 0: // (horizontal, in a turned flow)
			return right, bottom
		case turn(wm) < 0:
			return bottom, -right
		}
		return -bottom, right
	}
	top, right, bottom, left := reach(b, b)
	if fromRight {
		right = -left
	}
	if fromBottom {
		bottom = -top
	}
	return asSeen(b, right, bottom)
}

// Extent is the size of what's in b, scrolled to or not, and Client that
// of its padding box: scrollWidth and scrollHeight, clientWidth and
// clientHeight.
func Extent(b *Box) (w, h float32) {
	w, h = Client(b)
	right, bottom := originIn(b)
	if !scrolls(b) {
		right, bottom = seenOrigin(b)
	}
	x, y := reachFrom(b, right, bottom)
	if turn(flowOf(b)) == 0 && scrolls(b) {
		h = max(0, h-legendLead(b)) // (what's under its legend scrolls)
	}
	return w + max(x, -x), h + max(y, -y)
}

// seenOrigin is originIn for a box that doesn't scroll: what overflows it
// counts down the page whichever way its lines run, and a flex container's
// reversed directions don't matter, as in Chrome.
func seenOrigin(b *Box) (right, bottom bool) {
	way, lr := turnedIn(b)
	if orthogonal(b) {
		if wm := flowOf(b); turn(wm) != 0 {
			way, lr = turn(wm), wm == "vertical-lr"
		} else { // (horizontal, in a turned flow)
			way, lr = 0, false
		}
	}
	if way != 0 { // (its right is down the page, or up it)
		return way < 0, lr
	}
	if b.Style != nil && turn(b.Style.WritingMode) != 0 { // (laid out as the page is)
		wm := b.Style.WritingMode
		return turn(wm) > 0 && wm != "vertical-lr", false
	}
	return rtl(b), false
}

// asSeen is the offset (x, y) in the flow b is in as it is on the page,
// and ofFlow the other way round: a turned flow (vertical.go) has its own
// directions.
func asSeen(b *Box, x, y float32) (float32, float32) {
	switch way, _ := turnedIn(b); way {
	case 1:
		return -y, x
	case -1:
		return y, -x
	}
	return x, y
}

func ofFlow(b *Box, x, y float32) (float32, float32) {
	switch way, _ := turnedIn(b); way {
	case 1:
		return y, -x
	case -1:
		return -y, x
	}
	return x, y
}

// seenStyle is b's style as it's said, not turned as its flow is.
func seenStyle(b *Box) *style.Style {
	if b.vstyle != nil && b.vorig != nil {
		return b.vorig
	}
	return b.Style
}

// movedBy is how far what's in b is scrolled, in the flow b is in.
func (pg *Page) movedBy(b *Box) (x, y float32) {
	if x, y = pg.scrollOf(b); x == 0 && y == 0 {
		return 0, 0
	}
	return ofFlow(b, x, y)
}

// startsAt says whether what's in b starts at its right and at its bottom,
// and overflows (and scrolls) from there: right to left's at the right, and
// a reversed flex container's where its items start.
func startsAt(b *Box) (right, bottom bool) {
	if right = rtl(b); b.Style == nil || !isFlex(b) || turn(b.Style.WritingMode) != 0 {
		return right, false
	}
	dir, wrap := b.Style.FlexFlow()
	rev, wrev := strings.HasSuffix(dir, "-reverse"), strings.HasPrefix(wrap, "wrap-reverse")
	if flexColumn(b) {
		return right != wrev, rev
	}
	return right != rev, wrev
}

// originIn is startsAt in the directions b's content is laid out in: a
// vertical-lr flow's is turned over, and starts at the bottom.
func originIn(b *Box) (right, bottom bool) {
	right = rtl(b)
	if orthogonal(b) {
		bottom = flowOf(b) == "vertical-lr"
	} else if _, bottom = turnedIn(b); b.Style != nil && turn(b.Style.WritingMode) != 0 && (isFlex(b) || isGrid(b)) {
		// (laid out as the page is, its lines vertical)
		wm := b.Style.WritingMode
		right, bottom = turn(wm) > 0 && wm != "vertical-lr", right != (turn(wm) < 0)
	}
	if b.Style == nil || !isFlex(b) {
		return right, bottom
	}
	dir, wrap := b.Style.FlexFlow()
	rev, wrev := strings.HasSuffix(dir, "-reverse"), strings.HasPrefix(wrap, "wrap-reverse")
	if flexColumn(b) { // (as the page has it)
		return right != wrev, bottom != rev
	}
	return right != rev, bottom != wrev
}

// innerPadding is b's padding in the directions its content is laid out
// in.
func innerPadding(b *Box) [4]float32 {
	p := b.P
	if !orthogonal(b) {
		return p
	}
	way := turn(flowOf(b))
	if way == 0 { // (turned back)
		way, _ = turnedIn(b)
		way = -way
	}
	if way > 0 {
		return [4]float32{p[1], p[2], p[3], p[0]}
	}
	return [4]float32{p[3], p[0], p[1], p[2]}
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

// Sizes are b's border box's width and height as they're seen, and its
// content box's.
func Sizes(b *Box) (w, h, cw, ch float32) {
	_, _, cw, ch = b.ContentBox()
	if in, _ := turnedIn(b); in != 0 {
		return b.H, b.W, ch, cw
	}
	return b.W, b.H, cw, ch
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

// Paddings are b's, as Borders has its borders.
func Paddings(b *Box) [4]float32 {
	switch in, _ := turnedIn(b); in {
	case 1:
		return [4]float32{b.P[3], b.P[0], b.P[1], b.P[2]}
	case -1:
		return [4]float32{b.P[1], b.P[2], b.P[3], b.P[0]}
	}
	return b.P
}

// turnedIn says how the flow b is in is turned (turn: 0, it isn't), and
// whether it was turned over, for vertical-lr.
func turnedIn(b *Box) (way int, lr bool) {
	for q := b.Parent; q != nil; q = q.Parent {
		if q.vwrap {
			if q.Parent == nil || q.Parent.Style == nil {
				return 1, false
			}
			wm := flowOf(q.Parent)
			return turn(wm), wm == "vertical-lr"
		}
	}
	return 0, false
}

// extents are a rectangle, by its sides.
type extents struct{ l, t, r, b float32 }

var nowhere = extents{1, 1, 0, 0}

func (a extents) empty() bool { return a.r <= a.l || a.b <= a.t }

// with is a and o together (what's empty has no place).
func (a extents) with(o extents) extents {
	switch {
	case o.empty():
		return a
	case a.empty():
		return o
	}
	return extents{min(a.l, o.l), min(a.t, o.t), max(a.r, o.r), max(a.b, o.b)}
}

func (a extents) moved(dx, dy float32) extents {
	if a.empty() {
		return a // (nowhere)
	}
	return extents{a.l + dx, a.t + dy, a.r + dx, a.b + dy}
}

func boxExtents(b *Box) extents { return extents{b.X, b.Y, b.X + b.W, b.Y + b.H} }

// overflow works out how far what's in a box reaches, as browsers have
// it: by the border boxes of what's in it, transformed, and out of those
// that show what overflows them. Margins, and the box's padding after
// them, are only the scroll container's own.
type overflow struct {
	// out are absolutely positioned boxes met on the way to the boxes
	// they're placed in.
	out []escaped
}

type escaped struct {
	cb *Box
	a  extents
}

// reach is how far what's in from (b, or its turned block) reaches past
// each side of b's padding box, in from's own directions: top, right,
// bottom, left.
func reach(b, from *Box) (top, right, bottom, left float32) {
	b.settle() // (only what's in it counts, from it)
	from.settle()
	x0, y0, w, h := paddingBox(b)
	pad := innerPadding(b)
	if from != b {
		// The turned block is b's content box, its lines b's height long.
		x0, y0, w, h = from.X-pad[3], from.Y-pad[0], from.H+pad[1]+pad[3], from.W+pad[0]+pad[2]
	}
	in := extents{x0, y0, x0 + w, y0 + h}
	all := in
	scroller := scrolls(b) && !viewports(b)
	own := scroller || b.Style != nil && apartFrom(b.Style) // (layout containment's counted as a scroll container's)
	fromRight, fromBottom := originIn(b)
	var o overflow
	add := func(a extents) {
		if a.empty() || scroller && (!fromBottom && a.b <= in.t || fromBottom && a.t >= in.b || fromRight && a.l >= in.r || !fromRight && a.r <= in.l) {
			return // (scrolled to by nothing)
		}
		all = extents{min(all.l, a.l), min(all.t, a.t), max(all.r, a.r), max(all.b, a.b)} // (in may be empty)
	}
	o.each(from, add)
	if from != b {
		for _, e := range o.out {
			if e.cb == b { // (placed by b, turned with the rest)
				add(e.a)
			}
		}
	}
	if own {
		if a, ok := inflow(from); ok {
			a = extents{a.l - pad[3], a.t - pad[0], a.r + pad[1], a.b + pad[2]}
			if (a.b > a.t || a.r > a.l) && (!in.empty() || in == (extents{in.l, in.t, in.l, in.t}) ||
				max(in.r, a.r) > min(in.l, a.l) && max(in.b, a.b) > min(in.t, a.t)) {
				// (where there's room neither way, there's nothing to see)
				all = extents{min(all.l, a.l), min(all.t, a.t), max(all.r, a.r), max(all.b, a.b)}
			}
		}
	}
	return in.t - all.t, all.r - in.r, all.b - in.b, in.l - all.l
}

// inflow is where what's in the flow of b, a scroll container, is, with
// its margins.
func inflow(b *Box) (a extents, ok bool) {
	add := func(l, t, r, bt float32) {
		if !ok {
			a, ok = extents{l, t, r, bt}, true
			return
		}
		a = extents{min(a.l, l), min(a.t, t), max(a.r, r), max(a.b, bt)}
	}
	if b.cols != nil { // (its columns, whole)
		for _, c := range columnsOf(b) {
			add(b.X+c[0], b.Y+c[1], b.X+c[0]+c[2], b.Y+c[1]+c[3])
		}
		return a, ok
	}
	for _, ln := range b.Lines {
		if l, r, some := ln.span(); some {
			add(l, ln.Y, r, ln.Y+ln.H)
		}
	}
	if isGrid(b) && len(b.Tracks[0]) > 0 && len(b.Tracks[1]) > 0 {
		// (its tracks, not what's in them)
		x, y := b.tracksAt[0], b.tracksAt[1]
		add(b.X+x[0], b.Y+y[0], b.X+x[1], b.Y+y[1])
		return a, ok
	}
	flex := isFlex(b)
	_, over := turnedIn(b) // (turned over once it was laid out: its margins' ends are above)
	if b.vwrap {
		over = b.Parent != nil && b.Parent.Style != nil && flowOf(b.Parent) == "vertical-lr"
	}
	var end mstrut // the margins below the last box with a height, whose bottom is at base
	base, some := float32(0), false
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) || hollow(c) {
			continue
		}
		x, y := c.X-c.rel[0], c.Y-c.rel[1]
		under := c.M[2]
		if !flex && !isFloat(c) {
			if under = c.bottom.v(); c.selfCollapse {
				under = max(0, c.top.v()-c.topAlone.v()) // (it's below its margins already, but its own bottom one)
				if some {
					end = end.join(c.top).join(c.bottom)
					if under = base + end.v() - y - c.H; over {
						under = end.v() - base + y
					}
				}
			} else if end, base, some = c.bottom, y+c.H, true; over {
				base = y
			}
		} else if flex {
			under = max(under, -c.H)
		}
		l, r := x-c.M[3], x+c.W+c.M[1]
		if rtl(b) && c.Style != nil && !flex {
			_, _, w, _ := contentRect(b)
			l = x - c.Style.Margin[3].Resolve(w) // (the margin it's given, not what's left over)
		}
		switch {
		case flex:
			add(l, y-max(-c.H, c.M[0]), r, y+c.H+under)
		case over:
			add(l, y-under, r, y+c.H+max(0, c.M[0]))
		default:
			add(l, y-max(0, c.M[0]), r, y+c.H+under)
		}
	}
	return a, ok
}

func contentRect(b *Box) (x, y, w, h float32) {
	return b.X + b.B[3] + b.P[3], b.Y + b.B[0] + b.P[0],
		b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3], b.H - b.B[0] - b.B[2] - b.P[0] - b.P[2]
}

// span is from where to where what's on the line is, with its margins.
func (ln *Line) span() (l, r float32, ok bool) {
	for i := range ln.Frags {
		f := &ln.Frags[i]
		if f.extra {
			continue
		}
		in := f.Box
		if f.Kind == FragAtomic {
			in = in.Parent
		}
		dx, _ := inlineShift(in, ln.W)
		fl, fr := f.X-dx, f.X-dx+f.W
		switch f.Kind {
		case FragAtomic:
			fl, fr = fl-f.Box.M[3], fr+f.Box.M[1]
		case FragBox:
			if f.Start {
				fl -= f.Box.Style.Margin[3].Resolve(ln.W)
			}
			if f.End {
				fr += f.Box.Style.Margin[1].Resolve(ln.W)
			}
		}
		if ln.hangs {
			fl, fr = ln.held(fl), ln.held(fr)
		}
		if !ok {
			l, r, ok = fl, fr, true
		}
		l, r = min(l, fl), max(r, fr)
	}
	return l, r, ok
}

// held is x, or if that's among spaces hanging past what's on the line,
// where that ends: nothing overflows by them.
func (ln *Line) held(x float32) float32 {
	if !ln.hangs {
		return x
	}
	return min(max(x, ln.X+ln.lo), ln.X+ln.hi)
}

// each gives add where each thing in x is, with what overflows it.
func (o *overflow) each(x *Box, add func(extents)) {
	x.settle()
	if x.cols != nil {
		put := add
		for _, c := range columnsOf(x) {
			put(extents{x.X + c[0], x.Y + c[1], x.X + c[0] + c[2], x.Y + c[1] + c[3]})
		}
		add = func(a extents) { x.cols.place(x, a, put) }
	}
	for _, ln := range x.Lines {
		if ln.Empty {
			continue
		}
		if l, r, ok := ln.span(); ok {
			add(extents{l, ln.Y, r, ln.Y + ln.H})
		}
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragAtomic {
				add(o.of(f.Box))
			} else if !f.extra {
				add(extents{ln.held(f.X), f.Y, ln.held(f.X + f.W), f.Y + f.H})
			}
		}
	}
	mark := len(o.out)
	o.kids(x, add)
	// What's placed by x, met in it.
	keep := o.out[:mark]
	for _, e := range o.out[mark:] {
		if e.cb == x {
			add(e.a)
		} else {
			keep = append(keep, e)
		}
	}
	o.out = keep
}

func (o *overflow) kids(x *Box, add func(extents)) {
	for _, c := range x.Children {
		switch {
		case c.Kind == Inline:
			o.kids(c, add)
		case c.Kind != Block || hollow(c):
		case isAbs(c):
			cb := containingBlock(c)
			for cb != nil && cb.Kind == Inline {
				cb = cb.Parent
			}
			if cb != nil || !viewFixed(c) {
				o.out = append(o.out, escaped{cb, o.of(c)})
			}
		default:
			add(o.of(c))
		}
	}
}

// of is where c is, with what overflows it.
func (o *overflow) of(c *Box) extents {
	if c.vwrap {
		a := nowhere
		o.each(c, func(k extents) { a = a.with(k) })
		if a.empty() {
			return a
		}
		w, h := a.r-a.l, a.b-a.t
		if c.clockwise() {
			l, t := c.X+c.W-(a.t-c.Y)-h, c.Y+a.l-c.X
			return extents{l, t, l + h, t + w}
		}
		l, t := c.X+a.t-c.Y, c.Y+c.H-(a.l-c.X)-w
		return extents{l, t, l + h, t + w}
	}
	a := o.whole(c)
	if m, _, ok := turnedBy(c, false); ok && !a.empty() {
		x, y, w, h := m.round(a.l, a.t, a.r-a.l, a.b-a.t)
		a = extents{x, y, x + w, y + h}
	}
	return a
}

// clipRoom says whether a box styled s clips what's in it with room round
// it (overflow-clip-margin).
func clipRoom(s *style.Style) bool {
	if m := s.SaidValue("overflow-clip-margin"); m == "" || m == "0px" {
		return false
	}
	return s.OverflowX == "clip" && s.OverflowY == "clip" || holdsPaint(s) && s.OverflowX == "visible" && s.OverflowY == "visible"
}

// whole is of, c's own transform left out (kept till c, or what's in it,
// is laid out or restyled).
func (o *overflow) whole(c *Box) extents {
	if c.farOK {
		return c.reach.moved(c.X, c.Y)
	}
	a, out := boxExtents(c), len(o.out)
	if a.empty() {
		a = nowhere
	}
	if s := c.Style; s != nil && c.Replaced == nil && !skips(c) &&
		(c.Kind == Inline || c.Parent == nil || !apartFrom(s) || clipRoom(s)) { // (what sticks out of a contained box can't be scrolled to)
		ox, oy := s.OverflowX != "visible", s.OverflowY != "visible"
		roomy := clipRoom(s)
		if viewports(c) {
			ox, oy = false, false
		} else if roomy {
			ox, oy = true, true
		}
		// (what's placed further out gets out of one that clips, and its
		// margin's room shows what's in it)
		if in := nowhere; !ox || !oy || roomy || (c.sig == 0 || c.abs) && !s.Positioned() && !HoldsFixed(s) {
			o.each(c, func(k extents) { in = in.with(k) })
			var x, y, w, h float32
			if ox || oy {
				x, y, w, h, _ = clipArea(c)
			}
			if ox {
				in.l, in.r = max(in.l, x), min(in.r, x+w)
			}
			if oy {
				in.t, in.b = max(in.t, y), min(in.b, y+h)
			}
			a = a.with(in)
		}
	}
	// (what's placed out of it goes by more than c; what's placed in it has
	// it forgotten when it moves: absoluteIn)
	c.reach, c.farOK = a.moved(-c.X, -c.Y), c.sig != 0 && len(o.out) == out && c.Kind != Inline && !viewports(c)
	return a
}

// extent is how far down what's in b reaches.
func extent(b *Box) float32 { return max(b.Y+b.H, new(overflow).whole(b).b) }

// measure works out how big the page is: as big as the view, and as what
// can be scrolled to, hidden or not (scripts scroll it, though the reader
// can't).
func (p *Page) measure() {
	root, all := p.Root, p.overflow()
	p.Height = max(p.H, root.Y+root.H+root.M[2], all.b)
	if p.Rtl() {
		p.Left = max(0, -all.l)
	} else {
		p.Width = max(p.W, root.X+root.W+root.M[1], all.r)
	}
}

// atEdge says whether where b is says how big the page is, or may.
func (p *Page) atEdge(b *Box) bool {
	for a := b.Parent; a != nil; a = a.Parent {
		if a.Style != nil && len(a.Style.Transforms) > 0 || a.vwrap || a.cols != nil {
			return true // (it's elsewhere)
		}
	}
	a := new(overflow).of(p.to(b))
	const eps = 0.01
	return !a.empty() && (a.b > p.H && a.b >= p.Height-eps || a.r > p.W && a.r >= p.Width-eps || p.Rtl() && a.l < 0 && a.l <= -p.Left+eps)
}

// overflow is where what's in the page is, but for what can't be scrolled
// to: what's all above it, or before where it starts.
func (p *Page) overflow() extents { return p.overflowOf(extents{0, 0, p.W, p.H}) }

// NaturalSize is how large what's in the page is, whatever its viewport.
func (p *Page) NaturalSize() (w, h float32) {
	p.settled()
	if p.Root == nil {
		return 0, 0
	}
	var from extents
	if p.Rtl() || p.RightOrigin() {
		from.l, from.r = p.W, p.W
	}
	a, r := p.overflowOf(from), p.Root
	return round(max(a.r, r.X+r.W+r.M[1]) - min(a.l, r.X-r.M[3])), round(max(a.b, r.Y+r.H+r.M[2]) - a.t)
}

func (p *Page) overflowOf(all extents) extents {
	back := p.Rtl() || p.RightOrigin()
	add := func(a extents) {
		if a.empty() || a.b <= 0 || !back && a.r <= 0 || back && a.l >= p.W {
			return
		}
		all = extents{min(all.l, a.l), min(all.t, a.t), max(all.r, a.r), max(all.b, a.b)}
	}
	var o overflow
	o.each(p.Root, add)
	for _, e := range o.out { // (placed by the page itself)
		add(e.a)
	}
	return all
}

// place gives add the pieces of a, as laid out in b's one column, where
// b's columns show them.
func (c *columns) place(b *Box, a extents, add func(extents)) {
	if len(c.pieces) == 0 {
		add(a)
		return
	}
	for i, p := range c.pieces {
		t, bt := a.t, a.b
		if i > 0 {
			t = max(t, b.Y+p.start)
		}
		if i+1 < len(c.pieces) {
			bt = min(bt, b.Y+c.pieces[i+1].start)
		}
		if bt > t+eps || bt > t && bt-t == a.b-a.t { // (not a sliver of it that rounding leaves past a break)
			add(extents{a.l + p.x, t - p.start + p.out, a.r + p.x, bt - p.start + p.out})
		}
	}
}

// hollow says whether b is only there for empty inline boxes between
// blocks: it's nothing to scroll to.
func hollow(b *Box) bool {
	if !b.Anonymous || b.Kind != Block || b.H != 0 || len(b.Lines) == 0 {
		return false
	}
	for _, ln := range b.Lines {
		if !ln.Empty {
			return false
		}
	}
	for _, c := range b.Children {
		if c.Kind != Text && (c.Kind != Inline || holdsOut(c)) {
			return false
		}
	}
	return true
}

func holdsOut(b *Box) bool {
	for _, c := range b.Children {
		if c.Kind != Text && (c.Kind != Inline || holdsOut(c)) {
			return true
		}
	}
	return false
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
	pg.ScrollPut(n, [2]float32{at[0] + dx, at[1] + dy}, false)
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
		if mx == 0 && my == 0 {
			continue
		}
		x, y := pg.scrollOf(b)
		if Within(x+dx, mx) != x || Within(y+dy, my) != y ||
			dy != 0 && my != 0 && seenStyle(b).Contains(1) || dx != 0 && mx != 0 && seenStyle(b).Contains(0) {
			return b.scrollNode()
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

// ScrollIn is offset o kept to how far element n's box can be scrolled:
// by a script, or by the user, who leaves what's hidden where it is.
func (pg *Page) ScrollIn(n *dom.Node, o [2]float32, script bool) [2]float32 {
	b := pg.BoxOf(n)
	if b == nil {
		return [2]float32{}
	}
	mx, my := pg.ScrollRange(b)
	hx, hy := byScript(b, true), byScript(b, false)
	if (hx || hy) && b.Kind != Inline && b.Replaced == nil {
		if !script {
			at := pg.ScrollAt(n)
			if hx {
				o[0] = at[0]
			}
			if hy {
				o[1] = at[1]
			}
		}
		x, y := Reach(b)
		if hx {
			mx = x
		}
		if hy {
			my = y
		}
	}
	return [2]float32{Within(o[0], mx), Within(o[1], my)}
}

// ScrollPut scrolls element n's box to o; it reports whether that moved
// it.
func (pg *Page) ScrollPut(n *dom.Node, o [2]float32, script bool) bool {
	was := pg.ScrollAt(n)
	if o = pg.ScrollIn(n, o, script); o == was {
		return false
	}
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	pg.Scroll[n] = o
	pg.Eye(n)
	return true
}

// SetScrollY scrolls an element's box down to y (its range keeps it from
// going further when it's used), and reports whether it
// moved.
func (pg *Page) SetScrollY(n *dom.Node, y float32) bool {
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	o := pg.Scroll[n]
	if y == o[1] {
		return false
	}
	pg.Scroll[n] = [2]float32{o[0], y}
	pg.Eye(n)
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
	if b.Style == nil || b.Kind == Inline || rowish(b.Style.Display.Kind) {
		return false, false, false
	}
	clip := func(v string) bool { return v != "" && v != "visible" }
	ox, oy := b.Style.OverflowX, b.Style.OverflowY
	return clip(ox), clip(oy), clip(ox) && ox != "clip" || clip(oy) && oy != "clip"
}
