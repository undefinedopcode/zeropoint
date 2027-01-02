// Package layout is a CSS flexbox and grid layout engine, closely
// following taffy (the Rust engine the first puddle server
// used). It departs from CSS in one place, on request: a scroll
// container's content need not set its min-content size along the axis it
// scrolls (see scrollMinContent).
//
// It supports what puddle needs: flex rows and columns with wrapping,
// grow/shrink/basis, min/max sizes, padding, margins, gaps, alignment and
// justification, scroll containers that reserve scrollbar space, CSS grid
// with fixed, percentage, fr, auto and content-sized tracks, spans and
// placement, hidden nodes, and leaves measured by a callback. For the web
// engine it also has auto margins, reversed directions and wrap-reverse,
// minmax() and fit-content() tracks, implicit (grid-auto-*) tracks,
// placements by their end line and justify-items, and ComputeExact for
// unrounded results. It does not support absolute positioning, borders
// (callers fold them into padding), aspect ratios, baselines or
// right-to-left layout.
//
// All arithmetic is in float32, as in taffy, and the final layout is
// rounded the way taffy rounds it, so results match cell for cell.
//
// Copied from puddle (github.com/undefinedopcode/puddle, internal/layout at
// 6898499), where it lays out terminal cells. zeropoint feeds it physical
// pixels, so the rounding lands edges on device pixels.
package layout

import "math"

type f32 = float32

// none marks an unknown size, like Rust's Option::None.
var none = f32(math.NaN())

func some(v f32) bool { return v == v }

func or(a, b f32) f32 {
	if some(a) {
		return a
	}
	return b
}

// The maybe* functions follow taffy's MaybeMath for Option<f32>: an
// unknown left side stays unknown, an unknown right side is ignored.

func mMin(a, b f32) f32 {
	if some(a) && some(b) && b < a {
		return b
	}
	return a
}

func mMax(a, b f32) f32 {
	if some(a) && some(b) && b > a {
		return b
	}
	return a
}

func mClamp(a, lo, hi f32) f32 { return mMax(mMin(a, hi), lo) }

func mAdd(a, b f32) f32 {
	if some(a) && some(b) {
		return a + b
	}
	return a
}

func mSub(a, b f32) f32 {
	if some(a) && some(b) {
		return a - b
	}
	return a
}

// fmax and fmin are f32::max and f32::min, which ignore a NaN operand.
func fmax(a, b f32) f32 {
	if !some(a) || b > a {
		return b
	}
	return a
}

func fmin(a, b f32) f32 {
	if !some(a) || b < a {
		return b
	}
	return a
}

// round is taffy's rounding: halves round up, also for negatives.
func round(v f32) f32 { return f32(math.Floor(float64(v + 0.5))) }

// --------------------------------------------------------------- styles --

// Dimension is a size: auto, a length in cells, or a fraction of the
// parent's size.
type Dimension struct {
	Kind  DimKind
	Value f32
	// Add is added to a length or percentage (calc(50% + 10px), or a
	// content-box size's padding and border).
	Add f32
	// Of, if set, is a percentage's size from its basis in place of
	// Value*basis (a min() or round() of a percentage); Add is added.
	Of func(basis f32) f32
}

type DimKind uint8

const (
	DimAuto DimKind = iota
	DimLength
	DimPercent
)

// Auto, Length and Percent build dimensions; Percent takes a fraction
// (0.5 is 50%).
var Auto = Dimension{}

func Length(v f32) Dimension  { return Dimension{Kind: DimLength, Value: v} }
func Percent(v f32) Dimension { return Dimension{Kind: DimPercent, Value: v} }

// resolve is the size against basis, or none for auto (or a percentage of
// an unknown basis).
func (d Dimension) resolve(basis f32) f32 {
	switch d.Kind {
	case DimLength:
		return d.Value + d.Add
	case DimPercent:
		if some(basis) {
			if d.Of != nil {
				return d.Of(basis) + d.Add
			}
			return d.Value*basis + d.Add
		}
	}
	return none
}

