package layout

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Layout lays a box tree out.
type Layout struct {
	// Late has what's only moved left to be put in its place as it's asked
	// for (late.go): what's in the page is got at by its methods alone.
	Late   bool
	tables int // how deep in tables the layout is
	Text   *text.System
	Images Images
	// Unsized, if set, says whether an image that's loaded has no size of
	// its own (an SVG with at most a viewBox: what Images gives is what
	// it's taken to be), and its ratio, if it has one.
	Unsized func(url string) (ratio float32, ok bool)
	// Defaulted, if set, says which of an image's natural sizes, across and
	// down, are only the default ones (300 by 150), which its density has
	// no say in.
	Defaulted func(url string) (w, h bool)
	// Wants, if set, is told of each picture a box's style has (its
	// backgrounds, masks, border image...), to be fetched before it's
	// painted.
	Wants func(url string)
	// Broken, if set, says whether the image at url couldn't be loaded,
	// without asking for it (else Images is asked).
	Broken func(url string) bool
	// ShapeImage, if set, is the pixels (RGBA) of the image at url, that's
	// loaded, for a shape: an SVG's are w×h. None (0×0) if the page mayn't
	// see them, or not yet. With no w and h, only whether there are any
	// (a width).
	ShapeImage func(url string, w, h int) (pw, ph int, pix []byte)
	// Quirks lays lines out as browsers do in quirks mode: boxes without
	// text don't hold lines open.
	Quirks bool
	// LineQuirks does only that for lines (limited quirks mode's: pictures
	// in tables with no gap under them).
	LineQuirks bool
	// WebFont, if set, is the text system's family for a CSS family the
	// page has fonts of (web fonts), or "".
	WebFont func(style.Font, string) string
	// Memo, if set, keeps measures from layout to layout of the
	// document.
	Memo *Memo
	// ImplicitAnchor, if set, is an element's implicit anchor (a
	// popover's invoker), or nil.
	ImplicitAnchor func(n *dom.Node) *dom.Node
	// Scroll, ScrollX and ScrollY are how far elements, and the page,
	// are scrolled now (what's placed by an anchor goes by where that's
	// seen).
	Scroll           map[*dom.Node][2]float32
	ScrollX, ScrollY float32
	// DateWidth is a date or time input's content width, by its parts in
	// the user's locale: em is its font's size, measure its text's width.
	DateWidth func(n *dom.Node, em float32, measure func(string) float32) float32

	// FloatDown is how much lower than they'd go floats are placed
	// (printing: Paged.Down).
	FloatDown map[*dom.Node]float32

	// upright are the boxes uprightLength measures.
	upright map[*Box]bool
	turned  bool    // something in the tree's turned (vertical.go)
	signed  bool    // the tree's boxes have their signatures
	vh      float32 // the viewport's height (the initial containing block's)
	// anchors are the tree's anchors (anchor.go), found once a layout.
	anchors *anchorIndex
	roots   []*Box // what anchors are looked for in, in order

	cores     map[*Box]*Box      // (coreOp)
	ops       map[*Box]*operator // (op)
	intrinsic map[widthKey][2]float32
	hung      map[*Box]bool       // (hangs)
	wants     map[widthKey][]colw // (columns)
	tallAs    map[*Box]float32    // the heights of grid items being asked how wide they are
	bases     map[baseKey]basesAt
	acrossed  map[acrossKey][2]float32
	areaRoom  map[*Box]float32 // inAreas
	heights   map[hkey]float32
	fonts     map[*style.Style]text.Style
	// measuring > 0: laying out only to measure (in heightAt); what's
	// laid out will be laid out again, so text's glyphs are left out.
	measuring int
	// rowsH is how tall the rows of the grid last laid out are.
	rowsH float32
	// laying: in Lay. whole > 0: laying out something that goes on to
	// change what's deep in it (columns, clamped lines), so none of it's
	// left as it was. ifcs are the boxes with one.
	laying bool
	whole  int
	ifcs   []*Box
	again  int // blocks whose text an earlier layout had too (resizing)
	lms    map[*style.Style]lm
	marks  map[markKey]*emphasisMark
	sizes  map[*Box]int
	// crew lay blocks out on threads of their own (ahead.go); in one of
	// them, helper is set. asks and dates are held asking the engine.
	crew        []*Layout
	helper      bool
	asks, dates *sync.Mutex
	// buildLine's scratch.
	txRunes   []rune // addText's, kept between texts
	txSrcs    []int32
	lnBoxes   []lbox
	lnPieces  []linePiece
	lnWs      []float32 // (linePiece.ws)
	lnOff     []float32
	lnFragBox []int
	lnBoxOf   map[int]int
	lnKids    []*Box // (inlineKids)
}

// Page is a laid-out document.
type Page struct {
	webFont    func(style.Font, string) string // (Layout.WebFont)
	unlettered bool                            // it has no ::first-letter nor ::first-line
	Root       *Box
	parts      *parts  // (partsOf)
	caret      *Caret  // (SetCaret)
	scale      float32 // the device pixels to one of its, as last painted
	// W, H are the viewport's size; Height is how tall the content is
	// (at least the viewport), Width how wide (at least the viewport;
	// just the viewport if the root or body hides what overflows across).
	W, H, Height, Width float32
	// Left is how far a right to left page goes on to the left of 0.
	Left float32
	// SX is how far the viewport's scrolled across (painting and hit
	// testing: the vertical scroll is passed in).
	SX float32
	// Grab, if set, takes the elements with a view-transition-name out of
	// what Paint paints (capture.go).
	Grab *Grab
	// Unhit are elements a hit test passes over, with what's in them (a
	// view transition shows pictures of them instead).
	Unhit map[*dom.Node]string
	// HitSVG, if not nil, is the elements of the <svg> whose box b is (its
	// picture at url) that are at x, y of its content box, w×h, bottom
	// first: what a hit test of its box finds in it.
	HitSVG func(b *Box, url string, x, y, w, h float32) []*dom.Node
	// Clear: painting leaves what's under the page (no canvas colour).
	Clear bool
	// Host is the style of the element the page's frame is of, nil for
	// a page that isn't in one: what's under it shows through (paintCanvas).
	Host *style.Style
	// Scroll are the scroll containers' offsets, by element: the
	// engine's, kept across layouts.
	Scroll map[*dom.Node][2]float32
	// HotBar is the element whose scrollbar the pointer's on, or holds:
	// it's painted wider.
	HotBar *dom.Node
	// Paged is the page as broken into sheets, to print (Paginate).
	Paged *Paged
	// Field, printing, is how a field stands: its text, and whether it's
	// checked (ok false: as the page has it).
	Field func(n *dom.Node) (text string, on, ok bool)

	ranges map[*Box][2]float32
	// follows are the boxes that follow an anchor, once followed (follow.go).
	follows  []*Box
	followed bool
	reaches  map[*Box][2]float32 // (what scripts can scroll, hidden or not)
	// nodes says the elements' own boxes are on their nodes (Lay), and
	// index is the page by element, where that won't do (geometry.go).
	nodes bool
	index indexes
	check bool // compare the two ($ZEROPOINT_LAYOUT_CHECK)
	// orders are stacking contexts' layers, sorted (layersOf).
	orders map[*Box]*layers

	// Theme, if set, colours what the page leaves to the browser: the
	// canvas, when nothing gives it a colour, and text in the browser's
	// default colours, where it wouldn't be readable on what's behind it.
	Theme *Theme

	// Controls are the elements shown with the engine's own controls:
	// painting leaves out their content (ControlContent) or their whole
	// box (ControlBox), and notes where it would have drawn them in
	// Placed (those in view, or near it).
	Controls map[*dom.Node]ControlMode
	// Clock is the time for what moves by itself (a progress bar that
	// doesn't know how far it is); asked, there's to be another frame.
	Clock func() time.Time

	// ControlKey is what n's control is called in the picture's slots
	// (render.Slot), where the window draws it.
	ControlKey func(n *dom.Node) string
	Placed     map[*dom.Node]Placed
	// TopLayer are the elements in the top layer (fullscreen ones, open
	// popovers), in order: each painted over the rest, on its ::backdrop
	// (Backdrop), its box out of the stacking context it'd be in.
	TopLayer []*dom.Node
	backs    map[*dom.Node]topBack

	// Selected is the selected text, painted highlighted; Marks are what
	// find in page found, painted marked, Current (an index into Marks,
	// or -1) brighter.
	Selected TextRange
	// SelectedHolds says whether the selection has an element in it,
	// whole (nil: none).
	SelectedHolds func(*dom.Node) bool
	Marks         []TextRange
	Current       int
	// Highlighted is what custom highlights (CSS.highlights) mark, the
	// topmost last; HighlightGen is the caller's, 0 in a new page.
	Highlighted  []Highlight
	HighlightGen int
	hlSpans      map[int][]hlSpan // by text fragment

	textList []textFrag
	textIdx  map[*Frag]int
	textOf   map[*dom.Node]int // a text node's first fragment

	// What painting drew on the CPU, kept between paints.
	cache      map[string]*cached
	cacheBytes int
	paints     int
}

// holdImages has one answer for an image until what it gives is called:
// one loading meanwhile (on another goroutine) is laid out at the next
// layout, and the signatures (Memo) are of what's laid out.
func (l *Layout) holdImages() func() {
	live := l.Images
	if live == nil {
		return func() {}
	}
	seen := map[string][3]int{}
	l.Images = func(u string) (int, int, bool) {
		a, ok := seen[u]
		if !ok {
			w, h, loaded := live(u)
			a = [3]int{w, h, 0}
			if loaded {
				a[2] = 1
			}
			seen[u] = a
		}
		return a[0], a[1], a[2] == 1
	}
	return func() { l.Images = live }
}

