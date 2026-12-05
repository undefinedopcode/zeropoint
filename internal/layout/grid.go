package layout

// CSS grid layout, after taffy's compute/grid (mod.rs, placement.rs,
// implicit_grid.rs, explicit_grid.rs, alignment.rs). Only row-major sparse
// auto-placement, unnamed lines and plain track lists are supported.

// ozPlacement is one end of an item's placement in origin-zero lines.
type ozPlacement struct {
	kind uint8 // ozkAuto, ozkLine, ozkSpan
	v    int
}

const (
	ozkAuto uint8 = iota
	ozkLine
	ozkSpan
)

type ozLine [2]ozPlacement

func lineOf(p Placement) ozLine {
	switch {
	case p.Start > 0 && p.End > 0:
		return ozLine{{ozkLine, p.Start - 1}, {ozkLine, p.End - 1}}
	case p.End > 0 && p.Span > 1:
		return ozLine{{ozkSpan, p.Span}, {ozkLine, p.End - 1}}
	case p.End > 0:
		return ozLine{{}, {ozkLine, p.End - 1}}
	case p.Start > 0 && p.Span > 1:
		return ozLine{{ozkLine, p.Start - 1}, {ozkSpan, p.Span}}
	case p.Start > 0:
		return ozLine{{ozkLine, p.Start - 1}, {}}
	case p.Span > 1:
		return ozLine{{ozkSpan, p.Span}, {}}
	}
	return ozLine{}
}

func (l ozLine) definite() bool { return l[0].kind == ozkLine || l[1].kind == ozkLine }

func (l ozLine) indefiniteSpan() int {
	if l[0].kind == ozkSpan {
		return l[0].v
	}
	if l[1].kind == ozkSpan {
		return l[1].v
	}
	return 1
}

// resolveDefinite is taffy's resolve_definite_grid_lines.
func (l ozLine) resolveDefinite() [2]int {
	s, e := l[0], l[1]
	switch {
	case s.kind == ozkLine && e.kind == ozkLine:
		if s.v == e.v {
			return [2]int{s.v, s.v + 1}
		}
		return [2]int{min(s.v, e.v), max(s.v, e.v)}
	case s.kind == ozkLine && e.kind == ozkSpan:
		return [2]int{s.v, s.v + e.v}
	case s.kind == ozkLine:
		return [2]int{s.v, s.v + 1}
	case s.kind == ozkSpan:
		return [2]int{e.v - s.v, e.v}
	}
	return [2]int{e.v - 1, e.v}
}

// minMaxSpan is taffy's child_min_line_max_line_span.
func (l ozLine) minMaxSpan() (int, int, int) {
	s, e := l[0], l[1]
	if s.kind != ozkLine && e.kind != ozkLine {
		return 0, 0, l.indefiniteSpan()
	}
	var lo, hi int
	switch {
	case s.kind == ozkLine && e.kind == ozkLine:
		if s.v == e.v {
			lo, hi = s.v, s.v+1
		} else {
			lo, hi = min(s.v, e.v), max(s.v, e.v)
		}
	case s.kind == ozkLine && e.kind == ozkSpan:
		lo, hi = s.v, s.v+e.v
	case s.kind == ozkLine:
		lo, hi = s.v, s.v+1
	case s.kind == ozkSpan:
		lo, hi = e.v-s.v, e.v
	default:
		lo, hi = e.v-1, e.v
	}
	return lo, hi, 1
}

type trackCounts struct{ neg, explicit, pos int }

func (c trackCounts) len() int             { return c.neg + c.explicit + c.pos }
func (c trackCounts) startLine() int       { return -c.neg }
func (c trackCounts) endLine() int         { return c.explicit + c.pos }
func (c trackCounts) toTrack(line int) int { return line + c.neg }

// ------------------------------------------------------- cell occupancy --

const (
	unoccupied uint8 = iota
	definitelyPlaced
	autoPlaced
)

type interval struct {
	start, end int
	state      uint8
}

type trackIntervals struct {
	intervals []interval
	cursor    int
	hasCursor bool
}