func resolve2(d [2]Dimension, basis [2]f32) [2]f32 {
	return [2]f32{d[0].resolve(basis[0]), d[1].resolve(basis[1])}
}

type Display uint8

const (
	Flex Display = iota
	Grid
	None
)

type FlexDirection uint8

const (
	Row FlexDirection = iota
	Column
)

type Overflow uint8

const (
	Visible Overflow = iota
	Hidden
	Scroll
)

func (o Overflow) scrollContainer() bool { return o != Visible }

// Align is align-items / align-self / justify-self.
type Align uint8

const (
	AlignNormal Align = iota
	AlignStart
	AlignEnd
	AlignFlexStart
	AlignFlexEnd
	AlignCenter
	AlignStretch
	// (a row flex container's items: Node.Baseline)
	AlignBaseline
	AlignLastBaseline
)

// Content is justify-content / align-content.
type Content uint8

const (
	ContentNormal Content = iota
	ContentStart
	ContentEnd
	ContentFlexStart
	ContentFlexEnd
	ContentCenter
	ContentStretch
	ContentSpaceBetween
	ContentSpaceAround
	ContentSpaceEvenly
)

// Edges are padding or margin sizes, in cells.
type Edges struct{ Left, Right, Top, Bottom f32 }

func (e Edges) sum() [2]f32 { return [2]f32{e.Left + e.Right, e.Top + e.Bottom} }

// axisSum is the sum along axis 0 (horizontal) or 1 (vertical).
func (e Edges) axisSum(axis int) f32 { return e.sum()[axis] }

func (e Edges) start(axis int) f32 {
	if axis == 0 {
		return e.Left
	}
	return e.Top
}

func (e Edges) end(axis int) f32 {
	if axis == 0 {
		return e.Right
	}
	return e.Bottom
}

// TrackKind is the kind of a grid track sizing function.
type TrackKind uint8

const (
	TrackAuto TrackKind = iota
	TrackLength
	TrackPercent
	TrackFr
	TrackMinContent
	TrackMaxContent
	TrackFitContent
)

// Track is a grid track: Percent takes a fraction, as for Dimension.
// With HasMax it's minmax(Kind Value, MaxKind MaxValue); FitContent
// makes it fit-content(MaxValue, a length).
type Track struct {
	Kind     TrackKind
	Value    f32
	HasMax   bool
	MaxKind  TrackKind
	MaxValue f32
}

// Placement is where a grid item goes on one axis: a 1-based start line
// (0 for auto placement) and a span (0 or 1 for a single track), or an
// end line (0 for none) instead of the span or with the start.
type Placement struct {
	Start int
	Span  int
	End   int
	// Fixed says it goes from line From to line To, counted from 0 at the
	// explicit grid's first, wherever they are (before it, too).
	Fixed    bool
	From, To int
}

