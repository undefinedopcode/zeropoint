package layout

// CSS grid track sizing, after taffy's compute/grid/track_sizing.rs and
// types/grid_item.rs (https://www.w3.org/TR/css-grid-1/#layout-algorithm).
// Axis 0 is the inline axis (columns), 1 the block axis (rows).

import (
	"math"
	"sort"
)

var inff = f32(math.Inf(1))

// fnKind is the kind of a min or max track sizing function.
type fnKind uint8

const (
	fnAuto fnKind = iota
	fnLength
	fnPercent
	fnFr
	fnMinContent
	fnMaxContent
)

type trackFn struct {
	kind fnKind
	v    f32
}

func (f trackFn) definite(parent f32) f32 {
	switch f.kind {
	case fnLength:
		return f.v
	case fnPercent:
		if some(parent) {
			return f.v * parent
		}
	}
	return none
}

func (f trackFn) hasDefinite(parent f32) bool {
	return f.kind == fnLength || (f.kind == fnPercent && some(parent))
}

func (f trackFn) intrinsic() bool {
	return f.kind == fnAuto || f.kind == fnMinContent || f.kind == fnMaxContent
}

func (f trackFn) maxContentAlike() bool { return f.kind == fnAuto || f.kind == fnMaxContent }
func (f trackFn) minOrMaxContent() bool { return f.kind == fnMinContent || f.kind == fnMaxContent }
func (f trackFn) behavesAsAuto(p f32) bool {
	return f.kind == fnAuto || (!some(p) && f.kind == fnPercent)
}

type gridTrack struct {
	gutter        bool
	collapsed     bool
	minFn, maxFn  trackFn
	offset        f32
	base          f32
	growth        f32
	alignAdjust   f32
	itemIncurred  f32
	basePlanned   f32
	growthPlanned f32
	infGrowable   bool
	// fit is a fit-content() track's limit (NaN: none): it grows as a
	// max-content one, but no further than this.
	fit f32
}

func newTrack(t Track) gridTrack {
	if t.Kind == TrackFitContent {
		return gridTrack{minFn: trackFn{fnAuto, 0}, maxFn: trackFn{fnMaxContent, 0}, fit: t.MaxValue}
	}
	if t.HasMax {
		g := gridTrack{minFn: fnOf(t.Kind, t.Value), maxFn: fnOf(t.MaxKind, t.MaxValue), fit: none}
		if g.minFn.kind == fnFr {
			g.minFn = trackFn{fnAuto, 0}
		}
		return g
	}
	g := newTrack1(t)
	g.fit = none
	return g
}

func fnOf(k TrackKind, v f32) trackFn {
	switch k {
	case TrackLength:
		return trackFn{fnLength, v}
	case TrackPercent:
		return trackFn{fnPercent, v}
	case TrackFr:
		return trackFn{fnFr, v}
	case TrackMinContent:
		return trackFn{fnMinContent, 0}
	case TrackMaxContent:
		return trackFn{fnMaxContent, 0}
	}
	return trackFn{fnAuto, 0}
}

func newTrack1(t Track) gridTrack {
	switch t.Kind {
	case TrackLength:
		return gridTrack{minFn: trackFn{fnLength, t.Value}, maxFn: trackFn{fnLength, t.Value}}
	case TrackPercent:
		return gridTrack{minFn: trackFn{fnPercent, t.Value}, maxFn: trackFn{fnPercent, t.Value}}
	case TrackFr:
		return gridTrack{minFn: trackFn{fnAuto, 0}, maxFn: trackFn{fnFr, t.Value}}
	case TrackMinContent:
		return gridTrack{minFn: trackFn{fnMinContent, 0}, maxFn: trackFn{fnMinContent, 0}}
	case TrackMaxContent:
		return gridTrack{minFn: trackFn{fnMaxContent, 0}, maxFn: trackFn{fnMaxContent, 0}}
	}
	return gridTrack{}
}

func gutterTrack(gap f32) gridTrack {
	return gridTrack{gutter: true, minFn: trackFn{fnLength, gap}, maxFn: trackFn{fnLength, gap}, fit: none}
}

func (t *gridTrack) collapse() {
	t.collapsed = true
	t.minFn, t.maxFn = trackFn{fnLength, 0}, trackFn{fnLength, 0}
}

func (t *gridTrack) flexible() bool { return t.maxFn.kind == fnFr }

func (t *gridTrack) usesPercentage() bool {
	return t.minFn.kind == fnPercent || t.maxFn.kind == fnPercent
}

func (t *gridTrack) hasIntrinsic() bool { return t.minFn.intrinsic() || t.maxFn.intrinsic() }

