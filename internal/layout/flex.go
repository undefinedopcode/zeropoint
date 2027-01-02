package layout

// The flexbox algorithm, after taffy's compute/flexbox.rs, which follows
// https://www.w3.org/TR/css-flexbox-1/#layout-algorithm step by step.
// Sizes are [2]f32 indexed by axis (0 = horizontal, 1 = vertical); main
// and cross are the container's axes.

type flexItem struct {
	node      *Node
	size      [2]f32
	sizeStyle [2]Dimension
	minSize   [2]f32
	maxSize   [2]f32
	margin    Edges
	auto      [4]bool // auto margins: left, right, top, bottom
	padding   Edges
	alignSelf Align
	safe      bool
	overflow  [2]Overflow
	scrollbar f32
	grow      f32
	shrink    f32

	flexBasisIsDefinite bool
	flexBasis           f32
	innerFlexBasis      f32
	violation           f32
	frozen              bool
	resolvedMinMain     f32
	hypoInner           [2]f32
	hypoOuter           [2]f32
	target              [2]f32
	outerTarget         [2]f32
	contentFlexFraction f32
	offsetMain          f32
	offsetCross         f32
	// asc is how far its baseline is below its margin box's top, if it's
	// aligned by that (based).
	asc   f32
	based bool
}

func (it *flexItem) scrollContainer() bool {
	return it.overflow[0].scrollContainer() || it.overflow[1].scrollContainer()
}

func (it *flexItem) stretched(cross int) bool {
	return it.alignSelf == AlignStretch && !it.node.Style.NoStretch && (it.sizeStyle[cross].Kind == DimAuto || it.node.Style.Lined) &&
		!it.auto[2*cross] && !it.auto[2*cross+1]
}

// autoStart and autoEnd say whether the item's margins along axis are
// auto.
func (it *flexItem) autoStart(axis int) bool { return it.auto[2*axis] }
func (it *flexItem) autoEnd(axis int) bool   { return it.auto[2*axis+1] }

func addMargin(e *Edges, axis int, end bool, v f32) {
	switch {
	case axis == 0 && !end:
		e.Left += v
	case axis == 0:
		e.Right += v
	case !end:
		e.Top += v
	default:
		e.Bottom += v
	}
}

type flexLine struct {
	items     []*flexItem
	crossSize f32
	// above and below are the most its items aligned by their first
	// baselines (0), and by their last (1), reach either side of it.
	above, below [2]f32
	based        [2]bool // there are any
	offsetCross  f32
}

