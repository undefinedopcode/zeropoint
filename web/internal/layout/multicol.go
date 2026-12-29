package layout

import (
	"cmp"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Multi-column layout: a multicol container's content is laid out as one
// column of the columns' width, then cut between lines or blocks into
// columns of one height (balanced, unless column-fill: auto and a height
// say otherwise), painted side by side: each column is the flow's slice,
// moved across and up.

// columns is a multicol container's columns as laid out.
type columns struct {
	w, gap float32 // each one's width, and the gap between
	h      float32 // their height (the first set's)
	// pieces are where the content as laid out in one column shows: each
	// column (more than asked for when a height cuts the content short),
	// and each spanner (column-span: all) between sets of them.
	pieces []piece
	rtl    bool // the first column on the right, whose right edge is at right
	right  float32
	sets   []colSet
}

// piece is part of a multicol box's content, from start (as laid out in
// one column, from the box's top) to the next piece's start, shown moved
// across by x, its top at out (from the box's top).
type piece struct{ start, x, out float32 }

// colSet is a set of columns between spanners: pieces first to first+n,
// h tall from top (from the box's top), for drawing rules between them.
type colSet struct {
	first, n int
	top, h   float32
}

// spanner says whether c, in a multicol box, spans its columns.
func spanner(c *Box) bool {
	return c.Style != nil && c.Style.Multicol.Span && c.Kind == Block && !outOfFlow(c)
}

// isMulticol says whether b lays its content out in columns.
func isMulticol(b *Box) bool {
	s := b.Style
	return s != nil && (s.ColumnCount > 0 || s.ColumnWidth.Kind == style.Fixed) && b.Replaced == nil && b.Kind != Inline &&
		!isFlex(b) && !isGrid(b) && !isTable(b)
}

// columnsIn is how many columns of what width, with what gap, a multicol
// container w wide has.
func columnsIn(s *style.Style, w float32) (n int, cw, gap float32) {
	gap = s.Font.Size // normal: 1em
	if s.ColumnGap.Kind != style.Normal {
		gap = max(0, s.ColumnGap.Resolve(w))
	}
	n = s.ColumnCount
	if s.ColumnWidth.Kind == style.Fixed {
		cw := max(1, s.ColumnWidth.Resolve(w))
		fit := max(1, int((w+gap)/(cw+gap)))
		if n <= 0 || fit < n {
			n = fit
		}
	}
	n = max(1, n)
	return n, max(0, (w-float32(n-1)*gap)/float32(n)), gap
}

// span is part of the content, from a to b (from the multicol box's top).
type span struct{ a, b float32 }

// breaks are where content in a multicol box may break between columns:
// anywhere but inside what's monolithic (a line, with the lines next to
// it that orphans and widows keep with it; a box that doesn't split),
// margins between boxes cut off at a break; and where it must.
type breaks struct {
	mono, gaps []span
	forced     []float32
	abs        bool // boxes and lines are where they are in the page
	// trim is how much of a line's over and under what's trimmed at a
	// column's ends (text-box-trim), nil for none.
	trim func(b *Box, ln *Line) (over, under float32)
}

// splits says whether content may break between columns inside c.
func splits(c *Box) bool {
	s := c.Style
	return c.Kind == Block && c.Replaced == nil && !isFlex(c) && !isGrid(c) && !isTable(c) && c.cols == nil &&
		s.OverflowX == "visible" && s.OverflowY == "visible" && s.Breaks.Inside != "avoid" && s.Breaks.Inside != "avoid-column" &&
		!sizeContained(s)
}

// sizeContained says whether a box has size containment (which makes it
// monolithic).
func sizeContained(s *style.Style) bool {
	_, block := s.Containment()
	return block
}

func forcedBreak(k string) bool { return k == "column" || k == "always" }
func avoidBreak(k string) bool  { return k == "avoid" || k == "avoid-column" }

// add notes the breaks in b (at oy): its lines (two at least kept
// together at each end of a paragraph, as orphans and widows default to)
// and its blocks.
func (bk *breaks) add(b *Box, oy float32) {
	var ls []*Line
	for _, ln := range b.Lines {
		if !ln.Empty {
			ls = append(ls, ln)
		}
	}
	for i := 0; i < len(ls); {
		j := i + 1
		if i == 0 {
			j = min(len(ls), 2) // orphans
		}
		if len(ls)-j < 2 {
			j = len(ls) // widows
		}
		from, to := oy+ls[i].Y, oy+ls[j-1].Y+ls[j-1].H
		if bk.trim != nil { // (what's trimmed is cut off at a break, as a margin is)
			over, _ := bk.trim(b, ls[i])
			_, under := bk.trim(b, ls[j-1])
			if i > 0 {
				k := len(bk.mono) - 1
				bk.gaps = append(bk.gaps, span{bk.mono[k].b, from + over})
			}
			from, to = from+over, to-under
		}
		bk.mono = append(bk.mono, span{from, to})
		i = j
	}
	var prev *Box
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) || c.legend {
			continue
		}
		y := oy + c.Y
		if isFloat(c) {
			bk.mono = append(bk.mono, span{y, y + c.H})
			continue
		}
		if prev != nil {
			pb := oy + prev.Y + prev.H
			switch {
			case forcedBreak(c.Style.Breaks.Before) || forcedBreak(prev.Style.Breaks.After):
				bk.forced = append(bk.forced, y)
				bk.gaps = append(bk.gaps, span{min(pb, y), y})
			case avoidBreak(c.Style.Breaks.Before) || avoidBreak(prev.Style.Breaks.After):
				bk.mono = append(bk.mono, span{pb - 1, y + 1})
			default:
				bk.gaps = append(bk.gaps, span{min(pb, y), y})
			}
		}
		if splits(c) {
			// Not inside its borders and padding, nor between them and
			// what's in it.
			if t := c.B[0] + c.P[0]; t > 0 {
				bk.mono = append(bk.mono, span{y, y + t + 1})
			}
			if e := c.B[2] + c.P[2]; e > 0 {
				bk.mono = append(bk.mono, span{y + c.H - e - 1, y + c.H})
			}
			in := y
			if bk.abs {
				in = oy
			}
			bk.add(c, in)
		} else {
			bk.mono = append(bk.mono, span{y, y + c.H})
		}
		prev = c
	}
}