func (t *trackIntervals) paint(start, end int, state uint8) {
	if start >= end {
		return
	}
	if len(t.intervals) == 0 {
		t.intervals = append(t.intervals, interval{start, end, state})
		return
	}
	if last := &t.intervals[len(t.intervals)-1]; last.end <= start {
		if last.state == state && last.end == start {
			last.end = end
		} else {
			t.intervals = append(t.intervals, interval{start, end, state})
		}
		return
	}
	var result []interval
	for _, iv := range t.intervals {
		if iv.end <= start {
			result = append(result, iv)
		} else if iv.start < start {
			result = append(result, interval{iv.start, start, iv.state})
		}
	}
	if n := len(result); n > 0 && result[n-1].state == state && result[n-1].end == start {
		result[n-1].end = end
	} else {
		result = append(result, interval{start, end, state})
	}
	for _, iv := range t.intervals {
		var trimmed interval
		if iv.start >= end {
			trimmed = iv
		} else if iv.end > end {
			trimmed = interval{end, iv.end, iv.state}
		} else {
			continue
		}
		if n := len(result); n > 0 && result[n-1].state == trimmed.state && result[n-1].end == trimmed.start {
			result[n-1].end = trimmed.end
		} else {
			result = append(result, trimmed)
		}
	}
	t.intervals = result
}

func (t *trackIntervals) collisionExtent(start, end int) (int, bool) {
	for i := len(t.intervals) - 1; i >= 0; i-- {
		iv := t.intervals[i]
		if iv.end <= start {
			break
		}
		if iv.start < end && iv.end > start {
			return iv.end - 1, true
		}
	}
	return 0, false
}

// occupancy is taffy's CellOccupancyMatrix for row-major auto flow: the
// primary axis is columns (0), the secondary rows (1).
type occupancy struct {
	counts [2]trackCounts
	lists  [2][]trackIntervals // [0] per column (painted with row ranges), [1] per row
}

func newOccupancy(cols, rows trackCounts) *occupancy {
	return &occupancy{counts: [2]trackCounts{cols, rows},
		lists: [2][]trackIntervals{make([]trackIntervals, cols.len()), make([]trackIntervals, rows.len())}}
}

func (o *occupancy) expand(rowSpan, colSpan [2]int) {
	for axis, sp := range [2][2]int{colSpan, rowSpan} {
		c := &o.counts[axis]
		negReq := max(-c.neg-sp[0], 0)
		posReq := max(sp[1]-c.endLine(), 0)
		if negReq > 0 {
			o.lists[axis] = append(make([]trackIntervals, negReq), o.lists[axis]...)
		}
		if posReq > 0 {
			o.lists[axis] = append(o.lists[axis], make([]trackIntervals, posReq)...)
		}
		c.neg += negReq
		c.pos += posReq
	}
}

// mark marks the area (columns primary, rows secondary).
func (o *occupancy) mark(primary, secondary [2]int, state uint8) {
	o.expand(secondary, primary)
	if state == autoPlaced && primary[0] < primary[1] && secondary[0] < secondary[1] {
		t := &o.lists[1][o.counts[1].toTrack(secondary[0])]
		if !t.hasCursor || primary[1] > t.cursor {
			t.cursor, t.hasCursor = primary[1], true
		}
	}
	for r := o.counts[1].toTrack(secondary[0]); r < o.counts[1].toTrack(secondary[1]); r++ {
		o.lists[1][r].paint(primary[0], primary[1], state)
	}
	for c := o.counts[0].toTrack(primary[0]); c < o.counts[0].toTrack(primary[1]); c++ {
		o.lists[0][c].paint(secondary[0], secondary[1], state)
	}
}

// collisionJump checks the area for occupied cells along axis (the span
// in axis, against tracks of the other axis); it returns the line just
// past the furthest collision.
func (o *occupancy) collisionJump(axis int, span, otherSpan [2]int) (int, bool) {
	lists := o.lists[1-axis]
	c := o.counts[1-axis]
	lo := max(c.toTrack(otherSpan[0]), 0)
	hi := min(c.toTrack(otherSpan[1]), len(lists))
	best, found := 0, false
	for i := lo; i < hi; i++ {
		if cell, ok := lists[i].collisionExtent(span[0], span[1]); ok {
			if !found || cell > best {
				best = cell
			}
			found = true
		}
	}
	return best + 1, found
}

func (o *occupancy) occupiedTrackJump(axis int, span [2]int) (int, bool) {
	c := o.counts[axis]
	lists := o.lists[axis]
	lo := max(c.toTrack(span[0]), 0)
	hi := min(c.toTrack(span[1]), len(lists))
	for i := hi - 1; i >= lo; i-- {
		if len(lists[i].intervals) > 0 {
			return i - c.neg + 1, true
		}
	}
	return 0, false
}

