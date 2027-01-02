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
	case p.Fixed:
		return ozLine{{ozkLine, p.From}, {ozkLine, p.To}}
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

// occupancy is taffy's CellOccupancyMatrix, the way items flow: the
// primary axis is columns (0), the secondary rows (1). (Flowing by
// column, placeAll has them the other way about.)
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

// placeAll places a grid's items, giving how many tracks they need.
func placeAll(s *Style, items []*gridItem, places [][2]ozLine, explicit [2]int) [2]trackCounts {
	est := estimateCounts(places, explicit)
	if !s.FlowColumn {
		o := newOccupancy(est[0], est[1])
		placeItems(o, items, places, s.FlowDense)
		return o.counts
	}
	turned := make([][2]ozLine, len(places))
	for i, p := range places {
		turned[i] = [2]ozLine{p[1], p[0]}
	}
	o := newOccupancy(est[1], est[0])
	placeItems(o, items, turned, s.FlowDense)
	for _, it := range items {
		it.col, it.row = it.row, it.col
	}
	return [2]trackCounts{o.counts[1], o.counts[0]}
}

func placeItems(o *occupancy, items []*gridItem, places [][2]ozLine, dense bool) {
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
		if !ok || dense {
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
		if dense {
			primIdx, secIdx = o.counts[0].startLine(), o.counts[1].startLine()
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

// inAreas gives the items whose margins or padding go by it their areas'
// width, the columns sized (nil: they aren't).
func inAreas(items []*gridItem, columns []gridTrack) {
	for _, it := range items {
		if it.node.InArea == nil || it.virtual {
			continue
		}
		w := f32(-1)
		if columns != nil {
			w = sumBase(it.spanned(0, columns))
		}
		it.node.InArea(w)
		cs := &it.node.Style
		it.size, it.minSize, it.maxSize, it.padding, it.margin = cs.Size, cs.MinSize, cs.MaxSize, cs.Padding, cs.Margin
		it.areaCached, it.knownValid = false, false
		it.minContent[1], it.maxContent[1], it.minimum[1] = none, none, none
		it.node.measures, it.node.perform = sizes{}, nil
	}
}

// within puts what's placed outside a grid's own tracks in its first or
// last, in the axes it has no others in.
func within(places [][2]ozLine, explicit [2]int, only [2]bool) {
	for axis, on := range only {
		n := explicit[axis]
		if !on || n < 1 {
			continue
		}
		for i := range places {
			l := &places[i][axis]
			if !l.definite() {
				if k := l.indefiniteSpan(); k > n {
					*l = ozLine{{ozkSpan, n}, {}}
				}
				continue
			}
			at := l.resolveDefinite()
			from := min(max(at[0], 0), n-1)
			*l = ozLine{{ozkLine, from}, {ozkLine, min(max(at[1], from+1), n)}}
		}
	}
}

// collapseEmpty collapses the template tracks from fit[0] to fit[1] that
// no item is in, and the gutters beside them into one.
func collapseEmpty(tracks []gridTrack, axis int, counts trackCounts, fit [2]int, items []*gridItem) {
	if fit[1] <= fit[0] {
		return
	}
	used := make([]bool, len(tracks)/2)
	for _, it := range items {
		p := it.placement(axis)
		for i := counts.toTrack(p[0]); i < counts.toTrack(p[1]); i++ {
			if i >= 0 && i < len(used) {
				used[i] = true
			}
		}
	}
	some, any := false, false // a track that's not collapsed so far; one that is
	for i := range used {
		at := i - counts.neg
		gone := !used[i] && at >= fit[0] && at < fit[1]
		if gone {
			tracks[2*i+1] = gutterTrack(0)
			tracks[2*i+1].gutter = false
			tracks[2*i+1].collapse()
			any = true
		}
		if i > 0 && any && (gone || !some) {
			tracks[2*i] = gutterTrack(0)
			tracks[2*i].collapse()
		}
		some = some || !gone
	}
}

// subTracks are the tracks of its parent a subgrid spans in an axis,
// less its margins, borders and padding at the ends: its own.
type subTracks struct{ sizes, gutters []f32 }

func (a *subTracks) equal(b *subTracks) bool {
	if a == nil || b == nil {
		return a == b
	}
	return slicesEqual(a.sizes, b.sizes) && slicesEqual(a.gutters, b.gutters)
}

func slicesEqual(a, b []f32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// setSub gives subgrid n its tracks in axis; what it measured with others
// goes.
func setSub(n *Node, axis int, t *subTracks) {
	if n.sub[axis].equal(t) {
		return
	}
	n.sub[axis] = t
	n.measures, n.perform = sizes{}, nil
}

// isSubgrid says whether n is a subgrid in axis (with items to size its
// parent's tracks).
func isSubgrid(n *Node, axis int) bool {
	return n.Style.Display == Grid && n.Style.Subgrid[axis]
}

// SubTracks is how many of its parent's tracks a subgrid was given in axis.
func (n *Node) SubTracks(axis int) int {
	if t := n.sub[axis]; t != nil {
		return len(t.sizes)
	}
	return 0
}

// Given is the sizes of the parent's tracks a subgrid was given in axis,
// and of the gutters between them (nil: none).
func (n *Node) Given(axis int) (sizes, gutters []float32) {
	t := n.sub[axis]
	if t == nil {
		return nil, nil
	}
	for _, v := range t.sizes {
		sizes = append(sizes, float32(v))
	}
	for _, v := range t.gutters {
		gutters = append(gutters, float32(v))
	}
	return sizes, gutters
}

// startEnd is e's start and end in axis.
func startEnd(e Edges, axis int) (f32, f32) {
	if axis == 0 {
		return e.Left, e.Right
	}
	return e.Top, e.Bottom
}

func addStartEnd(e *Edges, axis int, start, end f32) {
	if axis == 0 {
		e.Left += start
		e.Right += end
	} else {
		e.Top += start
		e.Bottom += end
	}
}

// subTracksOf are the tracks between track vector indexes idx.
func subTracksOf(tracks []gridTrack, idx [2]int) *subTracks {
	t := &subTracks{}
	for i := idx[0] + 1; i < idx[1]; i += 2 {
		t.sizes = append(t.sizes, tracks[i].base)
		if i+2 < idx[1] {
			t.gutters = append(t.gutters, tracks[i+1].base)
		}
	}
	return t
}

// estimateCounts estimates a grid's tracks from its items' definite
// placements: explicit ones, and those before and after.
func estimateCounts(places [][2]ozLine, explicit [2]int) [2]trackCounts {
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
	return est
}

// newGridItem is c, the i'th child, as an item of a grid aligning its
// items so.
func newGridItem(c *Node, i int, alignItems, justifyItems Align) *gridItem {
	cs := &c.Style
	align, justify := cs.AlignSelf, cs.JustifySelf
	if align == AlignNormal {
		align = alignItems
	}
	if justify == AlignNormal {
		justify = justifyItems
	}
	return &gridItem{
		node: c, order: i, overflow: cs.Overflow, size: cs.Size, minSize: cs.MinSize, maxSize: cs.MaxSize,
		padding: cs.Padding, margin: cs.Margin, alignSelf: align, justifySelf: justify,
		minContent: [2]f32{none, none}, minimum: [2]f32{none, none}, maxContent: [2]f32{none, none},
	}
}

// subgridItems are subgrid item it's items, as its parent's in axis
// (for sizing its tracks there): placed in it, on the lines of the
// parent it spans; across, over all of it. Those at its ends have its
// margin and padding at that end as well as theirs. gaps are its
// parent's, root those of the grid whose tracks are sized; subgrids in it
// are added to inner.
func subgridItems(it *gridItem, axis int, gaps, root [2]f32, inner *[]*gridItem) []*gridItem {
	sub := it.node
	ss := sub.Style
	area := [2][2]int{it.col, it.row}
	span := [2]int{area[0][1] - area[0][0], area[1][1] - area[1][0]}
	explicit := [2]int{len(ss.Columns), len(ss.Rows)}
	for a := range 2 {
		if ss.Subgrid[a] {
			explicit[a] = span[a]
		}
	}
	var kids []*gridItem
	var places [][2]ozLine
	for i, c := range sub.Children {
		if c.Style.Display == None {
			continue
		}
		places = append(places, [2]ozLine{lineOf(c.Style.Column), lineOf(c.Style.Row)})
		kids = append(kids, newGridItem(c, i, ss.AlignItems, ss.JustifyItems))
	}
	within(places, explicit, ss.Subgrid)
	placeAll(&ss, kids, places, explicit)
	// Its gaps being other than the parent's, its tracks are more or less
	// than the parent's by half of that at each edge between them.
	n := span[axis]
	var start, end, half [2]f32
	for a := range 2 {
		start[a], end[a] = startEnd(it.margin, a)
		ps, pe := startEnd(ss.Padding, a)
		start[a], end[a] = start[a]+ps, end[a]+pe
		if ss.OwnGap[a] && ss.Subgrid[a] {
			gaps[a], it.ownGap[a] = ss.Gap[a], true
		}
		half[a], it.gap[a] = (gaps[a]-root[a])/2, gaps[a]
	}
	var out []*gridItem
	put := func(k *gridItem, s, e int) {
		k.virtual = true
		lines := [2]*[2]int{&k.col, &k.row}
		for a := range 2 {
			if a != axis && !ss.Subgrid[a] {
				*lines[a] = area[a] // the whole subgrid
				continue
			}
			l := *lines[a]
			if a == axis {
				l = [2]int{s, e}
			}
			l[0] = min(max(l[0], 0), span[a]-1)
			l[1] = min(max(l[1], l[0]+1), span[a])
			addS, addE := half[a], half[a]
			if k.order < 0 {
				addS, addE = 0, 0 // (an edge's)
			}
			if l[0] == 0 {
				addS = start[a]
			}
			if l[1] == span[a] {
				addE = end[a]
			}
			addStartEnd(&k.margin, a, addS, addE)
			*lines[a] = [2]int{area[a][0] + l[0], area[a][0] + l[1]}
		}
		out = append(out, k)
	}
	// Its edges take what they do whether or not there's anything by them.
	if start[axis] != 0 || end[axis] != 0 {
		put(newGridItem(emptyItem(), -1, AlignStart, AlignStart), 0, 1)
		put(newGridItem(emptyItem(), -1, AlignStart, AlignStart), n-1, n)
	}
	for _, k := range kids {
		l := k.placement(axis)
		put(k, l[0], l[1])
		if isSubgrid(k.node, axis) {
			k.ownGap = it.ownGap
			*inner = append(*inner, k)
			out = append(out[:len(out)-1], subgridItems(k, axis, gaps, root, inner)...)
		}
	}
	return out
}

func emptyItem() *Node {
	n := &Node{Style: NewStyle(), Measure: func([2]f32, [2]AvailableSpace) [2]f32 { return [2]f32{} }}
	return n
}

func gridLayout(n *Node, in input) output {
	s := &n.Style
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

	// A subgrid's tracks in an axis are those its parent gave it (none,
	// not in a grid).
	templates := [2][]Track{s.Columns, s.Rows}
	autos := [2][]Track{s.AutoColumns, s.AutoRows}
	for axis := range 2 {
		if t := n.sub[axis]; s.Subgrid[axis] && t != nil {
			templates[axis], autos[axis] = nil, nil
			for _, v := range t.sizes {
				templates[axis] = append(templates[axis], Track{Kind: TrackLength, Value: v})
			}
		}
	}
	explicit := [2]int{len(templates[0]), len(templates[1])}
	var items []*gridItem
	var places [][2]ozLine
	for i, c := range n.Children {
		if c.Style.Display == None {
			continue
		}
		places = append(places, [2]ozLine{lineOf(c.Style.Column), lineOf(c.Style.Row)})
		it := newGridItem(c, i, alignItems, justifyItems)
		if it.safe = [2]bool{c.Style.SafeJustifySelf, c.Style.SafeSelf}; c.Style.JustifySelf == AlignNormal {
			it.safe[0] = s.SafeJustifyItems
		}
		if c.Style.AlignSelf == AlignNormal {
			it.safe[1] = s.SafeItems
		}
		items = append(items, it)
	}

	// Estimate the grid's size from the definitely placed items.
	var only [2]bool
	for axis := range 2 {
		only[axis] = explicit[axis] > 0 && (s.NoMore[axis] || n.sub[axis] != nil && s.Subgrid[axis])
	}
	within(places, explicit, only)
	counts := placeAll(s, items, places, explicit)
	for axis := range 2 {
		if !only[axis] {
			continue
		}
		// A subgrid has no tracks of its own: what's placed past its
		// parent's goes in the last.
		for _, it := range items {
			l := &it.col
			if axis == 1 {
				l = &it.row
			}
			st := min(max(l[0], 0), explicit[axis]-1)
			*l = [2]int{st, min(max(l[1], st+1), explicit[axis])}
		}
		counts[axis] = trackCounts{explicit: explicit[axis]}
	}
	columns := initTracks(counts[0], templates[0], autos[0], s.Gap[0])
	rows := initTracks(counts[1], templates[1], autos[1], s.Gap[1])
	for axis, tracks := range [2][]gridTrack{columns, rows} {
		if t := n.sub[axis]; s.Subgrid[axis] && t != nil {
			for k, g := range t.gutters {
				if 2*k+2 < len(tracks)-1 {
					tracks[2*k+2] = gutterTrack(g)
				}
			}
		}
	}

	for axis, tracks := range [2][]gridTrack{columns, rows} {
		if n.sub[axis] == nil || !s.Subgrid[axis] {
			collapseEmpty(tracks, axis, counts[axis], s.AutoFit[axis], items)
		}
	}

	// The items sizing each axis's tracks: a subgrid's, in its place, in
	// an axis it's a subgrid in.
	axisItems := [2][]*gridItem{items, items}
	var subgrids []*gridItem
	for _, it := range items {
		if isSubgrid(it.node, 0) || isSubgrid(it.node, 1) {
			subgrids = append(subgrids, it)
		}
	}
	var given [2][]*gridItem // those to give their tracks, in each axis
	for axis := range 2 {
		var list []*gridItem
		for _, it := range items {
			if !isSubgrid(it.node, axis) {
				list = append(list, it)
				continue
			}
			given[axis] = append(given[axis], it)
			list = append(list, subgridItems(it, axis, s.Gap, s.Gap, &given[axis])...)
		}
		if len(subgrids) > 0 {
			axisItems[axis] = list
		}
	}
	index := func(it *gridItem) {
		it.colIdx = [2]int{2 * counts[0].toTrack(it.col[0]), 2 * counts[0].toTrack(it.col[1])}
		it.rowIdx = [2]int{2 * counts[1].toTrack(it.row[0]), 2 * counts[1].toTrack(it.row[1])}
		for axis, tracks := range [2][]gridTrack{columns, rows} {
			for _, t := range it.spanned(axis, tracks) {
				it.crossesFlex[axis] = it.crossesFlex[axis] || t.flexible()
				it.crossesIntrinsic[axis] = it.crossesIntrinsic[axis] || t.hasIntrinsic()
			}
		}
	}
	for _, it := range items {
		index(it)
	}
	if len(subgrids) > 0 {
		for axis := range 2 {
			for _, list := range [2][]*gridItem{axisItems[axis], given[axis]} {
				for _, it := range list {
					if it.virtual {
						index(it)
					}
				}
			}
		}
	}
	// giveTracks gives the subgrids their tracks in axis, sized.
	giveTracks := func(axis int) {
		for _, it := range given[axis] {
			idx, tracks := it.colIdx, columns
			if axis == 1 {
				idx, tracks = it.rowIdx, rows
			}
			t := subTracksOf(tracks, idx)
			if it.ownGap[axis] {
				for i, g := range t.gutters {
					d := (it.gap[axis] - g) / 2
					t.sizes[i], t.sizes[i+1], t.gutters[i] = t.sizes[i]-d, t.sizes[i+1]-d, it.gap[axis]
				}
			}
			if k := len(t.sizes); k > 0 {
				ms, me := startEnd(it.margin, axis)
				ps, pe := startEnd(it.node.Style.Padding, axis)
				t.sizes[0] -= ms + ps
				t.sizes[k-1] -= me + pe
			}
			setSub(it.node, axis, t)
		}
	}

	maxDefinite := func(t *gridTrack, parent f32) f32 { return t.maxFn.definite(parent) }
	inAreas(items, nil)
	baseSize := func(t *gridTrack, _ f32) f32 { return t.base }
	gridBaselines(0, axisItems[0], columns, rows, inner, maxDefinite, false)
	trackSizing(0, innerMin[0], innerMax[0], justifyContent, alignContent, availGrid, inner,
		columns, rows, axisItems[0], maxDefinite)
	giveTracks(0)
	inAreas(items, columns)
	colSum := sumBase(columns)
	byHeight := false // a width asked for that can depend on the rows
	if in.run == computeSize && in.need == 1 {
		for _, it := range axisItems[0] {
			cs := &it.node.Style
			byHeight = byHeight || it.crossesIntrinsic[0] && (cs.WidthOfHeight || cs.WidthBy != nil)
		}
	}
	if in.run == computeSize && in.need == 1 && !byHeight {
		// Only the width is wanted: the rows needn't be sized (nor the
		// items' heights found).
		w := fmax(mClamp(or(or(in.known[0], preferred[0]), colSum+insetSum[0]), minSize[0], maxSize[0]), pb[0])
		return output{size: [2]f32{w, 0}}
	}
	inner[0] = or(inner[0], colSum)
	for _, list := range axisItems {
		for _, it := range list {
			it.areaCached = false
		}
	}
	gridBaselines(1, axisItems[1], rows, columns, inner, baseSize, false)
	trackSizing(1, innerMin[1], innerMax[1], alignContent, justifyContent, availGrid, inner,
		rows, columns, axisItems[1], baseSize)
	giveTracks(1)
	rowSum := sumBase(rows)

	styleSize := [2]f32{or(in.known[0], preferred[0]), or(in.known[1], preferred[1])}
	borderBox := func(axis int, sum f32) f32 {
		return fmax(mClamp(or(styleSize[axis], sum+insetSum[axis]), minSize[axis], maxSize[axis]), pb[axis])
	}
	box := [2]f32{borderBox(0, colSum), borderBox(1, rowSum)}
	content := [2]f32{fmax(0, box[0]-insetSum[0]), fmax(0, box[1]-insetSum[1])}
	if in.run == computeSize && !byHeight {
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
	inAreas(items, nil) // (what they take of their columns, percentages of these aside)
	moved := gridBaselines(0, axisItems[0], columns, rows, inner, baseSize, false)
	rerunCols := !some(outer[0]) && hasPctCol || moved
	colChanged := false
	if !rerunCols {
		for _, it := range axisItems[0] {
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
		for _, it := range axisItems[0] {
			it.areaCached = false
			it.minContent[0], it.maxContent[0], it.minimum[0] = none, none, none
		}
	}
	rerunRows := !some(outer[1]) && hasPctRow
	if !some(outer[1]) {
		if s.RowGapOf != nil {
			g := s.RowGapOf(content[1])
			for i := 2; i < len(rows)-1; i += 2 {
				if !rows[i].collapsed {
					rows[i] = gutterTrack(g)
				}
			}
			rerunRows = true
		}
		for i := range rows {
			rerunRows = rerunRows || rows[i].flexible() // (of the height they make it)
		}
	}
	rowChanged := false
	if rerunRows {
		for _, it := range axisItems[1] {
			it.areaCached = false
			it.minContent[1], it.maxContent[1], it.minimum[1] = none, none, none
		}
	}
	if rerunCols {
		trackSizing(0, innerMin[0], innerMax[0], justifyContent, alignContent, availGrid, inner,
			columns, rows, axisItems[0], baseSize)
		giveTracks(0)
		inAreas(items, columns)
		if !rerunRows {
			for _, it := range axisItems[1] {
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
	if byHeight {
		return output{size: [2]f32{borderBox(0, sumBase(columns)), 0}}
	}
	if !rerunCols {
		inAreas(items, columns)
	}
	if rerunRows {
		gridBaselines(1, axisItems[1], rows, columns, inner, baseSize, false)
		trackSizing(1, innerMin[1], innerMax[1], alignContent, justifyContent, availGrid, inner,
			rows, columns, axisItems[1], baseSize)
		giveTracks(1)
	}
	if colChanged && !hasPctCol {
		box[0] = borderBox(0, sumBase(columns))
		content[0] = fmax(0, box[0]-insetSum[0])
	}
	// (Chrome keeps the height the first rows made it.)

	gridBaselines(0, axisItems[0], columns, rows, inner, baseSize, true)
	gridBaselines(1, axisItems[1], rows, columns, inner, baseSize, true)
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
		if n.NoteGaps {
			n.Cells = n.Cells[:0]
			for _, it := range items {
				n.Cells = append(n.Cells, [2][2]int{{it.colIdx[0] / 2, it.colIdx[1] / 2}, {it.rowIdx[0] / 2, it.rowIdx[1] / 2}})
			}
			for i, ts := range [2][]gridTrack{columns, rows} {
				n.Shut[i] = n.Shut[i][:0]
				for j := 1; j < len(ts); j += 2 {
					n.Shut[i] = append(n.Shut[i], ts[j].collapsed)
				}
			}
		}
		for i, ts := range [2][]gridTrack{columns, rows} {
			n.Before[i] = counts[i].neg
			n.Tracks[i], n.Gutters[i], n.TrackStarts[i] = n.Tracks[i][:0], n.Gutters[i][:0], n.TrackStarts[i][:0]
			for j, t := range ts {
				if !t.gutter {
					n.Tracks[i] = append(n.Tracks[i], float32(t.base))
					n.TrackStarts[i] = append(n.TrackStarts[i], float32(t.offset))
				} else if j > 0 && j < len(ts)-1 {
					n.Gutters[i] = append(n.Gutters[i], float32(t.base))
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
	cs := &it.node.Style
	cb := [2]f32{area.Right - area.Left, area.Bottom - area.Top}
	pb := cs.Padding.sum()
	inherent := resolve2(cs.Size, cb)
	minS, maxS := resolve2(cs.MinSize, cb), resolve2(cs.MaxSize, cb)
	for i := range 2 {
		minS[i] = mMax(or(minS[i], pb[i]), pb[i])
	}
	if cs.WidthBy != nil && !some(inherent[0]) && !some(inherent[1]) && it.justifySelf == AlignNormal && it.alignSelf == AlignStretch &&
		!cs.MarginAuto[2] && !cs.MarginAuto[3] {
		inherent[1] = fmax(cb[1]-cs.Margin.Top-cs.Margin.Bottom, 0) // (stretched down, its width's by its ratio)
	}
	if cs.WidthBy != nil && !some(inherent[0]) && some(inherent[1]) && it.justifySelf != AlignStretch {
		inherent[0] = cs.WidthBy(mClamp(inherent[1], minS[1], maxS[1]))
	}
	align := [2]Align{it.justifySelf, it.alignSelf}
	for i := range 2 {
		if align[i] == AlignNormal {
			if some(inherent[i]) || i == 1 && cs.WidthBy != nil && (some(inherent[0]) || align[0] == AlignStretch) {
				align[i] = AlignStart
			} else {
				align[i] = AlignStretch
			}
		}
		if cs.MarginAuto[2*i] || cs.MarginAuto[2*i+1] {
			align[i] = AlignStart // (they take what's free, below)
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
	if cs.WidthBy != nil && !some(size[0]) && some(size[1]) {
		size[0] = mClamp(cs.WidthBy(size[1]), minS[0], maxS[0])
	}
	out := computeChild(it.node, input{
		known: size, knownDef: [2]bool{true, true}, parent: cb,
		avail: [2]AvailableSpace{Definite(minus[0]), Definite(minus[1])}, sizing: inherentSize, run: performLayout,
	})
	var final [2]f32
	for i := range 2 {
		final[i] = mClamp(or(size[i], out.size[i]), minS[i], maxS[i])
	}
	for i := range 2 {
		s, e := cs.MarginAuto[2*i], cs.MarginAuto[2*i+1]
		ms, me := startEnd(m, i)
		free := fmax(cb[i]-final[i]-ms-me, 0)
		switch {
		case s && e:
			addStartEnd(&m, i, free/2, free/2)
		case s:
			addStartEnd(&m, i, free, 0)
		}
	}
	for i := range 2 {
		if s, e := startEnd(m, i); it.safe[i] && final[i]+s+e > cb[i] {
			align[i] = AlignStart
		}
	}
	x := alignInArea(area.Left, area.Right, align[0], final[0], m.Left+it.shim[0][0], m.Right+it.shim[0][1])
	y := alignInArea(area.Top, area.Bottom, align[1], final[1], m.Top+it.shim[1][0], m.Bottom+it.shim[1][1])
	sb := scrollbarSize(cs)
	it.node.unrounded = Layout{X: x, Y: y, W: final[0], H: final[1], Line: it.row[0], LastLine: it.row[1] - 1, Col: it.col[0], LastCol: it.col[1] - 1,
		AreaW: cb[0], AreaH: cb[1], ScrollbarW: sb[0], ScrollbarH: sb[1], Overflow: out.overflow}
	return overflowContribution([2]f32{x, y}, final, out.overflow, cs.Overflow, parentScrolls)
}

func alignInArea(start, end f32, align Align, size, mStart, mEnd f32) f32 {
	areaSize := fmax(end-start, 0)
	var off f32
	switch align {
	case AlignEnd, AlignFlexEnd, AlignLastBaseline:
		off = areaSize - size - mEnd
	case AlignCenter:
		off = (areaSize - size + mStart - mEnd) / 2
	default:
		off = mStart
	}
	return start + off
}