func (t *gridTrack) flexFactor() f32 {
	if t.maxFn.kind == fnFr {
		return t.maxFn.v
	}
	return 0
}

// ---------------------------------------------------------------- items --

type gridItem struct {
	node     *Node
	order    int
	col, row [2]int // origin-zero lines
	colIdx   [2]int // track vector indexes
	// gap is what a subgrid has between its tracks, if that's (ownGap)
	// other than its parent's gaps.
	gap         [2]f32
	ownGap      [2]bool
	rowIdx      [2]int
	overflow    [2]Overflow
	size        [2]Dimension
	minSize     [2]Dimension
	maxSize     [2]Dimension
	padding     Edges
	margin      Edges
	alignSelf   Align
	justifySelf Align
	safe        [2]bool // it's not to stick out before its area

	crossesFlex      [2]bool
	crossesIntrinsic [2]bool
	// shim is what's kept above and below it, past its margins, for its
	// baseline to be where its row's others' are (gridBaselines).
	shim [2]f32
	// virtual: a subgrid's item, sizing its parent's tracks.
	virtual bool

	areaCached bool
	areaCache  [2]f32
	knownValid bool
	knownArea  [2]f32
	known      [2]f32
	minContent [2]f32
	minimum    [2]f32
	maxContent [2]f32
}

func (it *gridItem) placement(axis int) [2]int {
	if axis == 0 {
		return it.col
	}
	return it.row
}

func (it *gridItem) indexes(axis int) [2]int {
	if axis == 0 {
		return it.colIdx
	}
	return it.rowIdx
}

func (it *gridItem) span(axis int) int {
	p := it.placement(axis)
	return max(p[1]-p[0], 0)
}

// spanned is the tracks (and gutters between them) the item spans.
func (it *gridItem) spanned(axis int, tracks []gridTrack) []gridTrack {
	i := it.indexes(axis)
	return tracks[i[0]+1 : i[1]]
}

func (it *gridItem) spansMatching(axis int, tracks []gridTrack, pred func(*gridTrack) bool) bool {
	sp := it.spanned(axis, tracks)
	for i := range sp {
		if pred(&sp[i]) {
			return true
		}
	}
	return false
}

func sameOpt(a, b f32) bool { return a == b || (!some(a) && !some(b)) }

func (it *gridItem) margins() [2]f32 { return it.margin.sum() }

// outside is what it takes of its area besides its border box, in axis.
func (it *gridItem) outside(axis int) f32 {
	m := it.margins()[axis]
	if axis == 1 {
		m += it.shim[0] + it.shim[1]
	}
	return m
}

// gridBaselines finds how far items aligned by their baselines are moved
// for them to line up: a row's by their first, those that end in a row by
// their last. sized says that the rows have been.
func gridBaselines(items []*gridItem, columns, rows []gridTrack, inner [2]f32, sized bool) {
	type group struct {
		row  int
		last bool
	}
	type reach struct{ above, below f32 }
	var groups map[group]reach
	var asc, below map[*gridItem]f32
	for _, it := range items {
		if it.shim = [2]f32{}; it.node.Shimmed {
			it.shim = it.node.Shim
			continue
		}
		if it.virtual {
			it.node.Shim = [2]f32{}
		}
		last := it.alignSelf == AlignLastBaseline
		auto := it.node.Style.MarginAuto
		if !last && it.alignSelf != AlignBaseline || auto[2] || auto[3] {
			continue
		}
		if it.node.Style.Synth && (it.crossesIntrinsic[1] || it.crossesFlex[1]) {
			continue
		}
		area := it.areaSize(1, rows, columns, inner, func(t *gridTrack, _ f32) f32 { return t.base })
		if sized {
			area[1] = sumBase(it.spanned(1, rows))
		}
		known := it.knownDims(area)
		avail := it.availMinusMargins(area)
		space := [2]AvailableSpace{MaxContent, MaxContent}
		if some(avail[0]) {
			space[0] = Definite(avail[0])
		}
		size := known
		for axis := range 2 {
			if !some(size[axis]) {
				size[axis] = measureSize(it.node, [2]f32{size[0], known[1]}, area, space, inherentSize, axis)
			}
		}
		at := size[1]
		if f := it.node.Baseline; f != nil {
			at = f(size[0], size[1], last)
		}
		if groups == nil {
			groups, asc, below = map[group]reach{}, map[*gridItem]f32{}, map[*gridItem]f32{}
		}
		asc[it], below[it] = it.margin.Top+at, size[1]-at+it.margin.Bottom
		k := it.baseGroup(last)
		r, ok := groups[group{k, last}]
		if !ok {
			r = reach{asc[it], below[it]}
		}
		groups[group{k, last}] = reach{fmax(r.above, asc[it]), fmax(r.below, below[it])}
	}
	for it, a := range asc {
		last := it.alignSelf == AlignLastBaseline
		if r := groups[group{it.baseGroup(last), last}]; last {
			it.shim[1] = r.below - below[it]
		} else {
			it.shim[0] = r.above - a
		}
		if it.virtual {
			it.node.Shim = it.shim
		}
	}
}

