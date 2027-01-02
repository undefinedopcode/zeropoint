package layout

import (
	"cmp"
	"slices"
	"strconv"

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
	n      int     // how many fit side by side
	// pieces are where the content as laid out in one column shows: each
	// column (more than asked for when a height cuts the content short),
	// and each spanner (column-span: all) between sets of them.
	pieces []piece
	count  int  // how many there's room for
	rtl    bool // the first column on the right, whose right edge is at right
	right  float32
	sets   []colSet
	// rows are the gaps between rows of columns (column-wrap), from the
	// box's top.
	rows [][2]float32
	full bool // its columns are filled, one after the other, however many
}

// piece is part of a multicol box's content, from start (as laid out in
// one column, from the box's top) to the next piece's start, shown moved
// across by x, its top at out (from the box's top).
type piece struct {
	start, x, out float32
	span          *Box // it's this box's, spanning the columns: none of what it's in shows
	// If what's in it goes on in the next column: where it stops, and
	// where its column ends. The boxes that go on fill it to there.
	stop, low float32
	added     bool // it's for what's placed past the end of the rest (goOnTo)
}

// tailed says whether there's room left in p's column under where it stops.
func (p piece) tailed() bool { return p.low > p.stop+0.01 }

// goOn notes where the pieces stop that go on in the next column.
func (cs *columns) goOn(bk *breaks) {
	for i, s := range cs.sets {
		for k := s.first; k < s.first+s.n && k+1 < len(cs.pieces); k++ {
			if k+1 == s.first+s.n && (i+1 == len(cs.sets) || cs.sets[i+1].apart || cs.sets[i+1].first != k+1) {
				break
			}
			p, next := &cs.pieces[k], cs.pieces[k+1].start
			p.stop = next
			for _, g := range bk.gaps {
				if abs(g.b-next) < 0.01 {
					p.stop = max(p.start, min(p.stop, g.a))
				}
			}
			p.low = p.start + min(s.used, s.h)
		}
	}
}

// colSet is a set of columns between spanners: pieces first to first+n,
// h tall from top (from the box's top), for drawing rules between them.
type colSet struct {
	first, n int
	top, h   float32
	apart    bool    // it's not just after the row before: there's a spanner between
	used     float32 // how tall its columns were made for what's in them (<= h)
}

// spanner says whether c, in a multicol box, spans its columns.
func spanner(c *Box) bool {
	return c.Style != nil && c.Style.Multicol.Span && c.Kind == Block && !outOfFlow(c)
}

// spanZone is where a box that spans columns is among what's round it.
type spanZone struct {
	lead, tail float32 // the margins before and after it, that are its own
	cut        float32 // the margin at the end of what's before it, that isn't kept
}

// spansOf is the multicol box whose columns c, a block of column-span: all,
// spans: what it's in, up to that, has to be in the same flow as it. (nil:
// none)
func spansOf(c *Box) *Box {
	if !spanner(c) {
		return nil
	}
	for p := c.Parent; p != nil; p = p.Parent {
		if isMulticol(p) {
			return p
		}
		if p.Style == nil || p.Kind != Block || bfcRoot(p, false) || holdsFixed(p) || p.Style.Multicol.Span {
			return nil
		}
	}
	return nil
}

// spanAt is a box that spans, and where it's laid out (from the multicol
// box's top).
type spanAt struct {
	b *Box
	y float32
}

// from and to are where its margins begin and end.
func (s spanAt) from() float32 { return s.y - s.b.span.lead }
func (s spanAt) to() float32   { return s.y + s.b.H + s.b.span.tail }

// spannersIn are what in b, at oy, spans; abs if it's placed in the page.
func spannersIn(b *Box, oy float32, abs bool, out []spanAt) []spanAt {
	for _, c := range b.Children {
		if c.span != nil {
			out = append(out, spanAt{c, oy + c.Y})
		} else if c.spanned && c.cols == nil {
			in := oy
			if !abs {
				in += c.Y
			}
			out = spannersIn(c, in, abs, out)
		}
	}
	return out
}

// anythingIn says whether there's more than margins in b, at oy, from from to
// to.
func anythingIn(b *Box, oy, from, to float32, abs bool) bool {
	const eps = 0.01
	cuts := func(y, h float32) bool { return h > eps && y < to-eps && y+h > from+eps }
	for _, ln := range b.Lines {
		if !ln.Empty && cuts(oy+ln.Y, ln.H) {
			return true
		}
	}
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) || c.legend || c.span != nil {
			continue
		}
		y := oy + c.Y
		if !c.spanned || c.cols != nil {
			if cuts(y, c.H) {
				return true
			}
			continue
		}
		if cuts(y, c.B[0]+c.P[0]) || cuts(y+c.H-c.B[2]-c.P[2], c.B[2]+c.P[2]) || !c.Style.Height.IsAuto() && cuts(y, c.H) {
			return true
		}
		in := oy
		if !abs {
			in = y
		}
		if anythingIn(c, in, from, to, abs) {
			return true
		}
	}
	return false
}