// Style is a node's CSS. Make one with NewStyle: flex-shrink defaults to 1.
type Style struct {
	Display   Display
	Direction FlexDirection
	Wrap      bool
	// Reverse lays the main axis out end to start (row-reverse,
	// column-reverse), WrapReverse the lines.
	Reverse, WrapReverse bool
	// Balance makes a wrapping container's lines as alike in length as can
	// be, and at least Lines of them (which any wrapping one's items take
	// their room across to be shared by).
	Balance        bool
	Lines          int
	Gap            [2]f32
	AlignItems     Align
	AlignSelf      Align
	JustifySelf    Align
	JustifyContent Content
	AlignContent   Content
	// SafeJustify, SafeContent and SafeSelf (an item's, and what a
	// container's items have) start at the start where there's no room.
	SafeJustify, SafeContent, SafeItems, SafeSelf bool
	// SafeJustifySelf and SafeJustifyItems are the same along a grid's rows.
	SafeJustifySelf, SafeJustifyItems bool
	// NoStretch: the item isn't stretched, for all that its size is auto.
	NoStretch bool
	// Lined: the item's stretched across its line though its size isn't
	// auto: that's only what its line is sized by.
	Lined bool
	// LinedMin and LinedMax: the least and the most it is across its line
	// is what the line has for it, once that's sized.
	LinedMin, LinedMax bool
	// ByContent: the item's flex-basis has it go by what's in it, whatever
	// its size along the main axis.
	ByContent    bool
	Grow, Shrink f32
	Basis        Dimension
	Size         [2]Dimension
	MinSize      [2]Dimension
	MaxSize      [2]Dimension
	Padding      Edges
	Margin       Edges
	Overflow     [2]Overflow
	// ScrolledMinContent leaves the content out of the node's
	// min-content size along the axes it scrolls: not CSS (see
	// scrollMinContent).
	ScrolledMinContent bool
	ScrollbarWidth     f32
	Columns, Rows      []Track
	Column, Row        Placement
	// AutoColumns and AutoRows size the tracks the explicit grid doesn't
	// have (repeating; none: auto).
	AutoColumns, AutoRows []Track
	JustifyItems          Align
	// Subgrid says, for a grid item that's a grid itself, that its
	// columns (0) or rows (1) are its parent's (grid-template-columns:
	// subgrid): its items, Children, size the parent's tracks it spans,
	// and are laid out on them. Not in a grid, it has none in that axis.
	Subgrid [2]bool
	// FlowColumn has a grid's items without a place fill its columns one
	// by one, not its rows; FlowDense, go back to fill gaps left before.
	// WidthBy, if set, is the width of a grid item without one of its own
	// once its height is known (its ratio's), both of its border box.
	WidthBy func(h float32) float32
	// WidthOfHeight says a grid item's width can depend on its height some
	// other way (an image in it as tall as it is).
	WidthOfHeight bool
	// RowGapOf, if set, is a grid's gap between rows from its height, not
	// known before it's laid out (Gap is what it is till then).
	RowGapOf func(h float32) float32
	// NoMore says a grid has no tracks in an axis but its template's: what
	// goes past them is in the last (a subgrid's, given it).
	NoMore [2]bool
	// OwnGap says a subgrid's gaps are its own Gap in an axis, not its
	// parent's.
	OwnGap [2]bool
	// AutoFit is, by axis (columns, rows), the template tracks collapsed
	// if there's nothing in them: from, to (repeat(auto-fit)).
	AutoFit               [2][2]int
	FlowColumn, FlowDense bool
	// MarginAuto says which margins (left, right, top, bottom) are auto:
	// they take the free space a flex or grid item leaves.
	MarginAuto [4]bool
	// Collapse lets a flex item be left out when a line without wrapping
	// hasn't room for its items at their smallest: those with the
	// lowest Collapse go first (the later of equals first), until the
	// rest fit. 0 never goes. Not CSS (see flexCollapse).
	Collapse int
}

func NewStyle() Style { return Style{Shrink: 1} }

// ---------------------------------------------------------------- nodes --

// AvailableSpace is the room a node is laid out into: a definite size, or
// a min- or max-content constraint.
type AvailableSpace struct {
	kind uint8
	v    f32
}

const (
	definite uint8 = iota
	minContent
	maxContent
)

func Definite(v f32) AvailableSpace { return AvailableSpace{definite, v} }

var (
	MinContent = AvailableSpace{kind: minContent}
	MaxContent = AvailableSpace{kind: maxContent}
)

// Value is the definite size, or none.
func (a AvailableSpace) Value() f32 {
	if a.kind == definite {
		return a.v
	}
	return none
}

func (a AvailableSpace) IsDefinite() bool   { return a.kind == definite }
func (a AvailableSpace) IsMinContent() bool { return a.kind == minContent }

func (a AvailableSpace) mapDefinite(f func(f32) f32) AvailableSpace {
	if a.kind == definite {
		return Definite(f(a.v))
	}
	return a
}

func (a AvailableSpace) sub(v f32) AvailableSpace {
	return a.mapDefinite(func(x f32) f32 { return x - v })
}