// Run lays out root in a viewport w by h.
func (l *Layout) Run(root *Box, w, h float32) *Page {
	l.intrinsic, l.hung, l.bases, l.acrossed, l.wants = map[widthKey][2]float32{}, nil, nil, nil, nil
	l.heights = map[hkey]float32{}
	l.cores, l.ops, l.crew = nil, nil, nil
	l.fonts, l.lms, l.marks = nil, nil, nil // styles may have changed in place
	p := &Page{Root: root, W: w, H: h, Height: h, Width: w, Current: -1, webFont: l.WebFont}
	if root == nil {
		return p
	}
	defer l.holdImages()()
	l.vh = h
	l.anchors, l.roots = nil, []*Box{root}
	l.turned = false
	l.prepVertical(root, false)
	if l.Memo != nil {
		l.Memo.turn(root, h, l.turned)
		l.sign(root, 0)
		l.signed = true
		defer func() { l.signed = false }()
	}
	l.again = 0
	defer func() {
		if l.laying && l.Memo != nil {
			l.Memo.resizing.had(l.again)
		}
		if l.laying && !l.turned && l.Memo.keepsText(l.ifcs) {
			l.ifcs = nil
			return
		}
		for i, b := range l.ifcs {
			b.ifc, l.ifcs[i] = nil, nil
		}
		l.ifcs = l.ifcs[:0]
	}()
	root.port = [2]float32{w, h}
	l.block(root, w, h, true, nil, 0, 0)
	root.X, root.Y = root.M[3], root.M[0]
	if p.RightOrigin() {
		// (its start at the right: at the viewport's right edge when it's
		// narrower, else scrolled to from the right)
		root.X = max(root.X, w-root.W-root.M[1])
	} else if rtl(root) && !(len(root.Children) == 1 && root.Children[0].vwrap) {
		root.X = w - root.W - root.M[1] // (what's too wide goes on to the left)
	}
	place(root, 0, 0)
	l.positioned(p)
	if !l.Late {
		root.settleAll()
	}
	p.measure()
	return p
}

// mstrut is a set of adjoining margins: the most positive and most
// negative, which collapse to their sum.
type mstrut struct{ pos, neg, quirk float32 }

// (quirk is the largest of those that are elements' own by default, which
// quirks mode has some boxes leave out: quirky)

func (s mstrut) add(m float32) mstrut {
	if m > 0 {
		s.pos = max(s.pos, m)
	} else {
		s.neg = min(s.neg, m)
	}
	return s
}

func (s mstrut) join(o mstrut) mstrut {
	return mstrut{max(s.pos, o.pos), min(s.neg, o.neg), max(s.quirk, o.quirk)}
}
func (s mstrut) v() float32 { return max(s.pos, s.quirk) + s.neg }

// said is s without the margins elements have by default.
func (s mstrut) said() mstrut { return mstrut{pos: s.pos, neg: s.neg} }

// strut is b's top (0) or bottom (2) margin, to collapse with others.
func (b *Box) strut(side int) mstrut { return strutOf(b.M[side], b.Style, side) }

func strutOf(m float32, s *style.Style, side int) mstrut {
	if m > 0 && s != nil && s.Margin[side].Default {
		return mstrut{quirk: m}
	}
	return mstrut{}.add(m)
}

// quirky says whether b, in quirks mode, leaves out the margins that
// elements at its top have by default: <body> and table cells do (and
// cells, at their bottom).
func (l *Layout) quirky(b *Box) (top, bottom bool) {
	if !l.Quirks || b.Style == nil {
		return false, false
	}
	cell := b.Style.Display.Kind == style.DisplayTableCell
	return cell || b.Node != nil && b.Node.Is(atom.Body) && b.Pseudo == "", cell
}

// edges resolves a box's margins, borders and padding against its
// containing block's width (auto margins as 0).
func edges(b *Box, cbW float32) {
	s := b.Style
	for i := range 4 {
		b.M[i] = s.Margin[i].Resolve(cbW)
		b.P[i] = max(0, s.Padding[i].Resolve(cbW))
		b.B[i] = 0
		if s.Border[i].Style != "none" && s.Border[i].Style != "hidden" {
			b.B[i] = s.Border[i].Width
		}
	}
	if isTick(b) {
		b.P, b.B = [4]float32{}, [4]float32{} // (the drawn ones have neither, whatever's said)
	}
	// Collapsed borders: half of each shared edge is the cell's (or the
	// table's), and a table has no padding.
	if s.BorderCollapse && b.Kind != Inline {
		switch {
		case isTable(b):
			b.B, b.P = tableGrid(b).outer, [4]float32{}
		case b.coll != nil:
			for i := range 4 {
				b.B[i] = b.coll.b[i].Width / 2
			}
		}
	}
}

// bfcRoot says whether b lays its content out on its own, so its margins
// don't collapse with its children's.
func bfcRoot(b *Box, root bool) bool {
	if root || b.Kind == Atomic || b.legend || orthogonal(b) || isMath(b) {
		return true
	}
	if n := b.Node; n != nil && (dom.IsPushButton(n) || n.Is(atom.Fieldset)) && b.Pseudo == "" && !b.Anonymous {
		return true
	}
	s := b.Style
	if s.OutOfFlow() || s.Float != "none" || isMulticol(b) || s.Multicol.Span && spansOf(b) != nil || (s.OverflowX != "visible" && s.OverflowX != "clip" ||
		s.OverflowY != "visible" && s.OverflowY != "clip") && !viewports(b) {
		return true
	}
	switch s.Display.Kind {
	case style.DisplayFlowRoot, style.DisplayFlex, style.DisplayGrid, style.DisplayTable, style.DisplayTableCell,
		style.DisplayTableCaption, style.DisplayInlineBlock, style.DisplayInlineFlex, style.DisplayInlineGrid,
		style.DisplayInlineTable:
		return true
	}
	return alignsBlock(b) || apartFrom(s) || s.ContentVisibility == "hidden" || strings.Contains(s.ContainerType, "size")
}

// alignsBlock says whether b is a block of blocks or lines that places
// them by its align-content.
func alignsBlock(b *Box) bool {
	switch b.Style.AlignContent {
	case "", "normal":
		return false
	}
	switch b.Style.Display.Kind {
	case style.DisplayBlock, style.DisplayFlowRoot, style.DisplayListItem, style.DisplayInlineBlock:
		return b.Kind != Inline && b.Kind != Text && b.Replaced == nil && (!b.Anonymous || b.Pseudo != "") && !dom.IsPushButton(b.Node)
	}
	return false
}

// alignContent is how far down a block's content goes with free room left
// under it, by its align-content.
func alignContent(v string, free float32) float32 {
	safe := !strings.Contains(v, "unsafe")
	if free <= 0 && safe {
		return 0
	}
	for _, w := range strings.Fields(v) {
		switch w {
		case "center", "space-around", "space-evenly":
			return free / 2
		case "end", "flex-end":
			return free
		}
	}
	return 0
}

// contained says which of b's sizes don't depend on what's in it: not a
// table's, nor its parts'.
func contained(b *Box) (w, h bool) {
	s := b.Style
	if s == nil || b.Kind == Inline || b.Kind == Text || s.ContentVisibility != "hidden" && (s.Contain == "" || s.Contain == "none") && (s.ContainerType == "" || s.ContainerType == "normal") {
		return false, false
	}
	if k := s.Display.Kind; isTable(b) || rowish(k) || k == style.DisplayTableCell || k == style.DisplayRubyText {
		return false, false
	}
	w, h = s.Containment()
	if vertical(b) {
		w, h = h, w
	}
	return w, h
}

// vertical says whether b's lines are vertical, and b as it is on the
// page, not turned (swapStyle).
func vertical(b *Box) bool {
	return b.Style != b.vstyle && b.Style.WritingMode != "" && b.Style.WritingMode != "horizontal-tb"
}

// intrinsicSize is what size containment takes what's in b to be:
// contain-intrinsic-size's, else of an empty box: its columns and rows.
func (l *Layout) intrinsicSize(b *Box, height bool) float32 {
	s := b.Style
	turned := b.vstyle != nil && s == b.vstyle
	if s.ContentVisibility == "hidden" && b.Node != nil && b.Node.Was != nil && b.Pseudo == "" && !b.Anonymous && s.IntrinsicAuto(height != turned) {
		i := 0
		if height != vertical(b) {
			i = 1
		}
		if v := b.Node.Was[i]; v == v {
			return v
		}
	}
	if v := s.IntrinsicSize(height != turned); v > 0 || b.Replaced != nil || !s.IntrinsicNone(height != turned) {
		return v
	}
	switch {
	case isGrid(b):
		kids := b.Children
		b.Children = nil
		defer func() { b.Children = kids }()
		if !height {
			_, w := l.flexGridPreferred(b)
			return w
		}
		w := b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3]
		tracks, before, lines, gaps, at, rows := b.Tracks, b.tracksBefore, b.lines, b.gaps, b.tracksAt, l.rowsH
		base, last := b.Baseline, b.LastBaseline
		h := l.flexGrid(b, w, -1, -1, -1)
		b.Tracks, b.tracksBefore, b.lines, b.gaps, b.tracksAt, l.rowsH = tracks, before, lines, gaps, at, rows
		b.Baseline, b.LastBaseline = base, last
		return h
	case isMulticol(b) && !height:
		_, w := columnWidths(b, 0, 0)
		return w
	}
	return 0
}