// lowest is how far down what's in b, at oy, goes: its children, and what
// overflows them that breaks.
func lowest(b *Box, oy float32, abs bool) float32 {
	low := float32(-1e6)
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) || c.legend {
			continue
		}
		low = max(low, oy+c.Y+c.H)
		if splits(c) && c.Style.OverflowY == "visible" {
			in := oy
			if !abs {
				in += c.Y
			}
			for _, ln := range c.Lines {
				if !ln.Empty {
					low = max(low, in+ln.Y+ln.H)
				}
			}
			low = max(low, lowest(c, in, abs))
		}
	}
	return low
}

// isMulticol says whether b lays its content out in columns.
func isMulticol(b *Box) bool {
	s := b.Style
	return s != nil && (s.ColumnCount > 0 || s.ColumnWidth.Kind == style.Fixed || s.ColumnHeight.Kind == style.Fixed) && b.Replaced == nil && b.Kind != Inline &&
		!isFlex(b) && !isGrid(b) && !isTable(b) && !(len(b.Children) == 1 && b.Children[0].vwrap) // (what's turned in it is)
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
	low, end   float32 // where the last thing in it ends, and with the margin after that
	lead       float32 // where the first thing in it starts, after its margin
	mono, gaps []span
	forced     []float32
	paras      []para
	soft       []span // what isn't broken if it fits in a column (break-inside: avoid)
	bad        bool   // a break leaves too few lines before it, since this was reset
	abs        bool   // boxes and lines are where they are in the page
	// trim is how much of a line's over and under what's trimmed at a
	// column's ends (text-box-trim), nil for none.
	trim func(b *Box, ln *Line) (over, under float32)
}

// para is a block's lines, and how many have to be left together before
// a break, and after one.
type para struct {
	lines           []span
	orphans, widows int
}

// linesKept is orphans' or widows' value.
func linesKept(s *style.Style, p string) int {
	if s != nil {
		if n, err := strconv.Atoi(s.SaidValue(p)); err == nil && n > 0 {
			return n
		}
	}
	return 2
}

// cut is where to break p instead of at y, in a column from cur: with as
// many lines after it as widows wants, if orphans leaves them. bad is that
// there are fewer than orphans before it, and it can't all go to the next
// column.
func (p *para) cut(cur, y float32) (at float32, bad bool) {
	const eps = 0.01
	n := len(p.lines)
	if y < p.lines[0].b-eps || y > p.lines[n-1].a+eps {
		return y, false // (not in it)
	}
	c := 0 // its first line in the column
	for c < n && p.lines[c].a < cur-eps {
		c++
	}
	k := c // the first after the break
	for k < n && p.lines[k].b <= y+eps {
		k++
	}
	if k >= n || k == c {
		return y, false
	}
	least := c + p.orphans
	if k < least {
		if c == 0 && p.lines[0].a > cur+eps {
			return p.lines[0].a, false // (none of it, then)
		}
		return y, true
	}
	if to := max(n-p.widows, least); to < k {
		return p.lines[to-1].b, false
	}
	return y, false
}

// splits says whether content may break between columns inside c.
func splits(c *Box) bool {
	s := c.Style
	if len(c.Children) == 1 && c.Children[0].vwrap {
		return false // (its lines go the other way)
	}
	return c.Kind == Block && c.Replaced == nil && c.cols == nil && (s.OverflowX == "visible" || s.OverflowX == "clip") &&
		(s.OverflowY == "visible" || s.OverflowY == "clip") && !sizeContained(s)
}

// beside says whether b's children are laid out in some way other than one
// below the other (or b's rows, or cells).
func beside(b *Box) bool {
	return isFlex(b) || isGrid(b) || isTable(b) || rowish(dk(b))
}

// sizeContained says whether a box has size containment (which makes it
// monolithic).
func sizeContained(s *style.Style) bool {
	_, block := s.Containment()
	return block
}

func forcedBreak(k string) bool { return k == "column" || k == "always" }
func avoidBreak(k string) bool  { return k == "avoid" || k == "avoid-column" }