// merge joins the monolithic spans that overlap (not those that only
// touch: lines one under another may break between).
func (bk *breaks) merge() {
	slices.SortFunc(bk.mono, func(x, y span) int { return cmp.Compare(x.a, y.a) })
	var out []span
	for _, m := range bk.mono {
		if n := len(out); n > 0 && m.a < out[n-1].b-0.01 {
			out[n-1].b = max(out[n-1].b, m.b)
			continue
		}
		out = append(out, m)
	}
	bk.mono = out
}

// at is where a column from cur at most h tall breaks: where it ends,
// and where the next starts (past a margin cut off there).
func (bk *breaks) at(cur, h, end float32) (stop, next float32) {
	const eps = 0.01
	for _, f := range bk.forced {
		if f > cur+eps && f <= cur+h+eps && f < end-eps {
			return bk.cut(f)
		}
	}
	if end-cur <= h+eps {
		return end, -1
	}
	y := cur + h
	for range 64 {
		moved := false
		for _, m := range bk.mono {
			if m.a < y-eps && y < m.b-eps {
				if m.a > cur+eps {
					y = m.a // before what can't break
				} else {
					y = m.b // (taller than a column: it overflows it)
				}
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	if y >= end-eps {
		return end, -1
	}
	return bk.cut(y)
}

// cut is a break at y: a margin there is cut off (what's before ends at
// its start, what's after starts at its end).
func (bk *breaks) cut(y float32) (stop, next float32) {
	for _, g := range bk.gaps {
		if y >= g.a-0.01 && y <= g.b+0.01 {
			return g.a, g.b
		}
	}
	return y, y
}

// balance cuts b's content, laid out in one column flowH tall, into n
// columns (or as many as its height ownH, if it has one, needs), and
// gives their height.
func (l *Layout) balance(b *Box, flowH, ownH float32, n int, cw, gap float32) float32 {
	trim := func(c *Box, ln *Line) (over, under float32) {
		t := columnTrims(b, c)
		if c.trims != 0 { // (its first and last lines have been)
			first, last := c.endLines()
			if ln == first {
				t |= c.trims & trimStart
			}
			if ln == last {
				t |= c.trims & trimEnd
			}
		}
		if t&trimStart != 0 {
			over = max(0, l.trimOff(c, ln, trimStart))
		}
		if t&trimEnd != 0 {
			under = max(0, l.trimOff(c, ln, trimEnd))
		}
		return over, under
	}
	h := balance(b, flowH, ownH, n, cw, gap, nil, trim)
	// Its baselines are where the columns put them.
	b.Baseline, b.LastBaseline = b.cols.down(b.Baseline), b.cols.down(b.LastBaseline)
	return h
}

// down is where y, from the box's top with its content in one column, is
// in its columns (< 0: nowhere).
func (cs *columns) down(y float32) float32 {
	if y < 0 {
		return y
	}
	at := y
	for _, p := range cs.pieces {
		if p.start > y {
			break
		}
		at = y - p.start + p.out
	}
	return at
}

// balance is Layout.balance; room, if not nil, breaks the columns
// between sheets of paper too: it's how far it is from y (from b's top)
// to the end of the sheet, and where the next starts.
func balance(b *Box, flowH, ownH float32, n int, cw, gap float32, room func(y float32) (h, next float32), trim func(b *Box, ln *Line) (over, under float32)) float32 {
	top := b.B[0] + b.P[0]
	var oy float32
	if room != nil {
		oy = -b.Y // (it's been put where it goes in the page)
	}
	// The content ends at its last box's border edge: the margin after
	// is cut off at the columns' end.
	end := top
	for _, ln := range b.Lines {
		y := oy + ln.Y + ln.H
		if trim != nil && !ln.Empty {
			_, under := trim(b, ln)
			y -= under
		}
		end = max(end, y)
	}
	for _, c := range b.Children {
		if c.Kind == Block && !isAbs(c) && !c.legend {
			end = max(end, oy+c.Y+c.H)
		}
	}
	if end <= top {
		end = top + flowH
	}
	flowH = end - top
	bk := breaks{abs: room != nil, trim: trim}
	bk.add(b, oy)
	bk.merge()
	// fill cuts the content from start to end into columns h tall
	// (taller where what won't break is), giving where each starts and
	// the tallest.
	fill := func(start, end, h float32) ([]float32, float32) {
		starts, cur, most := []float32{start}, start, float32(0)
		for len(starts) < 1000 {
			stop, next := bk.at(cur, max(h, 1), end)
			most = max(most, stop-cur)
			if next < 0 || next <= cur {
				break
			}
			cur = next
			starts = append(starts, cur)
		}
		return starts, most
	}
	// set balances the content from start to end into n columns (or
	// fills them ownH tall), giving where they start and their height.
	set := func(start, end, ownH float32) ([]float32, float32) {
		flowH := end - start
		var h float32
		if b.Style.Multicol.Fill == "auto" && ownH >= 0 {
			h = ownH
		} else {
			lo, hi := flowH/float32(n), max(flowH, 1)
			if s, _ := fill(start, end, lo); len(s) <= n {
				hi = lo
			}
			for range 24 {
				if hi-lo < 0.25 {
					break
				}
				mid := (lo + hi) / 2
				if s, _ := fill(start, end, mid); len(s) <= n {
					hi = mid
				} else {
					lo = mid
				}
			}
			h = hi
			if ownH >= 0 {
				h = min(h, ownH)
			}
		}
		starts, most := fill(start, end, h)
		if ownH >= 0 {
			most = ownH
		}
		return starts, most
	}
	cs := &columns{w: cw, gap: gap}
	// Right to left, the first column's on the right.
	colAt := func(k int) float32 { return float32(k) * (cw + gap) }
	if b.Style.Direction == "rtl" {
		cs.rtl, cs.right = true, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]
		colAt = func(k int) float32 { return cs.right - cw - float32(k)*(cw+gap) }
	}
	b.cols = cs
	// Sets of columns, between the spanners.
	var sps []*Box
	for _, c := range b.Children {
		if spanner(c) {
			sps = append(sps, c)
		}
	}
	if len(sps) == 0 && room == nil {
		starts, most := set(top, end, ownH)
		for k, st := range starts {
			cs.pieces = append(cs.pieces, piece{st, colAt(k), top})
		}
		cs.h = most
		cs.sets = []colSet{{0, len(starts), top, most}}
		return most
	}
	out, from := top, top // where the next set goes, and where its content starts
	addSet := func(to float32) {
		// (Its content is from its first box's border edge to its
		// last's: the margins round it are between it and what's next.)
		first, last := to, from
		for _, ln := range b.Lines {
			if y := oy + ln.Y; y >= from-0.01 && y+ln.H <= to+0.01 {
				first, last = min(first, y), max(last, y+ln.H)
			}
		}
		for _, c := range b.Children {
			if y := oy + c.Y; c.Kind == Block && !isAbs(c) && !c.legend && !spanner(c) && y >= from-0.01 && y < to {
				first, last = min(first, y), max(last, y+c.H)
			}
		}
		if last <= first+0.01 {
			out += to - from
			return // (nothing in it but margins)
		}
		out += first - from
		starts, most := set(first, last, -1)
		for try := 0; room != nil && try < 2000; try++ {
			h, next := room(out)
			if most <= h+0.5 {
				break
			}
			// (as much as the sheet's columns take, and how tall)
			ss, m, more := []float32{first}, float32(0), true
			for i := 0; i < n && more; i++ {
				stop, next := bk.at(ss[i], max(h, 1), last)
				m = max(m, stop-ss[i])
				if more = next > ss[i]; more {
					ss = append(ss, next)
				}
			}
			if m > h+0.5 && try%2 == 0 {
				out = next // (there's no room for a line of it)
				continue
			}
			// The sheet's filled, and the rest goes on to the next.
			k := min(n, len(ss))
			cs.sets = append(cs.sets, colSet{len(cs.pieces), k, out, m})
			for i, st := range ss[:k] {
				cs.pieces = append(cs.pieces, piece{st, colAt(i), out})
			}
			if k == len(ss) {
				out += m + (to - last)
				return
			}
			first, out = ss[k], next
			starts, most = set(first, last, -1)
			try = -1
		}
		cs.sets = append(cs.sets, colSet{len(cs.pieces), len(starts), out, most})
		for k, st := range starts {
			cs.pieces = append(cs.pieces, piece{st, colAt(k), out})
		}
		if cs.h == 0 {
			cs.h = most
		}
		out += most + (to - last) // (and the margin after it)
	}
	for _, sp := range sps {
		addSet(oy + sp.Y)
		if room != nil {
			if h, next := room(out); sp.H > h {
				out = next
			}
		}
		cs.pieces = append(cs.pieces, piece{oy + sp.Y, 0, out})
		out += sp.H
		from = oy + sp.Y + sp.H
	}
	addSet(max(end, from))
	return out - top
}

// colShift is how far content at y in the page (as laid out in one
// column) in multicol box b moves to show in its column.
func (b *Box) colShift(y float32) (dx, dy float32) {
	k := 0
	for i, p := range b.cols.pieces {
		if y >= b.Y+p.start-0.01 {
			k = i
		}
	}
	p := b.cols.pieces[k]
	return p.x, p.out - p.start
}

// inColumns runs f (painting what's in multicol box b) once a column, each
// time clipped to the column's slice of the content and moved to it.
func (pt *painter) inColumns(b *Box, f func()) { pt.inColumnsOf(b, nil, f) }

// inColumnsOf is inColumns for what's in the columns that box c (if not
// nil) reaches.
func (pt *painter) inColumnsOf(b, c *Box, f func()) {
	cs := b.cols
	dx, dy := pt.dx, pt.dy
	const far = 1e7
	for k, p := range cs.pieces {
		st := p.start
		if c != nil {
			if k > 0 && c.Y+c.H+extentPast(c) <= b.Y+st || k+1 < len(cs.pieces) && c.Y >= b.Y+cs.pieces[k+1].start {
				continue // (not in this column)
			}
		}
		y0, y1 := b.Y+st, float32(far)
		if k == 0 {
			y0 = -far
		}
		if k+1 < len(cs.pieces) {
			y1 = b.Y + cs.pieces[k+1].start
		}
		pt.dx, pt.dy = dx+p.x, dy+p.out-st
		pt.pushClip(-far, y0, 2*far, y1-y0)
		f()
		pt.popClip()
	}
	pt.dx, pt.dy = dx, dy
}

// columnRules draws the rules between a multicol box's columns.
func (pt *painter) columnRules(b *Box) {
	r := b.Style.Multicol.Rule
	if !r.Visible() {
		return
	}
	cs := b.cols
	x := b.X + b.B[3] + b.P[3]
	for _, set := range cs.sets {
		for k := 1; k < set.n; k++ {
			at := float32(k)*(cs.w+cs.gap) - cs.gap/2
			if cs.rtl {
				at = cs.right - at
			}
			cx := x + at - r.Width/2
			x, y, w, h := pt.snap(cx, b.Y+set.top, r.Width, set.h)
			pt.p.Rect(x+pt.dx, y+pt.dy, w, h, zc(r.Color))
		}
	}
}

// extentPast is how far c's content reaches below its box.
func extentPast(c *Box) float32 { return max(0, extent(c)-(c.Y+c.H)) }