// set replaces the space with a known size, if there is one.
func (a AvailableSpace) set(v f32) AvailableSpace {
	if some(v) {
		return Definite(v)
	}
	return a
}

func (a AvailableSpace) clamp(lo, hi f32) AvailableSpace {
	return a.mapDefinite(func(x f32) f32 { return mClamp(x, lo, hi) })
}

// MeasureFunc sizes a leaf's content: known holds sizes already decided
// (or NaN), avail the room there is.
type MeasureFunc func(known [2]float32, avail [2]AvailableSpace) [2]float32

// Node is a box in the layout tree.
type Node struct {
	Style    Style
	Children []*Node
	Measure  MeasureFunc
	// MeasureWidth, if set, is Measure's width alone, for when only that
	// is wanted (sizing columns): a leaf whose height takes laying out its
	// content needn't, then.
	MeasureWidth func(known [2]float32, avail [2]AvailableSpace) float32
	// WidthFree says the leaf's width doesn't depend on its height: a
	// column flex container of such items is as wide as they are, found
	// without laying them out for their heights.
	WidthFree bool
	// Baseline, if set, is how far below its top the leaf's first (or
	// last) baseline is when it's w by h, for AlignBaseline.
	Baseline func(w, h float32, last bool) float32
	// BaseAt, if set, is how far a grid item's baseline is from its left
	// (axis 0) or its top (1) when it's w by h: the one it's aligned by
	// with the others at the start of their tracks, or (end) at their end.
	// loose says it can't be, if the tracks are sized by what's in them: it
	// has no baseline of its own, and its size goes by theirs.
	BaseAt func(axis int, w, h float32, end bool) (at float32, loose bool)
	// InArea, if set, makes Style a grid item's in an area w wide (< 0:
	// not known), for one whose margins or padding are percentages of it.
	InArea func(w float32)
	// Shim is how far a subgrid's item is moved, down from the top and up
	// from the bottom, for its baseline to be where those of its parent's
	// row are; Shimmed says it's given.
	Shim    [2]f32
	Shimmed bool

	unrounded Layout
	// Layout is the result of the last Compute, rounded to whole cells.
	Layout Layout
	// Tracks are a grid container's column and row sizes, from the last
	// time it was laid out (not just measured), and Gutters the spaces
	// between them.
	Tracks, Gutters [2][]float32
	// TrackStarts are where the tracks start, in the border box.
	TrackStarts [2][]float32
	// Before is how many of the tracks come before the explicit grid.
	Before [2]int
	// NoteGaps has a container's gaps noted, for what's drawn in them:
	// a flexbox's lines, or which tracks are collapsed and which each of a
	// grid's items is in.
	NoteGaps  bool
	FlexLines []FlexLine
	Shut      [2][]bool
	Cells     [][2][2]int
	// sub are a subgrid's tracks, from its parent (Style.Subgrid).
	sub [2]*subTracks

	measures sizes
	perform  *cacheEntry
}

// FlexLine is a flexbox's line: from where to where it is across the
// lines, and from where to where each of its items is along it, with its
// margins. (Reversed, they go down from the far side.)
type FlexLine struct {
	From, To float32
	Items    [][2]float32
}

// Layout is a node's computed box, relative to its parent.
type Layout struct {
	X, Y, W, H f32
	// ScrollbarW is the width reserved for a vertical scrollbar,
	// ScrollbarH the height for a horizontal one.
	ScrollbarW, ScrollbarH f32
	// Overflow is the extent of the node's content (which may exceed the
	// node itself), relative to its origin.
	Overflow Rect
	// Collapsed says the node was left out for want of room
	// (Style.Collapse): it has no size, and nor has anything in it.
	Collapsed bool
	// Line is which of its flex container's lines the node's on; of a
	// grid's item, its first row, LastLine its last and Col its first
	// column (from the grid's first explicit ones, 0).
	Line, LastLine, Col, LastCol int
	// AreaW and AreaH are the size of a grid item's area.
	AreaW, AreaH f32
}

// Rect is a box by its edges.
type Rect struct{ Left, Right, Top, Bottom f32 }