func (o *occupancy) cursor(rowLine int) (int, bool) {
	i := o.counts[1].toTrack(rowLine)
	if i < 0 || i >= len(o.lists[1]) {
		return 0, false
	}
	return o.lists[1][i].cursor, o.lists[1][i].hasCursor
}

const minOZ, maxOZ = -10000, 10000

func clampSpan(sp [2]int) [2]int {
	s := min(max(sp[0], minOZ), maxOZ-1)
	e := min(max(sp[1], s+1), maxOZ)
	return [2]int{s, e}
}

func (o *occupancy) record(it *gridItem, primary, secondary [2]int, state uint8) {
	primary, secondary = clampSpan(primary), clampSpan(secondary)
	o.mark(primary, secondary, state)
	it.col, it.row = primary, secondary
}

func placeItems(o *occupancy, items []*gridItem, places [][2]ozLine) {
	for i, it := range items {
		p := places[i]
		if p[0].definite() && p[1].definite() {
			o.record(it, p[0].resolveDefinite(), p[1].resolveDefinite(), definitelyPlaced)
		}
	}
	for i, it := range items {
		p := places[i]
		if !(p[1].definite() && !p[0].definite()) {
			continue
		}
		second := p[1].resolveDefinite()
		pos, ok := o.cursor(second[0])
		if !ok {
			pos = o.counts[0].startLine()
		}
		span := p[0].indefiniteSpan()
		for {
			prim := [2]int{pos, pos + span}
			next, hit := o.collisionJump(0, prim, second)
			if !hit {
				o.record(it, prim, second, autoPlaced)
				break
			}
			pos = next
		}
	}
	primIdx, secIdx := o.counts[0].startLine(), o.counts[1].startLine()
	for i, it := range items {
		p := places[i]
		if p[1].definite() {
			continue
		}
		prim, sec := placeIndefinite(o, p, primIdx, secIdx)
		o.record(it, prim, sec, autoPlaced)
		primIdx, secIdx = prim[1], sec[0]
	}
}

func placeIndefinite(o *occupancy, p [2]ozLine, primIdx, secIdx int) ([2]int, [2]int) {
	secSpanN := p[1].indefiniteSpan()
	primStart := o.counts[0].startLine()
	if p[0].definite() {
		prim := p[0].resolveDefinite()
		if prim[0] < primIdx {
			secIdx++
		}
		for {
			sec := [2]int{secIdx, secIdx + secSpanN}
			if next, hit := o.collisionJump(1, sec, prim); hit {
				secIdx = next
				continue
			}
			return prim, sec
		}
	}
	primSpanN := p[0].indefiniteSpan()
	spansAll := primSpanN >= o.counts[0].len()
	for {
		prim := [2]int{primIdx, primIdx + primSpanN}
		sec := [2]int{secIdx, secIdx + secSpanN}
		if prim[1] > o.counts[0].endLine() {
			if primIdx == primStart {
				return prim, sec
			}
			secIdx++
			primIdx = primStart
			continue
		}
		if spansAll {
			if next, hit := o.occupiedTrackJump(1, sec); hit {
				secIdx = next
				primIdx = primStart
				continue
			}
			return prim, sec
		}
		if next, hit := o.collisionJump(0, prim, sec); hit {
			primIdx = next
			continue
		}
		return prim, sec
	}
}

// ------------------------------------------------------------- layout --

func initTracks(counts trackCounts, template, auto []Track, gap f32) []gridTrack {
	tracks := []gridTrack{gutterTrack(gap)}
	implicit := func(i int) gridTrack {
		if len(auto) == 0 {
			return newTrack(Track{})
		}
		return newTrack(auto[((i%len(auto))+len(auto))%len(auto)])
	}
	for i := range counts.neg {
		tracks = append(tracks, implicit(i-counts.neg), gutterTrack(gap))
	}
	n := 0
	for _, t := range template {
		if n < counts.explicit {
			tracks = append(tracks, newTrack(t), gutterTrack(gap))
			n++
		}
	}
	for i := range counts.pos + (counts.explicit - n) {
		tracks = append(tracks, implicit(i), gutterTrack(gap))
	}
	tracks[0].collapse()
	tracks[len(tracks)-1].collapse()
	return tracks
}