// baseGroup is the row whose items it's aligned with by its first or last
// baseline.
func (it *gridItem) baseGroup(last bool) int {
	if last {
		return it.row[1] - 1
	}
	return it.row[0]
}

func stretchAligned(a Align) bool { return a == AlignStretch || a == AlignNormal }

func (it *gridItem) knownDims(area [2]f32) [2]f32 {
	if it.knownValid && sameOpt(it.knownArea[0], area[0]) && sameOpt(it.knownArea[1], area[1]) {
		return it.known
	}
	m := it.margins()
	pb := it.padding.sum()
	inherent := resolve2(it.size, area)
	minS := resolve2(it.minSize, area)
	maxS := resolve2(it.maxSize, area)
	var minus [2]f32
	for i := range 2 {
		minS[i] = mMax(or(minS[i], pb[i]), pb[i])
		minus[i] = mMax(mSub(area[i], m[i]), 0)
	}
	w, h := inherent[0], inherent[1]
	auto := it.node.Style.MarginAuto
	by := it.node.Style.WidthBy
	if by != nil && !some(w) && some(h) && it.justifySelf != AlignStretch {
		w = by(mClamp(h, minS[1], maxS[1]))
	}
	if !some(w) && stretchAligned(it.justifySelf) && !auto[0] && !auto[1] {
		w = minus[0]
	}
	// (one with a ratio isn't stretched down as well, unless it's said to be)
	if !some(h) && stretchAligned(it.alignSelf) && !auto[2] && !auto[3] && !(by != nil && some(w) && it.alignSelf == AlignNormal) {
		h = minus[1]
	}
	if by != nil && !some(w) && some(h) {
		w = by(mClamp(h, minS[1], maxS[1]))
	}
	k := [2]f32{mClamp(w, minS[0], maxS[0]), mClamp(h, minS[1], maxS[1])}
	it.knownValid, it.knownArea, it.known = true, area, k
	return k
}

// areaSize is the item's grid area as far as it is known: in axis, the
// sum of fixed tracks; across it, estimates of the other axis's tracks.
func (it *gridItem) areaSize(axis int, tracks, other []gridTrack, avail [2]f32, estimate func(*gridTrack, f32) f32) [2]f32 {
	var size [2]f32
	sum := f32(0)
	for _, t := range it.spanned(axis, tracks) {
		lo, hi := t.minFn.definite(avail[axis]), t.maxFn.definite(avail[axis])
		if !some(lo) || !some(hi) || lo != hi {
			sum = none
			break
		}
		sum += t.base
	}
	size[axis] = sum
	o := 1 - axis
	sum = 0
	for i := range it.spanned(o, other) {
		t := &it.spanned(o, other)[i]
		e := estimate(t, avail[o])
		if !some(e) {
			sum = none
			break
		}
		sum += e + t.alignAdjust
	}
	size[o] = sum
	return size
}

func (it *gridItem) areaSizeCached(axis int, tracks, other []gridTrack, avail [2]f32, estimate func(*gridTrack, f32) f32) [2]f32 {
	if !it.areaCached {
		it.areaCache, it.areaCached = it.areaSize(axis, tracks, other, avail, estimate), true
	}
	return it.areaCache
}

func (it *gridItem) availMinusMargins(avail [2]f32) [2]f32 {
	if !some(avail[0]) && !some(avail[1]) {
		return avail
	}
	m := it.margins()
	out := avail
	for i := range 2 {
		if some(out[i]) {
			out[i] = fmax(out[i]-m[i], 0)
		}
	}
	return out
}

func (it *gridItem) contentContribution(axis int, area, avail [2]f32, fallback AvailableSpace) f32 {
	known := it.knownDims(area)
	if some(known[axis]) {
		return known[axis]
	}
	a := it.availMinusMargins(avail)
	var space [2]AvailableSpace
	for i := range 2 {
		if some(a[i]) {
			space[i] = Definite(a[i])
		} else {
			space[i] = fallback
		}
	}
	return measureSize(it.node, known, area, space, inherentSize, axis)
}

func (it *gridItem) minContentCached(axis int, area, avail [2]f32) f32 {
	if !some(it.minContent[axis]) {
		it.minContent[axis] = it.contentContribution(axis, area, avail, MinContent)
	}
	return it.minContent[axis]
}