func (r Rect) union(o Rect) Rect {
	return Rect{fmin(r.Left, o.Left), fmax(r.Right, o.Right), fmin(r.Top, o.Top), fmax(r.Bottom, o.Bottom)}
}

const (
	computeSize uint8 = iota
	performLayout
)

const (
	inherentSize uint8 = iota
	contentSize
)

type input struct {
	known    [2]f32
	knownDef [2]bool
	parent   [2]f32
	avail    [2]AvailableSpace
	sizing   uint8
	run      uint8
	// need is the size wanted: 0 both, 1 the width, 2 the height.
	need uint8
}

type output struct {
	size     [2]f32
	overflow Rect
}

type cacheKey struct {
	known, parent [2]f32 // -1 for none
	knownDef      [2]bool
	avail         [2]AvailableSpace
	sizing, run   uint8
	need          uint8
}

type cacheEntry struct {
	key cacheKey
	out output
}

// sizes are what a node was measured at: a few, mostly, gone through one
// by one, and those past fewSizes by their keys' hashes.
type sizes struct {
	few  []cacheEntry
	more map[cacheKey]output
}

const fewSizes = 12

func (z *sizes) find(k *cacheKey) *output {
	for i := range z.few {
		if e := &z.few[i]; e.key == *k {
			return &e.out
		}
	}
	if z.more != nil {
		if out, ok := z.more[*k]; ok {
			return &out
		}
	}
	return nil
}

func (z *sizes) add(k *cacheKey, out *output) {
	if len(z.few) < fewSizes {
		if z.few == nil {
			z.few = make([]cacheEntry, 0, 3)
		}
		z.few = append(z.few, cacheEntry{*k, *out})
		return
	}
	if z.more == nil {
		z.more = map[cacheKey]output{}
	}
	z.more[*k] = *out
}

func keyOf(in input) cacheKey {
	k := cacheKey{knownDef: in.knownDef, avail: in.avail, sizing: in.sizing, run: in.run, need: in.need}
	for i := range 2 {
		k.known[i], k.parent[i] = or(in.known[i], -1), or(in.parent[i], -1)
		if !in.avail[i].IsDefinite() {
			k.avail[i].v = 0
		}
	}
	return k
}

// Compute lays out root (and everything under it) into width x height
// cells; results are in each node's Layout. Repeated calls reuse earlier
// work as long as the tree hasn't changed; after changing a tree, build a
// new one rather than editing nodes in place.
func Compute(root *Node, width, height float32) {
	in := input{
		known:    [2]f32{none, none},
		knownDef: [2]bool{true, true},
		parent:   [2]f32{width, height},
		avail:    [2]AvailableSpace{Definite(width), Definite(height)},
		sizing:   inherentSize,
		run:      performLayout,
	}
	m := root.Style.Margin
	in.avail[0] = Definite(fmax(width-m.Left-m.Right, 0))
	in.avail[1] = Definite(fmax(height-m.Top-m.Bottom, 0))
	out := computeChild(root, in)
	root.unrounded = Layout{
		X: m.Left, Y: m.Top, W: out.size[0], H: out.size[1],
		ScrollbarW: scrollbarSize(&root.Style)[0], ScrollbarH: scrollbarSize(&root.Style)[1],
		Overflow: out.overflow,
	}
	roundLayout(root, 0, 0)
}

func scrollbarSize(s *Style) [2]f32 {
	var sz [2]f32
	if s.Overflow[1] == Scroll {
		sz[0] = s.ScrollbarWidth
	}
	if s.Overflow[0] == Scroll {
		sz[1] = s.ScrollbarWidth
	}
	return sz
}

// gutter is the space reserved for scrollbars: a vertically scrolling
// node needs horizontal room, and vice versa.
func gutter(s *Style) [2]f32 {
	var g [2]f32
	if s.Overflow[1] == Scroll {
		g[0] = s.ScrollbarWidth
	}
	if s.Overflow[0] == Scroll {
		g[1] = s.ScrollbarWidth
	}
	return g
}