// add notes the breaks in b (at oy): its lines and its blocks.
func (bk *breaks) add(b *Box, oy float32) {
	var ls []*Line
	for _, ln := range b.Lines {
		if !ln.Empty {
			ls = append(ls, ln)
		}
	}
	pa := para{orphans: linesKept(b.Style, "orphans"), widows: linesKept(b.Style, "widows")}
	for i, ln := range ls {
		from, to := oy+ln.Y, oy+ln.Y+ln.H
		if bk.trim != nil { // (what's trimmed is cut off at a break, as a margin is)
			over, under := bk.trim(b, ln)
			from, to = from+over, to-under
			if i > 0 {
				bk.gaps = append(bk.gaps, span{pa.lines[i-1].b, from})
			}
		}
		pa.lines = append(pa.lines, span{from, to})
	}
	bk.mono = append(bk.mono, pa.lines...)
	if len(ls) > 1 && (pa.orphans > 1 || pa.widows > 1) {
		bk.paras = append(bk.paras, pa)
	}
	if beside(b) {
		bk.addBeside(b, oy)
		return
	}
	bk.inlineFloats(b, oy)
	var prev *Box
	floated := float32(-1e6) // how far down floats since prev go
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) || c.legend {
			continue
		}
		y := oy + c.Y
		if c.span != nil {
			prev = nil
			continue
		}
		if isFloat(c) {
			bk.float(c, oy, y)
			floated = max(floated, y+c.H+max(0, c.M[2]))
			continue
		}
		if prev != nil {
			pb := oy + prev.Y + prev.H
			if floated > pb { // (floats between them aren't cut off)
				pb = min(floated, y)
			}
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
		bk.inside(c, oy, y)
		prev, floated = c, -1e6
	}
}

// addBeside is add for b whose children may be beside each other: where one
// can't break, none does.
func (bk *breaks) addBeside(b *Box, oy float32) {
	low, after := float32(-1e6), false // how far down those so far go, and whether there's to be a break after them
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) {
			continue
		}
		y := oy + c.Y
		if low > -1e6 && y >= low-0.01 {
			if after || forcedBreak(c.Style.Breaks.Before) {
				bk.forced = append(bk.forced, y)
			} else if avoidBreak(c.Style.Breaks.Before) {
				bk.mono = append(bk.mono, span{low - 1, y + 1})
			}
			after = false
		}
		low = max(low, y+c.H)
		after = after || forcedBreak(c.Style.Breaks.After)
		bk.inside(c, oy, y)
	}
}

// float notes the breaks in float c, a child of a box at oy, itself at y:
// not in its margins, nor between them and it.
func (bk *breaks) float(c *Box, oy, y float32) {
	bk.inside(c, oy, y)
	if m := c.M[0]; m > 0 {
		bk.mono = append(bk.mono, span{y - m, y + min(1, c.H)})
	}
	if m := c.M[2]; m > 0 {
		bk.mono = append(bk.mono, span{y + max(0, c.H-1), y + c.H + m})
	}
}

// inlineFloats notes the breaks in the floats in the inline boxes b, at oy,
// holds.
func (bk *breaks) inlineFloats(b *Box, oy float32) {
	for _, c := range b.Children {
		y := oy + c.Y
		switch {
		case c.Kind == Inline && !bk.abs:
			bk.inlineFloats(c, y)
		case c.Kind == Inline:
			bk.inlineFloats(c, oy)
		case b.Kind == Inline && c.Kind == Block && isFloat(c):
			bk.float(c, oy, y)
		}
	}
}

// inside notes the breaks in c, a child of a box at oy, itself at y.
func (bk *breaks) inside(c *Box, oy, y float32) {
	if !splits(c) {
		bk.mono = append(bk.mono, span{y, y + c.H})
		return
	}
	if avoidBreak(c.Style.Breaks.Inside) {
		bk.soft = append(bk.soft, span{y, y + c.H})
	}
	// Not inside its borders and padding, nor between them and what's in
	// it.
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
	if end == bk.end && bk.low > cur+eps && bk.low-cur <= h+eps {
		return bk.low, -1 // (the margin after it all needs no room)
	}
	y := cur + h
	for range 64 {
		moved := false
		bad := false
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
		for i := range bk.paras {
			to, b := bk.paras[i].cut(cur, y)
			if bad = bad || b; abs(to-y) > eps {
				y, moved = to, true
			}
		}
		for _, m := range bk.soft {
			if m.a < y-eps && y < m.b-eps {
				if m.a > cur+eps {
					y, moved = m.a, true
				} else {
					bad = true
				}
			}
		}
		if !moved {
			bk.bad = bk.bad || bad
			break
		}
	}
	if y >= end-eps {
		return end, -1
	}
	if cur < bk.lead-eps && y <= bk.lead+eps {
		bk.bad = true // (a column of nothing but the margin it all starts with)
	}
	return bk.cut(y)
}

// floatsLow is where the lowest margin of a float in b's flow ends.
func floatsLow(b *Box, oy float32) (low float32) {
	for _, c := range b.Children {
		if y := oy + c.Y; isFloat(c) {
			low = max(low, y+c.H+c.M[2])
		} else if c.Kind == Block && !outOfFlow(c) && !bfcRoot(c, false) {
			low = max(low, floatsLow(c, y))
		}
	}
	return low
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
	b.cols.highest(b)
	return h
}