type flexConsts struct {
	main, cross        int
	isRow, isWrap      bool
	balance            bool
	lines              int // at least so many, balancing
	reverse            bool
	wrapReverse        bool
	minSize            [2]f32
	maxSize            [2]f32
	gap                [2]f32
	inset              Edges // padding plus scrollbar gutter
	gutter             [2]f32
	scrollContainer    bool
	alignItems         Align
	alignContent       Content
	justifyContent     Content
	safeJustify        bool
	safeContent        bool
	nodeOuter          [2]f32
	nodeInner          [2]f32
	knownMainDefinite  bool
	hasDefiniteMain    bool
	hasDefiniteCross   bool
	crossAvailDefinite bool
	container          [2]f32
	innerContainer     [2]f32
	// widthOnly: only the container's width is wanted.
	widthOnly bool
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func sumGaps(gap f32, n int) f32 {
	if n <= 1 {
		return 0
	}
	return gap * f32(n-1)
}

func flexLayout(n *Node, in input) output {
	s := &n.Style
	pb := s.Padding.sum()
	minSize, maxSize := resolve2(s.MinSize, in.parent), resolve2(s.MaxSize, in.parent)
	clamped := [2]f32{none, none}
	if in.sizing == inherentSize {
		st := resolve2(s.Size, in.parent)
		for i := range 2 {
			clamped[i] = mClamp(st[i], minSize[i], maxSize[i])
		}
	}
	known := in.known
	for i := range 2 {
		minMax := none
		if some(minSize[i]) && some(maxSize[i]) && maxSize[i] <= minSize[i] {
			minMax = minSize[i]
		}
		known[i] = or(in.known[i], mMax(or(minMax, clamped[i]), pb[i]))
	}
	if in.run == computeSize && some(known[0]) && (some(known[1]) || in.need == 1) {
		return output{size: known} // (only the width wanted, and it's known)
	}
	in.knownDef = [2]bool{in.knownDef[0] || !some(in.known[0]), in.knownDef[1] || !some(in.known[1])}
	in.known = known
	return flexPreliminary(n, in)
}

func flexConstants(s Style, in input) flexConsts {
	c := flexConsts{main: 0, cross: 1, isRow: s.Direction == Row, isWrap: s.Wrap, reverse: s.Reverse, wrapReverse: s.Wrap && s.WrapReverse}
	if !c.isRow {
		c.main, c.cross = 1, 0
	}
	c.balance, c.lines = s.Wrap && s.Balance, max(1, s.Lines)
	c.alignItems = s.AlignItems
	if c.alignItems == AlignNormal {
		c.alignItems = AlignStretch
	}
	c.alignContent = s.AlignContent
	if c.alignContent == ContentNormal {
		c.alignContent = ContentStretch
	}
	c.justifyContent = s.JustifyContent
	if c.justifyContent == ContentNormal {
		c.justifyContent = ContentFlexStart
	}
	c.safeJustify, c.safeContent = s.SafeJustify, s.SafeContent
	c.gutter = gutter(&s)
	c.scrollContainer = s.Overflow[0].scrollContainer() || s.Overflow[1].scrollContainer()
	c.inset = s.Padding
	c.inset.Bottom += c.gutter[1]
	c.inset.Right += c.gutter[0]
	c.nodeOuter = in.known
	insetSum := c.inset.sum()
	c.nodeInner = [2]f32{mSub(in.known[0], insetSum[0]), mSub(in.known[1], insetSum[1])}
	c.knownMainDefinite = in.knownDef[c.main]
	c.hasDefiniteMain = c.knownMainDefinite && some(in.known[c.main])
	c.hasDefiniteCross = in.knownDef[c.cross] && some(in.known[c.cross])
	c.crossAvailDefinite = c.hasDefiniteCross || in.avail[c.cross].IsDefinite()
	c.gap = s.Gap
	c.minSize, c.maxSize = resolve2(s.MinSize, in.parent), resolve2(s.MaxSize, in.parent)
	return c
}

func flexPreliminary(n *Node, in input) output {
	c := flexConstants(n.Style, in)
	if len(n.Children) == 0 {
		return flexEmpty(in, &c)
	}
	items := flexItems(n, &c)
	avail := flexAvailable(in.known, in.avail, &c)
	widthOnly := in.run == computeSize && in.need == 1
	c.widthOnly = widthOnly
	if widthOnly && !c.isRow && !c.isWrap && widthFree(items) && !collapsible(items) {
		// A column's width is its widest item's, and the items' widths
		// don't depend on their heights: they needn't be laid out for
		// them (nested columns, each measuring its items at each width
		// it's asked about, made it many times over).
		for _, it := range items {
			it.target[c.main] = none
		}
		lines := []*flexLine{{items: items}}
		hypotheticalCrossSize(lines[0], &c, in.known, avail)
		flexLineCrossSizes(lines, in.known, &c)
		flexContainerCrossSize(lines, in.known, &c)
		return output{size: c.container}
	}
	flexBaseSizes(&c, avail, items)
	items, dropped := flexCollapse(&c, avail, items)
	lines := flexLines(&c, avail, items)

	if some(c.nodeInner[c.main]) {
		c.innerContainer[c.main] = c.nodeInner[c.main]
		c.container[c.main] = c.nodeInner[c.main] + c.inset.axisSum(c.main)
	} else {
		flexContainerMainSize(avail, lines, &c)
		c.nodeInner[c.main] = c.innerContainer[c.main]
		c.nodeOuter[c.main] = c.container[c.main]
		c.gap[c.main] = n.Style.Gap[c.main]
	}
	if widthOnly && c.isRow {
		// A row's width is its main size: its items' heights needn't be
		// found.
		return output{size: c.container}
	}

	for _, l := range lines {
		resolveFlexibleLengths(l, &c)
	}
	for _, l := range lines {
		hypotheticalCrossSize(l, &c, in.known, avail)
	}
	flexBaselines(lines, &c)
	flexLineCrossSizes(lines, in.known, &c)
	alignContentStretch(lines, in.known, &c)
	usedCrossSize(lines, &c)
	distributeFreeSpace(lines, &c)
	alignItemsCross(lines, &c)
	totalCross := flexContainerCrossSize(lines, in.known, &c)
	if in.run == computeSize {
		return output{size: c.container}
	}
	alignLines(lines, &c, totalCross)
	overflow := flexFinalPass(lines, &c)
	if n.NoteGaps {
		n.FlexLines = noteLines(lines, &c)
	}
	for _, child := range n.Children {
		if child.Style.Display == None {
			hide(child)
		}
	}
	for _, it := range dropped {
		hide(it.node)
		it.node.unrounded.Collapsed = true
	}
	return output{size: c.container, overflow: overflow}
}

func collapsible(items []*flexItem) bool {
	for _, it := range items {
		if it.node.Style.Collapse > 0 {
			return true
		}
	}
	return false
}

// flexCollapse leaves out the items that may go (Style.Collapse), in
// their order, until the rest fit the line at their smallest: their
// minimum sizes, or their hypothetical sizes if they won't shrink. Not
// CSS, which has the items overflow instead; a toolbar wants its least
// needed controls gone, and the rest whole. With no room to speak of (a
// min-content size) they all go; with all the room wanted (max-content)
// none does. A wrapping line has room for them on the next line.
func flexCollapse(c *flexConsts, avail [2]AvailableSpace, items []*flexItem) (kept, dropped []*flexItem) {
	if c.isWrap || !collapsible(items) {
		return items, nil
	}
	main := c.main
	room := c.nodeInner[main]
	if !some(room) {
		switch a := avail[main]; a.kind {
		case definite:
			room = a.v
		case minContent:
			room = 0
		default:
			return items, nil
		}
		if some(c.maxSize[main]) {
			room = fmin(room, c.maxSize[main]-c.inset.axisSum(main))
		}
	}
	smallest := make([]f32, len(items))
	for i, it := range items {
		m := it.hypoInner[main]
		if it.shrink > 0 {
			m = fmax(fmax(or(it.resolvedMinMain, 0), or(it.minSize[main], 0)), it.padding.axisSum(main))
		}
		smallest[i] = m + it.margin.axisSum(main)
	}
	gone := make([]bool, len(items))
	for {
		need, n := f32(0), 0
		for i := range items {
			if !gone[i] {
				need += smallest[i]
				n++
			}
		}
		if need+sumGaps(c.gap[main], n) <= room {
			break
		}
		next := -1
		for i, it := range items {
			k := it.node.Style.Collapse
			if !gone[i] && k > 0 && (next < 0 || k <= items[next].node.Style.Collapse) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		gone[next] = true
	}
	kept = items[:0:0]
	for i, it := range items {
		if gone[i] {
			dropped = append(dropped, it)
		} else {
			kept = append(kept, it)
		}
	}
	return kept, dropped
}

func flexEmpty(in input, c *flexConsts) output {
	avail := flexAvailable(in.known, in.avail, c)
	if some(c.nodeInner[c.main]) {
		c.innerContainer[c.main] = c.nodeInner[c.main]
		c.container[c.main] = c.nodeInner[c.main] + c.inset.axisSum(c.main)
	} else {
		flexContainerMainSize(avail, nil, c)
	}
	flexContainerCrossSize(nil, in.known, c)
	return output{size: c.container}
}

func flexItems(n *Node, c *flexConsts) []*flexItem {
	percentBasis := c.nodeInner
	if !c.knownMainDefinite {
		percentBasis[c.main] = none
	}
	var items []*flexItem
	for _, child := range n.Children {
		s := child.Style
		if s.Display == None {
			continue
		}
		align, safe := s.AlignSelf, s.SafeSelf
		if align == AlignNormal {
			align, safe = c.alignItems, n.Style.SafeItems
		}
		if align == AlignNormal {
			align = AlignStretch
		}
		items = append(items, &flexItem{
			node:      child,
			size:      resolve2(s.Size, percentBasis),
			sizeStyle: s.Size,
			minSize:   resolve2(s.MinSize, percentBasis),
			maxSize:   resolve2(s.MaxSize, percentBasis),
			margin:    s.Margin,
			auto:      s.MarginAuto,
			padding:   s.Padding,
			alignSelf: align,
			safe:      safe,
			overflow:  s.Overflow,
			scrollbar: s.ScrollbarWidth,
			grow:      s.Grow,
			shrink:    s.Shrink,
		})
	}
	return items
}

func flexAvailable(known [2]f32, outer [2]AvailableSpace, c *flexConsts) [2]AvailableSpace {
	var avail [2]AvailableSpace
	insetSum := c.inset.sum()
	for i := range 2 {
		if some(known[i]) {
			avail[i] = Definite(fmax(known[i]-insetSum[i], 0))
		} else {
			avail[i] = outer[i].sub(insetSum[i]).mapDefinite(func(v f32) f32 { return fmax(v, 0) })
		}
	}
	return avail
}

func withAxis(v [2]f32, axis int, x f32) [2]f32 {
	v[axis] = x
	return v
}

func flexBaseSizes(c *flexConsts, avail [2]AvailableSpace, items []*flexItem) {
	main, cross := c.main, c.cross
	for _, it := range items {
		crossParent := c.nodeInner[cross]
		parent := [2]f32{none, none}
		parent[cross] = crossParent

		var crossAvail AvailableSpace
		switch a := avail[cross]; a.kind {
		case definite:
			crossAvail = Definite(mClamp(fmax(c.share(or(crossParent, a.v))-it.margin.axisSum(cross), 0), it.minSize[cross], it.maxSize[cross]))
		case minContent:
			crossAvail = MinContent
			if some(it.minSize[cross]) {
				crossAvail = Definite(it.minSize[cross])
			}
		default:
			crossAvail = MaxContent
			if some(it.maxSize[cross]) {
				crossAvail = Definite(it.maxSize[cross])
			}
		}

		known := withAxis(it.size, main, none)
		known[cross] = mClamp(known[cross], it.minSize[cross], it.maxSize[cross])
		if it.alignSelf == AlignStretch && !some(known[cross]) && (!c.isRow || some(crossParent) && !c.isWrap) {
			// (how tall a line will be isn't known, but a row's only one's)
			known[cross] = crossAvail.Value()
		}

		percentMain := none
		if c.knownMainDefinite {
			percentMain = c.nodeInner[main]
		}
		basisStyle := it.node.Style.Basis
		flexBasis := basisStyle.resolve(percentMain)

		it.flexBasis = func() f32 {
			b := flexBasis
			if !some(b) && basisStyle.Kind == DimAuto && !it.node.Style.ByContent {
				b = it.size[main]
			}
			if some(b) {
				it.flexBasisIsDefinite = true
				return b
			}
			childAvail := [2]AvailableSpace{MaxContent, MaxContent}
			if avail[main].IsMinContent() {
				childAvail[main] = MinContent
			}
			childAvail[cross] = crossAvail
			return measureSize(it.node, known, parent, childAvail, contentSize, main)
		}()

		pbMain := it.padding.axisSum(main)
		it.flexBasis = fmax(it.flexBasis, pbMain)
		it.innerFlexBasis = it.flexBasis - pbMain
		pbSums := it.padding.sum()

		styleMin := it.minSize[main]
		if !some(styleMin) && it.overflow[main].scrollContainer() {
			styleMin = 0
		}
		if some(styleMin) {
			it.resolvedMinMain = styleMin
		} else {
			childAvail := [2]AvailableSpace{MinContent, MinContent}
			childAvail[cross] = crossAvail
			minContentMain := measureSize(it.node, known, parent, childAvail, contentSize, main)
			it.resolvedMinMain = mMax(mMin(mMin(minContentMain, it.size[main]), it.maxSize[main]), pbSums[main])
		}

		hypoMin := mMax(mMax(it.resolvedMinMain, it.minSize[main]), pbSums[main])
		inner := mClamp(it.flexBasis, hypoMin, it.maxSize[main])
		it.hypoInner[main] = inner
		it.hypoOuter[main] = inner + it.margin.axisSum(main)
	}
}

func flexLines(c *flexConsts, avail [2]AvailableSpace, items []*flexItem) []*flexLine {
	if !c.isWrap || !c.knownMainDefinite {
		return []*flexLine{{items: items}}
	}
	main := c.main
	var space AvailableSpace
	switch {
	case some(c.maxSize[main]):
		a := or(avail[main].Value(), c.maxSize[main])
		if !c.hasDefiniteMain {
			a = fmin(a, c.maxSize[main])
		}
		space = Definite(mMax(a, c.minSize[main]))
	case !c.isRow && !c.hasDefiniteMain && avail[main].IsDefinite():
		space = MaxContent
	default:
		space = avail[main]
	}
	if c.balance && space.kind != minContent {
		return balanced(c, items, space)
	}
	switch space.kind {
	case maxContent:
		return []*flexLine{{items: items}}
	case minContent:
		lines := make([]*flexLine, len(items))
		for i, it := range items {
			lines[i] = &flexLine{items: []*flexItem{it}}
		}
		return lines
	}
	var lines []*flexLine
	for len(items) > 0 {
		length := f32(0)
		idx := len(items)
		for i, it := range items {
			g := c.gap[main]
			if i == 0 {
				g = 0
			}
			length += it.hypoOuter[main] + g
			if length > space.v && i != 0 {
				idx = i
				break
			}
		}
		lines = append(lines, &flexLine{items: items[:idx]})
		items = items[idx:]
	}
	return lines
}

func flexContainerMainSize(avail [2]AvailableSpace, lines []*flexLine, c *flexConsts) {
	main, cross := c.main, c.cross
	insetMain := c.inset.axisSum(main)
	itemLength := func(it *flexItem) f32 {
		return fmax(mMax(it.flexBasis, it.minSize[main])+it.margin.axisSum(main), it.padding.axisSum(main))
	}
	longestLine := func() f32 {
		longest := f32(0)
		for _, l := range lines {
			total := sumGaps(c.gap[main], len(l.items))
			for _, it := range l.items {
				total += itemLength(it)
			}
			longest = fmax(longest, total)
		}
		return longest
	}
	outer := c.nodeOuter[main]
	if !some(outer) {
		switch a := avail[main]; {
		case a.IsDefinite():
			outer = longestLine() + insetMain
			if len(lines) > 1 {
				outer = fmax(outer, a.v)
			}
		case a.IsMinContent() && c.isWrap:
			outer = longestLine() + insetMain
		default:
			mainSize := f32(0)
			for _, l := range lines {
				if !c.isRow {
					// (as tall as its items are before they're flexed)
					sum := sumGaps(c.gap[main], len(l.items))
					for _, it := range l.items {
						sum += it.hypoOuter[main]
					}
					mainSize = fmax(mainSize, sum)
					continue
				}
				for _, it := range l.items {
					styleMin, stylePref, styleMax := it.minSize[main], it.size[main], it.maxSize[main]
					if it.node.Style.ByContent {
						stylePref = none
					}
					marginSum := it.margin.axisSum(main)
					clampingBasis := it.flexBasis
					if c.isRow {
						clampingBasis = mMax(it.flexBasis, stylePref)
					}
					basisMin, basisMax := none, none
					if it.shrink == 0 {
						basisMin = clampingBasis
					}
					if it.grow == 0 {
						basisMax = clampingBasis
					}
					minMain := or(or(mMax(styleMin, basisMin), basisMin), it.resolvedMinMain)
					minMain = fmax(minMain, it.resolvedMinMain)
					maxMain := or(or(mMin(styleMax, basisMax), basisMax), f32(inf))

					var contribution f32
					switch {
					case some(stylePref) && (maxMain <= minMain || maxMain <= stylePref):
						contribution = fmax(fmin(stylePref, maxMain), minMain) + marginSum
					case maxMain <= minMain:
						contribution = minMain + marginSum
					case it.scrollContainer():
						// (clamped by its min and max sizes, as any
						// contribution is: an overflow: hidden label with
						// a max-width is no wider for its text)
						contribution = mClamp(it.flexBasis, styleMin, styleMax) + marginSum
					case some(stylePref):
						innerMain := fmax(stylePref, it.padding.axisSum(main))
						if c.isRow {
							contribution = mClamp(innerMain+marginSum, styleMin, styleMax)
						} else {
							contribution = mClamp(fmax(innerMain, it.flexBasis)+marginSum, styleMin, styleMax)
						}
					default:
						crossParent := c.nodeInner[cross]
						crossAvail := avail[cross].mapDefinite(func(v f32) f32 {
							return fmax(or(crossParent, v)-it.margin.axisSum(cross), 0)
						}).clamp(it.minSize[cross], it.maxSize[cross])
						childAvail := avail
						childAvail[cross] = crossAvail
						known := withAxis(it.size, main, none)
						known[cross] = mClamp(known[cross], it.minSize[cross], it.maxSize[cross])
						if it.alignSelf == AlignStretch && !some(known[cross]) {
							known[cross] = crossAvail.Value()
						}
						measured := measureSize(it.node, known, c.nodeInner, childAvail, contentSize, main)
						if c.isRow {
							contribution = mClamp(measured+marginSum, styleMin, styleMax)
						} else {
							contribution = mClamp(fmax(measured, it.flexBasis)+marginSum, styleMin, styleMax)
						}
						// (no less than its base size if it won't shrink,
						// nor more if it won't grow)
						contribution = fmax(fmin(contribution, maxMain+marginSum), minMain+marginSum)
					}
					contribution = mClamp(contribution-marginSum, styleMin, styleMax) + marginSum
					diff := contribution - marginSum - it.flexBasis
					switch {
					case diff > 0:
						it.contentFlexFraction = diff / fmax(1, it.grow)
					case diff < 0:
						it.contentFlexFraction = diff / (fmax(1, it.shrink) * it.innerFlexBasis)
					default:
						it.contentFlexFraction = 0
					}
				}
				floorByLargest := c.isWrap && c.isRow
				largest := f32(0)
				sum := f32(0)
				for _, it := range l.items {
					var contribution f32
					switch {
					case it.contentFlexFraction > 0:
						contribution = fmax(1, it.grow) * it.contentFlexFraction
					case it.contentFlexFraction < 0:
						scaled := fmax(1, it.shrink) * it.innerFlexBasis
						if scaled != 0 {
							contribution = scaled * it.contentFlexFraction
						}
					}
					size := it.flexBasis + contribution + it.margin.axisSum(main)
					if floorByLargest {
						largest = fmax(largest, size)
					}
					sum += size
				}
				mainSize = fmax(mainSize, fmax(largest, sum+sumGaps(c.gap[main], len(l.items))))
			}
			outer = mainSize + insetMain
		}
	}
	outer = fmax(mClamp(outer, c.minSize[main], c.maxSize[main]), insetMain-c.gutter[main])
	inner := fmax(outer-insetMain, 0)
	c.container[main] = outer
	c.innerContainer[main] = inner
	c.nodeInner[main] = inner
}

const inf = 1 << 62

func resolveFlexibleLengths(l *flexLine, c *flexConsts) {
	main := c.main
	totalGap := sumGaps(c.gap[main], len(l.items))
	hypoSum := f32(0)
	for _, it := range l.items {
		hypoSum += it.hypoOuter[main]
	}
	usedFlexFactor := totalGap + hypoSum
	innerMain := or(c.nodeInner[main], 0)
	growing := usedFlexFactor < innerMain
	shrinking := usedFlexFactor > innerMain
	exact := !growing && !shrinking

	for _, it := range l.items {
		it.target[main] = it.hypoInner[main]
		if exact || (it.grow == 0 && it.shrink == 0) ||
			(growing && it.flexBasis > it.hypoInner[main]) ||
			(shrinking && it.flexBasis < it.hypoInner[main]) {
			it.frozen = true
			it.outerTarget[main] = it.target[main] + it.margin.axisSum(main)
		}
	}
	if exact {
		return
	}
	used := totalGap
	for _, it := range l.items {
		if it.frozen {
			used += it.outerTarget[main]
		} else {
			used += it.flexBasis + it.margin.axisSum(main)
		}
	}
	initialFree := or(mSub(c.nodeInner[main], used), 0)

	for {
		allFrozen := true
		itemsSpace, sumGrow, sumShrink := f32(0), f32(0), f32(0)
		for _, it := range l.items {
			if it.frozen {
				itemsSpace += it.outerTarget[main]
			} else {
				allFrozen = false
				itemsSpace += it.flexBasis + it.margin.axisSum(main)
				sumGrow += it.grow
				sumShrink += it.shrink
			}
		}
		if allFrozen {
			break
		}
		used := totalGap + itemsSpace
		var free f32
		switch {
		case growing && sumGrow < 1:
			free = mMin(initialFree*sumGrow-totalGap, mSub(c.nodeInner[main], used))
		case shrinking && sumShrink < 1:
			free = mMax(initialFree*sumShrink-totalGap, mSub(c.nodeInner[main], used))
		default:
			free = or(mSub(c.nodeInner[main], used), usedFlexFactor-used)
		}
		if isNormal(free) {
			if growing && sumGrow > 0 {
				for _, it := range l.items {
					if !it.frozen {
						it.target[main] = it.flexBasis + free*(it.grow/sumGrow)
					}
				}
			} else if shrinking && sumShrink > 0 {
				sumScaled := f32(0)
				for _, it := range l.items {
					if !it.frozen {
						sumScaled += it.innerFlexBasis * it.shrink
					}
				}
				if sumScaled > 0 {
					for _, it := range l.items {
						if !it.frozen {
							it.target[main] = it.flexBasis + free*(it.innerFlexBasis*it.shrink/sumScaled)
						}
					}
				}
			}
		}
		totalViolation := f32(0)
		for _, it := range l.items {
			if it.frozen {
				continue
			}
			clamped := fmax(mClamp(it.target[main], it.resolvedMinMain, it.maxSize[main]), 0)
			it.violation = clamped - it.target[main]
			it.target[main] = clamped
			it.outerTarget[main] = clamped + it.margin.axisSum(main)
			totalViolation += it.violation
		}
		for _, it := range l.items {
			if it.frozen {
				continue
			}
			switch {
			case totalViolation > 0:
				it.frozen = it.violation > 0
			case totalViolation < 0:
				it.frozen = it.violation < 0
			default:
				it.frozen = true
			}
		}
	}
}

// isNormal is f32::is_normal: neither zero, subnormal, infinite nor NaN.
func isNormal(v f32) bool {
	a := v
	if a < 0 {
		a = -a
	}
	return some(v) && a >= 1.1754944e-38 && a <= 3.4028235e38
}

func itemDefiniteness(c *flexConsts, it *flexItem) [2]bool {
	mainDef := c.hasDefiniteMain || it.flexBasisIsDefinite
	crossDef := it.stretched(c.cross) || some(it.size[c.cross]) || (!c.isRow && c.crossAvailDefinite)
	var d [2]bool
	d[c.main], d[c.cross] = mainDef, crossDef
	return d
}

func hypotheticalCrossSize(l *flexLine, c *flexConsts, nodeSize [2]f32, avail [2]AvailableSpace) {
	main, cross := c.main, c.cross
	lineCrossKnown := !c.isWrap && some(nodeSize[cross])
	for _, it := range l.items {
		pbCross := it.padding.axisSum(cross)
		if lineCrossKnown && it.stretched(cross) {
			continue
		}
		availMain := Definite(fmax(c.container[main]-it.margin.axisSum(main), 0))
		childCross := mMax(mClamp(it.size[cross], it.minSize[cross], it.maxSize[cross]), pbCross)
		availCross := avail[cross].mapDefinite(func(v f32) f32 {
			return fmax(c.share(v)-it.margin.axisSum(cross), 0)
		}).clamp(it.minSize[cross], it.maxSize[cross]).mapDefinite(func(v f32) f32 { return fmax(v, pbCross) })

		inner := childCross
		if !some(inner) {
			var known [2]f32
			known[main], known[cross] = it.target[main], childCross
			var childAvail [2]AvailableSpace
			childAvail[main], childAvail[cross] = availMain, availCross
			var need uint8
			if c.widthOnly && cross == 0 {
				need = 1 // a column's width wanted: the items' heights aren't
			}
			out := computeChild(it.node, input{
				known: known, knownDef: itemDefiniteness(c, it), parent: c.nodeInner,
				avail: childAvail, sizing: contentSize, run: computeSize, need: need,
			})
			inner = fmax(mClamp(out.size[cross], it.minSize[cross], it.maxSize[cross]), pbCross)
		}
		it.hypoInner[cross] = inner
		it.hypoOuter[cross] = inner + it.margin.axisSum(cross)
	}
}

// flexBaselines finds the baselines of the items aligned by them: down a
// column, their near edges.
func flexBaselines(lines []*flexLine, c *flexConsts) {
	for _, l := range lines {
		for _, it := range l.items {
			last := it.alignSelf == AlignLastBaseline
			if !last && it.alignSelf != AlignBaseline || it.autoStart(c.cross) || it.autoEnd(c.cross) {
				continue
			}
			it.based, it.asc = true, it.margin.start(c.cross)
			if c.isRow {
				h := it.hypoInner[1]
				if f := it.node.Baseline; f != nil {
					h = f(it.target[0], h, last)
				}
				it.asc += h
			}
			i := btoi(last)
			below := it.hypoOuter[c.cross] - it.asc
			if !l.based[i] {
				l.based[i], l.above[i], l.below[i] = true, it.asc, below
				continue
			}
			l.above[i], l.below[i] = fmax(l.above[i], it.asc), fmax(l.below[i], below)
		}
	}
}

func flexLineCrossSizes(lines []*flexLine, nodeSize [2]f32, c *flexConsts) {
	cross := c.cross
	insetCross := c.inset.axisSum(cross)
	if !c.isWrap && some(nodeSize[cross]) {
		lines[0].crossSize = or(mMax(mSub(mClamp(nodeSize[cross], c.minSize[cross], c.maxSize[cross]), insetCross), 0), 0)
		return
	}
	for _, l := range lines {
		l.crossSize = 0
		for _, it := range l.items {
			l.crossSize = fmax(l.crossSize, it.hypoOuter[cross])
		}
		for i := range l.above {
			l.crossSize = fmax(l.crossSize, l.above[i]+l.below[i])
		}
	}
	if !c.isWrap {
		lines[0].crossSize = mClamp(lines[0].crossSize, mSub(c.minSize[cross], insetCross), mSub(c.maxSize[cross], insetCross))
	}
}

func alignContentStretch(lines []*flexLine, nodeSize [2]f32, c *flexConsts) {
	if c.alignContent != ContentStretch {
		return
	}
	cross := c.cross
	minInner := or(mMax(mSub(mClamp(or(nodeSize[cross], c.minSize[cross]), c.minSize[cross], c.maxSize[cross]), c.inset.axisSum(cross)), 0), 0)
	total := sumGaps(c.gap[cross], len(lines))
	for _, l := range lines {
		total += l.crossSize
	}
	if total < minInner {
		add := (minInner - total) / f32(len(lines))
		for _, l := range lines {
			l.crossSize += add
		}
	}
}

func usedCrossSize(lines []*flexLine, c *flexConsts) {
	cross := c.cross
	for _, l := range lines {
		for _, it := range l.items {
			st, room := it.node.Style, fmax(l.crossSize-it.margin.axisSum(cross), 0)
			least, most := it.minSize[cross], resolve2(st.MaxSize, c.nodeInner)[cross]
			if st.LinedMin {
				least = room
			}
			if st.LinedMax {
				most = room
			}
			switch {
			case it.stretched(cross):
				it.target[cross] = mClamp(room, least, most)
			case st.LinedMin || st.LinedMax:
				it.target[cross] = mClamp(or(it.size[cross], it.hypoInner[cross]), least, most)
			default:
				it.target[cross] = it.hypoInner[cross]
			}
			it.outerTarget[cross] = it.target[cross] + it.margin.axisSum(cross)
		}
	}
}

// alignmentFallback is taffy's apply_alignment_fallback.
func alignmentFallback(free f32, n int, mode Content) Content {
	if mode == ContentNormal {
		mode = ContentStretch
	}
	safe := false
	if n <= 1 || free <= 0 {
		switch mode {
		case ContentStretch, ContentSpaceBetween:
			mode = ContentFlexStart
		case ContentSpaceAround, ContentSpaceEvenly:
			mode, safe = ContentCenter, true
		}
	}
	if free <= 0 && safe {
		mode = ContentStart
	}
	return mode
}

// placed is mode with start and end, which don't turn round with the axis,
// as the ends of one that's reversed; and start if it's to be safe and
// there's no room.
func placed(mode Content, free f32, safe, reversed bool) Content {
	if safe && free < 0 {
		mode = ContentStart
	}
	if reversed {
		switch mode {
		case ContentStart:
			return ContentFlexEnd
		case ContentEnd:
			return ContentFlexStart
		}
	}
	return mode
}

// alignmentOffset is taffy's compute_alignment_offset (never reversed).
func alignmentOffset(free f32, n int, gap f32, mode Content, first bool) f32 {
	if first {
		switch mode {
		case ContentEnd, ContentFlexEnd:
			return free
		case ContentCenter:
			return free / 2
		case ContentSpaceAround:
			if free >= 0 {
				return free / f32(n) / 2
			}
			return free / 2
		case ContentSpaceEvenly:
			if free >= 0 {
				return free / f32(n+1)
			}
			return free / 2
		}
		return 0
	}
	free = fmax(free, 0)
	switch mode {
	case ContentSpaceBetween:
		return gap + free/f32(n-1)
	case ContentSpaceAround:
		return gap + free/f32(n)
	case ContentSpaceEvenly:
		return gap + free/f32(n+1)
	}
	return gap
}

func distributeFreeSpace(lines []*flexLine, c *flexConsts) {
	main := c.main
	for _, l := range lines {
		used := sumGaps(c.gap[main], len(l.items))
		for _, it := range l.items {
			used += it.outerTarget[main]
		}
		free := c.innerContainer[main] - used
		autos := 0
		for _, it := range l.items {
			if it.autoStart(main) {
				autos++
			}
			if it.autoEnd(main) {
				autos++
			}
		}
		if autos > 0 {
			// Auto margins take the free space, before justify-content.
			share := fmax(free, 0) / f32(autos)
			for i, it := range l.items {
				if it.autoStart(main) {
					addMargin(&it.margin, main, false, share)
				}
				if it.autoEnd(main) {
					addMargin(&it.margin, main, true, share)
				}
				if it.autoStart(main) || it.autoEnd(main) {
					it.outerTarget[main] += share * f32(btoi(it.autoStart(main))+btoi(it.autoEnd(main)))
				}
				it.offsetMain = 0
				if i > 0 {
					it.offsetMain = c.gap[main]
				}
			}
			continue
		}
		mode := placed(alignmentFallback(free, len(l.items), c.justifyContent), free, c.safeJustify, c.reverse)
		for i, it := range l.items {
			it.offsetMain = alignmentOffset(free, len(l.items), c.gap[main], mode, i == 0)
		}
	}
}

func alignItemsCross(lines []*flexLine, c *flexConsts) {
	cross := c.cross
	for _, l := range lines {
		for _, it := range l.items {
			free := l.crossSize - it.outerTarget[cross]
			if s, e := it.autoStart(cross), it.autoEnd(cross); s || e {
				if c.wrapReverse {
					s, e = e, s
				}
				free = fmax(free, 0)
				switch {
				case s && e:
					it.offsetCross = free / 2
				case s:
					it.offsetCross = free
				default:
					it.offsetCross = 0
				}
				continue
			}
			if it.based {
				// Its group's at the start of the line, or at the end (a
				// last baseline's), as one.
				i := btoi(it.alignSelf == AlignLastBaseline)
				off := l.above[i] - it.asc
				if (i == 1) != c.wrapReverse {
					off += l.crossSize - l.above[i] - l.below[i]
				}
				if c.wrapReverse {
					off = free - off
				}
				it.offsetCross = off
				continue
			}
			at := it.alignSelf
			if it.safe && free < 0 {
				at = AlignStart
			}
			if c.wrapReverse {
				switch at {
				case AlignStart:
					at = AlignFlexEnd
				case AlignEnd:
					at = AlignFlexStart
				}
			}
			switch at {
			case AlignEnd, AlignFlexEnd, AlignLastBaseline:
				it.offsetCross = free
			case AlignCenter:
				it.offsetCross = free / 2
			default:
				it.offsetCross = 0
			}
		}
	}
}

func flexContainerCrossSize(lines []*flexLine, nodeSize [2]f32, c *flexConsts) f32 {
	cross := c.cross
	total := f32(0)
	for _, l := range lines {
		total += l.crossSize
	}
	insetCross := c.inset.axisSum(cross)
	outer := or(nodeSize[cross], total+sumGaps(c.gap[cross], len(lines))+insetCross)
	outer = fmax(mClamp(outer, c.minSize[cross], c.maxSize[cross]), insetCross-c.gutter[cross])
	c.container[cross] = outer
	c.innerContainer[cross] = fmax(outer-insetCross, 0)
	return total
}

func alignLines(lines []*flexLine, c *flexConsts, totalCross f32) {
	cross := c.cross
	free := c.innerContainer[cross] - totalCross - sumGaps(c.gap[cross], len(lines))
	mode := placed(alignmentFallback(free, len(lines), c.alignContent), free, c.safeContent, c.wrapReverse)
	for i, l := range lines {
		l.offsetCross = alignmentOffset(free, len(lines), c.gap[cross], mode, i == 0)
	}
}

// noteLines says where laid out lines and their items are.
func noteLines(lines []*flexLine, c *flexConsts) []FlexLine {
	out := make([]FlexLine, len(lines))
	at := c.inset.start(c.cross)
	place := func(axis int, back bool, from, size f32) (a, b float32) {
		if back {
			s0 := c.inset.start(axis)
			from = s0 + c.innerContainer[axis] - (from - s0) - size
		}
		return float32(from), float32(from + size)
	}
	for i, l := range lines {
		at += l.offsetCross
		out[i].From, out[i].To = place(c.cross, c.wrapReverse, at, l.crossSize)
		at += l.crossSize
		x := c.inset.start(c.main)
		for _, it := range l.items {
			size := it.margin.axisSum(c.main) + it.target[c.main]
			a, b := place(c.main, c.reverse, x+it.offsetMain, size)
			out[i].Items = append(out[i].Items, [2]float32{a, b})
			x += it.offsetMain + size
		}
	}
	return out
}

func flexFinalPass(lines []*flexLine, c *flexConsts) Rect {
	main, cross := c.main, c.cross
	offsetCross := c.inset.start(cross)
	var overflow Rect
	for li, l := range lines {
		offsetMain := c.inset.start(main)
		for _, it := range l.items {
			var avail [2]AvailableSpace
			msum := it.margin.sum()
			for i := range 2 {
				avail[i] = Definite(fmax(c.container[i]-msum[i], 0))
			}
			out := computeChild(it.node, input{
				known: it.target, knownDef: itemDefiniteness(c, it), parent: c.nodeInner,
				avail: avail, sizing: contentSize, run: performLayout,
			})
			// (reversed, an item's far margin comes first: it's placed
			// from the far side)
			lead := [2]f32{it.margin.start(0), it.margin.start(1)}
			if c.reverse {
				lead[main] = it.margin.end(main)
			}
			if c.wrapReverse {
				lead[cross] = it.margin.end(cross)
			}
			om := offsetMain + it.offsetMain + lead[main]
			oc := offsetCross + it.offsetCross + l.offsetCross + lead[cross]
			if c.reverse {
				s0 := c.inset.start(main)
				om = s0 + c.innerContainer[main] - (om - s0) - out.size[main]
			}
			if c.wrapReverse {
				s0 := c.inset.start(cross)
				oc = s0 + c.innerContainer[cross] - (oc - s0) - out.size[cross]
			}
			var loc [2]f32
			loc[main], loc[cross] = om, oc
			sb := scrollbarSize(&it.node.Style)
			it.node.unrounded = Layout{X: loc[0], Y: loc[1], W: out.size[0], H: out.size[1],
				ScrollbarW: sb[0], ScrollbarH: sb[1], Overflow: out.overflow, Line: li}
			offsetMain += it.offsetMain + it.margin.axisSum(main) + out.size[main]
			overflow = overflow.union(overflowContribution(loc, out.size, out.overflow, it.overflow, c.scrollContainer))
		}
		offsetCross += l.offsetCross + l.crossSize
	}
	if c.scrollContainer {
		overflow.Right += c.inset.Right - c.gutter[0]
		overflow.Bottom += c.inset.Bottom - c.gutter[1]
	}
	return overflow
}

// overflowContribution is taffy's compute_scrollable_overflow_contribution.
func overflowContribution(loc, size [2]f32, r Rect, ov [2]Overflow, parentScrolls bool) Rect {
	scroll := ov[0].scrollContainer() || ov[1].scrollContainer()
	px, py := !scroll && ov[0] == Visible, !scroll && ov[1] == Visible
	endW, endH := size[0], size[1]
	if px {
		endW = fmax(size[0], r.Right)
	}
	if py {
		endH = fmax(size[1], r.Bottom)
	}
	if endW <= 0 || endH <= 0 {
		return Rect{}
	}
	var sx, sy f32
	if px {
		sx = fmin(0, r.Left)
	}
	if py {
		sy = fmin(0, r.Top)
	}
	out := Rect{Left: loc[0] + sx, Right: loc[0] + endW, Top: loc[1] + sy, Bottom: loc[1] + endH}
	if parentScrolls && (out.Right <= 0 || out.Bottom <= 0) {
		return Rect{}
	}
	return out
}

// widthFree says whether all the items are leaves whose widths don't
// depend on their heights.
func widthFree(items []*flexItem) bool {
	for _, it := range items {
		if !it.node.WidthFree || len(it.node.Children) > 0 {
			return false
		}
	}
	return true
}