func roundLayout(n *Node, cx, cy f32) {
	u := n.unrounded
	l := u
	px, py := cx, cy
	cx, cy = cx+u.X, cy+u.Y
	l.X = round(cx) - round(px)
	l.Y = round(cy) - round(py)
	l.W = round(cx+u.W) - round(cx)
	l.H = round(cy+u.H) - round(cy)
	l.ScrollbarW, l.ScrollbarH = round(u.ScrollbarW), round(u.ScrollbarH)
	l.Overflow = Rect{
		Left:   round(cx+u.Overflow.Left) - round(cx),
		Right:  round(cx+u.Overflow.Right) - round(cx),
		Top:    round(cy+u.Overflow.Top) - round(cy),
		Bottom: round(cy+u.Overflow.Bottom) - round(cy),
	}
	n.Layout = l
	for _, c := range n.Children {
		roundLayout(c, cx, cy)
	}
}

// ComputeExact is Compute for CSS: the room may be a min- or max-content
// constraint (an auto height is MaxContent), and the results aren't
// rounded (Layout holds them unrounded, relative to the parent).
func ComputeExact(root *Node, width, height AvailableSpace) {
	in := input{
		known:    [2]f32{none, none},
		knownDef: [2]bool{true, true},
		parent:   [2]f32{width.Value(), height.Value()},
		avail:    [2]AvailableSpace{width, height},
		sizing:   inherentSize,
		run:      performLayout,
	}
	m := root.Style.Margin
	in.avail[0] = width.mapDefinite(func(v f32) f32 { return fmax(v-m.Left-m.Right, 0) })
	in.avail[1] = height.mapDefinite(func(v f32) f32 { return fmax(v-m.Top-m.Bottom, 0) })
	out := computeChild(root, in)
	root.unrounded = Layout{X: m.Left, Y: m.Top, W: out.size[0], H: out.size[1], Overflow: out.overflow}
	exactLayout(root)
}

// ComputeWidth is root's width in the room width gives (a min- or
// max-content constraint, or definite), worked out without sizing what
// doesn't bear on it (a grid's rows).
func ComputeWidth(root *Node, width AvailableSpace) float32 {
	m := root.Style.Margin
	in := input{
		known:    [2]f32{none, none},
		knownDef: [2]bool{true, true},
		parent:   [2]f32{width.Value(), none},
		avail:    [2]AvailableSpace{width.mapDefinite(func(v f32) f32 { return fmax(v-m.Left-m.Right, 0) }), MaxContent},
		sizing:   inherentSize,
		run:      computeSize,
		need:     1,
	}
	return computeChild(root, in).size[0]
}

func exactLayout(n *Node) {
	n.Layout = n.unrounded
	for _, c := range n.Children {
		exactLayout(c)
	}
}

// computeChild is taffy's compute_child_layout: cached dispatch to the
// node's layout algorithm.
func computeChild(n *Node, in input) output {
	key := keyOf(in)
	if in.run == performLayout {
		if n.perform != nil && n.perform.key == key {
			return n.perform.out
		}
	} else if out := n.measures.find(&key); out != nil {
		return *out
	}
	var out output
	switch {
	case n.Style.Display == None:
		hide(n)
	case len(n.Children) > 0 && n.Style.Display == Flex:
		out = flexLayout(n, in)
	case n.Style.Display == Grid && (len(n.Children) > 0 || n.Measure == nil && len(n.Style.Columns)+len(n.Style.Rows) > 0):
		// (its tracks have sizes with nothing in them)
		out = gridLayout(n, in)
	default:
		out = leafLayout(n, in)
	}
	if in.run == computeSize {
		scrollMinContent(n, in, &out)
	}
	if in.run == performLayout {
		n.perform = &cacheEntry{key, out}
	} else {
		n.measures.add(&key, &out)
	}
	return out
}

