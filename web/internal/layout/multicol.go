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
	apart    bool // it's not just after the row before: there's a spanner between
}

// spanner says whether c, in a multicol box, spans its columns.
func spanner(c *Box) bool {
	return c.Style != nil && c.Style.Multicol.Span && c.Kind == Block && !outOfFlow(c)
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
	mono, gaps []span
	forced     []float32
	paras      []para
	abs        bool // boxes and lines are where they are in the page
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

// cut is where to break p instead of at y, in a column from cur.
func (p *para) cut(cur, y float32) float32 {
	const eps = 0.01
	n := len(p.lines)
	if y < p.lines[0].b-eps || y > p.lines[n-1].a+eps {
		return y // (not in it)
	}
	c := 0 // its first line in the column
	for c < n && p.lines[c].a < cur-eps {
		c++
	}
	k := c // the first after the break
	for k < n && p.lines[k].b <= y+eps {
		k++
	}
	ok := func(k int) bool { return k-c >= p.orphans && n-k >= p.widows }
	if k >= n || ok(k) {
		return y
	}
	for i := k; i > c; i-- {
		if ok(i) {
			return p.lines[i-1].b
		}
	}
	if c == 0 && p.lines[0].a > cur+eps {
		return p.lines[0].a // (none of it, then)
	}
	for i := k + 1; i < n; i++ {
		if ok(i) {
			return p.lines[i-1].b
		}
	}
	return p.lines[n-1].b
}

// splits says whether content may break between columns inside c.
func splits(c *Box) bool {
	s := c.Style
	if len(c.Children) == 1 && c.Children[0].vwrap {
		return false // (its lines go the other way)
	}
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
		for i := range bk.paras {
			if to := bk.paras[i].cut(cur, y); abs(to-y) > eps {
				y, moved = to, true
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
			case splits(c):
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
	set := func(start, end, ownH float32, final bool) ([]float32, float32) {
		flowH := end - start
		var h float32
		if b.Style.Multicol.Fill == "auto" && ownH >= 0 && final {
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
		if ownH >= 0 && final {
			most = ownH
		}
		return starts, most
	}
	cs := &columns{w: cw, gap: gap, n: n}
	if b.Style.ColumnCount > 0 {
		cs.count = n // (else as many as are used)
	}
	// Right to left, the first column's on the right.
	colAt := func(k int) float32 { return float32(k) * (cw + gap) }
	if b.Style.Direction == "rtl" {
		cs.rtl, cs.right = true, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]
		colAt = func(k int) float32 { return cs.right - cw - float32(k)*(cw+gap) }
	}
	b.cols = cs
	rowH, wrap := columnRows(b, ownH)
	if rowH >= 0 && !wrap && room == nil && (ownH < 0 || rowH < ownH) {
		ownH = rowH
	}
	// Sets of columns, between the spanners.
	var sps []*Box
	for _, c := range b.Children {
		if spanner(c) {
			sps = append(sps, c)
		}
	}
	if wrap {
		return cs.inRows(b, &bk, sps, top, end, oy, rowH, ownH, n, colAt, fill)
	}
	if len(sps) == 0 && room == nil {
		starts, most := set(top, end, ownH, true)
		for k, st := range starts {
			cs.pieces = append(cs.pieces, piece{st, colAt(k), top})
		}
		cs.h = most
		cs.sets = []colSet{{0, len(starts), top, most, false}}
		b.gaps = columnGaps(b)
		return most
	}
	out, from := top, top // where the next set goes, and where its content starts
	final := false        // it's the last set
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
			cs.sets = append(cs.sets, colSet{len(cs.pieces), k, out, m, true})
			for i, st := range ss[:k] {
				cs.pieces = append(cs.pieces, piece{st, colAt(i), out})
			}
			if k == len(ss) {
				out += m + (to - last)
				return
			}
			first, out = ss[k], next
			starts, most = set(first, last, -1, false)
			try = -1
		}
		cs.sets = append(cs.sets, colSet{len(cs.pieces), len(starts), out, most, true})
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
	final = true
	addSet(max(end, from))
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
func (cs *columns) inRows(b *Box, bk *breaks, sps []*Box, top, end, oy, rowH, ownH float32, n int, colAt func(int) float32, fill func(start, end, h float32) ([]float32, float32)) float32 {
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
	add := func(to float32, from float32) {
		first, last := to, from
		for _, ln := range b.Lines {
			if y := oy + ln.Y; y >= from-eps && y+ln.H <= to+eps {
				first, last = min(first, y), max(last, y+ln.H)
			}
		}
		for _, c := range b.Children {
			if y := oy + c.Y; c.Kind == Block && !isAbs(c) && !c.legend && !spanner(c) && y >= from-eps && y < to {
				first, last = min(first, y), max(last, y+c.H)
			}
		}
		if last <= first+eps {
			return
		}
		for range 10000 {
			h := room()
			starts, most := fill(first, last, h)
			more := len(starts) > n
			stop := last
			if more {
				stop = starts[n]
			}
			if (!more || rowH < 0) && (!auto || to < end) { // (before a spanner, always)
				starts, most = evenly(fill, first, stop, h, n)
			}
			tall := h
			if rowH < 0 {
				tall = most
			}
			k := min(n, len(starts))
			cs.sets = append(cs.sets, colSet{len(cs.pieces), k, at, tall, apart})
			for i, st := range starts[:k] {
				cs.pieces = append(cs.pieces, piece{st, colAt(i), at})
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
		add(oy+sp.Y, from)
		sets, was := len(cs.sets), at
		if h := room(); sp.H > h+eps && at > row+eps && rowH >= 0 {
			next()
		}
		if sets > begun && at == was { // (its columns end at the spanner)
			s := &cs.sets[sets-1]
			s.h = at - s.top
		}
		cs.pieces = append(cs.pieces, piece{oy + sp.Y, 0, at})
		at += sp.H
		low = max(low, at)
		from, apart = oy+sp.Y+sp.H, true
	}
	add(max(end, from), from)
	low = max(low, full)
	if rowH >= 0 {
		low = max(low, row+rowH)
	}
	b.gaps = columnGaps(b)
	return low - top
}

// evenly cuts content from start to end into n columns as short as they
// can be, at most h tall.
func evenly(fill func(start, end, h float32) ([]float32, float32), start, end, h float32, n int) ([]float32, float32) {
	lo, hi := (end-start)/float32(n), min(h, max(end-start, 1))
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
		out[n-1-k] = piece{start, p.x, start + p.start - p.out}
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