// Containers are the sizes of the content boxes of the page's query
// containers.
func (p *Page) Containers() map[*dom.Node][2]float32 {
	out := map[*dom.Node][2]float32{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.Node != nil && b.Style != nil && b.Kind != Inline && b.Kind != Text && strings.Contains(b.Style.ContainerType, "size") && !tableish(b) {
			if _, ok := out[b.Node]; !ok {
				out[b.Node] = [2]float32{max(0, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]), max(0, b.H-b.B[0]-b.B[2]-b.P[0]-b.P[2])}
			}
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	if p.Root != nil {
		walk(p.Root)
	}
	return out
}

// tableish says b is a table, or a part of one: its size isn't kept from
// what's in it, whatever's asked.
func tableish(b *Box) bool {
	return isTable(b) || rowish(b.Style.Display.Kind) || b.Style.Display.Kind == style.DisplayTableCell
}

// Tried are the position fallbacks that boxes with container-type:
// anchored are laid out with, those that have one.
func (p *Page) Tried() (out map[*dom.Node]string) {
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.tried != "" && b.Node != nil && b.Style != nil && strings.Contains(b.Style.ContainerType, "anchored") {
			if out == nil {
				out = map[*dom.Node]string{}
			}
			out[b.Node] = b.tried
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	if p.Root != nil {
		walk(p.Root)
	}
	return out
}

// shrinks says whether a block-level box's auto width shrinks to fit its
// content instead of filling its containing block.
func shrinks(b *Box) bool {
	s := b.Style
	if s.OutOfFlow() || isFloat(b) || b.Kind == Atomic || isButton(b) || b.legend {
		return true // (a button's as wide as what's in it, whatever its display)
	}
	switch s.Display.Kind {
	case style.DisplayTable, style.DisplayInlineTable:
		return true
	}
	// (its width is how far its lines go down the page's way)
	return (isFlex(b) || isGrid(b)) && turn(s.WritingMode) != 0 || inMath(b) || b.Anonymous && s.Display.Math
}

// boxSizing is what a specified width or height is of: the border box
// adds nothing, the content box adds borders and padding.
func contentSize(b *Box, l style.Length, base float32, horizontal bool) float32 {
	v := l.Resolve(base)
	if b.Style.BoxSizing == "border-box" {
		if horizontal {
			v -= b.B[1] + b.B[3] + b.P[1] + b.P[3]
		} else {
			v -= b.B[0] + b.B[2] + b.P[0] + b.P[2]
		}
	}
	return max(0, v)
}

// definite says whether a length can be resolved: not auto, and any
// percentage against a known size (base >= 0).
func definite(l style.Length, base float32) bool {
	if l.Kind != style.Fixed {
		return false
	}
	return !l.HasPct() || base >= 0
}

// widthOf is the content width of a block-level box in a containing block
// cbW wide, after min and max, with auto margins resolved.
func (l *Layout) widthOf(b *Box, cbW, cbH float32) float32 {
	s, just := b.Style, justifiedIn(b)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	avail := cbW - b.M[1] - b.M[3] - hz
	if b.beside != nil {
		avail = *b.beside - b.M[1] - b.M[3] - hz
	}
	var w float32
	if b.Replaced != nil {
		w, _ = l.replacedSize(b, cbW, cbH)
	} else if v := l.usedWidth(b, s.Width, cbW, avail, true); v.Kind == style.Fixed {
		w = contentSize(b, v, cbW, true)
	} else if rw, ok := l.byRatio(b, cbH); ok {
		w = rw
	} else {
		if (shrinks(b) || just.says) && !just.stretch {
			w = l.fitWidth(b, cbW, avail)
		} else {
			w = max(0, avail)
		}
		w = ratioLimits(b, w, cbH)
	}
	if b.Replaced == nil {
		w = max(l.clampW(b, w, cbW, avail), l.tableNeeds(b))
	}
	shareMargins(b, just, cbW, w+hz)
	return w
}

// shareMargins gives b, a block w wide in cbW, its auto margins of what's
// left beside it, or puts it where its parent or itself says.
func shareMargins(b *Box, just justified, cbW, w float32) {
	if s := b.Style; b.Kind == Block && !s.OutOfFlow() && !isFloat(b) && b.beside == nil && !inMath(b) {
		left := cbW - w - b.M[1] - b.M[3]
		la, ra := s.Margin[3].IsAuto(), s.Margin[1].IsAuto()
		switch {
		case la && ra:
			b.M[3] = max(0, left/2)
			b.M[1] = b.M[3]
		case la:
			b.M[3] = max(0, left)
		case ra:
			b.M[1] = left
		case just.says || just.stretch:
			b.M[3] += just.share(left)
		case b.Parent != nil && b.Parent.Style != nil && left > 0:
			// <center> and align="center": blocks are centred (or put
			// right) when their margins don't say.
			switch b.Parent.Style.TextAlign {
			case "-webkit-center":
				b.M[3] += left / 2
			case "-webkit-right":
				b.M[3] += left
			default:
				if b.Parent.Style.Direction == "rtl" && b.Parent.Style.TextAlign != "-webkit-left" {
					b.M[3] += left // (against the right edge)
				}
			}
		case b.Parent != nil && b.Parent.Style != nil && left < 0 && b.Parent.Style.Direction == "rtl":
			b.M[3] += left // (sticking out on the left)
		}
	}
}

// block lays out a block-level box (or an atomic inline as one) in a
// containing block cbW wide and cbH tall (cbH < 0: unknown): its size,
// and its content relative to its border box. fc are the floats of the
// formatting context it's in (nil: it starts one), with its containing
// block's content box starting at cx and its border box's top at by.
func (l *Layout) block(b *Box, cbW, cbH float32, root bool, fc *floats, cx, by float32) {
	if b.initial != nil {
		l.layInitial(b, cbW)
		return
	}
	if orthogonal(b) {
		l.orthogonal(b, cbW, cbH)
		return
	}
	if h := l.uprightLength(b, cbW, cbH); h >= 0 {
		defer l.tallFor(b, h)()
	}
	b.fullAt = nil // whatever it was laid out as before, it isn't now
	key, keep := l.layKeyOf(b, cbW, cbH, root, fc, by)
	if keep && l.recall(b, key) {
		return
	}
	forget(b)
	b.unlay()
	b.cols = nil
	edges(b, cbW)
	s := b.Style
	w := l.widthOf(b, cbW, cbH)
	if b.forced != nil && b.forced[0] >= 0 {
		w = b.forced[0]
	}
	isRoot := bfcRoot(b, root)
	var bx float32
	beside := func(float32) (float32, float32) { return 0, b.W }
	if b.Marker != nil && !isRoot && fc != nil && len(fc.list) > 0 { // (a root's box is beside them itself)
		had, ox, oy := &floats{list: fc.list[:len(fc.list):len(fc.list)]}, cx+b.M[3], by
		beside = func(y float32) (float32, float32) {
			x0, x1 := had.lineBand(oy+y, 0, ox, ox+b.W)
			return x0 - ox, x1 - ox
		}
	}
	if isRoot || fc == nil {
		fc, bx, by = &floats{}, 0, 0
	} else {
		bx = cx + b.M[3]
	}
	lead := float32(0) // how much further down a fieldset's legend puts what's in it
	if c := legendOf(b); c != nil {
		h := float32(-1)
		if b.forced != nil && b.forced[1] >= 0 && !b.indefH {
			h = b.forced[1]
		} else if v := usedHeight(b, s.Height, cbH); definite(v, cbH) {
			h = l.clampH(b, contentSize(b, v, cbH, false), cbH)
		}
		lead = l.layLegend(b, c, w, h)
		b.B[0] += lead
	}
	under := lead // (a height said of the border box takes it in as it is)
	if s.BoxSizing == "border-box" {
		under = 0
	}
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]
	b.W = w + hz
	// What's in it is laid out lw wide: a column's width, in columns.
	lw, ncols, colGap := w, 0, float32(0)
	if isMulticol(b) {
		ncols, lw, colGap = columnsIn(s, w)
	}
	b.Baseline, b.LastBaseline, b.lineUp, b.across = -1, -1, 0, [2]float32{-1, -1}
	b.Lines = nil
	b.spanned, b.spans = false, 0
	b.trims = b.given | trimsOf(s)

	// The height children's percentages are of.
	var ownH float32 = -1
	ratioH := false // ownH is its width's, by its aspect-ratio
	if b.Replaced != nil {
		_, h := l.replacedSize(b, cbW, cbH)
		ownH = h
	} else if v := usedHeight(b, s.Height, cbH); definite(v, cbH) {
		ownH = contentSize(b, v, cbH, false)
		if l.Quirks && dk(b) == style.DisplayTableCell && s.BoxSizing != "border-box" {
			ownH = max(0, ownH-vt) // (in quirks mode a cell's height takes its padding in)
		}
	} else if p := b.Parent; p != nil && p.sizing && s.Height.HasPct() && scrolls(b) {
		ownH = 0
	} else if s.AspectRatio > 0 && !(b.forced != nil && b.forced[1] >= 0) {
		ownH, ratioH = ratioHeight(b, w), true
	}
	if ownH >= 0 || isTable(b) && s.MinHeight.Kind == style.Fixed {
		ownH = l.clampH(b, ownH, cbH) // (a table with only a min-height: its rows share it)
		if under > 0 {
			ownH = max(0, ownH-under)
		}
	}
	// What percentages in it are of: its height, if that's definite (an
	// anonymous block's: what it's in's).
	pct := ownH
	fill := float32(-1)
	b.passes = false
	if l.Quirks && pct < 0 && cbH >= 0 && s.Height.IsAuto() && b.Replaced == nil {
		// In quirks mode a box as tall as what's in it passes on the height
		// it's in, and the page's <html> and <body> fill the window.
		switch {
		case b.Parent == nil || b.Node != nil && b.Node.Is(atom.Body) && b.Pseudo == "" && b.Parent.Parent == nil:
			if !isAbs(b) && !isFloat(b) {
				fill = max(0, cbH-b.M[0]-b.M[2]-vt)
				pct, b.passes = fill, true
			}
		case !isAbs(b) && dk(b) != style.DisplayTableCell && (b.Parent.Style == nil || dk(b.Parent) != style.DisplayTableCell) && !isFlex(b) && !isGrid(b) && !isTable(b):
			pct, b.passes = cbH, true
		}
	}
	if b.Anonymous && b.Pseudo == "" && !b.vwrap && b.Kind == Block && b.Replaced == nil && s.Display.Kind == style.DisplayBlock {
		pct = cbH
	}
	if b.forced != nil && b.forced[1] >= 0 {
		ownH = max(0, b.forced[1]-lead)
		if !b.indefH {
			pct = ownH
		} else if definite(s.Height, cbH) {
			pct = -1 // (a column's item going by what's in it, whatever its height says)
		}
	}

	clamped := s.Clamped() && b.Replaced == nil && !isTable(b)
	if clamped || ncols > 0 {
		l.whole++
		defer func() { l.whole-- }()
	}

	collapseTop := !isRoot && b.B[0] == 0 && b.P[0] == 0
	collapseBottom := !isRoot && b.B[2] == 0 && b.P[2] == 0 && (s.Height.IsAuto() || keyword(s.Height) && ownH < 0 && !s.Height.IsCalcSize() || s.Height.HasPct() && ownH < 0)

	var contentH float32
	switch {
	case b.Replaced != nil:
		contentH = ownH
		b.top, b.bottom = b.strut(0), b.strut(2)
		b.selfCollapse = false
		l.controlBaseline(b, ownH)
	case isFrameset(b.Node) && !b.Anonymous && b.Pseudo == "":
		contentH = l.frameset(b, w, ownH)
		b.top, b.bottom = b.strut(0), b.strut(2)
		b.selfCollapse = false
	case isMath(b):
		contentH, w = l.math(b, w, ownH)
		b.W = w + hz
	case isFlex(b) || isGrid(b):
		contentH = l.flexGrid(b, w, ownH, pct, cbH)
		if ratioH && unscrolled(s, 1) && s.MinHeight.IsAuto() && !(isFlex(b) && flexColumn(b) && wraps(b)) &&
			(isFlex(b) && flexColumn(b) || overruns(b, vt+ownH)) {
			// Its automatic minimum is what its items take.
			h := l.rowsH
			if isFlex(b) {
				h = l.flexGrid(b, w, -1, pct, cbH)
			}
			if h = l.clampH(b, h, cbH); h > ownH {
				contentH = l.flexGrid(b, w, h, pct, cbH)
			}
		}
	case isTable(b):
		contentH = l.table(b, w, ownH)
		w = b.W - hz
	case l.inlineContent(b):
		top, left := b.B[0]+b.P[0], b.B[3]+b.P[3]
		contentH = l.trimInline(b, lw, pct, fc, bx+left, by+top)
		b.below = 0
		if n := len(b.Lines); n > 0 {
			b.below = roomUnder(b, b.Lines[n-1].room.below)
		}
		l.ellipsize(b)
		for _, ln := range b.Lines {
			ln.X += left
			ln.Y += top
		}
		// The baselines are of lines with something on them: one with
		// only floats isn't a line box (an inline-block holding only a
		// float sits on its bottom edge, as Google's apps button does).
		for _, ln := range b.Lines {
			if !ln.Empty {
				if b.Baseline < 0 {
					b.Baseline = ln.Y + ln.Baseline
				}
				b.LastBaseline = ln.Y + ln.Baseline
			}
		}
		empty := contentH == 0 && !anyLine(b)
		b.top, b.bottom = b.strut(0), b.strut(2)
		b.selfCollapse = empty && collapseTop && through(b)
		if b.selfCollapse {
			b.topAlone = b.top
			b.top = b.top.join(b.bottom)
		}
		l.outOfFlowChildren(b, w, pct, 0)
	default:
		contentH = l.blocks(b, lw, pct, collapseTop, collapseBottom, fc, bx, by)
		if ownH >= 0 && pct < 0 && ncols == 0 {
			contentH = ownH
		}
		b.passBaselines()
	}
	inCols := b.spanned && ncols == 0 // (what spans the columns it's in isn't of its height)
	if inCols {
		contentH = max(0, contentH-b.spans)
	}
	if ncols > 0 {
		if isRoot && len(fc.list) > 0 {
			contentH = max(contentH, fc.bottom()-(b.B[0]+b.P[0]))
		}
		contentH = l.balance(b, contentH, ownH, ncols, lw, colGap)
		b.spanned, b.spans = false, 0
	}
	if clamped {
		contentH = l.lineClamp(b, contentH)
	}
	if contentH == 0 && b.Replaced == nil && !isTable(b) && editingHost(b.Node) && !anyLine(b) && !slices.ContainsFunc(b.Children, func(c *Box) bool { return c.Kind == Block && !outOfFlow(c) }) {
		// What's typed will have a line, and it has the room for one.
		contentH = l.metrics(s).lineHeight(s)
		if b.selfCollapse {
			b.top, b.selfCollapse = b.strut(0), false
		}
	}
	// A formatting context's root holds its floats.
	if isRoot && b.Replaced == nil && len(fc.list) > 0 && ncols == 0 {
		contentH = max(contentH, fc.bottom()-(b.B[0]+b.P[0]))
		b.selfCollapse = false
	}
	if _, ch := contained(b); ch && b.Replaced == nil {
		contentH = max(0, l.intrinsicSize(b, true)-lead)
		b.selfCollapse = false
	}
	free := contentH // (whatever min-height and the like say)
	if b.Replaced == nil && !isTable(b) {
		nat := contentH
		if ratioH && unscrolled(s, 1) && s.MinHeight.IsAuto() && !isFieldset(b) {
			// Its automatic minimum: what's in it, which can make it
			// taller than its ratio.
			contentH = l.clampUnder(b, max(ownH, contentH), cbH, under)
		} else if ownH >= 0 {
			contentH = ownH
		} else {
			contentH = l.clampUnder(b, contentH, cbH, under)
			if collapseBottom && !b.selfCollapse && abs32(contentH-nat) > eps {
				b.bottom = b.strut(2) // (what's in it doesn't end where it does)
			}
		}
		if ratioH {
			// (its content's height is its ratio's; and margins at the end
			// of what's in it stay in it, and add nothing)
			nat = contentH
			if collapseBottom && !b.selfCollapse {
				b.bottom = b.strut(2)
			}
		}
		if keyword(s.Height) || keyword(s.MinHeight) || keyword(s.MaxHeight) {
			if b.forced == nil || b.forced[1] < 0 || isAbs(b) && !keyword(s.Height) {
				contentH = contentHeights(b, contentH, nat, cbH)
			}
		}
	}
	if fill >= 0 && b.Parent != nil && !isRoot {
		// (<body>'s margins as they collapsed with what's in it)
		fill = max(0, cbH-b.top.v()-b.bottom.v()-vt)
	}
	contentH = max(contentH, fill)
	if inCols {
		contentH += b.spans
	}
	b.H = contentH + vt
	if b.Node != nil && b.Node.Namespace == "math" && b.Node.Tag == "mtable" && isTable(b) {
		// (its middle's on the axis)
		b.Baseline = b.H/2 + l.mathFont(b).Consts[text.AxisHeight]
		b.LastBaseline = b.Baseline
	}
	if lead > 0 {
		defer func() { b.B[0] -= lead }()
	}
	// A button's content is in its middle when the button is taller
	// (Google's search button: a 24px icon in a 50px button).
	if isButton(b) && !isFlex(b) && !isGrid(b) && !isTable(b) {
		if d := contentH - (l.contentBottom(b) - b.B[0] - b.P[0]); d > 0.5 {
			shiftContent(b, d/2)
		}
	}
	if b.selfCollapse && b.H > 0 {
		b.selfCollapse = false
		b.top, b.bottom = b.topAlone, b.strut(2)
	}
	// An inline-block's baseline is its last line's, unless it clips.
	button := isButton(b)
	if b.Kind == Atomic && !button && (s.OverflowX != "visible" || s.OverflowY != "visible") && !isFlex(b) && !isGrid(b) && !isTable(b) {
		b.LastBaseline, b.lineUp = -1, 0
	}
	if holdsLayout(s) ||
		s.ContentVisibility != "" && s.ContentVisibility != "visible" {
		b.Baseline, b.LastBaseline, b.lineUp, b.across = -1, -1, 0, [2]float32{-1, -1}
	} else if b.Replaced == nil && scrolls(b) {
		for _, v := range []*float32{&b.Baseline, &b.LastBaseline} { // (however far it's scrolled)
			if *v = min(*v, b.H); *v < 0 && *v != -1 {
				*v = 0
			}
		}
	}
	if button && b.LastBaseline < 0 {
		// (a button with no lines: its content box's bottom edge)
		b.Baseline, b.LastBaseline, b.lineUp = b.H-b.B[2]-b.P[2], b.H-b.B[2]-b.P[2], 0
	}
	if alignsBlock(b) {
		if d := alignContent(s.AlignContent, b.H-vt-free); d != 0 {
			shiftContent(b, d)
		}
	}
	if down := l.placeMarker(b, beside); down > 0 && s.Height.IsAuto() && ownH < 0 {
		if h := vt + l.clampH(b, free+down, cbH); b.H < h {
			b.H = h
		}
	}
	if m := b.Marker; m != nil && len(m.Lines) > 0 && s.Height.IsAuto() && b.Replaced == nil && !firstLine(b) {
		// A list item with no line for its marker has one for it alone.
		if h := vt + l.clampH(b, m.Lines[0].H, cbH); b.H < h {
			b.H = h
			if b.selfCollapse {
				b.selfCollapse = false
				b.top, b.bottom = b.strut(0), b.strut(2)
			}
		}
	}
	b.rel[0], b.rel[1] = relOffset(b, cbW, realH(b, cbH))
	if keep {
		b.B[0] -= lead
		l.remember(b, key)
		b.B[0] += lead
	}
}

// isButton says whether b is a push button's box.
func isButton(b *Box) bool {
	return b.Node != nil && b.Pseudo == "" && !b.Anonymous && b.Replaced == nil && dom.IsPushButton(b.Node)
}

// ratioHeight is the content height a box w wide has by its
// aspect-ratio, which is of its box-sizing box (ratioAdd).
func ratioHeight(b *Box, w float32) float32 {
	return max(0, (w+ratioAdd(b, true))/b.Style.AspectRatio-ratioAdd(b, false))
}

// clampW is content width w within b's min- and max-width, in a
// containing block cbW wide that leaves it avail.
func (l *Layout) clampW(b *Box, w, cbW, avail float32) float32 {
	if m := l.usedWidth(b, b.Style.MaxWidth, cbW, avail, false); m.Kind == style.Fixed {
		w = min(w, contentSize(b, m, cbW, true))
	}
	if m := l.usedWidth(b, b.Style.MinWidth, cbW, avail, false); m.Kind == style.Fixed {
		w = max(w, contentSize(b, m, cbW, true))
	}
	return w
}

// clampUnder is clampH, lead of what it's of being taken by b's legend.
func (l *Layout) clampUnder(b *Box, h, cbH, lead float32) float32 {
	if lead <= 0 {
		return l.clampH(b, h, cbH)
	}
	return max(0, l.clampH(b, h+lead, cbH)-lead)
}

func (l *Layout) clampH(b *Box, h, cbH float32) float32 {
	if m := usedHeight(b, b.Style.MaxHeight, cbH); definite(m, cbH) {
		h = min(h, contentSize(b, m, cbH, false))
	}
	if m := usedHeight(b, b.Style.MinHeight, cbH); definite(m, cbH) && dk(b) != style.DisplayTableCell { // (a cell's is ignored)
		h = max(h, contentSize(b, m, cbH, false))
	}
	return h
}

// through says whether b's own margins may meet through it, if there's
// nothing in it: no edge at its bottom, and no height it's given but 0. (Or a
// percentage, which may be nothing: it's looked at again once it's laid out.)
func through(b *Box) bool {
	zero := func(l style.Length) bool { return l.Kind != style.Fixed || l.HasPct() || l.Resolve(0) == 0 }
	return b.B[2] == 0 && b.P[2] == 0 && zero(b.Style.Height) && zero(b.Style.MinHeight)
}

// firstLine says whether there's a line in b, however deep, for its
// marker to be on: not one that goes down the page beside it.
func firstLine(b *Box) bool {
	if anyLine(b) {
		return true
	}
	for _, c := range b.Children {
		if c.Kind == Block && !outOfFlow(c) && !orthogonal(c) && firstLine(c) {
			return true
		}
	}
	return false
}

func anyLine(b *Box) bool {
	for _, ln := range b.Lines {
		if !ln.Empty {
			return true
		}
	}
	return false
}

// inlineContent says whether b's children flow in lines (none are
// block-level in flow).
func (l *Layout) inlineContent(b *Box) bool {
	if len(b.Children) == 0 {
		return false
	}
	for _, c := range b.Children {
		if c.Kind == Block && !outOfFlow(c) {
			return false
		}
	}
	return true
}

// passBaselines gives b the first and last baselines of its blocks.
func (b *Box) passBaselines() {
	for _, c := range b.Children {
		if c.Kind != Block || outOfFlow(c) || c.Node != nil && c.Node.Is(atom.Legend) && b.Node != nil && b.Node.Is(atom.Fieldset) {
			continue
		}
		if b.Baseline < 0 && c.Baseline >= 0 {
			b.Baseline = c.Y + c.Baseline
		}
		if c.LastBaseline >= 0 {
			b.LastBaseline = c.Y + c.LastBaseline
			switch b.lineUp = c.LastBaseline - c.lineBase(); {
			case isFlex(c) || isGrid(c):
			case scrolls(c):
				b.lineUp = c.LastBaseline - c.H - c.M[2] // (its margins' edge)
			}
		}
	}
}

// blocks lays out b's block-level children one below the other,
// collapsing margins, and returns the content height. It sets b's own
// collapsed margins (top, bottom) and whether it collapses through. fc
// are the floats beside it, b's border box at ox, oy among them.
func (l *Layout) blocks(b *Box, w, ownH float32, collapseTop, collapseBottom bool, fc *floats, ox, oy float32) float32 {
	left, top := b.B[3]+b.P[3], b.B[0]+b.P[0]
	cl, cr := ox+left, ox+left+w
	topStrut := b.strut(0)
	atTop := collapseTop
	var cursor float32
	pending := mstrut{}
	// Till there's something in b, quirks mode may leave margins out.
	bare, bareEnd := l.quirky(b)
	said := func(s mstrut) mstrut {
		if bare {
			return s.said()
		}
		return s
	}
	var below float32  // the leading under the last line so far
	var queued []*Box  // floats waiting for where the next box goes
	var inlines []*Box // positioned boxes that would have been on a line
	place := func(y float32) {
		for _, f := range queued {
			l.float(f, w, ownH, fc, y, cl, cr, ox, oy)
		}
		queued = queued[:0]
	}
	// The floats before the next box that go where it does, that not
	// settled.
	var meets uint8
	if collapseTop {
		meets = b.meets
	}
	passTrims(b)
	shut := false // the last box in it, empty and moved down past floats, keeps its margins in b
	// What spans the columns b's in (column-span: all) is laid out as wide
	// as they are together. Its margins only collapse with those of
	// another, next to it.
	var spanned *Box // the one just before
	settle := func() {
		if spanned != nil {
			spanned.span.tail = pending.v()
			b.spans += pending.v()
			cursor += pending.v()
			pending, spanned = mstrut{}, nil
		}
	}
	span := func(c, m *Box) {
		z := &spanZone{}
		atTop, shut, bare = false, false, false
		if spanned == nil {
			z.cut = pending.v()
			cursor += pending.v()
			pending = mstrut{}
			place(oy + top + cursor)
			if y := fc.clearY("both") - oy - top; y > cursor {
				cursor, z.cut = y, 0
			}
			if m == b {
				z.cut = 0
			}
		}
		cw := m.W - (m.B[1] + m.B[3] + m.P[1] + m.P[3])
		pct := ownH
		if m != b {
			pct = -1
		}
		edges(c, cw)
		l.block(c, cw, pct, true, nil, 0, 0)
		c.X = left + c.M[3]
		for q := b; q != m; q = q.Parent {
			c.X -= q.M[3] + q.B[3] + q.P[3]
		}
		z.lead = pending.join(c.strut(0)).v()
		c.Y = top + cursor + z.lead
		c.span, spanned = z, c
		b.spanned = true
		b.spans += z.lead + c.H
		cursor = c.Y - top + c.H
		pending, below = c.strut(2), 0
	}
	alone := 0 // (splitAlone: 1, or not: 2)
	l.ahead(b, w, ownH, fc, ox+left, oy+top)
	for i, c := range b.Children {
		c.span = nil
		if c.legend {
			continue // (laid out already)
		}
		if outOfFlow(c) {
			if isFloat(c) {
				settle()
				if c.Style.Float == "right" {
					meets |= metRight
				} else {
					meets |= metLeft
				}
				// Where the content so far ends, if that's settled; if not
				// (only margins yet, which may collapse with what's next),
				// wherever the next box goes.
				queued = append(queued, c)
				if !atTop {
					place(oy + top + cursor + pending.v())
				}
				continue
			}
			c.staticX, c.staticY = left, top+cursor+pending.v()
			if atTop {
				c.staticY = top
			}
			staticRTL(b, c, w)
			if c.Style.WasInline {
				inlines = append(inlines, c)
			}
			continue
		}
		if c.Style.Multicol.Span {
			if m := spansOf(c); m != nil {
				span(c, m)
				continue
			}
		}
		settle()
		cw := w
		edges(c, cw)
		// Where c's border box goes, before it's laid out: its margins
		// collapsed with what's above.
		rel := top
		var ahead mstrut // the next one's, if c goes where that does
		if !atTop {
			if opensSplit(b, i) {
				if alone == 0 {
					if alone = 2; splitAlone(b) {
						alone = 1
					}
				}
				if next := b.Children[i+1]; alone == 2 && (next.Style.Clear == "" || next.Style.Clear == "none") {
					edges(next, w)
					ahead = said(l.leadStrut(next, w))
				}
			}
			lead := pending.join(said(l.leadStrut(c, cw))).join(ahead).v()
			rel = top + cursor + lead
			c.above, c.before, c.lead = lead, below, lead
		} else {
			c.above, c.before = max(b.above, topStrut.join(said(c.strut(0))).v()), 0
			c.lead = b.lead
		}
		cleared := false
		mark, waiting := len(fc.list), append([]*Box(nil), queued...)
		for try := 0; ; try++ {
			// Floats waiting for this box go where it would, before any
			// clearance moves it below them. One whose top margin would be
			// b's too always has clearance, past a float with no height
			// even.
			met := atTop && (meets&metLeft != 0 && clears(c.Style.Clear, false) || meets&metRight != 0 && clears(c.Style.Clear, true))
			place(oy + rel)
			if cs := c.Style.Clear; cs != "none" && cs != "" {
				at := oy + rel
				if atTop {
					// (where its margin puts b, and it in it)
					at += topStrut.join(said(l.leadStrut(c, cw))).v() - b.lead
				}
				if cy := fc.clearY(cs); met || cy > at+eps {
					rel, cleared = max(rel, cy-oy), true
				}
			}
			c.meets = 0
			if atTop && !cleared {
				c.meets = meets
			}
			avoid := bfcRoot(c, false) && len(fc.list) > 0
			if avoid {
				x, y := l.besideFloats(c, cw, ownH, fc, cl, oy+rel)
				c.X = x - ox
				if y > oy+rel {
					rel, cleared = y-oy, true
				}
			} else {
				l.block(c, cw, ownH, false, fc, ox+left, oy+rel)
				c.X = left + c.M[3]
			}
			if cleared {
				c.Y = rel
				break
			}
			got := top
			if !atTop {
				m := c.top
				if c.selfCollapse && c.inPieces == nil {
					m = c.topAlone // (as if it had a bottom edge)
				}
				got = top + cursor + pending.join(said(m)).join(ahead).v()
			}
			c.Y = got
			if try > 0 || abs32(got-rel) <= eps || len(fc.list) == 0 {
				break
			}
			// The guess was wrong and floats are about: again, where it is.
			fc.list = fc.list[:mark]
			queued = append(queued[:0], waiting...)
			rel = got
			if !atTop {
				c.lead = got - top - cursor
			}
		}
		if c.spanned {
			b.spanned = true
			b.spans += c.spans
		}
		ctop := said(c.top)
		if !c.selfCollapse {
			shut = false
			below, bare = c.below, false
		}
		if cleared {
			// Clearance: c's margins don't collapse with what's above.
			atTop = false
			if c.selfCollapse {
				// (what's next goes from where its margins began)
				cursor = c.Y - top - said(c.topAlone).v()
				pending, shut = ctop, true
			} else {
				cursor = c.Y - top + c.H
				pending = c.bottom
			}
			continue
		}
		if atTop {
			topStrut = topStrut.join(ctop)
			if c.selfCollapse {
				continue
			}
			atTop = false
			cursor = c.H
			pending = c.bottom
			continue
		}
		if c.selfCollapse {
			pending = pending.join(ctop)
			continue
		}
		cursor = c.Y - top + c.H
		pending = c.bottom
	}
	startSplits(b)
	settle()
	if atTop {
		place(oy + top)
	} else {
		place(oy + top + cursor + pending.v())
	}
	for _, c := range inlines {
		staticStart(b, c, fc, cl, cr, ox, oy)
	}
	var h float32
	switch {
	case atTop:
		// Nothing but margins: they collapse through b if it's empty.
		b.top = topStrut
		b.bottom = b.strut(2)
		b.selfCollapse = collapseTop && through(b)
		b.topAlone = b.top
		if b.selfCollapse {
			b.top = b.top.join(b.bottom)
		} else if !collapseTop {
			b.top = b.strut(0)
		}
		h = 0
	case collapseBottom && !shut:
		b.top = b.strut(0)
		if collapseTop {
			b.top = topStrut
		}
		b.bottom = pending.add(b.M[2])
		b.selfCollapse = false
		h = cursor
	default:
		b.top = b.strut(0)
		if collapseTop {
			b.top = topStrut
		}
		b.bottom = b.strut(2)
		b.selfCollapse = false
		if bareEnd {
			pending = pending.said()
		}
		h = cursor + pending.v()
	}
	b.below = roomUnder(b, below)
	return max(0, h)
}

// splitAlone says whether all that's in block b is inline, if some of that
// holds blocks: it has the lines round those itself, in Chrome.
func splitAlone(b *Box) bool {
	some := false
	for _, k := range b.Children {
		if len(k.inInline) > 0 {
			some = true
		} else if !outOfFlow(k) && !k.Anonymous {
			return false
		}
	}
	return some
}

// opensSplit says whether the i'th of b's children is the empty start of an
// inline element, and what's before that in its line, with a block next that's
// in the element.
func opensSplit(b *Box, i int) bool {
	if i+1 >= len(b.Children) || len(b.Children[i+1].inInline) == 0 || i > 0 && len(b.Children[i-1].inInline) > 0 { // (or it's between two)
		return false
	}
	c := b.Children[i]
	return c.Anonymous && c.Kind == Block && len(c.inInline) == 0 && collapsible(c.Children)
}

// startSplits puts the empty start of an inline element that holds a block,
// beside other blocks of b's, where that block starts: in Chrome they're in a
// box whose place the block's margin decides.
func startSplits(b *Box) {
	for i := 0; i+1 < len(b.Children); i++ {
		c, next := b.Children[i], b.Children[i+1]
		if !opensSplit(b, i) || !c.selfCollapse || c.H != 0 {
			continue
		}
		if splitAlone(b) {
			return // (the lines are b's own)
		}
		if !slices.ContainsFunc(c.Children, isFloat) { // (which are where they're put)
			c.Y = max(c.Y, next.Y)
		}
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// staticRTL puts c's static position, at the left of b's content box (w
// wide), at its right if b goes right to left.
func staticRTL(b, c *Box, w float32) {
	c.staticAlign, c.staticSpace, c.staticSafe = [2]float32{}, [2]float32{}, [2]uint8{}
	rtl := b.Style.Direction == "rtl"
	if rtl {
		c.staticAlign[0], c.staticSpace[0] = 1, w
	}
	// Aligned by itself: across b's content box, and about where it is.
	own := c.Style.JustifySelf
	if own == "auto" || own == "" {
		own = b.Style.JustifyItems
	}
	if at, says, _ := selfAlign(own, rtl, c.Style.Direction == "rtl"); says {
		if v := lastWord(own); rtl && cbGoesLeft(c) && (v == "left" || v == "right") {
			at = 1 - at // (Chrome's: as start and end)
		}
		c.staticAlign[0], c.staticSpace[0] = at, w
		c.staticSafe[0] = keptInside(own)
	}
	if at, says, _ := selfAlign(c.Style.AlignSelf, false, false); says {
		c.staticAlign[1] = at
		c.staticSafe[1] = keptInside(c.Style.AlignSelf)
	}
}

// cbGoesLeft says whether c's containing block goes right to left.
func cbGoesLeft(c *Box) bool {
	cb := containingBlock(c)
	return cb != nil && cb.Style != nil && cb.Style.Direction == "rtl"
}

// staticInside is staticSafe for what's kept in its containing block, where
// it would come out of it.
const staticInside = 3

func keptInside(v string) uint8 {
	if strings.HasPrefix(v, "safe ") {
		return staticInside
	}
	return 0
}

// staticOnLine aligns c by itself about its place on a line of b's: a point
// across, as tall as the line (lineAlign: which of its sides is there, if it
// doesn't say).
func staticOnLine(b, c *Box) {
	base, rtl := c.lineAlign, c.Style.Direction == "rtl"
	c.staticAlign, c.staticSpace, c.staticSafe = [2]float32{base}, [2]float32{0, c.staticLine.H}, [2]uint8{}
	if at, says, _ := selfAlign(c.Style.JustifySelf, false, rtl && base == 0 || !rtl && base == 1); says {
		if base == 1 && !strings.Contains(c.Style.JustifySelf, "self-") {
			at = 1 - at // (Chrome's left is its start, and its right its end)
		}
		c.staticAlign[0], c.staticSafe[0] = at, keptInside(c.Style.JustifySelf)
	}
	if at, says, _ := selfAlign(c.Style.AlignSelf, false, false); says {
		c.staticAlign[1], c.staticSafe[1] = at, keptInside(c.Style.AlignSelf)
	}
}

// staticStart puts c, among b's blocks but inline before it was positioned,
// where a line with nothing on it would start: beside the floats there
// (cl to cr being b's content box among them), indented and aligned.
func staticStart(b, c *Box, fc *floats, cl, cr, ox, oy float32) {
	c.staticAlign, c.staticSpace, c.staticSafe = [2]float32{}, [2]float32{}, [2]uint8{}
	l, r := fc.lineBand(oy+c.staticY, 0, cl, cr)
	rtl := b.Style.Direction == "rtl"
	if rtl {
		r -= b.Style.TextIndent.Resolve(cr - cl)
		c.staticAlign[0] = 1 // (its right edge is there)
	} else {
		l += b.Style.TextIndent.Resolve(cr - cl)
	}
	x := l
	switch a := b.Style.TextAlign; {
	case strings.HasSuffix(a, "center"):
		x = l + max(0, r-l)/2
	case strings.HasSuffix(a, "right"), a == "end" && !rtl, rtl && a != "end" && !strings.HasSuffix(a, "left"):
		x = max(l, r)
	}
	c.staticX = x - ox
}

// outOfFlowChildren notes where the absolutely positioned boxes among
// b's inline content would have been: on their lines.
func (l *Layout) outOfFlowChildren(b *Box, w, ownH, y float32) {
	// With nothing else in it, b has no lines to align them on.
	alone := !slices.ContainsFunc(b.Children, func(c *Box) bool {
		return !isAbs(c) && !(c.Kind == Text && strings.TrimSpace(c.Text) == "")
	})
	var walk func(p *Box)
	walk = func(p *Box) {
		for _, c := range p.Children {
			switch {
			case isAbs(c):
				c.staticX, c.staticY = b.B[3]+b.P[3], b.B[0]+b.P[0]
				if c.staticLine == nil {
					staticRTL(b, c, w)
				} else {
					x := c.staticX
					c.staticX, c.staticY = c.staticLine.X+c.lineX, c.staticLine.Y
					if c.staticBelow {
						c.staticY += c.staticLine.H
					}
					if !c.Style.WasInline {
						// (a block's: at the start of the content box, whatever
						// the line's alignment, or aligned by itself across it)
						c.staticX = x
						staticRTL(b, c, w)
						if alone {
							continue
						}
						if b.Style.Direction == "rtl" {
							c.staticX += w
						}
						c.lineAlign = 0
						if b.Style.Direction == "rtl" {
							c.lineAlign = 1
						}
					}
					if !alone {
						staticOnLine(b, c)
					}
				}
			case c.Kind == Inline:
				walk(c)
			}
		}
	}
	walk(b)
}

// replacedSize is a replaced element's content size in a containing
// block cbW wide (cbH tall, < 0 unknown).
func (l *Layout) replacedSize(b *Box, cbW, cbH float32) (w, h float32) {
	defer stretching(b)()
	r, s := b.Replaced, b.Style
	cbH = ofCell(b, cbH)
	nw, nh, ok := r.DefaultW, r.DefaultH, r.DefaultW > 0
	if r.Control == "range" {
		if s.Appearance == "slider-vertical" {
			nh = nw
		} else if turn(s.WritingMode) != 0 {
			nw, nh = nh, nw
		}
	}
	noRatio := r.NoRatio
	// In a turned block a picture stands: its own sizes are the other way
	// round there.
	stands := standsUp(b)
	if stands {
		nw, nh = nh, nw
	}
	unsized := false
	sw, sh := s.Width, usedHeight(b, s.Height, cbH)
	if sw.Kind == style.Stretch && cbW >= 0 {
		sw = l.usedWidth(b, sw, cbW, cbW-b.M[1]-b.M[3]-b.B[1]-b.B[3]-b.P[1]-b.P[3], true)
	}
	wSet := sw.Kind == style.Fixed && (!sw.HasPct() || cbW >= 0)
	hSet := definite(sh, cbH)
	// An image's natural size is asked for only if it matters: the
	// engine lays the page out again when it arrives.
	if vw, vh, vok := l.videoSize(b); vok && vw > 0 && vh > 0 {
		nw, nh, ok, noRatio = float32(vw), float32(vh), true, false
		if stands {
			nw, nh = nh, nw
		}
		// (a video's frames size it, not its poster)
	} else if r.URL != "" && !r.Held && l.Images != nil && !(wSet && hSet && !anyKeyword(s.MinWidth, s.MaxWidth, s.MinHeight, s.MaxHeight)) && !IsCanvasURL(r.URL) {
		iw, ih, loaded := l.Images(r.URL)
		if loaded && (r.NoRatio || r.Said) && b.Node.Namespace == "svg" {
			r.Loaded = true // (its size is what the page says, in the page)
		} else if loaded {
			nw, nh, ok, noRatio = float32(iw), float32(ih), true, false
			if r.Density > 0 {
				var noW, noH bool
				if l.Defaulted != nil {
					noW, noH = l.Defaulted(r.URL)
				}
				if !noW {
					nw /= r.Density
				}
				if !noH {
					nh /= r.Density
				}
			}
			r.Loaded = true
			if l.Unsized != nil {
				r.Ratio, unsized = l.Unsized(r.URL) // (as wide as there's room for)
				r.Shapeless = unsized && r.Ratio == 0
				noRatio = r.Shapeless
			}
			if stands {
				nw, nh = nh, nw
				if r.Ratio > 0 {
					r.Ratio = 1 / r.Ratio
				}
			}
		}
		r.Failed = !loaded && iw < 0
	}
	cw, ch := contained(b)
	if cw {
		nw, ok = l.intrinsicSize(b, false), true
	}
	if ch {
		nh = l.intrinsicSize(b, true)
	}
	if r.Control == "select" && (cw || ch) {
		// (one with nothing in it still has its arrow, and its rows)
		own := *r
		r.Label = ""
		ew, eh := l.controlSize(b)
		if *r = own; ListRows(b.Node) > 1 {
			ew = scrollbarW
		}
		if cw && s.IntrinsicNone(turn(s.WritingMode) != 0) {
			nw = ew
		}
		if ch && s.IntrinsicNone(turn(s.WritingMode) == 0) {
			nh = eh
		}
	}
	if z := s.EffectiveZoom(); z != 1 && !cw {
		nw, nh = nw*z, nh*z // (natural sizes are in unzoomed px)
	}
	switch {
	case !ok || cw || ch || r.Failed || unsized:
	case stands:
		_, _, nh, nw, _ = s.ViewBox(nh, nw)
	default:
		_, _, nw, nh, _ = s.ViewBox(nw, nh)
	}
	if r.Control != "" && r.DefaultW == 0 && !cw {
		nw, nh = l.controlSize(b)
		ok = true
	}
	ratio := float32(0)
	switch {
	case b.Node != nil && b.Node.Is(atom.Audio): // (whatever aspect-ratio says)
	case s.AspectRatio > 0 && !s.AspectAuto:
		ratio = s.AspectRatio
	case cw:
		ratio = s.AspectRatio // (what's in it has no say in its shape either, but its attributes do)
		if ratio == 0 && (b.Node.Is(atom.Img) || b.Node.Is(atom.Canvas) || b.Node.Is(atom.Video)) {
			if ratio = attrRatio(b.Node); stands && ratio > 0 {
				ratio = 1 / ratio
			}
		}
	case r.Ratio > 0:
		ratio = r.Ratio
	case noRatio && b.Node != nil && b.Node.Is(atom.Video):
		// (no picture yet: the shape its attributes say)
		if ratio = attrRatio(b.Node); stands && ratio > 0 {
			ratio = 1 / ratio
		}
	case !ok && !r.Failed && b.Node.Is(atom.Img):
		// (not come yet: its attributes keep the shape of its place)
		if ratio = attrRatio(b.Node); stands && ratio > 0 {
			ratio = 1 / ratio
		}
	case ok && nh > 0 && r.Control == "" && !noRatio && !(r.Media && b.Node.Is(atom.Audio)):
		// A control has a natural size but no natural ratio: a textarea
		// given a width keeps its rows' height (and an audio's controls
		// theirs).
		ratio = nw / nh
	}
	if s.AspectAuto && !(b.Node != nil && b.Node.Is(atom.Audio)) && (ratio == 0 || !ok && r.Ratio == 0) {
		ratio = s.AspectRatio
	}
	// (an aspect-ratio said is of the box-sizing box)
	var addW, addH float32
	if s.AspectRatio > 0 && !s.AspectAuto {
		addW, addH = boxAdd(b, true), boxAdd(b, false)
	}
	tall := func(w float32) float32 { return max(0, (w+addW)/ratio-addH) }
	wide := func(h float32) float32 { return max(0, (h+addH)*ratio-addW) }
	ratioW := ratio // what a height makes of the width
	if keepsWidth(b) {
		ratioW = 0
	}
	if b.Node != nil && b.Node.Is(atom.Img) && !ok {
		// Not loaded (yet): the attributes' size if any, else nothing.
		nw, nh = 0, 0
	}
	switch {
	case wSet && hSet:
		w, h = contentSize(b, sw, cbW, true), contentSize(b, sh, cbH, false)
	case wSet:
		w = contentSize(b, sw, cbW, true)
		h = nh
		if ratio > 0 {
			h = tall(w)
		}
	case hSet:
		h = contentSize(b, sh, cbH, false)
		w = nw
		if ratioW > 0 {
			w = wide(h)
		}
	case r.ByHeight && ratioW > 0 && !ch:
		w, h = wide(nh), nh
	case r.Ratio > 0 && !cw, noRatio && !r.Sized && ratio > 0 && !cw && r.Control == "":
		// No natural size: as wide as there's room for (and of itself, 0).
		if w = 0; cbW >= 0 {
			w = max(0, cbW-b.M[1]-b.M[3]-b.B[1]-b.B[3]-b.P[1]-b.P[3])
			if b.roomW != nil {
				w = max(0, *b.roomW)
			}
		} else if sw.HasPct() {
			w = 300 // (a share of a width that's to come from it)
		}
		h = tall(w)
	default:
		w, h = nw, nh
		if s.AspectRatio > 0 && !s.AspectAuto && nw > 0 && ratio > 0 {
			h = tall(w)
		}
	}
	if r.Control == "textarea" && !hSet && !ch && fieldSized(s) {
		// (as tall as its text, in the width it gets)
		defer func() {
			if h == nh {
				h = l.textRows(b, w)
			}
		}()
	}
	if v, ok := s.Width.CalcSize(w+boxAdd(b, true), cbW); ok {
		w, wSet = max(0, v-boxAdd(b, true)), true
		if !hSet && ratio > 0 {
			h = tall(w)
		}
	}
	if v, ok := s.Height.CalcSize(h+boxAdd(b, false), cbH); ok && !hSet {
		h, hSet = max(0, v-boxAdd(b, false)), true
		if !wSet && ratio > 0 {
			w = wide(h)
		}
	}
	limit := func(v style.Length) style.Length {
		if v.Kind == style.Stretch && cbW >= 0 {
			return l.usedWidth(b, v, cbW, cbW-b.M[1]-b.M[3]-b.B[1]-b.B[3]-b.P[1]-b.P[3], false)
		}
		return v
	}
	// (a keyword's its own size: what its height, or width, makes of it)
	most, least := float32(math.Inf(1)), float32(0)
	// natural is its natural size within the other axis's limits by its ratio.
	natural := func(across bool) float32 {
		own, other, lo, hi, cb := nw, nh, usedHeight(b, s.MinHeight, cbH), usedHeight(b, s.MaxHeight, cbH), cbH
		by, k := wide, ratioW
		if !across {
			own, other, lo, hi, cb = nh, nw, limit(s.MinWidth), limit(s.MaxWidth), cbW
			by, k = tall, ratio
		}
		is := other
		if hi.Kind == style.Fixed && definite(hi, cb) {
			is = min(is, contentSize(b, hi, cb, !across))
		}
		if lo.Kind == style.Fixed && definite(lo, cb) {
			is = max(is, contentSize(b, lo, cb, !across))
		}
		if k > 0 && is != other {
			return by(is)
		}
		return own
	}
	inner := func(m style.Length, cb float32, across bool) (float32, bool) {
		switch {
		case m.Kind == style.Fixed && (across || definite(m, cb)):
			return contentSize(b, m, cb, across), true
		case !keyword(m) || m.Kind == style.Stretch || m.IsCalcSize() || r.Control != "":
			return 0, false
		case across && hSet && ratioW > 0:
			return wide(h), true
		case across:
			return natural(true), true
		case wSet && ratio > 0:
			return tall(w), true
		}
		return natural(false), true
	}
	if mw, ok := inner(limit(s.MaxWidth), cbW, true); ok && (cbW >= 0 || s.MaxWidth.Kind != style.Fixed) {
		if most = mw; w > mw {
			w = mw
			if !hSet && ratio > 0 {
				h = tall(w)
			}
		}
	}
	if mw, ok := inner(limit(s.MinWidth), cbW, true); ok {
		if least = mw; w < mw {
			w = mw
			if !hSet && ratio > 0 {
				h = tall(w)
			}
		}
	}
	if mh, ok := inner(usedHeight(b, s.MinHeight, cbH), cbH, false); ok {
		if h < mh {
			h = mh
			if !wSet && ratio > 0 {
				w = max(least, min(most, wide(h)))
			}
		}
	}
	if mh, ok := inner(usedHeight(b, s.MaxHeight, cbH), cbH, false); ok {
		if h > mh {
			h = mh
			if !wSet && ratio > 0 {
				w = max(least, min(most, wide(h)))
			}
		}
	}
	return max(0, w), max(0, h)
}

func attrInt(n *dom.Node, name string, def int) int {
	if n == nil {
		return def
	}
	v := 0
	for _, c := range n.Attr(name) {
		if c < '0' || c > '9' {
			break
		}
		v = v*10 + int(c-'0')
	}
	if v <= 0 {
		return def
	}
	return v
}

func cut(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

// placeMarker puts a list item's outside marker beside its first line. A
// marker that would stick out above what the line's in moves b's content
// down: by how much is what it gives.
//
// It's at the item's own edge, wherever its text starts; but floats that
// were there before the item move it, beside being what's left between
// them at a height.
func (l *Layout) placeMarker(b *Box, beside func(y float32) (l, r float32)) (down float32) {
	m := b.Marker
	if m == nil {
		return 0
	}
	it := l.ifcOf(m, true)
	rtl := b.Style.Direction == "rtl"
	// Its line's as wide as it is, wherever its text is aligned.
	l.atomics(it, 1e9, -1, false)
	var room float32
	for u := range it.units {
		room += it.width(u, room)
	}
	if !rtl { // (its line's right edge is its start: no more than that)
		room += 0.01
	}
	lines := l.fitLines(it, room, -1, nil, 0, 0)
	if len(lines) == 0 {
		return 0
	}
	ln := lines[0]
	// The first line box in b, however deep.
	by, base := b.B[0]+b.P[0], float32(-1)
	var find func(x *Box, ox, oy float32) bool
	find = func(x *Box, ox, oy float32) bool {
		if len(x.Lines) > 0 {
			for _, fl := range x.Lines {
				if !fl.Empty {
					_, ly := x.lineAt(fl)
					base = oy + ly + fl.Baseline
					return true
				}
			}
			return false
		}
		for _, c := range x.Children {
			if c.Kind == Block && !outOfFlow(c) && !orthogonal(c) {
				if cx, cy := x.kidAt(c); find(c, ox+cx, oy+cy) {
					return true
				}
			}
		}
		return false
	}
	top := by // of b's line, or its block, that the marker's beside
	if find(b, 0, 0); base >= 0 {
		for _, fl := range b.Lines {
			if !fl.Empty {
				_, top = b.lineAt(fl)
				break
			}
		}
		if len(b.Lines) == 0 {
			for _, c := range b.Children {
				if c.Kind == Block && !outOfFlow(c) && !orthogonal(c) && firstLine(c) {
					_, top = b.kidAt(c)
					break
				}
			}
		}
		over := ln.Baseline
		if b.trims&trimStart != 0 { // (its line's trimmed too)
			o, _ := l.edgeMetrics(m.Style)
			over = min(over, o)
		}
		if down = over - (base - top); down > 0.5 {
			shiftContent(b, down)
			base += down
		} else {
			down = 0
		}
	} else {
		base = by + ln.Baseline
	}
	m.Lines = []*Line{ln}
	var w float32 // the marker's own width
	for _, f := range ln.Frags {
		end := f.X + f.W
		if f.Kind == FragAtomic {
			end += f.Box.M[1]
		}
		w = max(w, end)
	}
	ln.W = w
	ln.Y = base - ln.Baseline
	left, right := beside(ln.Y)
	if ln.X = left - w; rtl {
		ln.X = right
	}
	m.X, m.Y, m.W, m.H = 0, 0, 0, 0
	return down
}

// place moves positions relative to parents into the document: b's
// X, Y are relative to (ox, oy), and its lines' and children's to b.
// Relatively positioned boxes move by their offsets; absolutely
// positioned ones only note their static position (they're laid out
// after). What b holds may be placed already, from a layout before: then
// it's moved from where that says it is in b, if b has moved.
// It says whether anything moved, or is another size.
func place(b *Box, ox, oy float32) bool {
	b.rx, b.ry = b.X, b.Y
	b.X += ox + b.rel[0]
	b.Y += oy + b.rel[1]
	if b.span != nil { // (what it's in being moved doesn't move it)
		for p := b.Parent; p != nil && p.cols == nil; p = p.Parent {
			b.X -= p.rel[0]
			b.Y -= p.rel[1]
		}
	}
	again := b.placed
	if again && b.px == b.X && b.py == b.Y {
		same := b.pw == b.W && b.ph == b.H
		if !same { // (a table's cell, taller with its row)
			b.stirred, b.anew, b.absHeld = true, true, 0
			b.pw, b.ph, b.inked, b.farOK = b.W, b.H, false, false
			b.kidsAt = nil
		}
		return !same
	}
	if !again || b.pw != b.W || b.ph != b.H {
		b.inked, b.farOK, b.kidsAt = false, false, nil // (only moved, it's all as it was in it)
	}
	moved := again && b.pw == b.W && b.ph == b.H
	if moved {
		b.slid = true
	} else {
		b.stirred, b.anew, b.absHeld = true, true, 0
	}
	b.placed, b.px, b.py, b.pw, b.ph = true, b.X, b.Y, b.W, b.H
	if moved && b.plain {
		b.late = true // (what's in it: as it's asked for)
		return true
	}
	b.late = false
	if again && b.plain {
		slide(b)
		return true
	}
	cbW := b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3]
	lines := func(ls []*Line, own bool) {
		for _, ln := range ls {
			if !again {
				ln.rx, ln.ry, ln.shifts = ln.X, ln.Y, false
			}
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if !again {
					f.rx, f.ry, f.rb = f.X, f.Y, f.Baseline
				}
				var dx, dy float32
				switch {
				case !own: // (a marker's)
					if f.Kind == FragAtomic {
						f.Box.X, f.Box.Y = ln.rx+f.rx, ln.ry+f.ry
						place(f.Box, b.X, b.Y)
						b.lateIn = b.lateIn || f.Box.late || f.Box.lateIn
					}
				case f.Kind == FragAtomic:
					if !again || ln.shifts {
						dx, dy = inlineShift(f.Box.Parent, cbW)
					}
					f.Box.X, f.Box.Y = ln.rx+f.rx, ln.ry+f.ry
					place(f.Box, b.X+dx, b.Y+dy)
					b.lateIn = b.lateIn || f.Box.late || f.Box.lateIn
				case !again || ln.shifts:
					dx, dy = inlineShift(f.Box, cbW)
				}
				ln.shifts = ln.shifts || dx != 0 || dy != 0
				f.X = f.rx + (ln.rx + b.X + dx)
				f.Y = f.ry + (ln.ry + b.Y + dy)
				f.Baseline = f.rb + (ln.ry + b.Y + dy)
			}
			ln.X, ln.Y = ln.rx+b.X, ln.ry+b.Y
		}
	}
	lines(b.Lines, true)
	if b.Marker != nil {
		lines(b.Marker.Lines, false)
	}
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			switch {
			case isAbs(c):
				dx, dy := inlineShift(p, cbW)
				c.sx, c.sy = b.X+c.staticX+dx, b.Y+c.staticY+dy
				if again {
					carry(b, c)
					b.lateIn = b.lateIn || c.late || c.lateIn
				}
			case c.Kind == Block:
				if again {
					c.X, c.Y = c.rx, c.ry
				}
				// (one in relatively positioned inline boxes goes with them)
				dx, dy := inlineShift(p, cbW)
				for _, in := range c.inPieces {
					x, y := relOffset(in, cbW, inlineH(b))
					dx, dy = dx+x, dy+y
				}
				place(c, b.X+dx, b.Y+dy)
				b.lateIn = b.lateIn || c.late || c.lateIn
			case c.Kind == Inline:
				kids(c)
			}
		}
	}
	kids(b)
	if !again {
		b.plain = plainIn(b)
	}
	return true
}