// scrollMinContent is where puddle departs from CSS, for nodes with
// ScrolledMinContent: along an axis it scrolls, a scroll container's
// min-content size is its padding, scrollbar and min size, not its
// content. In CSS a scroll container can shrink below its content, but
// its content still sets the min-content size of its ancestors, so a long
// document in a scroll pushes them (and whatever follows it) past the
// window unless each one has min-height: 0. Here the scroll shrinks and
// scrolls instead.
func scrollMinContent(n *Node, in input, out *output) {
	s := &n.Style
	if !s.ScrolledMinContent {
		return
	}
	g := gutter(s)
	for a := range 2 {
		if s.Overflow[a] != Scroll || !in.avail[a].IsMinContent() || some(in.known[a]) || s.Size[a].Kind != DimAuto {
			continue
		}
		floor := s.Padding.axisSum(a) + g[a]
		if m := s.MinSize[a].resolve(in.parent[a]); some(m) {
			floor = fmax(floor, m)
		}
		out.size[a] = fmin(out.size[a], floor)
	}
}

// hide gives a node and everything under it an empty layout.
func hide(n *Node) {
	n.measures, n.perform = sizes{}, nil
	n.unrounded = Layout{}
	for _, c := range n.Children {
		hide(c)
	}
}

// measureSize is taffy's measure_child_size: one axis of a child's size.
func measureSize(n *Node, known, parent [2]f32, avail [2]AvailableSpace, sizing uint8, axis int) f32 {
	return computeChild(n, input{known: known, knownDef: [2]bool{true, true}, parent: parent,
		avail: avail, sizing: sizing, run: computeSize, need: uint8(axis + 1)}).size[axis]
}

// ----------------------------------------------------------------- leaf --

func leafLayout(n *Node, in input) output {
	s := &n.Style
	pad := s.Padding
	pb := pad.sum()
	var size, minSize, maxSize [2]f32
	if in.sizing == contentSize {
		size, minSize, maxSize = in.known, [2]f32{none, none}, [2]f32{none, none}
	} else {
		style := resolve2(s.Size, in.parent)
		minSize, maxSize = resolve2(s.MinSize, in.parent), resolve2(s.MaxSize, in.parent)
		size = [2]f32{or(in.known[0], style[0]), or(in.known[1], style[1])}
	}
	g := gutter(s)
	inset := [2]f32{pb[0] + g[0], pb[1] + g[1]}

	if in.run == computeSize && some(size[0]) && some(size[1]) {
		var out output
		for i := range 2 {
			out.size[i] = fmax(mClamp(size[i], minSize[i], maxSize[i]), pb[i])
		}
		return out
	}

	var avail [2]AvailableSpace
	for i := range 2 {
		a := in.avail[i]
		if some(in.known[i]) {
			a = Definite(in.known[i])
		}
		a = a.set(in.known[i]).set(size[i])
		avail[i] = a.mapDefinite(func(v f32) f32 { return mClamp(v, minSize[i], maxSize[i]) - inset[i] })
	}
	// What's known is told the measure when laying out as when sizing: a
	// leaf whose width is set (a grid item stretched across its area) and
	// whose height isn't (aligned to its start) is measured at that width,
	// not at its preferred one (nothing, for content that's all percentage
	// padding: an image's aspect-ratio box).
	known := in.known
	var measured [2]f32
	switch {
	case in.need == 1 && n.MeasureWidth != nil && in.run == computeSize:
		measured[0] = n.MeasureWidth(known, avail)
	case n.Measure != nil:
		measured = n.Measure(known, avail)
	}
	var out output
	for i := range 2 {
		v := or(in.known[i], size[i])
		if !some(v) {
			v = measured[i] + inset[i]
		}
		out.size[i] = fmax(mClamp(v, minSize[i], maxSize[i]), pb[i])
	}
	scroll := s.Overflow[0].scrollContainer() || s.Overflow[1].scrollContainer()
	out.overflow = Rect{Right: pad.Left + measured[0], Bottom: pad.Top + measured[1]}
	if scroll {
		out.overflow.Right += pad.Right
		out.overflow.Bottom += pad.Bottom
	}
	return out
}