func (it *gridItem) maxContentCached(axis int, area, avail [2]f32) f32 {
	if !some(it.maxContent[axis]) {
		it.maxContent[axis] = it.contentContribution(axis, area, avail, MaxContent)
	}
	return it.maxContent[axis]
}

func (it *gridItem) fixedLimit(axis int, tracks []gridTrack, parent f32) f32 {
	sum := f32(0)
	for _, t := range it.spanned(axis, tracks) {
		v := t.maxFn.definite(parent)
		if !some(v) {
			return none
		}
		sum += v
	}
	return sum
}

func (it *gridItem) minimumContribution(axis int, tracks []gridTrack, area, inner [2]f32) f32 {
	pb := it.padding.sum()
	if size := it.size[axis].resolve(area[axis]); some(size) {
		if it.minSize[axis].Kind == DimAuto && it.maxSize[axis].Kind == DimAuto {
			return size
		}
		return mClamp(size, it.minSize[axis].resolve(area[axis]), it.maxSize[axis].resolve(area[axis]))
	}
	if m := it.minSize[axis].resolve(or(area[axis], 0)); some(m) {
		return m
	}
	if it.overflow[axis].scrollContainer() {
		return 0
	}
	sp := it.spanned(axis, tracks)
	autoMin, anyFr := false, false
	for _, t := range sp {
		autoMin = autoMin || t.minFn.behavesAsAuto(inner[axis])
		anyFr = anyFr || t.maxFn.kind == fnFr
	}
	if !(autoMin && (len(sp) == 1 || !anyFr)) {
		return 0
	}
	c := it.minContentCached(axis, area, area)
	if limit := it.fixedLimit(axis, tracks, inner[axis]); some(limit) {
		c = mMin(c, fmax(limit, pb[axis]))
	}
	return c
}

func (it *gridItem) minimumCached(axis int, tracks []gridTrack, area, inner [2]f32) f32 {
	if !some(it.minimum[axis]) {
		it.minimum[axis] = it.minimumContribution(axis, tracks, area, inner)
	}
	return it.minimum[axis]
}

// sizer is taffy's IntrinsicSizeMeasurer.
type sizer struct {
	axis     int
	other    []gridTrack
	inner    [2]f32
	estimate func(*gridTrack, f32) f32
}

func (s *sizer) area(it *gridItem, tracks []gridTrack) [2]f32 {
	return it.areaSizeCached(s.axis, tracks, s.other, s.inner, s.estimate)
}

func (s *sizer) minContent(it *gridItem, tracks []gridTrack) f32 {
	area := s.area(it, tracks)
	avail := area
	avail[s.axis] = none
	return it.minContentCached(s.axis, area, avail) + it.outside(s.axis)
}

func (s *sizer) maxContent(it *gridItem, tracks []gridTrack) f32 {
	area := s.area(it, tracks)
	avail := area
	avail[s.axis] = none
	return it.maxContentCached(s.axis, area, avail) + it.outside(s.axis)
}

func (s *sizer) minimum(it *gridItem, tracks []gridTrack) f32 {
	area := s.area(it, tracks)
	return it.minimumCached(s.axis, tracks, area, s.inner) + it.outside(s.axis)
}

// --------------------------------------------------------- track sizing --

func alignmentGutterAdjustment(align Content, inner f32, estimate func(*gridTrack, f32) f32, tracks []gridTrack) f32 {
	if len(tracks) <= 1 {
		return 0
	}
	outer, innerW := 0, 0
	switch align {
	case ContentStart, ContentFlexStart, ContentEnd, ContentFlexEnd, ContentCenter:
		outer = 1
	case ContentSpaceBetween:
		innerW = 1
	case ContentSpaceAround:
		outer, innerW = 1, 2
	case ContentSpaceEvenly:
		outer, innerW = 1, 1
	}
	if innerW == 0 || !some(inner) {
		return 0
	}
	sum := f32(0)
	for i := range tracks {
		e := estimate(&tracks[i], inner)
		if !some(e) {
			sum = none
			break
		}
		sum += e
	}
	free := f32(0)
	if some(sum) {
		free = fmax(0, inner-sum)
	}
	n := 0
	for i := 1; i < len(tracks); i += 2 {
		if !tracks[i].collapsed {
			n++
		}
	}
	weighted := (n-1)*innerW + 2*outer
	if n < 1 || weighted <= 0 {
		return 0
	}
	return free / f32(weighted) * f32(innerW)
}