// plainIn says whether placing b, moved, needs only slide; and notes what of
// what's in it is out of the flow.
func plainIn(b *Box) bool {
	plain := b.Marker == nil
	for _, ln := range b.Lines {
		plain = plain && !ln.shifts
	}
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			c.outside = isAbs(c)
			plain = plain && !(p != b && c.outside) && (c.outside || c.Kind != Block || c.inPieces == nil)
			if p != b && c.Kind == Block && !c.outside {
				dx, dy := inlineShift(p, b.W)
				plain = plain && dx == 0 && dy == 0 // (a float, moved with the inline box it's in)
			}
			if c.Kind == Inline && !c.outside {
				kids(c)
			}
		}
	}
	kids(b)
	return plain
}

// slide is place for what's in b, that's placed already and has moved: as it
// is for a box that's plain.
func slide(b *Box) {
	x, y := b.X, b.Y
	for _, ln := range b.Lines {
		lx, ly := ln.rx+x, ln.ry+y
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind == FragAtomic {
				f.Box.X, f.Box.Y = ln.rx+f.rx, ln.ry+f.ry
				place(f.Box, x, y)
				b.lateIn = b.lateIn || f.Box.late || f.Box.lateIn
			}
			f.X, f.Y, f.Baseline = f.rx+lx, f.ry+ly, f.rb+ly
		}
		ln.X, ln.Y = lx, ly
	}
	slideKids(b, b)
}