func gridLayout(n *Node, in input) output {
	s := n.Style
	pad := s.Padding
	pb := pad.sum()
	minSize, maxSize := resolve2(s.MinSize, in.parent), resolve2(s.MaxSize, in.parent)
	preferred := [2]f32{none, none}
	if in.sizing == inherentSize {
		preferred = resolve2(s.Size, in.parent)
	}
	g := gutter(s)
	inset := pad
	inset.Bottom += g[1]
	inset.Right += g[0]
	insetSum := inset.sum()
	scrollContainer := s.Overflow[0].scrollContainer() || s.Overflow[1].scrollContainer()
	alignContent, justifyContent := s.AlignContent, s.JustifyContent
	if alignContent == ContentNormal {
		alignContent = ContentStretch
	}
	if justifyContent == ContentNormal {
		justifyContent = ContentStretch
	}
	alignItems, justifyItems := s.AlignItems, s.JustifyItems

	var availGrid [2]AvailableSpace
	var outer, innerMin, innerMax, inner [2]f32
	for i := range 2 {
		a := in.avail[i]
		if v := or(in.known[i], preferred[i]); some(v) {
			a = Definite(v)
		}
		a = a.clamp(minSize[i], maxSize[i]).mapDefinite(func(v f32) f32 { return fmax(v, pb[i]) })
		availGrid[i] = a.mapDefinite(func(v f32) f32 { return v - insetSum[i] })
		outer[i] = mMax(mClamp(or(in.known[i], preferred[i]), minSize[i], maxSize[i]), pb[i])
		innerMin[i] = mSub(minSize[i], insetSum[i])
		innerMax[i] = mSub(maxSize[i], insetSum[i])
		inner[i] = mSub(outer[i], insetSum[i])
	}
	if in.run == computeSize && some(outer[0]) && some(outer[1]) {
		return output{size: outer}
	}

	explicit := [2]int{len(s.Columns), len(s.Rows)}
	var items []*gridItem
	var places [][2]ozLine
	for i, c := range n.Children {
		cs := c.Style
		if cs.Display == None {
			continue
		}
		places = append(places, [2]ozLine{lineOf(cs.Column), lineOf(cs.Row)})
		align, justify := cs.AlignSelf, cs.JustifySelf
		if align == AlignNormal {
			align = alignItems
		}
		if justify == AlignNormal {
			justify = justifyItems
		}
		items = append(items, &gridItem{
			node: c, order: i, overflow: cs.Overflow, size: cs.Size, minSize: cs.MinSize, maxSize: cs.MaxSize,
			padding: cs.Padding, margin: cs.Margin, alignSelf: align, justifySelf: justify,
			minContent: [2]f32{none, none}, minimum: [2]f32{none, none}, maxContent: [2]f32{none, none},
		})
	}

	// Estimate the grid's size from the definitely placed items.
	var est [2]trackCounts
	for axis := range 2 {
		lo, hi, span := 0, 0, 0
		for _, p := range places {
			l, h, sp := p[axis].minMaxSpan()
			lo, hi, span = min(lo, max(l, minOZ)), max(hi, min(h, maxOZ)), max(span, sp)
		}
		c := trackCounts{neg: max(-lo, 0), explicit: explicit[axis], pos: max(hi-explicit[axis], 0)}
		if c.len() < span {
			c.pos = span - c.explicit - c.neg
		}
		est[axis] = c
	}
	occ := newOccupancy(est[0], est[1])
	placeItems(occ, items, places)
	counts := occ.counts
	columns := initTracks(counts[0], s.Columns, s.AutoColumns, s.Gap[0])
	rows := initTracks(counts[1], s.Rows, s.AutoRows, s.Gap[1])

	for _, it := range items {
		it.colIdx = [2]int{2 * counts[0].toTrack(it.col[0]), 2 * counts[0].toTrack(it.col[1])}
		it.rowIdx = [2]int{2 * counts[1].toTrack(it.row[0]), 2 * counts[1].toTrack(it.row[1])}
		for axis, tracks := range [2][]gridTrack{columns, rows} {
			for _, t := range it.spanned(axis, tracks) {
				it.crossesFlex[axis] = it.crossesFlex[axis] || t.flexible()
				it.crossesIntrinsic[axis] = it.crossesIntrinsic[axis] || t.hasIntrinsic()
			}
		}
	}

	maxDefinite := func(t *gridTrack, parent f32) f32 { return t.maxFn.definite(parent) }
	baseSize := func(t *gridTrack, _ f32) f32 { return t.base }
	trackSizing(0, innerMin[0], innerMax[0], justifyContent, alignContent, availGrid, inner,
		columns, rows, items, maxDefinite)
	colSum := sumBase(columns)
	if in.run == computeSize && in.need == 1 {
		// Only the width is wanted: the rows needn't be sized (nor the
		// items' heights found).
		w := fmax(mClamp(or(or(in.known[0], preferred[0]), colSum+insetSum[0]), minSize[0], maxSize[0]), pb[0])
		return output{size: [2]f32{w, 0}}
	}
	inner[0] = or(inner[0], colSum)
	for _, it := range items {
		it.areaCached = false
	}
	trackSizing(1, innerMin[1], innerMax[1], alignContent, justifyContent, availGrid, inner,
		rows, columns, items, baseSize)
	rowSum := sumBase(rows)

	styleSize := [2]f32{or(in.known[0], preferred[0]), or(in.known[1], preferred[1])}
	borderBox := func(axis int, sum f32) f32 {
		return fmax(mClamp(or(styleSize[axis], sum+insetSum[axis]), minSize[axis], maxSize[axis]), pb[axis])
	}
	box := [2]f32{borderBox(0, colSum), borderBox(1, rowSum)}
	content := [2]f32{fmax(0, box[0]-insetSum[0]), fmax(0, box[1]-insetSum[1])}
	if in.run == computeSize {
		return output{size: box}
	}
	inner = content

	hasPctCol, hasPctRow := false, false
	for i := range columns {
		hasPctCol = hasPctCol || columns[i].usesPercentage()
	}
	for i := range rows {
		hasPctRow = hasPctRow || rows[i].usesPercentage()
	}
	rerunCols := !some(outer[0]) && hasPctCol
	colChanged := false
	if !rerunCols {
		for _, it := range items {
			if !it.crossesIntrinsic[0] {
				continue
			}
			area := it.areaSize(0, columns, rows, inner, baseSize)
			avail := area
			avail[0] = none
			c := it.contentContribution(0, area, avail, MinContent)
			colChanged = colChanged || !sameOpt(c, it.minContent[0])
			it.areaCache, it.areaCached = area, true
			it.minContent[0], it.maxContent[0], it.minimum[0] = c, none, none
		}
		rerunCols = colChanged
	} else {
		for _, it := range items {
			it.areaCached = false
			it.minContent[0], it.maxContent[0], it.minimum[0] = none, none, none
		}
	}
	rerunRows := !some(outer[1]) && hasPctRow
	rowChanged := false
	if rerunRows {
		for _, it := range items {
			it.areaCached = false
			it.minContent[1], it.maxContent[1], it.minimum[1] = none, none, none
		}
	}
	if rerunCols {
		trackSizing(0, innerMin[0], innerMax[0], justifyContent, alignContent, availGrid, inner,
			columns, rows, items, baseSize)
		if !rerunRows {
			for _, it := range items {
				if !it.crossesIntrinsic[1] {
					continue
				}
				area := it.areaSize(1, rows, columns, inner, baseSize)
				avail := area
				avail[1] = none
				c := it.contentContribution(1, area, avail, MinContent)
				rowChanged = rowChanged || !sameOpt(c, it.minContent[1])
				it.areaCache, it.areaCached = area, true
				it.minContent[1], it.maxContent[1], it.minimum[1] = c, none, none
			}
			rerunRows = rowChanged
		}
	}
	if rerunRows {
		trackSizing(1, innerMin[1], innerMax[1], alignContent, justifyContent, availGrid, inner,
			rows, columns, items, baseSize)
	}
	if colChanged && !hasPctCol {
		box[0] = borderBox(0, sumBase(columns))
		content[0] = fmax(0, box[0]-insetSum[0])
	}
	if rowChanged && !hasPctRow {
		box[1] = borderBox(1, sumBase(rows))
		content[1] = fmax(0, box[1]-insetSum[1])
	}

	alignTracks(content[0], pad.Left, columns, justifyContent)
	alignTracks(content[1], pad.Top, rows, alignContent)

	var overflow Rect
	for _, it := range items {
		area := Rect{
			Top: rows[it.rowIdx[0]+1].offset, Bottom: rows[it.rowIdx[1]].offset,
			Left: columns[it.colIdx[0]+1].offset, Right: columns[it.colIdx[1]].offset,
		}
		overflow = overflow.union(positionItem(it, area, scrollContainer))
	}
	for _, c := range n.Children {
		if c.Style.Display == None {
			hide(c)
		}
	}
	if scrollContainer {
		overflow.Right += pad.Right
		overflow.Bottom += pad.Bottom
	}
	if in.run == performLayout {
		for i, ts := range [2][]gridTrack{columns, rows} {
			n.Tracks[i] = n.Tracks[i][:0]
			for _, t := range ts {
				if !t.gutter {
					n.Tracks[i] = append(n.Tracks[i], float32(t.base))
				}
			}
		}
	}
	return output{size: box, overflow: overflow}
}