func trackSizing(axis int, axisMin, axisMax f32, axisAlign, otherAlign Content, availGrid [2]AvailableSpace,
	inner [2]f32, tracks, other []gridTrack, items []*gridItem, estimate func(*gridTrack, f32) f32) {
	basis := or(inner[axis], axisMin)
	for i := range tracks {
		t := &tracks[i]
		t.base = or(t.minFn.definite(basis), 0)
		t.growth = or(t.maxFn.definite(basis), inff)
		if t.growth < t.base {
			t.growth = t.base
		}
	}
	allFixed := true
	for i := range tracks {
		t := &tracks[i]
		if t.base != t.growth || !some(t.minFn.definite(basis)) {
			allFixed = false
			break
		}
	}
	if allFixed {
		return
	}
	adj := alignmentGutterAdjustment(otherAlign, inner[1-axis], estimate, other)
	if len(other) > 3 {
		for i := 2; i < len(other); i += 2 {
			if !other[i].collapsed {
				other[i].alignAdjust = adj
			}
		}
	}
	resolveIntrinsicTrackSizes(axis, tracks, other, items, availGrid[axis], inner, estimate)
	maximiseTracks(tracks, availGrid[axis])
	var expansion AvailableSpace
	switch {
	case some(inner[axis]):
		expansion = Definite(inner[axis])
	case availGrid[axis].IsMinContent() && axis == 0:
		expansion = MinContent
	default:
		expansion = MaxContent
	}
	expandFlexibleTracks(axis, tracks, other, items, axisMin, axisMax, expansion, inner, estimate)
	if axisAlign == ContentStretch {
		stretchAutoTracks(tracks, axisMin, expansion)
	}
}

func crossedFlexSum(tracks []gridTrack) f32 {
	s := f32(0)
	for i := range tracks {
		if tracks[i].flexible() {
			s += tracks[i].flexFactor()
		}
	}
	return s
}

func flushBase(tracks []gridTrack) {
	for i := range tracks {
		tracks[i].base += tracks[i].basePlanned
		tracks[i].basePlanned = 0
	}
}

func flushGrowth(tracks []gridTrack, setInf bool) {
	for i := range tracks {
		t := &tracks[i]
		if t.growthPlanned > 0 {
			if t.growth == inff {
				t.growth = t.base + t.growthPlanned
			} else {
				t.growth += t.growthPlanned
			}
			t.infGrowable = setInf
		} else {
			t.infGrowable = false
		}
		t.growthPlanned = 0
	}
}