func slideKids(b, p *Box) {
	for _, c := range p.Children {
		switch {
		case c.outside: // (only noted: it's laid out after)
			c.sx, c.sy = b.X+c.staticX, b.Y+c.staticY
			carry(b, c)
			b.lateIn = b.lateIn || c.late || c.lateIn
		case c.Kind == Block:
			c.X, c.Y = c.rx, c.ry
			place(c, b.X, b.Y)
			b.lateIn = b.lateIn || c.late || c.lateIn
		case c.Kind == Inline:
			slideKids(b, c)
		}
	}
}

// skips says whether b's contents are skipped: laid out, but not in its
// size, nor painted or hit (content-visibility: hidden, a closed
// <details>' contents).
func skips(b *Box) bool {
	return b.Style != nil && b.Style.ContentVisibility == "hidden" && b.Kind != Inline && b.Kind != Text && b.Replaced == nil
}

func round(v float32) float32 { return float32(math.Round(float64(v))) }

// altIcon is the size of the icon a broken image shows before its alt
// text.
const altIcon = 16

// lineClamp clamps b (-webkit-line-clamp: a vertical -webkit-box) to its
// first N lines, counted through the blocks in its flow: its height ends
// at the Nth line's bottom, which ends in "…" when more follows. What
// comes after is still laid out (overflow: hidden, as such boxes have,
// hides it). It gives the content height, contentH if there are no more
// than N lines.
func (l *Layout) lineClamp(b *Box, contentH float32) float32 {
	n := b.Style.LineClamp
	var hit *Line
	var owner *Box
	var hitY float32
	var count int
	more := false
	// (lines' Y are from their block's border box; children's from
	// their parent's)
	var walk func(p *Box, oy float32) bool
	walk = func(p *Box, oy float32) bool {
		if len(p.Lines) > 0 {
			for _, ln := range p.Lines {
				if ln.Empty {
					continue
				}
				if hit != nil {
					more = true
					return false
				}
				if count++; count == n {
					hit, owner, hitY = ln, p, oy+ln.Y+ln.H
				}
			}
			return true
		}
		for _, c := range p.Children {
			if c.Kind != Block || isAbs(c) || c.Style.Float != "none" {
				continue
			}
			if c.Replaced != nil || isTable(c) || bfcRoot(c, false) {
				// (its lines are its own, not the clamp's; an atomic piece of the flow: past the clamp, it's more)
				if hit != nil {
					more = true
					return false
				}
				continue
			}
			if !walk(c, oy+c.Y) {
				return false
			}
		}
		return true
	}
	walk(b, 0)
	if hit == nil || !more {
		return contentH
	}
	if l.measuring == 0 {
		left := owner.B[3] + owner.P[3]
		l.cutLine(owner, hit, hit == owner.Lines[0], left, "…", true)
	}
	if b.trims&trimEnd != 0 {
		hitY -= l.trimOff(owner, hit, trimEnd)
	}
	return max(0, hitY-b.B[0]-b.P[0])
}