func sumBase(tracks []gridTrack) f32 {
	s := f32(0)
	for i := range tracks {
		s += tracks[i].base
	}
	return s
}

func alignTracks(size, origin f32, tracks []gridTrack, align Content) {
	free := size - sumBase(tracks)
	n := 0
	for i := 1; i < len(tracks); i += 2 {
		if !tracks[i].collapsed {
			n++
		}
	}
	mode := alignmentFallback(free, n, align)
	offset := origin
	if n == 0 {
		offset += alignmentOffset(free, n, 0, mode, true)
	}
	seen := false
	for i := range tracks {
		t := &tracks[i]
		isTrack := i%2 == 1 && !t.collapsed
		var o f32
		if isTrack {
			o = alignmentOffset(free, n, 0, mode, !seen)
			seen = true
		}
		t.offset = offset + o
		offset += o + t.base
	}
}

func positionItem(it *gridItem, area Rect, parentScrolls bool) Rect {
	cs := it.node.Style
	cb := [2]f32{area.Right - area.Left, area.Bottom - area.Top}
	pb := cs.Padding.sum()
	inherent := resolve2(cs.Size, cb)
	minS, maxS := resolve2(cs.MinSize, cb), resolve2(cs.MaxSize, cb)
	for i := range 2 {
		minS[i] = mMax(or(minS[i], pb[i]), pb[i])
	}
	align := [2]Align{it.justifySelf, it.alignSelf}
	for i := range 2 {
		if align[i] == AlignNormal {
			if some(inherent[i]) {
				align[i] = AlignStart
			} else {
				align[i] = AlignStretch
			}
		}
	}
	m := cs.Margin
	minus := [2]f32{fmax(cb[0]-m.Left-m.Right, 0), fmax(cb[1]-m.Top-m.Bottom, 0)}
	size := inherent
	for i := range 2 {
		if !some(size[i]) && align[i] == AlignStretch {
			size[i] = minus[i]
		}
		size[i] = mClamp(size[i], minS[i], maxS[i])
	}
	out := computeChild(it.node, input{
		known: size, knownDef: [2]bool{true, true}, parent: cb,
		avail: [2]AvailableSpace{Definite(minus[0]), Definite(minus[1])}, sizing: inherentSize, run: performLayout,
	})
	var final [2]f32
	for i := range 2 {
		final[i] = mClamp(or(size[i], out.size[i]), minS[i], maxS[i])
	}
	x := alignInArea(area.Left, area.Right, align[0], final[0], m.Left, m.Right)
	y := alignInArea(area.Top, area.Bottom, align[1], final[1], m.Top, m.Bottom)
	sb := scrollbarSize(cs)
	it.node.unrounded = Layout{X: x, Y: y, W: final[0], H: final[1], ScrollbarW: sb[0], ScrollbarH: sb[1], Overflow: out.overflow}
	return overflowContribution([2]f32{x, y}, final, out.overflow, cs.Overflow, parentScrolls)
}

func alignInArea(start, end f32, align Align, size, mStart, mEnd f32) f32 {
	areaSize := fmax(end-start, 0)
	var off f32
	switch align {
	case AlignEnd, AlignFlexEnd:
		off = areaSize - size - mEnd
	case AlignCenter:
		off = (areaSize - size + mStart - mEnd) / 2
	default:
		off = mStart
	}
	return start + off
}