func resolveIntrinsicTrackSizes(axis int, tracks, other []gridTrack, items []*gridItem, avail AvailableSpace, inner [2]f32, estimate func(*gridTrack, f32) f32) {
	// Non-flexible items first (sorted by span, stably), then flexible
	// ones in reverse order (as taffy's FrontBackVecBuilder leaves them).
	var front, back []*gridItem
	needsSort := false
	for _, it := range items {
		if it.crossesFlex[axis] {
			back = append(back, it)
		} else {
			needsSort = needsSort || it.span(axis) > 1
			front = append(front, it)
		}
	}
	if needsSort {
		sort.SliceStable(front, func(i, j int) bool { return front[i].span(axis) < front[j].span(axis) })
	}
	all := front
	for i := len(back) - 1; i >= 0; i-- {
		all = append(all, back[i])
	}
	axisInner := inner[axis]
	s := &sizer{axis: axis, other: other, inner: inner, estimate: estimate}

	offset := 0
	curFlex := false
	for !curFlex && offset < len(all) {
		curSpan := all[offset].span(axis)
		curFlex = all[offset].crossesFlex[axis]
		next := len(all)
		if !curFlex {
			for i, it := range all {
				if it.crossesFlex[axis] || it.span(axis) > curSpan {
					next = i
					break
				}
			}
		}
		batch := all[offset:next]
		offset = next
		isFlex := curFlex
		batchSpan := batch[0].span(axis)

		if !isFlex && batchSpan == 1 {
			for _, it := range batch {
				ti := it.indexes(axis)[0] + 1
				t := &tracks[ti]
				newBase := t.base
				switch {
				case t.minFn.kind == fnMinContent:
					newBase = fmax(t.base, s.minContent(it, tracks))
				case t.minFn.kind == fnMaxContent:
					newBase = fmax(t.base, s.maxContent(it, tracks))
				case t.minFn.behavesAsAuto(axisInner):
					var space f32
					if !avail.IsDefinite() && !it.overflow[axis].scrollContainer() {
						minimum := s.minimum(it, tracks)
						minc := s.minContent(it, tracks)
						limit := t.maxFn.definite(axisInner)
						space = fmax(mMin(minc, limit), minimum)
					} else {
						space = s.minimum(it, tracks)
					}
					newBase = fmax(t.base, space)
				}
				tracks[ti].base = newBase
				t = &tracks[ti]
				minc := none
				if t.hasIntrinsic() {
					minc = s.minContent(it, tracks)
				}
				planned := none
				switch {
				case t.maxFn.maxContentAlike() || (t.maxFn.kind == fnPercent && !some(axisInner)):
					planned = s.maxContent(it, tracks)
				case t.maxFn.intrinsic():
					planned = minc
				}
				if some(planned) {
					tracks[ti].growthPlanned = fmax(tracks[ti].growthPlanned, planned)
				}
			}
			for i := range tracks {
				t := &tracks[i]
				if t.growthPlanned > 0 {
					if t.growth == inff {
						t.growth = t.growthPlanned
					} else {
						t.growth = fmax(t.growth, t.growthPlanned)
					}
				}
				t.infGrowable = false
				t.growthPlanned = 0
				if some(t.fit) && t.growth != inff {
					t.growth = fmin(t.growth, fmax(t.fit, t.base))
				}
				if t.growth < t.base {
					t.growth = t.base
				}
			}
			continue
		}

		growthLimit := func(t *gridTrack) f32 { return t.growth }
		for _, it := range batch {
			if !it.crossesIntrinsic[axis] {
				continue
			}
			var space f32
			if !avail.IsDefinite() && !it.overflow[axis].scrollContainer() {
				minimum := s.minimum(it, tracks)
				minc := s.minContent(it, tracks)
				limit := it.fixedLimit(axis, tracks, axisInner)
				limited := fmax(mMin(minc, limit), minimum)
				if isFlex {
					sp := it.spanned(axis, tracks)
					inflexible := f32(0)
					for i := range sp {
						if !sp[i].flexible() {
							inflexible += sp[i].base
						}
					}
					scale := fmin(crossedFlexSum(sp), 1)
					excess := fmax(limited-inflexible, 0)
					space = fmax(minimum, inflexible+excess*scale)
				} else {
					space = limited
				}
			} else {
				space = s.minimum(it, tracks)
			}
			sp := it.spanned(axis, tracks)
			if space > 0 {
				intrinsicMin := func(t *gridTrack) bool { return !some(t.minFn.definite(axisInner)) }
				distributeToBase(isFlex, space, sp, intrinsicMin, growthLimit, false)
			}
		}
		flushBase(tracks)

		minOrMax := func(t *gridTrack) bool { return t.minFn.minOrMaxContent() }
		for _, it := range batch {
			if !it.spansMatching(axis, tracks, minOrMax) {
				continue
			}
			space := s.minContent(it, tracks)
			if space > 0 {
				distributeToBase(isFlex, space, it.spanned(axis, tracks), minOrMax, growthLimit, false)
			}
		}
		flushBase(tracks)

		maxContentMin := func(t *gridTrack) bool { return t.minFn.kind == fnMaxContent }
		if avail.kind == maxContent {
			autoMin := func(t *gridTrack) bool { return t.minFn.kind == fnAuto && t.maxFn.kind != fnMinContent }
			for _, it := range batch {
				if !it.spansMatching(axis, tracks, func(t *gridTrack) bool { return autoMin(t) || maxContentMin(t) }) {
					continue
				}
				space := mMin(s.maxContent(it, tracks), it.fixedLimit(axis, tracks, axisInner))
				sp := it.spanned(axis, tracks)
				if isFlex {
					inflexible := f32(0)
					for i := range sp {
						if !sp[i].flexible() {
							inflexible += sp[i].base
						}
					}
					scale := fmin(crossedFlexSum(sp), 1)
					space = inflexible + fmax(space-inflexible, 0)*scale
				}
				if space > 0 {
					anyMax := false
					for i := range sp {
						anyMax = anyMax || maxContentMin(&sp[i])
					}
					if anyMax {
						distributeToBase(isFlex, space, sp, maxContentMin, func(*gridTrack) f32 { return inff }, true)
					} else {
						distributeToBase(isFlex, space, sp, autoMin, growthLimit, true)
					}
				}
			}
			flushBase(tracks)
		}

		for _, it := range batch {
			if !it.spansMatching(axis, tracks, maxContentMin) {
				continue
			}
			space := s.maxContent(it, tracks)
			if space > 0 {
				distributeToBase(isFlex, space, it.spanned(axis, tracks), maxContentMin, growthLimit, true)
			}
		}
		flushBase(tracks)
		for i := range tracks {
			if tracks[i].growth < tracks[i].base {
				tracks[i].growth = tracks[i].base
			}
		}

		if !isFlex {
			intrinsicMax := func(t *gridTrack) bool { return !t.maxFn.hasDefinite(axisInner) }
			for _, it := range batch {
				if !it.spansMatching(axis, tracks, intrinsicMax) {
					continue
				}
				space := s.minContent(it, tracks)
				if space > 0 {
					distributeToGrowth(space, it.spanned(axis, tracks), intrinsicMax)
				}
			}
			flushGrowth(tracks, true)
			maxContentMax := func(t *gridTrack) bool {
				return t.maxFn.maxContentAlike() || (t.maxFn.kind == fnPercent && !some(axisInner))
			}
			for _, it := range batch {
				if !it.spansMatching(axis, tracks, maxContentMax) {
					continue
				}
				space := s.maxContent(it, tracks)
				if space > 0 {
					distributeToGrowth(space, it.spanned(axis, tracks), maxContentMax)
				}
			}
			flushGrowth(tracks, false)
		}
	}
	for i := range tracks {
		if tracks[i].growth == inff {
			tracks[i].growth = tracks[i].base
		}
	}
}