// highest moves b's first baseline to the highest of its first columns'
// ones.
func (cs *columns) highest(b *Box) {
	if b.Baseline < 0 || len(cs.pieces) < 2 {
		return
	}
	seen := make([]bool, len(cs.pieces))
	top := cs.pieces[0].out
	note := func(y, base float32) {
		k := 0
		for k+1 < len(cs.pieces) && cs.pieces[k+1].start <= y+0.01 {
			k++
		}
		if p := cs.pieces[k]; !seen[k] && p.out == top {
			seen[k] = true
			b.Baseline = min(b.Baseline, base-p.start+p.out)
		}
	}
	var walk func(x *Box, y float32)
	walk = func(x *Box, y float32) {
		for _, ln := range x.Lines {
			if !ln.Empty {
				note(y+ln.Y, y+ln.Y+ln.Baseline)
			}
		}
		for _, c := range x.Children {
			switch {
			case c.Kind != Block || outOfFlow(c) || c.legend || spanner(c):
			case splits(c) && !beside(c):
				walk(c, y+c.Y)
			case c.Baseline >= 0:
				note(y+c.Y, y+c.Y+c.Baseline)
			}
		}
	}
	walk(b, 0)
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
	end := top
	for _, ln := range b.Lines {
		y := oy + ln.Y + ln.H
		if trim != nil && !ln.Empty {
			_, under := trim(b, ln)
			y -= under
		}
		end = max(end, y)
	}
	end = max(end, lowest(b, oy, room != nil))
	low := max(end, floatsLow(b, oy)) // (a float's margin does need room)
	if end <= top || room == nil {
		end = max(end, top+flowH) // (with the margin after it)
	}
	flowH = end - top
	bk := breaks{abs: room != nil, trim: trim, low: low, end: end}
	if room == nil {
		for _, c := range b.Children {
			if !outOfFlow(c) {
				if c.Kind == Block && len(b.Lines) == 0 && !c.Style.Multicol.Span && !c.spanned {
					bk.lead = c.Y
				}
				break
			}
		}
	}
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
	used := float32(0) // how tall the last ones were made
	set := func(start, end, ownH float32, final bool) ([]float32, float32) {
		flowH := end - start
		var h float32
		fits := func(h float32) bool { return bk.fits(fill, start, end, h, n) }
		even := false // shared out evenly, as tall as that makes them
		if b.Style.Multicol.Fill == "auto" && ownH >= 0 && final {
			h = ownH
		} else {
			lo, hi := flowH/float32(n), max(flowH, 1)
			if fits(lo) {
				hi, even = lo, true
			}
			for range 24 {
				if hi-lo < 0.25 {
					break
				}
				mid := (lo + hi) / 2
				if fits(mid) {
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
		if used = most; even || b.Style.Multicol.Fill == "auto" && final || ownH >= 0 && len(starts) > n {
			// (or there's more than there's room for: each is filled)
			used = max(most, h)
		}
		if ownH >= 0 && final {
			most = ownH
		} else if even {
			most = max(most, h)
		}
		return starts, most
	}
	cs := &columns{w: cw, gap: gap, n: n}
	if b.Style.ColumnCount > 0 {
		cs.count = n // (else as many as are used)
	}
	// Right to left, the first column's on the right.
	if b.Style.Direction == "rtl" {
		cs.rtl, cs.right = true, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]
	}
	colAt := cs.at
	b.cols = cs
	rowH, wrap := columnRows(b, ownH)
	cs.full = !wrap && (ownH >= 0 || rowH >= 0) && b.Style.Multicol.Fill == "auto" && room == nil
	if rowH >= 0 && !wrap && room == nil && (ownH < 0 || rowH < ownH) {
		ownH = rowH
	}
	// Sets of columns, between the spanners.
	sps := spannersIn(b, oy, room != nil, nil)
	if wrap {
		return cs.inRows(b, &bk, sps, top, end, oy, rowH, ownH, n, colAt, fill)
	}
	if len(sps) == 0 && room == nil {
		starts, most := set(top, end, ownH, true)
		for k, st := range starts {
			cs.pieces = append(cs.pieces, piece{st, colAt(k), top, nil, 0, 0, false})
		}
		cs.h = most
		cs.sets = []colSet{{0, len(starts), top, most, false, used}}
		cs.goOn(&bk)
		b.gaps = columnGaps(b)
		return most
	}
	out, from := top, top // where the next set goes, and where its content starts
	final := false        // it's the last set
	addSet := func(to, cut float32) {
		first, last := from, to-cut
		if last <= first+0.01 {
			return
		}
		if !anythingIn(b, oy, from, to, room != nil) { // (nothing in it but margins)
			if final && room == nil {
				first += (last - first) * float32(n-1) / float32(n)
			}
			out += last - first
			return
		}
		left := float32(-1)
		if ownH >= 0 && room == nil {
			left = max(1, ownH-(out-top))
		}
		starts, most := set(first, last, left, final)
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
			cs.sets = append(cs.sets, colSet{len(cs.pieces), k, out, m, true, m})
			for i, st := range ss[:k] {
				cs.pieces = append(cs.pieces, piece{st, colAt(i), out, nil, 0, 0, false})
			}
			if k == len(ss) {
				out += m
				return
			}
			first, out = ss[k], next
			starts, most = set(first, last, -1, false)
			try = -1
		}
		cs.sets = append(cs.sets, colSet{len(cs.pieces), len(starts), out, most, true, used})
		for k, st := range starts {
			cs.pieces = append(cs.pieces, piece{st, colAt(k), out, nil, 0, 0, false})
		}
		if cs.h == 0 {
			cs.h = most
		}
		out += most
	}
	for _, sp := range sps {
		at, h := sp.from(), sp.to()-sp.from()
		addSet(at, sp.b.span.cut)
		if room != nil {
			if left, next := room(out); h > left {
				out = next
			}
		}
		cs.pieces = append(cs.pieces, piece{at, 0, out, sp.b, 0, 0, false})
		out += h
		from = sp.to()
	}
	final = true
	addSet(max(end, from), 0)
	cs.goOn(&bk)
	b.gaps = columnGaps(b)
	return out - top
}

// columnRows says whether multicol box b's columns go on in rows, and how tall
// a row is (< 0: as its columns need), its content ownH tall (< 0: auto).
func columnRows(b *Box, ownH float32) (h float32, wrap bool) {
	s := b.Style
	h = -1
	if s.ColumnHeight.Kind == style.Fixed {
		h = s.ColumnHeight.Resolve(0)
	}
	switch s.Multicol.Wrap {
	case "wrap":
		if h < 0 {
			h = ownH
		}
		return h, true
	case "nowrap":
		return h, false
	}
	return h, h >= 0
}

// inRows cuts b's content, from top to end, into rows of n columns, rowH
// tall (< 0: as tall as they need), one below the other; between them
// spanners. A spanner goes on over the rows it's too tall for, and starts
// a new one if there's no room for it in one that's begun.
func (cs *columns) inRows(b *Box, bk *breaks, sps []spanAt, top, end, oy, rowH, ownH float32, n int, colAt func(int) float32, fill func(start, end, h float32) ([]float32, float32)) float32 {
	gap := b.Style.Font.Size // normal: 1em
	if b.Style.RowGap.Kind != style.Normal {
		gap = max(0, b.Style.RowGap.Resolve(max(0, ownH)))
	}
	const eps = 0.01
	auto := b.Style.Multicol.Fill == "auto"
	at, row := top, top // where what's next goes, and its row starts
	low, apart := top, true
	full := top // where the last set's columns end, filling their row
	next := func() {
		h := rowH
		if h < 0 {
			h = at - row
		}
		cs.rows = append(cs.rows, [2]float32{row + h, row + h + gap})
		row += h + gap
		at = row
	}
	// room is what's left of the row at at, going on to the next one if
	// that's nothing.
	room := func() float32 {
		if rowH < 0 {
			return 1e6
		}
		for try := 0; at > row+max(rowH-eps, 0) && at > row+eps && try < 10000; try++ {
			was := at
			next()
			at = max(at, was)
		}
		return rowH - (at - row)
	}
	add := func(to, cut, from float32) {
		first, last := from, to-cut
		if last <= first+eps {
			return
		}
		if !anythingIn(b, oy, from, to, bk.abs) {
			at += last - first
			return
		}
		for range 10000 {
			h := room()
			starts, most := fill(first, last, h)
			used := h
			more := len(starts) > n
			stop := last
			if more {
				stop = starts[n]
			}
			if (!more || rowH < 0) && (!auto || to < end) { // (before a spanner, always)
				starts, most = bk.evenly(fill, first, stop, h, n)
				used = most
			} else if more && !auto && bk.allForced(starts[1:n+1]) {
				_, used = fill(first, stop, h) // (it's as tall as what's in it, then)
			}
			tall := h
			if rowH < 0 {
				tall = most
			}
			k := min(n, len(starts))
			cs.sets = append(cs.sets, colSet{len(cs.pieces), k, at, tall, apart, min(used, tall)})
			for i, st := range starts[:k] {
				cs.pieces = append(cs.pieces, piece{st, colAt(i), at, nil, 0, 0, false})
			}
			apart = false
			if cs.h == 0 {
				cs.h = tall
			}
			if !more {
				full = at + tall
				at += min(most, tall)
				return
			}
			low = max(low, at+tall)
			first = stop
			if rowH >= 0 {
				at = row + rowH
			} else {
				at += tall
			}
			next()
		}
	}
	from := top
	for _, sp := range sps {
		begun := len(cs.sets)
		start, tall := sp.from(), sp.to()-sp.from()
		add(start, sp.b.span.cut, from)
		sets, was := len(cs.sets), at
		if h := room(); tall > h+eps && at > row+eps && rowH >= 0 {
			next()
		}
		if sets > begun && at == was { // (its columns end at the spanner)
			s := &cs.sets[sets-1]
			s.h = at - s.top
		}
		cs.pieces = append(cs.pieces, piece{start, 0, at, sp.b, 0, 0, false})
		at += tall
		low = max(low, at)
		from, apart = sp.to(), true
	}
	add(max(end, from), 0, from)
	low = max(low, full)
	if rowH >= 0 {
		low = max(low, row+rowH)
	}
	cs.goOn(bk)
	b.gaps = columnGaps(b)
	return low - top
}

// evenly cuts content from start to end into n columns as short as they
// can be, at most h tall.
func (bk *breaks) evenly(fill func(start, end, h float32) ([]float32, float32), start, end, h float32, n int) ([]float32, float32) {
	fits := func(h float32) bool { return bk.fits(fill, start, end, h, n) }
	lo, hi := (end-start)/float32(n), min(h, max(end-start, 1))
	if fits(lo) {
		hi = lo
	}
	for range 24 {
		if hi-lo < 0.25 {
			break
		}
		mid := (lo + hi) / 2
		if fits(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return fill(start, end, hi)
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
	was := pt.span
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
			if p.low > 0 {
				y1 = min(y1, b.Y+max(p.stop, p.low))
			}
		}
		pt.dx, pt.dy = dx+p.x, dy+p.out-st
		pt.pushClip(-far, y0, 2*far, y1-y0)
		pt.span = p.span
		f()
		pt.popClip()
		if p.tailed() && pt.hit == nil && !pt.ink && pt.tail == nil {
			pt.tail = &tail{b.Y + p.stop, p.low - p.stop}
			pt.pushClip(-far, b.Y+p.stop, 2*far, p.low-p.stop)
			f()
			pt.popClip()
			pt.tail = nil
		}
	}
	pt.span = was
	pt.dx, pt.dy = dx, dy
}

// columnGaps is where the gaps between b's columns, and between its rows
// of columns, are: nil if nothing's drawn in them.
func columnGaps(b *Box) *gapMap {
	if !b.Style.HasRules() {
		return nil
	}
	cs := b.cols
	m := &gapMap{joined: true}
	left := b.B[3] + b.P[3]
	n := cs.count
	for _, s := range cs.sets {
		n = max(n, s.n)
	}
	x := func(v float32) float32 {
		if cs.rtl {
			return left + cs.right - v
		}
		return left + v
	}
	pitch := cs.w + cs.gap
	for k := 1; k < n; k++ {
		if len(cs.sets) == 0 {
			break
		}
		g := gutter{from: x(float32(k)*pitch - cs.gap), to: x(float32(k) * pitch), line: k - 1}
		for _, s := range cs.sets {
			i := len(g.segs)
			if k >= cs.n && i > 0 && s.apart {
				g.segs[i-1].to = s.top + s.h // (past where a spanner goes)
				continue
			}
			sg := gapSeg{from: s.top, to: s.top + s.h, near: k-1 < s.n, far: k < s.n, cross: -1, crossFirst: -1, crossLast: -1}
			if i > 0 {
				if last := &g.segs[i-1]; s.apart {
					last.cut = true
				} else {
					last.cross = cs.rowAt(s.top)
				}
			}
			// (one that ends at a gap between rows meets it, whatever's
			// on the other side)
			for j, r := range cs.rows {
				if abs(r[1]-sg.from) < 0.01 {
					sg.crossFirst, sg.pad[0] = j, r[1]-r[0]
				}
				if abs(r[0]-sg.to) < 0.01 {
					sg.crossLast, sg.pad[1] = j, r[1]-r[0]
				}
			}
			g.segs = append(g.segs, sg)
		}
		m.gaps[0] = append(m.gaps[0], g)
	}
	// in is how many columns the row after gap i has.
	in := func(i int) int {
		most := 0
		for _, s := range cs.sets {
			if (i < 0 || s.top >= cs.rows[i][1]-0.01) && (i+1 >= len(cs.rows) || s.top < cs.rows[i+1][0]+0.01) {
				most = max(most, s.n)
			}
		}
		return most
	}
	for i, r := range cs.rows {
		g := gutter{from: r[0], to: r[1], flat: true, back: cs.rtl, line: i}
		up, down := in(i-1), in(i)
		for k := range n {
			s := gapSeg{from: x(float32(k) * pitch), to: x(float32(k)*pitch + cs.w), near: k < up, far: k < down, cross: k, crossFirst: -1, crossLast: -1}
			if k == n-1 {
				s.cross = -1
			}
			g.segs = append(g.segs, s)
		}
		m.gaps[1] = append(m.gaps[1], g)
	}
	return m
}

// rowAt is which gap between rows ends at y (-1: none).
func (cs *columns) rowAt(y float32) int {
	for i, r := range cs.rows {
		if abs(r[1]-y) < 0.01 {
			return i
		}
	}
	return -1
}

// extentPast is how far c's content reaches below its box.
func extentPast(c *Box) float32 { return max(0, extent(c)-(c.Y+c.H)) }

// inColumn says whether c, in multicol box a, is in its columns: what's
// placed from a's edges isn't.
func inColumn(a, c *Box) bool {
	if !isAbs(c) || c.Style.Inset[0].Kind == style.Auto && c.Style.Inset[2].Kind == style.Auto {
		return true
	}
	return containingBlock(c) != a
}

// flip turns b's columns over with what's in them (flipBlock): the last's
// the first of what's laid out.
func (cs *columns) flip(b *Box) {
	n := len(cs.pieces)
	out := make([]piece, n)
	for k, p := range cs.pieces {
		start := float32(-1e6) // (what's past the last column's in it)
		if k+1 < n {
			start = b.H - cs.pieces[k+1].start
		}
		out[n-1-k] = piece{start, p.x, start + p.start - p.out, p.span, 0, 0, false}
	}
	cs.pieces = out
	for i, s := range cs.sets {
		cs.sets[i].first, cs.sets[i].top = n-s.first-s.n, b.H-s.top-s.h
	}
	for i, r := range cs.rows {
		cs.rows[i] = [2]float32{b.H - r[1], b.H - r[0]}
	}
	if b.gaps == nil {
		return
	}
	for i := range b.gaps.gaps[0] {
		g := &b.gaps.gaps[0][i]
		g.back = true
		for j := range g.segs {
			g.segs[j].from, g.segs[j].to = b.H-g.segs[j].from, b.H-g.segs[j].to
		}
	}
	for i := range b.gaps.gaps[1] {
		g := &b.gaps.gaps[1][i]
		g.from, g.to = b.H-g.to, b.H-g.from
	}
}

// tail is what's under where the content of a column stops, h tall: only
// what goes on in the next one is painted there.
type tail struct{ y, h float32 }

// long is b as it's painted there: nil if it doesn't go on.
func (t *tail) long(b *Box) *Box {
	if b.Y > t.y-0.01 || b.Y+b.H < t.y+0.01 || !splits(b) {
		return nil
	}
	c := *b
	c.H += t.h
	return &c
}

// parted is ps with the boxes that go on from one column to the next cut
// where they do.
func parted(ps []part) []part {
	var out []part
	for i, p := range ps {
		if p.f != nil || p.inside && !p.run || p.b == nil {
			if out != nil {
				out = append(out, p)
			}
			continue
		}
		cut := p.columns()
		if out == nil {
			if len(cut) == 1 && cut[0] == p {
				continue
			}
			out = append(out, ps[:i]...)
		}
		out = append(out, cut...)
	}
	if out == nil {
		return ps
	}
	return out
}

// columns are p's parts in the columns it's in.
func (p part) columns() []part {
	out := []part{p}
	if p.run && p.b.cols != nil {
		out = p.b.cols.cut(p.b, p)
	}
	for b := p.b; b != nil; {
		up := Holder(b)
		if up == nil {
			break
		}
		if up.cols == nil || !inColumn(up, b) {
			b = up
			continue
		}
		var cut []part
		for _, q := range out {
			cut = append(cut, up.cols.cut(up, q)...)
		}
		out, b = cut, up
	}
	return out
}

// cut are q's parts in the columns of b.
func (cs *columns) cut(b *Box, q part) []part {
	const eps = 0.01
	var out []part
	at := func(y float32) {
		part := q
		part.y, part.h = y, 0
		out = append(out, part)
	}
	bare := false      // there's been nothing of it since what's in it spans
	low := float32(-1) // how far down what overflows it goes, once asked
	for k, p := range cs.pieces {
		if p.span != nil {
			if within(q.b, p.span) {
				return []part{q}
			}
			// What it's in doesn't show there, but does on either side,
			// if only as a line.
			if within(p.span, q.b) {
				if bare || len(out) == 0 {
					at(max(q.y, b.Y+p.start))
				}
				bare = true
			}
			continue
		}
		from, to := b.Y+p.start, float32(1e7)
		if k+1 < len(cs.pieces) {
			to = b.Y + cs.pieces[k+1].start
			if sp := cs.pieces[k+1].span; sp != nil && sp.span != nil {
				to -= sp.span.cut
			}
		}
		if k == 0 {
			from = min(from, q.y)
		}
		y0, y1 := max(q.y, from), min(q.y+q.h, to)
		if y1 < y0-eps || y1 <= y0+eps && !(q.h <= eps && q.y >= from-eps && q.y < to-eps) {
			if len(out) > 0 && !bare && q.b.X == q.x && q.b.Y == q.y {
				if low < 0 {
					low = bottomOf(q.b)
				}
				if low > from+eps {
					at(from) // (what overflows it goes on, and it with that)
				}
			}
			continue
		}
		part := q
		part.y, part.h = y0, max(0, y1-y0)
		if p.low > 0 && q.b.X == q.x && q.y+q.h > b.Y+p.stop+eps && splits(q.b) {
			if q.y >= b.Y+p.stop-eps {
				continue // (it's in the next one)
			}
			part.h = max(0, b.Y+max(p.low, p.stop)-y0)
		}
		out = append(out, part)
		bare = false
	}
	if bare {
		at(q.y + q.h)
	}
	if len(out) == 0 {
		return []part{q}
	}
	return out
}

// fits says whether what's from start to end goes into n columns h tall, with
// good breaks between them.
func (bk *breaks) fits(fill func(start, end, h float32) ([]float32, float32), start, end, h float32, n int) bool {
	bk.bad = false
	s, _ := fill(start, end, h)
	return len(s) <= n && !bk.bad
}

// at is how far across column k is.
func (cs *columns) at(k int) float32 {
	if cs.rtl {
		return cs.right - cs.w - float32(k)*(cs.w+cs.gap)
	}
	return float32(k) * (cs.w + cs.gap)
}

// moreColumns gives multicol boxes the columns that placed boxes in them,
// abs, take past the end of the rest.
func moreColumns(abs []*Box) {
	in := map[*Box][]*Box{}
	ends := map[*Box]float32{} // how far down in the page they show
	for _, c := range abs {
		end := float32(1e7)
		for b := c; b != nil; {
			up := Holder(b)
			if up == nil {
				break
			}
			if up.cols != nil && inColumn(up, b) {
				if up.cols.full {
					in[up] = append(in[up], c)
					ends[c] = end
				}
				break
			}
			if up.Kind != Inline && up.Style != nil && up.Style.OverflowY != "visible" {
				end = min(end, up.Y+up.H)
			}
			b = up
		}
	}
	for m, abs := range in {
		m.cols.goOnTo(m, abs, ends)
	}
}

func (cs *columns) goOnTo(m *Box, abs []*Box, ends map[*Box]float32) {
	n := len(cs.pieces)
	for n > 1 && cs.pieces[n-1].added {
		n--
	}
	if n == 0 || len(cs.sets) == 0 {
		return
	}
	s := &cs.sets[len(cs.sets)-1]
	s.n -= len(cs.pieces) - n
	cs.pieces = cs.pieces[:n]
	if s.first+s.n != n || s.used < 1 {
		return // (a spanner's last)
	}
	bk, low := breaks{abs: true}, float32(0)
	for _, c := range abs {
		bk.inside(c, -m.Y, c.Y-m.Y)
		low = max(low, min(bottomOf(c), ends[c])-m.Y)
	}
	bk.merge()
	last := cs.pieces[n-1]
	for len(cs.pieces) < 1000 {
		_, next := bk.at(last.start, s.used, low)
		if next <= last.start {
			break
		}
		last = piece{start: next, x: cs.at(s.n), out: last.out, added: true}
		cs.pieces = append(cs.pieces, last)
		s.n++
	}
	if len(cs.pieces) > n {
		cs.goOn(&bk)
		m.gaps = columnGaps(m)
	}
}

// bottomOf is how far down c goes in the page, with what overflows it that
// breaks.
func bottomOf(c *Box) float32 {
	low := c.Y + c.H
	if splits(c) && c.Style.OverflowY == "visible" {
		low = max(low, lowest(c, 0, true))
		for _, ln := range c.Lines {
			if !ln.Empty {
				low = max(low, ln.Y+ln.H)
			}
		}
	}
	return low
}

// allForced says whether the breaks at ys are all forced ones.
func (bk *breaks) allForced(ys []float32) bool {
	for _, y := range ys {
		if !slices.ContainsFunc(bk.forced, func(f float32) bool { return abs(f-y) < 0.01 }) {
			return false
		}
	}
	return true
}