func distributeToBase(isFlex bool, space f32, tracks []gridTrack, affected func(*gridTrack) bool, limit func(*gridTrack) f32, maximum bool) {
	prop := func(*gridTrack) f32 { return 1 }
	if isFlex {
		inner := affected
		affected = func(t *gridTrack) bool { return t.flexible() && inner(t) }
		sum := f32(0)
		for i := range tracks {
			if affected(&tracks[i]) {
				sum += tracks[i].flexFactor()
			}
		}
		if sum > 0 {
			prop = func(t *gridTrack) f32 { return t.flexFactor() }
		}
	}
	any := false
	for i := range tracks {
		any = any || affected(&tracks[i])
	}
	if space == 0 || !any {
		return
	}
	base := func(t *gridTrack) f32 { return t.base }
	sizes := f32(0)
	for i := range tracks {
		sizes += tracks[i].base
	}
	extra := distributeUpToLimits(fmax(0, space-sizes), tracks, affected, prop, base, limit)
	if extra > 0.000001 {
		filter := func(t *gridTrack) bool { return t.maxFn.intrinsic() }
		if maximum {
			filter = func(t *gridTrack) bool { return t.maxFn.kind == fnMaxContent }
		}
		n := 0
		for i := range tracks {
			if affected(&tracks[i]) && filter(&tracks[i]) {
				n++
			}
		}
		if n == 0 {
			filter = func(*gridTrack) bool { return true }
		}
		distributeUpToLimits(extra, tracks, func(t *gridTrack) bool { return affected(t) && filter(t) }, prop, base,
			func(*gridTrack) f32 { return inff })
	}
	for i := range tracks {
		t := &tracks[i]
		if t.itemIncurred > t.basePlanned {
			t.basePlanned = t.itemIncurred
		}
		t.itemIncurred = 0
	}
}

func distributeToGrowth(space f32, tracks []gridTrack, affected func(*gridTrack) bool) {
	n := 0
	for i := range tracks {
		if affected(&tracks[i]) {
			n++
		}
	}
	if space == 0 || n == 0 {
		return
	}
	glOrBase := func(t *gridTrack) f32 {
		if t.growth == inff {
			return t.base
		}
		return t.growth
	}
	sizes := f32(0)
	for i := range tracks {
		sizes += glOrBase(&tracks[i])
	}
	one := func(*gridTrack) f32 { return 1 }
	noLimit := func(*gridTrack) f32 { return inff }
	extra := distributeUpToLimits(fmax(0, space-sizes), tracks,
		func(t *gridTrack) bool { return affected(t) && (t.infGrowable || t.growth == inff) }, one, glOrBase, noLimit)
	if extra > 0 {
		distributeUpToLimits(extra, tracks, affected, one, glOrBase, noLimit)
	}
	for i := range tracks {
		t := &tracks[i]
		if t.itemIncurred > t.growthPlanned {
			t.growthPlanned = t.itemIncurred
		}
		if some(t.fit) {
			t.growthPlanned = fmin(t.growthPlanned, fmax(t.fit, t.base))
		}
		t.itemIncurred = 0
	}
}

func maximiseTracks(tracks []gridTrack, avail AvailableSpace) {
	used := f32(0)
	for i := range tracks {
		used += tracks[i].base
	}
	free := freeSpace(avail, used)
	if free == inff {
		for i := range tracks {
			tracks[i].base = tracks[i].growth
		}
	} else if free > 0 {
		distributeUpToLimits(free, tracks, func(*gridTrack) bool { return true }, func(*gridTrack) f32 { return 1 },
			func(t *gridTrack) f32 { return t.base }, func(t *gridTrack) f32 { return t.growth })
		for i := range tracks {
			tracks[i].base += tracks[i].itemIncurred
			tracks[i].itemIncurred = 0
		}
	}
}

func freeSpace(a AvailableSpace, used f32) f32 {
	switch a.kind {
	case maxContent:
		return inff
	case minContent:
		return 0
	}
	return a.v - used
}

func expandFlexibleTracks(axis int, tracks, other []gridTrack, items []*gridItem, axisMin, axisMax f32,
	avail AvailableSpace, inner [2]f32, estimate func(*gridTrack, f32) f32) {
	s := &sizer{axis: axis, other: other, inner: inner, estimate: estimate}
	var fraction f32
	switch avail.kind {
	case definite:
		used := f32(0)
		for i := range tracks {
			used += tracks[i].base
		}
		if avail.v-used > 0 {
			fraction = findSizeOfFr(tracks, avail.v)
		}
	case minContent:
		fraction = 0
	default:
		a := f32(0)
		haveA := false
		for i := range tracks {
			t := &tracks[i]
			if t.maxFn.kind != fnFr {
				continue
			}
			v := t.base
			if f := t.flexFactor(); f > 1 {
				v = t.base / f
			}
			if !haveA || v > a {
				a = v
			}
			haveA = true
		}
		b := f32(0)
		haveB := false
		for _, it := range items {
			if !it.crossesFlex[axis] {
				continue
			}
			c := s.maxContent(it, tracks)
			v := findSizeOfFr(it.spanned(axis, tracks), c)
			if !haveB || v > b {
				b = v
			}
			haveB = true
		}
		fraction = fmax(a, b)
		hypo := f32(0)
		for i := range tracks {
			t := &tracks[i]
			if t.maxFn.kind == fnFr {
				hypo += fmax(t.base, t.maxFn.v*fraction)
			} else {
				hypo += t.base
			}
		}
		lo, hi := or(axisMin, 0), or(axisMax, inff)
		if hypo < lo {
			fraction = findSizeOfFr(tracks, lo)
		} else if hypo > hi {
			fraction = findSizeOfFr(tracks, hi)
		}
	}
	for i := range tracks {
		t := &tracks[i]
		if t.maxFn.kind == fnFr {
			t.base = fmax(t.base, t.maxFn.v*fraction)
		}
	}
}

func findSizeOfFr(tracks []gridTrack, space f32) f32 {
	if space == 0 {
		return 0
	}
	hypo := inff
	for range len(tracks) + 1 {
		used, flexSum := f32(0), f32(0)
		for i := range tracks {
			t := &tracks[i]
			if t.maxFn.kind == fnFr && t.maxFn.v*hypo >= t.base {
				flexSum += t.maxFn.v
			} else {
				used += t.base
			}
		}
		prev := hypo
		hypo = (space - used) / fmax(flexSum, 1)
		valid := true
		for i := range tracks {
			t := &tracks[i]
			if t.maxFn.kind == fnFr && !(t.maxFn.v*hypo >= t.base || t.maxFn.v*prev < t.base) {
				valid = false
				break
			}
		}
		if valid {
			break
		}
	}
	return hypo
}

func stretchAutoTracks(tracks []gridTrack, axisMin f32, avail AvailableSpace) {
	n := 0
	for i := range tracks {
		if tracks[i].maxFn.kind == fnAuto {
			n++
		}
	}
	if n == 0 {
		return
	}
	used := f32(0)
	for i := range tracks {
		used += tracks[i].base
	}
	var free f32
	if avail.IsDefinite() {
		free = freeSpace(avail, used)
	} else if some(axisMin) {
		free = axisMin - used
	}
	if free > 0 {
		each := free / f32(n)
		for i := range tracks {
			if tracks[i].maxFn.kind == fnAuto {
				tracks[i].base += each
			}
		}
	}
}

func distributeUpToLimits(space f32, tracks []gridTrack, affected func(*gridTrack) bool, prop func(*gridTrack) f32,
	property func(*gridTrack) f32, limit func(*gridTrack) f32) f32 {
	const threshold = 0.01
	for range len(tracks) + 1 {
		if space <= threshold {
			break
		}
		propSum := f32(0)
		minLimit := f32(0)
		haveMin := false
		for i := range tracks {
			t := &tracks[i]
			if property(t)+t.itemIncurred < limit(t) && affected(t) {
				propSum += prop(t)
				v := (limit(t) - property(t) - t.itemIncurred) / prop(t)
				if !haveMin || v < minLimit {
					minLimit = v
				}
				haveMin = true
			}
		}
		if propSum == 0 {
			break
		}
		inc := fmin(minLimit, space/propSum)
		for i := range tracks {
			t := &tracks[i]
			if !affected(t) {
				continue
			}
			d := inc * prop(t)
			if d > 0 && property(t)+t.itemIncurred+d <= limit(t)+threshold {
				t.itemIncurred += d
				space -= d
			}
		}
	}
	return space
}
