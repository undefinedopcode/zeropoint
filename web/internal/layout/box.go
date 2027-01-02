// Package layout turns a styled document into boxes and lays them out in
// CSS pixels: block formatting (normal flow, margin collapsing, sizes and
// their limits), inline formatting (line boxes across elements of
// different fonts, baselines and vertical-align, text-align, white space
// and line breaking), with images and inline-blocks as atomic inlines,
// floats (lines shorten beside them; clear; formatting contexts avoid
// them) and positioning (relative, absolute, fixed and sticky). Flex and
// grid containers are laid out by zeropoint's flex and grid engine
// (internal/layout), each item a leaf measured by block layout; tables by
// CSS 2.1's model: anonymous table parts, the auto and fixed column
// algorithms, row and column spans, separated and collapsed borders,
// captions and vertical-align in cells. It paints a page in CSS's order,
// by stacking context and z-index, with scroll containers clipping and
// scrolling what's in them: backgrounds (colours, images and gradients,
// sized, positioned and repeated), borders in every style with
// elliptical corners, box and text shadows, outlines, text decorations;
// a stacking context's opacity, filters, transforms, clip-path and mask
// as a layer composited with them. What the GPU can't draw (gradients,
// non-circular corners, styled borders) is drawn on the CPU and kept
// between paints. Given a theme, it colours what the page leaves to the
// browser.
package layout

import (
	"encoding/base64"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Kind is what a box is.
type Kind uint8

const (
	// Block is a block-level block container.
	Block Kind = iota
	// Inline is an inline box: its content flows in its parent's lines.
	Inline
	// Text is a run of text in an inline formatting context.
	Text
	// Atomic is an inline-level box laid out as a whole: an inline-block
	// or a replaced element (an image, a form control).
	Atomic
	// Break is a forced line break (<br>).
	Break
)

// Box is a box in the box tree, and, after layout, where it is.
type Box struct {
	// What placing goes by comes first, together: moving one thing on a long
	// page places all that's after it (place), and what's read of each box
	// is best side by side.

	Kind Kind
	// placed: what's in it is in the document's coordinates (place), the
	// box's border box then at px, py. rx, ry are X and Y as they were
	// before, relative to the parent.
	placed bool
	// outside: it's out of the flow (isAbs), as it was when its parent was
	// placed. plain: nothing in its lines, nor the blocks in it, is moved by
	// inline boxes they're in.
	outside, plain bool
	// late: it's moved, and what's in it hasn't yet; lateIn: something in it
	// is late (late.go).
	late, lateIn bool
	// anew: it was placed afresh, or changed size, since positioned went
	// by; absHeld whether what's out of the flow in it is placed in it (1)
	// or not (2; 0: not known).
	anew    bool
	absHeld uint8
	// stirred: it, or something in it, was placed since the page's last
	// frame (shift.go); slid: it was moved since, and what's in it with it.
	stirred, slid bool
	// X, Y, W, H are the border box, in the document after layout (relative
	// to the parent's border box during it). Inline boxes have no rectangle
	// of their own: their fragments are in their block's Lines.
	X, Y, W, H             float32
	px, py, pw, ph, rx, ry float32
	rel                    [2]float32 // a relatively positioned box's offset
	from                   [2]float32 // one out of the flow: where it is from the block it's in (carry)
	Children               []*Box
	Lines                  []*Line // a block container's line boxes
	// Marker is a list item's outside marker, laid out beside its first
	// line.
	Marker *Box
	span   *spanZone // set if it spans the columns it's in (column-span: all)
	// inPieces are the pieces of inline boxes it was split out of, those
	// just before it.
	inPieces []*Box

	// eye is how far what's in it is scrolled, if it has a perspective:
	// its origin stays where it is in the view (Eyes).
	eye [2]float32
	// at is where a text box's text starts in its node's, in UTF-16 units
	// (a first letter's taken out before it).
	at int32
	// lang is the language of a field's text, which has no Node
	// (fieldtext.go).
	lang string
	// line has the ::first-line b's first line is.
	line *style.Computed
	// tried is the position fallback b was laid out with ("": none).
	tried string
	// cols are a multicol container's columns as laid out (multicol.go).
	cols *columns
	// foreign: a <foreignObject>'s box, the <svg>'s it's in (foreign.go).
	foreign *Box
	// Tracks are a grid container's column and row sizes as laid out.
	Tracks [2][]float32
	// room is, of a vertical flow in a grid being measured, how long its
	// lines may be, and 1 more (0: not known).
	room float32
	// inArea is the width a flex or grid item's percentages are of: its
	// container's, or its area's in a grid.
	inArea float32
	// tracksBefore is how many of those come before the template's own.
	tracksBefore [2]int
	// tracksAt is where they are from its border box: from and to, across
	// and down.
	tracksAt [2][2]float32
	// gaps are a grid's or flexbox's gaps, if anything's drawn in them.
	gaps *gapMap
	// lines are a grid container's lines, across and down, if it has
	// absolutely positioned children to put by them.
	lines *[2]gridLines
	// sub are a subgrid's tracks, columns and rows, from its parent
	// grid's layout (nil: none given; see subgrid).
	sub [2]*subgridTracks
	// spanned is set if something in it (not in columns of its own) spans
	// its columns, and spans is how much of its height that takes.
	spanned bool
	spans   float32
	// subLines is how many lines it was given in each (0: none).
	subLines [2]int
	// shims are how far a row subgrid's items (by order) are moved for
	// their baselines to line up with the parent's others': down from the
	// top, and up from the bottom.
	shims [][2]float32

	// vwrap marks the anonymous block that holds a vertical writing
	// mode's content, laid out horizontally and turned (vertical.go);
	// vorig is a box's own style where vertical.go gave it a swapped one
	// (vstyle).
	vwrap bool
	// vtable marks the anonymous vertical flow a vertical table is put in.
	vtable        bool
	vorig, vstyle *style.Style
	shape         *keptShape // its shape-outside, a float's
	track         *keptTrack // its offset-path
	port          [2]float32 // (the page's outermost box) the viewport's size
	// flipped: turned over since it was laid out (flipBlock), so its
	// style's top border is at its bottom.
	flipped bool
	// lr: in a vertical-lr flow (which will be turned over).
	lr bool
	// vown, vprin: the root's own style and its used one with the
	// principal writing mode (the body's), when they differ.
	vown, vprin *style.Style
	// anchorStyle is an anchor positioned box's style as laid out
	// (anchor.go).
	anchorStyle *style.Style
	// areaIn is how far in from its containing block's sides its
	// position-area is.
	areaIn [4]float32
	// follow is how it goes with its anchor (follow.go).
	follow *following
	// hidden: position-visibility hides it, as it was laid out.
	hidden bool

	Node   *dom.Node // the element or text node; nil for anonymous boxes
	Style  *style.Style
	Pseudo string // before, after or marker for generated boxes
	Alt    string // a generated box's alternative text (its style's ContentAlt)
	Parent *Box

	// Text is a Text box's text, as in the document.
	Text string
	// Replaced is a replaced element's content: what sizes it.
	Replaced *Replaced
	// Deco are the text decorations a Text box draws, from its ancestors.
	Deco []Deco
	// NoStart and NoEnd mark the pieces of an inline box split around a
	// block: the first has no end edge, the last no start edge.
	NoStart, NoEnd bool
	// goesOn marks an anonymous block that isn't the first of its block's:
	// its first line isn't indented.
	goesOn bool
	// legend marks a fieldset's rendered legend (legend.go).
	legend bool
	// bars is how a frameset is shared out (frameset.go).
	bars *frameBars
	// Anonymous marks a box the tree needed but no element made.
	Anonymous bool
	// wbr: it's a <wbr>'s: a place to break the line, and nothing else.
	wbr bool

	// Layout results, in CSS pixels (and X, Y, W, H and Lines).
	M, B, P [4]float32 // used margins, borders and padding: top right bottom left
	// Baseline is the first line's baseline from the border box's top,
	// and LastBaseline the last's; -1 when there are no lines.
	Baseline, LastBaseline float32
	// across are, of a vertical flow's box, how far its first and last
	// lines' baselines are from its border box's left; -1
	// when there are none.
	across [2]float32
	// lineUp is how much higher than its last an inline-block's own is, if
	// what it has last is a flex or grid container (whose first it is), a
	// scroller or a table (its bottom).
	lineUp float32

	// margin collapsing state (block layout)
	top, bottom  mstrut
	topAlone     mstrut // top, without its own bottom margin if that collapses through it
	selfCollapse bool
	ifc          *ifc    // inline content, kept between layouts of one tree
	texted       uint32  // the layout that last had that (Memo.round)
	staticLine   *Line   // the line a positioned box in inline content was on
	lineX        float32 // and where on it
	staticBelow  bool    // or below it (a block after inline content)
	// An absolutely positioned box's static position: relative to its
	// parent during layout, then (sx, sy) in the document.
	staticX, staticY float32
	sx, sy           float32
	// In a flex or grid container, an absolute box's static position is
	// aligned in the content box (staticSpace) by these fractions.
	staticAlign, staticSpace [2]float32
	staticSafe               [2]uint8 // (see staticAlign)
	lineAlign                float32  // on a line: staticAlign[0], if it doesn't say
	// roomH is the content height an absolutely positioned box's insets
	// leave it, while it's laid out.
	roomH *float32
	// roomW is the content width they leave, for a picture of no size.
	roomW  *float32
	note   bool        // it's a ruby annotation (ruby.go)
	forced *[2]float32 // content width and height set by positioning (-1: not)
	meets  uint8       // floats before it that go where it does (metLeft, metRight), its margins and its parents' meeting
	lead   float32     // how much of where it is is its top margin, met with those above
	beside *float32    // the width it has beside floats, its margins in it, in place of its containing block's
	// fullAt is the width, containing block and height a flex or grid
	// item was last laid out at in full while measuring it (nil if not,
	// or it has been since).
	fullAt *[4]float32
	// above is the margins above a block that's a block's child, before
	// the leading of the line before it, and below what its own last line
	// has under its text: room for emphasis marks.
	above, before, below float32
	marksUp              bool // some have used the room above it (its, or its first line's further in)
	// given is what the block it's in asks to be trimmed of its lines, and
	// trims that with what it asks itself (text-box-trim).
	given, trims uint8
	initial      *initial // it's a first letter with initial-letter
	// sizing: a table's cell, laid out to see how tall it is, that'll have a
	// height percentages are of: what scrolls in it takes nothing by then.
	sizing bool
	// indefH says a forced height isn't definite: percentages in the box
	// aren't of it (a flex item not stretched, say).
	indefH bool
	// passes says it passed on the height it's in to its percentage heights
	// (quirks mode's): nothing else in it is to go by that height.
	passes bool
	relIn  [2]float32 // (relatively positioned) what its insets' percentages are of
	// inInline are the inline elements a block was split out of.
	inInline []*dom.Node
	// tg is a table's grid; coll a cell's collapsed borders.
	tg   *tgrid
	coll *cellSides
	// maths is what a formula's part draws, and stretch how far an
	// operator in one is to (math.go).
	maths   *mathMade
	stretch mathStretch
	// sig is the box's signature (Memo), as the tree is laid out.
	sig uint64

	// Kept from layout to layout (keep.go): what it was made of, what it
	// was laid out as, and that it's been normalized.
	made   *origin
	kept   *kept
	normal bool
	// Kept till it, or something in it, moves or is restyled (unseen):
	// how far it paints (extentOf), how far its content reaches (far),
	// whether there are layers in it (hasLayers). Where they are is from its
	// own corner: they're good when it's moved with all that's in it.
	ink          inkBox
	inked, farOK bool
	reach        extents
	layers       uint8
	kidsAt       *kidSpans // (the same: nearKids)
	// offs is where an absolutely positioned box was, from its parent and
	// from what it's placed in, when they were last forgotten for it.
	offs [4]float32
	on   []*Line // an inline layer's lines (onLines)
	// view is the part of what's in it that may be in view, in painting
	// viewOf (viewIn).
	view   inkBox
	viewOf uint64
	// What's in it, as signed (about): absolutely positioned boxes,
	// negative margins, floats that reach out of it, tables; how many
	// boxes (it included).
	abs, neg, leaks, tabs bool
	firsts                bool    // and a ::first-line, or it has one
	ahead                 bool    // being laid out by a helper (ahead.go)
	aheadW                float32 // how wide what's in it was, as ahead last looked
	count                 int
	// svgRefs: an inline <svg> that refers to elements by id.
	svgRefs bool
}

// Deco is a text decoration a box gives its text.
type Deco struct {
	Underline, Overline, LineThrough bool
	Color                            style.Color
	Style                            string
	Thickness                        float32         // px
	FromFont                         bool            // it's the font's
	OfSize                           bool            // it goes by the font's size
	Inset                            [2]style.Length // how much shorter lines are, at the start and end of all its text
}

// Replaced is what a replaced element shows: an image's natural size (0
// until it's known), or a control's.
type Replaced struct {
	URL         string // an image's, resolved
	Held        bool   // not to be fetched yet (loading=lazy)
	W, H        float32
	Loaded      bool
	DefaultW    float32 // size when there's none (300x150 for video, canvas…)
	DefaultH    float32
	Control     string     // input, textarea, select, button (input types)
	Label       string     // a control's text
	line        *labelLine // it laid out, once painted
	Placeholder bool       // Label is a placeholder
	// Ratio is an aspect ratio without a natural size (an <svg>'s
	// viewBox): it fills the line's width when nothing sizes it.
	Ratio float32
	// NoRatio: its default size says nothing of its shape (an iframe's).
	NoRatio bool
	// Sized: the file it shows says how big it is (shaped).
	Sized bool
	// ByHeight: its height is its own all the same, and any ratio it's given
	// makes its width of that (an iframe sized by what's in it).
	ByHeight bool
	// Said: its attributes say its natural size (an <svg>'s).
	Said bool
	// Shapeless: its picture has come, and has neither a size nor a shape.
	Shapeless bool
	// Failed: the image couldn't be loaded; its alt text is shown
	// instead.
	Failed bool
	// Density is the image's pixels per CSS pixel, as its srcset says
	// (0: 1).
	Density float32
	// Media: an <audio> or <video> (the engine paints its frame and its
	// controls; URL is a video's poster).
	Media bool
	// Pic: a view transition's captured picture.
	Pic *Picture
	// Grad: content's gradient.
	Grad *style.Gradient
	// Symbol: a list marker's shape (symbolOf), Inside its item or not, and
	// Rtl: to the right of it.
	Symbol      string
	Inside, Rtl bool
}

// BlockLevel says whether the box stacks in block flow.
func (b *Box) BlockLevel() bool { return b.Kind == Block }

// InlineLevel says whether the box sits in lines.
func (b *Box) InlineLevel() bool { return b.Kind != Block }

// ContentBox is the content box in document coordinates.
func (b *Box) ContentBox() (x, y, w, h float32) {
	return b.X + b.B[3] + b.P[3], b.Y + b.B[0] + b.P[0],
		b.W - b.B[1] - b.B[3] - b.P[1] - b.P[3], b.H - b.B[0] - b.B[2] - b.P[0] - b.P[2]
}

// Element is the element the box belongs to: its own, or for text and
// anonymous boxes the nearest ancestor's.
func (b *Box) Element() *dom.Node {
	for x := b; x != nil; x = x.Parent {
		if x.Node != nil {
			if x.Node.Type == dom.ElementNode {
				return x.Node
			}
			return x.Node.ParentElement()
		}
	}
	return nil
}

// Images answers what the layout needs of images: their natural sizes
// (a negative width, not ok, for one that couldn't be loaded)
// (ok false until known).
type Images func(url string) (w, h int, ok bool)

// builder makes the box tree.
type builder struct {
	doc      *dom.Document
	valueOf  func(*dom.Node) (string, bool) // BuildWith's
	pics     map[*dom.Node]*Picture         // (BuildPseudo's)
	counters map[string][]counter
	quotes   int  // open-quote depth
	shut     bool // it's in what content-visibility: hidden skips
	scope    int  // the depth of the innermost element with style containment
	resolve  func(string) string
	depth    int
	env      css.Env         // (for <img>s' srcset)
	keep     *Memo           // the boxes kept (Lay), or nil
	l        *Layout         // (Lay's)
	pictures []shownImage    // the images in the boxes made for the element being made
	svgRefs  bool            // the last inline <svg> refers to elements
	letter   *style.Computed // whose ::first-letter's still to come
	line     *style.Computed // whose ::first-line's still to come
	lineIn   *Box            // the block container it's come to
	lone     *Box            // a first letter of only punctuation, with no text after it yet
	loneText *Box            // (what it was made of)
	group    *markers        // whose ::scroll-marker-group markers go in
	marks    int             // the elements with ::scroll-markers come to
	holders  [2]*markers     // group, for what's absolutely positioned and what's fixed
}

type counter struct {
	v     int
	depth int
}

// Build makes the box tree of a styled document: the root element's box,
// or nil if it has none. resolve makes an image's src absolute.
func Build(doc *dom.Document, resolve func(string) string) *Box {
	return BuildIn(doc, resolve, css.Env{})
}

// BuildIn is Build for a viewport and device as env says, which images'
// srcsets choose from.
func BuildIn(doc *dom.Document, resolve func(string) string, env css.Env) *Box {
	return BuildWith(doc, resolve, env, nil)
}

// BuildWith is BuildIn with the form controls' values: value is what a
// control shows now, if that's not what its markup says (nil: none do).
// Only those sized by what's in them (field-sizing: content) are asked.
func BuildWith(doc *dom.Document, resolve func(string) string, env css.Env, value func(*dom.Node) (string, bool)) *Box {
	return buildFor(nil, doc, resolve, env, value)
}

// buildFor is BuildWith for l to lay out, which knows the images' sizes
// (nil: nobody does).
func buildFor(l *Layout, doc *dom.Document, resolve func(string) string, env css.Env, value func(*dom.Node) (string, bool)) *Box {
	root := doc.DocumentElement()
	if root == nil {
		return nil
	}
	if resolve == nil {
		resolve = func(s string) string { return s }
	}
	b := &builder{doc: doc, counters: map[string][]counter{}, resolve: resolve, env: env, valueOf: value, l: l}
	return b.root(root)
}

// element makes the boxes an element generates (none, one, or for
// display: contents its children's).
func (b *builder) element(n *dom.Node, deco []Deco) []*Box {
	c := style.Of(n)
	if c == nil || c.Display.Kind == style.DisplayNone {
		return nil
	}
	if b.letter != nil || b.line != nil {
		if c.OutOfFlow() || c.Float != "none" { // (they aren't in these)
			letter, line := b.letter, b.line
			b.letter, b.line = nil, nil
			defer func() { b.letter, b.line = letter, line }()
		} else if !lettersIn(n, c.Style) {
			if b.letter = nil; c.Display.InlineLevel() {
				b.begin()
			}
			b.line = nil
		}
	}
	if b.keep == nil {
		return b.make(n, c, deco)
	}
	if o := b.kept(n, c, deco); o != nil {
		return []*Box{o}
	}
	in, lettered, marks := b.counts(), b.letter != nil || b.line != nil, b.marks
	shown := b.pictures
	b.pictures = nil
	out := b.make(n, c, deco)
	b.note(n, c, deco, in, lettered, b.marks-marks, out)
	if n.Box != nil {
		b.pictures = shown
	} else { // (it's made again when what it's in is)
		b.pictures = append(shown, b.pictures...)
	}
	return out
}

// make is element, made afresh.
func (b *builder) make(n *dom.Node, c *style.Computed, deco []Deco) []*Box {
	if !style.CarouselSaid.Load() {
		return b.makes(n, c, deco)
	}
	// (What's placed in something further out than a scroll container isn't
	// scrolled by it, so its marker's not in its group.)
	was, holders := b.group, b.holders
	switch c.Style.Position {
	case "absolute":
		b.group = holders[0]
	case "fixed":
		b.group = holders[1]
	}
	defer func() { b.group, b.holders = was, holders }()
	if c.Extras == nil {
		return b.makes(n, c, deco)
	}
	return b.carousel(n, c, deco)
}

func (b *builder) makes(n *dom.Node, c *style.Computed, deco []Deco) []*Box {
	s := c.Style
	if c.Display.Kind == style.DisplayContents {
		// (No box: its counter properties do nothing, and what's in it
		// counts as if it weren't there.)
		var out []*Box
		if c.Before != nil {
			out = append(out, b.generated(n, c.Before, "before", deco)...)
		}
		out = append(out, b.children(n, deco)...)
		if c.After != nil {
			out = append(out, b.generated(n, c.After, "after", deco)...)
		}
		return out
	}

	if b.shut && n.State&dom.InTop != 0 {
		return nil // (nothing skipped gets out by the top layer)
	}
	if n.Is(atom.Embed) && !n.HasAttr("src") && !n.HasAttr("type") {
		return nil
	}

	b.depth++
	defer func() { b.depth-- }()
	b.countersFor(n, s)
	defer b.leave()
	if c.Extras != nil && c.Extras.Mark != nil {
		b.mark(n, c.Extras.Mark)
	}
	if c.Extras != nil && c.Extras.Group != nil && !toViewport(n, s) {
		b.group = &markers{} // (its own marker's in the one it's in)
	}
	if c.Extras != nil && c.Extras.Cols != nil {
		b.columnMarks(n, c.Extras)
	}
	if s.Positioned() || n.Parent != nil && n.Parent.Type == dom.DocumentNode {
		b.holders[0] = b.group
	}
	if holding(s) > 0 {
		b.holders = [2]*markers{b.group, b.group}
	}
	if s.HoldsCounters() {
		scope, quotes := b.scope, b.quotes
		b.scope = b.depth
		defer func() { b.scope, b.quotes = scope, quotes }()
	}
	if n.Is(atom.Fieldset) {
		s = notTable(s)
	}
	if isFrameset(n) || isFrame(n) {
		s = framesetStyle(s)
	}
	if n.Is(atom.Input) && dom.IsPushButton(n) {
		s = labelled(s)
	}
	b.wants(s)
	box := &Box{Node: n, Style: s}
	rep := b.replaced(n, s)
	if rep != nil && (n.Is(atom.Img) || n.Is(atom.Input) && rep.Control == "") {
		if box := b.broken(n, s, rep, deco); box != nil {
			return []*Box{box}
		}
	}
	switch {
	case rep != nil:
		box.Replaced = rep
		if s.Display.InlineLevel() {
			box.Kind = Atomic
		} else {
			box.Kind = Block
		}
	case n.Is(atom.Br):
		box.Kind = Break
		return []*Box{box}
	case n.Is(atom.Wbr) && n.Namespace == "": // (whatever its display)
		return []*Box{{Kind: Text, Anonymous: true, Style: s, Text: "\u200b", wbr: true}}
	case n.Is(atom.Input) && s.Display.InlineLevel():
		// A checkbox or radio the page draws (appearance: none) is a box
		// of its own, sized as the page says, with its ::before and
		// ::after: an inline-block, as a control is.
		box.Kind = Atomic
	case inFieldset(n, s):
		box.Kind = Block
	case (s.Display.Kind == style.DisplayInline || s.Display.Kind == style.DisplayRuby) && !n.Is(atom.Fieldset): // (that's an inline-block, whatever it says)
		box.Kind = Inline
	case s.Display.Kind == style.DisplayRubyText:
		box.Kind, box.note = Atomic, true
	case s.Display.InlineLevel():
		box.Kind = Atomic
	default:
		box.Kind = Block
	}
	// Decorations reach in-flow inline content, not atomic inlines or
	// what's out of flow.
	if box.Kind == Atomic && undecorated(n, s) || s.OutOfFlow() || s.Float != "none" {
		deco = nil
	}
	if !s.TextDecoration.None() {
		deco = append(deco[:len(deco):len(deco)], decoOf(s, s.Font.Size))
	}
	if rep != nil {
		if n.Namespace == "svg" && n.Tag == "svg" {
			box.svgRefs = b.svgRefs
			box.Children = b.foreignObjects(n, box)
		}
		return []*Box{box}
	}
	if isGauge(n) { // (what's in it is for browsers without them)
		if !drawnGauge(box) {
			box.Children = b.gauge(n, c)
			for _, k := range box.Children {
				k.Parent = box
			}
		}
		return []*Box{box}
	}
	if s.ContentVisibility == "hidden" && box.Kind != Inline && !b.shut {
		b.shut = true
		defer func() { b.shut = false }()
	}
	if c.Letter != nil {
		b.letter = c
	}
	if c.Line != nil {
		b.line = c
	}
	if box.Kind != Inline {
		// (what's after a block without any text isn't its first letter)
		was := b.lineIn
		b.lineIn = box
		defer func() {
			b.letter, b.line, b.lineIn = nil, nil, was
			b.unletter()
		}()
	}
	var kids []*Box
	if c.Marker != nil && !c.Marker.ContentNone && !n.Is(atom.Fieldset) && (s.ListStyleType != "none" || s.ListStyleImage != nil || c.Marker.Content != nil) {
		if m := b.marker(n, s, c.Marker); m != nil {
			if s.ListStylePosition == "inside" || box.Kind != Block {
				kids = append(kids, m)
			} else {
				box.Marker = m
				m.Parent = box
			}
		}
	}
	if c.Check != nil {
		kids = append(kids, b.generated(n, c.Check, "checkmark", deco)...)
	}
	if c.Before != nil {
		kids = append(kids, b.generated(n, c.Before, "before", deco)...)
	}
	kids = append(kids, b.children(n, deco)...)
	if c.After != nil {
		kids = append(kids, b.generated(n, c.After, "after", deco)...)
	}
	if c.Icon != nil {
		kids = append(kids, b.generated(n, c.Icon, "picker-icon", deco)...)
	}
	if n.Namespace == "math" {
		switch {
		case n.Tag == "mtd" && s.Display.Kind == style.DisplayTableCell:
			// (what's in a cell is a row of its own)
			row := &Box{Kind: Block, Style: style.Anonymous(s, style.DisplayBlock), Anonymous: true}
			row.Style.Display.Math = true
			row.Children = mathOnly(kids)
			for _, k := range row.Children {
				k.Parent = row
			}
			kids = []*Box{row}
		case s.Display.Math && n.Tag == "mspace":
			kids = nil
		case s.Display.Math && !mathToken[n.Tag]:
			kids = mathOnly(kids)
		}
	}
	box.Children = kids
	for _, k := range kids {
		k.Parent = box
	}
	if n.Is(atom.Fieldset) {
		setLegend(box)
	}
	return []*Box{box}
}

// labelled is <input> button's style s as it's laid out: its label is in
// a block in it, whatever its display.
func labelled(s *style.Style) *style.Style {
	switch s.Display.Kind {
	case style.DisplayFlex, style.DisplayGrid:
		c := *s
		c.Display = style.Display{Kind: style.DisplayBlock}
		return &c
	case style.DisplayInlineFlex, style.DisplayInlineGrid:
		c := *s
		c.Display = style.Display{Kind: style.DisplayInlineBlock}
		return &c
	}
	return s
}

// children makes the boxes of n's child nodes.
func (b *builder) children(n *dom.Node, deco []Deco) []*Box {
	var out []*Box
	ps := style.Of(n)
	if p := dom.Picker(n); p != nil && ps != nil {
		// A select the page draws, with no button of the page's: its
		// option's text.
		if dom.SelectButton(n) == nil {
			if o := dom.SelectedOption(n); o != nil {
				out = append(out, &Box{Kind: Text, Anonymous: true, Style: ps.Style, Text: optionLabel(o), Deco: deco})
			}
		}
	}
	if p := dom.Inner(n); p != nil {
		p.Dirty |= n.Dirty & dom.BoxDirty // (marks go by the tree)
	}
	if n.Is(atom.Input) && ps != nil && dom.IsPushButton(n) {
		l := dom.ButtonLabel(n)
		if l == "" {
			l = "\u200b" // (it has its line all the same)
		}
		return b.text(n, &Box{Kind: Text, Anonymous: true, Style: ps.Style, Text: l, Deco: deco})
	}
	if n.Is(atom.Optgroup) && ps != nil && n.HasAttr("label") {
		if l := b.groupLabel(n, ps.Style, deco); l != nil {
			out = append(out, l)
		}
	}
	// By the flat tree: a shadow host's shadow tree, slots' assignees.
	dom.FlatChildren(n, func(ch *dom.Node) {
		switch ch.Type {
		case dom.TextNode:
			if ch.Data == "" || ps == nil {
				return
			}
			// (MathML renders no white space between its elements: only
			// a token element's text)
			if n.Namespace == "math" && !mathToken[n.Tag] && strings.TrimSpace(ch.Data) == "" {
				return
			}
			out = append(out, b.unboxed(n, ps, b.text(n, &Box{Kind: Text, Node: ch, Style: ps.Style, Text: ch.Data, Deco: deco}))...)
		case dom.ElementNode:
			// (a part of a drawing outside one isn't shown)
			if n.Namespace == "" && ch.Namespace == "svg" && ch.Tag != "svg" {
				return
			}
			if n.Namespace == "svg" && n.Tag != "foreignObject" {
				return // SVG content is painted as the <svg>'s picture
			}
			out = append(out, b.element(ch, deco)...)
		}
	})
	if dom.IsDetails(n) && ps != nil && dom.Summary(n) == nil {
		// (a summary of the browser's own)
		mark := "▾ "
		if !n.HasAttr("open") {
			mark = "▸ "
		}
		sum := &Box{Kind: Block, Anonymous: true, Style: style.Anonymous(ps.Style, style.DisplayBlock)}
		sum.Children = []*Box{{Kind: Text, Anonymous: true, Style: ps.Style, Text: mark + "Details", Deco: deco, Parent: sum}}
		out = append([]*Box{sum}, out...)
	}
	return out
}

// unboxed is text of n's, in an inline box of its own if n has none
// (display: contents) and its text isn't sized as that round it is: the
// line's to be as tall as it says.
func (b *builder) unboxed(n *dom.Node, c *style.Computed, text []*Box) []*Box {
	if c.Display.Kind != style.DisplayContents || len(text) == 0 || collapsible(text) {
		return text
	}
	up := c
	for p := n; up != nil && up.Display.Kind == style.DisplayContents; up = style.Of(p) {
		if p = dom.FlatParentElement(p); p == nil {
			return text
		}
	}
	if up == nil || reflect.DeepEqual(up.Font, c.Font) && up.LineHeight == c.LineHeight {
		return text
	}
	return []*Box{inlineRound(c.Style, text)}
}

// inlineRound is an inline box of no element's round text styled s.
func inlineRound(s *style.Style, text []*Box) *Box {
	in := &Box{Kind: Inline, Anonymous: true, Pseudo: "contents", Style: style.Anonymous(s, style.DisplayInline), Children: text}
	for _, t := range text {
		t.Parent = in
	}
	return in
}

// OptionHidden says whether option o isn't displayed, or what it's in
// isn't: it's not in its select's list.
func OptionHidden(o *dom.Node) bool {
	for p := o; p != nil && !p.Is(atom.Select); p = p.Parent {
		if c := style.Of(p); c != nil && c.Display.Kind == style.DisplayNone {
			return true
		}
	}
	return false
}

// groupedMark begins the label of an option in an <optgroup>, among
// Replaced.Label's.
const groupedMark = "\x01"

// optionLabel is what option o shows as in a drop-down.
func optionLabel(o *dom.Node) string {
	if l := o.Attr("label"); l != "" {
		return l
	}
	return strings.Join(strings.Fields(o.TextContent()), " ")
}

// groupLabel is the box of optgroup n's label, as a <legend>'s in it
// would be: nil if it has one, or isn't in a select the page draws.
func (b *builder) groupLabel(n *dom.Node, s *style.Style, deco []Deco) *Box {
	var sel *dom.Node
	for p := n.Parent; p != nil && sel == nil; p = p.Parent {
		if p.Is(atom.Select) {
			sel = p
		}
	}
	if sel == nil || sel.State&dom.BasePicker == 0 {
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Is(atom.Legend) {
			return nil
		}
	}
	ls := style.Anonymous(s, style.DisplayBlock)
	pad := style.Px(s.Font.Size / 2)
	ls.Padding[1], ls.Padding[3] = pad, pad
	l := &Box{Kind: Block, Anonymous: true, Style: ls}
	l.Children = []*Box{{Kind: Text, Anonymous: true, Style: ls, Text: n.Attr("label"), Deco: deco, Parent: l}}
	return l
}

// generated makes a ::before or ::after box (or a ::checkmark's…).
func (b *builder) generated(n *dom.Node, s *style.Style, pseudo string, deco []Deco) []*Box {
	b.depth++
	b.countersFor(nil, s)
	alt := b.content(n, s, s.AltItems)
	kids := b.contents(n, s, s.Content)
	b.leave()
	b.depth--
	if s.Display.Kind == style.DisplayContents {
		var out []*Box
		for _, k := range kids {
			if k.Kind != Text {
				out = append(out, k)
				continue
			}
			k.Deco = deco
			if t := b.text(n, k); len(t) > 0 {
				out = append(out, inlineRound(s, t))
			}
		}
		return out
	}
	b.wants(s)
	box := &Box{Node: nil, Style: s, Pseudo: pseudo, Alt: alt, Anonymous: true}
	switch {
	case s.Display.Kind == style.DisplayInline || s.Display.Kind == style.DisplayRuby || s.Display.Kind == style.DisplayRubyText:
		box.Kind = Inline
	case s.Display.InlineLevel():
		box.Kind = Atomic
	default:
		box.Kind = Block
	}
	if !s.TextDecoration.None() {
		deco = append(deco[:len(deco):len(deco)], decoOf(s, s.Font.Size))
	}
	box.Node = n // hit testing finds the element
	if len(kids) > 0 {
		if s.OutOfFlow() || s.Float != "none" || box.Kind == Atomic {
			letter, line := b.letter, b.line
			b.letter, b.line = nil, nil
			defer func() { b.letter, b.line = letter, line }()
		}
		for _, k := range kids {
			if k.Kind == Text {
				k.Deco = deco
				box.Children = append(box.Children, b.text(n, k)...)
				continue
			}
			b.letter = nil // (it comes before any)
			box.Children = append(box.Children, k)
		}
		for _, k := range box.Children {
			k.Parent = box
		}
	}
	if box.Kind != Inline && !s.OutOfFlow() && s.Float == "none" {
		b.letter = nil
	}
	return []*Box{box}
}

// content is generated content's text, in a box of n's styled s.
func (b *builder) content(n *dom.Node, s *style.Style, items []style.ContentItem) string {
	var sb strings.Builder
	for _, it := range items {
		switch it.Kind {
		case "text":
			sb.WriteString(it.Text)
		case "counter":
			sb.WriteString(it.Counter.For(s).Text(b.value(it.Name)))
		case "counters":
			vs := b.counters[it.Name]
			if len(vs) == 0 {
				sb.WriteString(it.Counter.For(s).Text(0))
			}
			for i, v := range vs {
				if i > 0 {
					sb.WriteString(it.Text)
				}
				sb.WriteString(it.Counter.For(s).Text(v.v))
			}
		case "open-quote":
			sb.WriteString(quote(n, s, b.quotes, true))
			b.quotes++
		case "close-quote":
			if b.quotes > 0 { // (one that closes nothing isn't there)
				b.quotes--
				sb.WriteString(quote(n, s, b.quotes, false))
			}
		case "no-open-quote":
			b.quotes++
		case "no-close-quote":
			if b.quotes > 0 {
				b.quotes--
			}
		}
	}
	return sb.String()
}

// marker makes a list item's marker box.
func (b *builder) marker(n *dom.Node, s, ms *style.Style) *Box {
	var txt string
	var kids []*Box
	if ms.Content != nil {
		kids = b.contents(n, ms, ms.Content)
	} else if p := b.markerImage(s, ms); p != nil {
		kids = []*Box{p}
	} else if shape := symbolOf(s); shape != "" {
		kids = []*Box{b.symbol(shape, s, ms)}
	} else {
		switch t := s.ListStyleType; {
		case s.ListStyleString:
			txt = t
		case s.ListStyle != nil:
			txt = s.ListStyle.For(s).Marker(b.value("list-item"))
		}
	}
	if txt != "" {
		kids = []*Box{{Kind: Text, Text: txt, Anonymous: true}}
	}
	if len(kids) == 0 {
		return nil
	}
	ms = markerStyle(s, ms)
	m := &Box{Kind: Inline, Node: n, Style: ms, Pseudo: "marker", Anonymous: true, Children: kids}
	for _, k := range kids {
		if k.Parent = m; k.Kind == Text {
			k.Style = ms
		}
	}
	return m
}

// markerStyle is what the marker of an item styled s is styled, its own
// style being ms.
func markerStyle(s, ms *style.Style) *style.Style {
	if s.Direction == "rtl" { // (on its own, before the item's text)
		c := *ms
		c.UnicodeBidi, ms = "isolate", &c
	}
	return ms
}

// Lazy says whether <img> n's image waits till it's near what shows.
func Lazy(n *dom.Node) bool { return strings.EqualFold(n.Attr("loading"), "lazy") }

// naturalLength is an SVG width or height attribute in px, if it's a
// number or an absolute length, 0 or more.
func naturalLength(v string) (float32, bool) {
	t := css.TrimWS(css.Tokenize(v))
	if len(t) != 1 || t[0].Num < 0 {
		return 0, false
	}
	switch t[0].Kind {
	case css.Number:
		return float32(t[0].Num), true
	case css.Dimension:
		if px, ok := map[string]float64{"px": 1, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "q": 96 / 101.6, "pt": 96. / 72, "pc": 16}[strings.ToLower(t[0].Unit)]; ok {
			return float32(t[0].Num * px), true
		}
	}
	return 0, false
}

// ViewBoxRatio is an SVG viewBox's width over its height (0: it has none).
func ViewBoxRatio(v string) float32 {
	f := strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' })
	if len(f) != 4 {
		return 0
	}
	w, err1 := strconv.ParseFloat(f[2], 32)
	h, err2 := strconv.ParseFloat(f[3], 32)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0
	}
	return float32(w / h)
}

// shaped gives r the natural size of an SVG file: its width and height, and
// its view box's ratio (0: none).
func (r *Replaced) shaped(w, h, ratio float32) {
	if w > 0 && h > 0 {
		ratio = w / h
	}
	r.NoRatio = ratio <= 0
	switch {
	case w < 0 && h < 0:
		r.Ratio = max(0, ratio) // (as wide as there's room for)
		return
	case ratio > 0 && h <= 0 && w >= 0:
		h = w / ratio // (one that says 0 too, as Chrome has it; not a width)
	case ratio > 0 && w < 0:
		w = h * ratio
	}
	r.Sized = true
	if w >= 0 {
		r.DefaultW = w
	}
	if h >= 0 {
		r.DefaultH = h
	}
}

// FrameSizing is which of an <iframe>'s sizes are what's in it's, by its
// frame-sizing: 0 for its width, 1 for its height, -1 for neither.
func FrameSizing(s *style.Style) int {
	way := 0
	switch s.SaidValue("frame-sizing") {
	case "content-width":
		return 0
	case "content-height":
		return 1
	case "content-inline-size":
	case "content-block-size":
		way = 1
	default:
		return -1
	}
	if turn(s.WritingMode) != 0 {
		way = 1 - way
	}
	return way
}

// replaced is what a replaced element shows, or nil if n isn't one.
func (b *builder) replaced(n *dom.Node, s *style.Style) *Replaced {
	if n.Pseudo != nil {
		if p := b.pics[n]; p != nil {
			return &Replaced{Pic: p, DefaultW: p.W, DefaultH: p.H}
		}
		return nil
	}
	if im := contentImage(s); im != nil && n.Namespace == "" {
		return b.showing(s, im)
	}
	if n.Namespace == "svg" && n.Tag == "svg" {
		r := &Replaced{DefaultW: 300, DefaultH: 150}
		r.URL, b.svgRefs = inlineSVG(n, s)
		// The viewBox gives it an aspect ratio, if not a size.
		r.Ratio = ViewBoxRatio(n.Attr("viewBox"))
		r.NoRatio = r.Ratio == 0
		// Its attributes are its natural size, where the page's style has
		// it go by that.
		w, wok := naturalLength(n.Attr("width"))
		h, hok := naturalLength(n.Attr("height"))
		r.Said = wok || hok
		switch {
		case wok && hok && (w == 0 || h == 0) && r.Ratio > 0: // (too thin to have a ratio of their own: the view box's)
			r.DefaultW, r.DefaultH = w, w/r.Ratio
			r.Ratio, r.NoRatio = 0, w == 0
		case wok && hok:
			r.DefaultW, r.DefaultH = w, h
			r.Ratio, r.NoRatio = 0, w == 0 || h == 0
		case wok && r.Ratio > 0:
			r.DefaultW, r.DefaultH, r.Ratio = w, w/r.Ratio, 0
		case hok && r.Ratio > 0:
			r.DefaultW, r.DefaultH, r.Ratio = h*r.Ratio, h, 0
		case wok:
			r.DefaultW = w
		case hok:
			r.DefaultH = h
		}
		return r
	}
	if n.Namespace != "" {
		return nil
	}
	switch n.Atom {
	case atom.Img:
		src, density := ImageSource(n, b.env)
		r := &Replaced{}
		if src != "" {
			r.URL = b.resolve(src)
			if d := b.doc; d != nil && d.ImageWidth != nil {
				d.ImageWidth(r.URL, SourceWidth(n, b.env))
			}
			if s.ImageOrientation == "none" {
				r.URL = AsIs + r.URL
			}
			if density != 1 {
				r.Density = float32(density)
			}
			if d := b.doc; d != nil && d.HoldLazy && !n.Near && Lazy(n) {
				if r.Held = n.Shown == nil; d.Held == nil {
					d.Held = map[*dom.Node]bool{}
				}
				d.Held[n] = true
			}
		}
		return r
	case atom.Video:
		// Its frames, once it has one; until then its poster, if it has
		// one, is what's shown, and sizes it.
		r := &Replaced{DefaultW: 300, DefaultH: 150, Media: true, NoRatio: true}
		if p := strings.TrimSpace(n.Attr("poster")); p != "" {
			r.URL = b.resolve(p)
		}
		return r
	case atom.Audio:
		// (Shown only with controls: the style sheet hides it otherwise.)
		return &Replaced{DefaultW: 300, DefaultH: 54, Media: true}
	case atom.Canvas:
		// Its bitmap, as big as its attributes say, is its natural size.
		w, h := CanvasSize(n)
		return &Replaced{URL: CanvasURL(n), DefaultW: float32(w), DefaultH: float32(h)}
	case atom.Object, atom.Embed:
		switch n.Embeds() {
		case dom.EmbedsNone:
			if n.Atom == atom.Object {
				return nil // its content, as any element's
			}
			return &Replaced{NoRatio: true} // (no size, unless it's given one)
		case dom.EmbedsImage:
			return &Replaced{URL: b.resolve(n.EmbedURL())}
		}
		fallthrough
	case atom.Iframe, atom.Frame:
		r := &Replaced{DefaultW: 300, DefaultH: 150, NoRatio: true}
		if b.doc != nil && n.Embeds() != dom.EmbedsNone {
			if f, ok := b.doc.Shapes[n]; ok {
				r.shaped(f[0], f[1], f[2])
			}
		}
		if way := FrameSizing(s); way >= 0 && b.doc != nil {
			if f, ok := b.doc.Naturals[n]; ok && way == 0 {
				r.DefaultW = f[0]
			} else if ok {
				r.DefaultH, r.ByHeight = f[1], true
			}
		}
		return r
	case atom.Input:
		t := strings.ToLower(n.Attr("type"))
		switch t {
		case "hidden":
			return nil
		case "checkbox", "radio":
			if s.Appearance == "none" {
				return nil // the page draws it
			}
			return &Replaced{Control: t, DefaultW: 13, DefaultH: 13}
		case "submit", "button", "reset":
			return nil // (as a <button> with its label in it)
		case "image":
			if n.Shown != nil {
				return &Replaced{URL: n.Shown.URL}
			}
			return &Replaced{URL: b.resolve(n.Attr("src"))}
		case "range":
			return &Replaced{Control: t, DefaultW: 129, DefaultH: 16}
		case "color":
			return &Replaced{Control: t, DefaultW: 6, DefaultH: 10} // (the least its swatch takes: the style sheet sizes it)
		}
		r := &Replaced{Control: "input", Label: n.Attr("value")}
		if v, ok := b.shown(n, s); ok {
			r.Label = v
		}
		if r.Label == "" && n.Attr("placeholder") != "" {
			r.Label, r.Placeholder = n.Attr("placeholder"), true
		}
		if t == "password" {
			r.Label = strings.Repeat("•", utf8.RuneCountInString(r.Label))
		}
		return r
	case atom.Textarea:
		r := &Replaced{Control: "textarea", Label: n.TextContent()}
		if v, ok := b.shown(n, s); ok {
			r.Label = v
		}
		if r.Label == "" && n.Attr("placeholder") != "" {
			r.Label, r.Placeholder = n.Attr("placeholder"), true
		}
		return r
	case atom.Select:
		if s.Appearance == "base-select" {
			return nil // the page draws it
		}
		r := &Replaced{Control: "select"}
		var labels []string
		seen, longest, sel := map[string]bool{}, 0, ""
		cur := dom.SelectedOption(n)
		rows := ListRows(n)
		for _, o := range dom.Options(n) {
			if rows > 1 && OptionHidden(o) {
				continue // (a drop-down is as wide as they'd be)
			}
			t := optionLabel(o)
			if o == cur {
				sel = t
			}
			if !seen[t] {
				seen[t] = true
				if o.Parent != nil && o.Parent.Is(atom.Optgroup) {
					t = groupedMark + t
				}
				labels = append(labels, t)
				longest = max(longest, utf8.RuneCountInString(t))
			}
		}
		// The widest sizes it: one of the longer ones.
		labels = slices.DeleteFunc(labels, func(t string) bool { return utf8.RuneCountInString(t)*2 < longest })
		r.Label = sel + "\x00" + strings.Join(labels, "\x00")
		return r
	}
	return nil
}

// shown is what a control sized by its contents shows now, if that's not
// what its markup says.
func (b *builder) shown(n *dom.Node, s *style.Style) (string, bool) {
	if b.valueOf == nil || !fieldSized(s) {
		return "", false
	}
	return b.valueOf(n)
}

// ------------------------------------------------------------ counters --

// countersFor applies an element's counter-reset, counter-increment and
// counter-set (and a list item's implicit increment).
func (b *builder) countersFor(n *dom.Node, s *style.Style) {
	down := n.Is(atom.Ol) && n.HasAttr("reversed")
	for _, c := range s.CounterReset {
		if down && c.Name == "list-item" {
			if v, ok := style.HTMLInteger(n.Attr("start")); ok {
				c.Value = v + 1
			} else {
				c.Value = listItems(n) + 1
			}
		}
		st := b.counters[c.Name]
		if len(st) > 0 && st[len(st)-1].depth == b.depth {
			st[len(st)-1].v = c.Value
		} else {
			b.counters[c.Name] = append(st, counter{c.Value, b.depth})
		}
	}
	incList := s.Display.Kind == style.DisplayListItem || s.Display.ListItem
	for _, c := range s.CounterIncrement {
		if c.Name == "list-item" {
			incList = false
		}
		b.add(c.Name, c.Value)
	}
	if incList {
		if listOf(n).Is(atom.Ol) && listOf(n).HasAttr("reversed") {
			b.add("list-item", -1)
		} else {
			b.add("list-item", 1)
		}
	}
	setList := false // (which goes over a value attribute)
	for _, c := range s.CounterSet {
		b.set(c.Name, c.Value)
		setList = setList || c.Name == "list-item"
	}
	if n.Is(atom.Li) && !setList {
		if v, ok := style.HTMLInteger(n.Attr("value")); ok {
			b.set("list-item", v)
		}
	}
}

// listOf is the list n is an item of, or nil.
func listOf(n *dom.Node) *dom.Node {
	if n == nil {
		return nil
	}
	for p := dom.FlatParent(n); p != nil; p = dom.FlatParent(p) {
		if isList(p) {
			return p
		}
		if s := style.Of(p); s != nil && s.HoldsCounters() {
			return nil // (its items are counted apart)
		}
	}
	return nil
}

func isList(n *dom.Node) bool { return n.Is(atom.Ol) || n.Is(atom.Ul) || n.Is(atom.Menu) }

// listItems is how many items list n has, those of lists in it aside.
func listItems(n *dom.Node) (items int) {
	dom.FlatChildren(n, func(c *dom.Node) {
		s := style.Of(c)
		if s == nil || s.Display.Kind == style.DisplayNone {
			return
		}
		if s.Display.Kind == style.DisplayListItem || s.Display.ListItem {
			items++
		}
		if !isList(c) && !s.HoldsCounters() {
			items += listItems(c)
		}
	})
	return items
}

// own are the counters called name, the last one of them for changing: a
// new one if there's none, or it's of what's outside the innermost element
// with style containment.
func (b *builder) own(name string) []counter {
	st := b.counters[name]
	switch {
	case b.scope > 0 && (len(st) == 0 || st[len(st)-1].depth <= b.scope):
		return append(st, counter{0, b.depth})
	case len(st) == 0:
		return append(st, counter{0, b.depth})
	}
	return st
}

func (b *builder) add(name string, d int) {
	st := b.own(name)
	if v := st[len(st)-1].v + d; v >= math.MinInt32 && v <= math.MaxInt32 { // (else it stays)
		st[len(st)-1].v = v
	}
	b.counters[name] = st
}

func (b *builder) set(name string, v int) {
	st := b.own(name)
	st[len(st)-1].v = v
	b.counters[name] = st
}

func (b *builder) value(name string) int {
	st := b.counters[name]
	if len(st) == 0 {
		return 0
	}
	return st[len(st)-1].v
}

// leave ends the scope of counters made inside the element being left:
// those made by its children.
func (b *builder) leave() {
	for name, st := range b.counters {
		i := len(st)
		for i > 0 && st[i-1].depth > b.depth {
			i--
		}
		b.counters[name] = st[:i]
	}
}

// ---------------------------------------------------- normalizing --

// normalize fixes the tree up as CSS requires: an inline box holding
// blocks is split around them, and a block container holding both
// block-level and inline-level boxes wraps runs of the inline ones in
// anonymous blocks.
func normalize(b *Box) {
	if b.normal {
		return // (kept: it was)
	}
	b.normal = true
	if b.Replaced != nil {
		for _, c := range b.Children {
			normalize(c) // (an <svg>'s foreignObjects)
		}
		return
	}
	if b.Kind == Text || b.Kind == Break {
		return
	}
	tableFixup(b)
	for _, c := range b.Children {
		normalize(c)
	}
	if b.Kind == Inline {
		return // split by its block container
	}
	var flat []*Box
	blocks := false
	for _, c := range b.Children {
		for _, p := range split(c) {
			flat = append(flat, p)
			if p.Kind == Block && !outOfFlow(p) {
				blocks = true
			}
		}
	}
	// A flex or grid container's text runs are items: anonymous blocks.
	if !blocks && !(b.Style != nil && (isFlex(b) || isGrid(b))) {
		b.Children = flat
		for _, c := range flat {
			c.Parent = b
		}
		return
	}
	var out, run []*Box
	fg := b.Style != nil && (isFlex(b) || isGrid(b))
	flush := func() {
		var inline []*Box
		for _, c := range run {
			if c.Kind != Block {
				inline = append(inline, c)
			}
		}
		if len(inline) == 0 || fg && onlySpace(inline) || collapsible(inline) && !slices.ContainsFunc(inline, func(c *Box) bool { return c.Kind == Inline }) {
			// Floats and positioned boxes between blocks, with nothing
			// but white space round them, are children of b. (An inline
			// box, empty, still has a place; and there may be such in it.)
			for _, c := range run {
				if c.Kind == Block {
					c.Parent = b
					out = append(out, c)
				}
			}
			run = nil
			return
		}
		if len(run) > 0 {
			a := &Box{Kind: Block, Style: style.Anonymous(b.Style, style.DisplayBlock), Anonymous: true, Parent: b}
			a.Children = run
			a.goesOn = !(isFlex(b) || isGrid(b)) && slices.ContainsFunc(out, func(c *Box) bool { return !outOfFlow(c) })
			a.line, b.line = b.line, nil // (its first line)
			for _, c := range run {
				c.Parent = a
			}
			out = append(out, a)
		}
		run = nil
	}
	for _, c := range flat {
		if fg && b.Style.Display.WebkitBox && c.Kind == Text && collapsible([]*Box{c}) {
			continue // (white space between an old box's inline children is nothing)
		}
		if c.Kind == Block && (!outOfFlow(c) || fg && isAbs(c)) {
			// (A flex or grid container's absolutely positioned
			// children are its own, placed as if its only item, not in
			// a text run's anonymous item.)
			flush()
			c.Parent = b
			out = append(out, c)
		} else {
			run = append(run, c)
		}
	}
	flush()
	b.Children = out
}

// onlySpace says whether bs are text with nothing but white space in it: no
// item of a flex or grid container, even where it would be kept.
func onlySpace(bs []*Box) bool {
	for _, b := range bs {
		if b.Kind != Text || strings.ContainsFunc(b.Text, func(r rune) bool { return !isSpace(r) }) {
			return false
		}
	}
	return true
}

func outOfFlow(b *Box) bool {
	return b.Style != nil && (b.Style.OutOfFlow() || isFloat(b)) && (b.Node != nil || b.Replaced != nil && b.Replaced.Symbol == brokenIcon)
}

// split flattens an inline box that holds block-level boxes into pieces
// of it with the blocks between them.
func split(b *Box) []*Box {
	if b.Kind != Inline || !holdsBlock(b) {
		return []*Box{b}
	}
	var out []*Box
	piece := func() *Box {
		p := *b
		p.Children = nil
		p.NoStart = true
		return &p
	}
	cur := piece()
	cur.NoStart = b.NoStart
	for _, c := range b.Children {
		for _, p := range split(c) {
			if p.Kind == Block && !outOfFlow(p) {
				if b.Node != nil && b.Pseudo == "" {
					p.inInline = append(p.inInline, b.Node)
				}
				p.inPieces = append(p.inPieces, cur)
				cur.NoEnd = true
				out = append(out, cur, p)
				cur = piece()
			} else {
				p.Parent = cur
				cur.Children = append(cur.Children, p)
			}
		}
	}
	cur.NoEnd = b.NoEnd
	return append(out, cur)
}

func holdsBlock(b *Box) bool {
	for _, c := range b.Children {
		if c.Kind == Block && !outOfFlow(c) || c.Kind == Inline && holdsBlock(c) {
			return true
		}
	}
	return false
}

// collapsible says whether inline boxes hold nothing but white space
// that collapses away (so need no anonymous block).
func collapsible(bs []*Box) bool {
	for _, c := range bs {
		switch c.Kind {
		case Text:
			if c.Style.PreservesSpaces() || c.Style.PreservesBreaks() && strings.ContainsAny(c.Text, "\n\r") {
				return false
			}
			if strings.TrimFunc(c.Text, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }) != "" {
				return false
			}
		case Inline:
			if !collapsible(c.Children) || hasEdges(c) {
				return false
			}
		case Block:
			// out of flow: placed by its own rules
		default:
			return false
		}
	}
	return true
}

func hasEdges(b *Box) bool {
	s := b.Style
	for _, i := range []int{1, 3} {
		if i == 1 && b.NoEnd || i == 3 && b.NoStart {
			continue
		}
		if s.Border[i].Visible() || s.Padding[i].Resolve(0) != 0 || s.Margin[i].Resolve(0) != 0 {
			return true
		}
	}
	return false
}

// fontStyle is the text system's style for a computed font.
func fontStyle(f style.Font) text.Style { return fontStyleWith(f, nil) }

// alike are the families that stand in for one that isn't there.
var alike = map[string]string{
	"arial": "Helvetica", "helvetica": "Arial",
	"times": "Times New Roman", "times new roman": "Times",
	"courier": "Courier New", "courier new": "Courier",
}

// fontStyleWith is fontStyle, with the page's web fonts (web gives the
// text system's family for a CSS one it has).
func fontStyleWith(f style.Font, web func(style.Font, string) string) text.Style {
	fams := make([]string, 0, len(f.Families))
	for _, n := range f.Families {
		if web != nil {
			if w := web(f, n); w != "" {
				fams = append(fams, w)
			}
		}
		switch strings.ToLower(n) {
		case "serif":
			n = "Times New Roman"
		case "sans-serif":
			n = "Arial"
		case "system-ui":
			n = "sans-serif"
		case "-apple-system", "blinkmacsystemfont":
			if runtime.GOOS != "darwin" {
				continue // (Chrome knows them on macOS alone, and the ui- ones nowhere)
			}
			n = "sans-serif"
		case "math":
			n = "Latin Modern Math"
		}
		fams = append(fams, n)
		if other := alike[strings.ToLower(n)]; other != "" {
			fams = append(fams, other)
		}
	}
	if len(fams) == 0 || fams[len(fams)-1] != "Times New Roman" {
		fams = append(fams, "Times New Roman") // (Chrome's standard font, when it has none of them)
	}
	st := text.Style{Family: strings.Join(fams, ","), Size: f.Size, Exact: true, Italic: f.Style != "normal",
		Features: f.OpenTypeFeatures()}
	st.Variations, st.OpticalSize = f.OpenTypeVariations()
	st.Weight = fontWeight(f.Weight)
	st.NoSynth = f.NoSynth & (style.NoSynthWeight | style.NoSynthStyle) // (the same bits)
	return st
}

// FontUnits measures a font with ts (web: the page's web fonts, as in
// fontStyleWith).
func FontUnits(ts *text.System, f style.Font, web func(style.Font, string) string) style.FontUnits {
	st := fontStyleWith(f, web)
	m := ts.Metrics(st)
	u := style.FontUnits{Ch: m.Zero, Ex: m.XHeight, Cap: m.CapHeight, Ic: f.Size, Normal: round(m.Ascent) + round(m.Descent) + round(m.Gap)}
	if f.Size > 0 {
		mf := ts.Math(st)
		u.Script, u.ScriptScript = mf.ScriptScale, mf.ScriptScriptScale
	}
	return u
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

// decoOf is the decoration a text-decoration gives text, for a font size
// (what percentage thicknesses are of).
func decoOf(s *style.Style, size float32) Deco {
	td := s.TextDecoration
	th := size / 10
	if !td.Thickness.IsAuto() {
		th = round(td.Thickness.Resolve(size))
	}
	return Deco{Underline: td.Underline, Overline: td.Overline, LineThrough: td.LineThrough,
		Color: s.LineColor(), Style: td.Style, Thickness: th, FromFont: td.FromFont, OfSize: td.Thickness.IsAuto() || td.Thickness.HasPct(), Inset: td.Inset}
}

// FontFamily is the family list text in style s is drawn in.
func FontFamily(s *style.Style) string { return fontStyle(s.Font).Family }

// DrawnSVG starts the URLs of the pictures layout makes of what's in the
// page (its <svg>s): not images of their own, as a page's data: URLs are.
const DrawnSVG = "data:image/svg+xml;zp=drawn;base64,"

// inlineSVG is an <svg> in the page as an image's URL (a data: URL of its
// markup), drawn as an SVG file would be. Each element carries what the
// page's style sheets made of its paint properties (fill, stroke…) and
// its color (for currentColor), in its style attribute.
func inlineSVG(n *dom.Node, s *style.Style) (url string, refs bool) {
	viewed := false // (something in it goes by the viewport)
	if d := n.Doc(); d != nil && d.InPx != nil {
		in := d.InPx
		d.InPx = func(x *dom.Node, v string) string {
			viewed = true
			return in(x, v)
		}
		defer func() { d.InPx = in }()
	}
	markup := n.XML(func(x *dom.Node) string { return svgStyle(x, n, s, nil) })
	head, rest, ok := strings.Cut(markup, ">")
	if !ok {
		return "", false
	}
	if !strings.Contains(head, "xmlns=") {
		head += ` xmlns="http://www.w3.org/2000/svg"`
	}
	if strings.Contains(rest, "xlink:") && !strings.Contains(head, "xmlns:xlink=") {
		head += ` xmlns:xlink="http://www.w3.org/1999/xlink"`
	}
	if defs := svgElsewhere(n, markup); defs != "" {
		if strings.Contains(defs, "xlink:") && !strings.Contains(head, "xmlns:xlink=") {
			head += ` xmlns:xlink="http://www.w3.org/1999/xlink"`
		}
		rest = strings.TrimSuffix(rest, "</"+n.QName()+">") + "<defs>" + defs + "</defs></" + n.QName() + ">"
	}
	return dataSVG(head + ">" + rest), viewed || svgRefs.MatchString(markup)
}

// dataSVG is SVG markup as a data: URL.
func dataSVG(markup string) string {
	return DrawnSVG + base64.StdEncoding.EncodeToString([]byte(markup))
}

// svgStyle is what the page's style sheets made of x, an element of <svg>
// n (whose box's style is s), as a style attribute. up, if not nil, is
// x's parent's style, for an element of another <svg> n uses: only what's
// x's own is given then, as it inherits from where it's used.
func svgStyle(x, n *dom.Node, s, up *style.Style) string {
	c := style.Of(x)
	if c == nil {
		if x == n && s != nil {
			return "color:" + s.Color.String()
		}
		return ""
	}
	var b strings.Builder
	if z := c.EffectiveZoom(); x == n && z > 0 && z != 1 {
		fmt.Fprintf(&b, "-zp-zoom:%g;", z)
	}
	if up == nil || c.Color != up.Color {
		b.WriteString("color:" + c.Color.String())
	}
	switch x.Tag {
	case "text", "tspan", "textPath":
		// Its font, as the page's style sheets and its attributes make
		// it (drawn as SVG text: its glyphs' outlines).
		fams := make([]string, len(c.Font.Families))
		for i, f := range c.Font.Families {
			fams[i] = strconv.Quote(f)
		}
		style := "normal"
		if c.Font.Style == "italic" || c.Font.Style == "oblique" {
			style = "italic"
		}
		// (in user units, which zoom doesn't change: it's the picture's)
		zoom := c.EffectiveZoom()
		if zoom <= 0 {
			zoom = 1
		}
		fmt.Fprintf(&b, ";font-family:%s;font-size:%gpx;font-weight:%g;font-style:%s",
			strings.Join(fams, ","), c.Font.Size/zoom, c.Font.Weight, style)
		if c.LetterSpacing != 0 {
			fmt.Fprintf(&b, ";letter-spacing:%gpx", c.LetterSpacing/zoom)
		}
		if c.WordSpacing != 0 {
			fmt.Fprintf(&b, ";word-spacing:%gpx", c.WordSpacing/zoom)
		}
	}
	if x != n {
		// what the page's style sheets hide, or make translucent (the
		// <svg>'s own are the page's to draw)
		if c.Display.Kind == style.DisplayNone && x.Tag != "symbol" {
			b.WriteString(";display:none")
		}
		if c.Opacity < 1 {
			fmt.Fprintf(&b, ";opacity:%g", c.Opacity)
		}
		b.WriteString(style.SVGOwnStyle(x))
		if len(c.ClipPath) > 0 && (c.ClipPath[0].Kind == css.URL || c.ClipPath[0].Kind == css.Function && strings.EqualFold(c.ClipPath[0].Value, "url")) {
			b.WriteString(";clip-path:" + css.Serialize(c.ClipPath))
		} else if c.ClipShape != nil {
			b.WriteString(";clip-path:" + style.Unzoom(c.ClipShape.String(), c.EffectiveZoom()))
		} else if _, ok := attrOK(x, "clip-path"); ok && len(c.ClipPath) == 0 {
			b.WriteString(";clip-path:none") // (a style sheet's, over the attribute)
		}
		if len(c.Mask) == 1 && c.Mask[0].Image.Ref != "" { // (images as masks aren't drawn in an <svg>)
			b.WriteString(";mask:url(#" + c.Mask[0].Image.Ref + ")")
			if m := c.SaidValue("mask-mode"); m == "alpha" || m == "luminance" {
				b.WriteString(";-zp-mask-mode:" + m)
			}
		}
		if t := style.SVGTransform(c.Style, func() ([6]float64, bool) { return svgAttrTransform(x) }, svgMoved(x)); t != "" {
			b.WriteString(";-zp-transform:" + t)
		}
		if x.Anim != nil && x.Anim.Motion != "" {
			b.WriteString(";-zp-motion:" + x.Anim.Motion)
		}
	}
	if (c.Visibility == "hidden" || c.Visibility == "collapse") && (up == nil || up.Visibility != c.Visibility) {
		b.WriteString(";visibility:hidden")
	}
	if v := c.VectorEffect; v != "" && v != "none" {
		b.WriteString(";vector-effect:" + v)
	}
	if x != n && len(c.Filter) > 0 {
		// (The <svg>'s own is the page's to draw, as an element's.)
		b.WriteString(";filter:" + css.Serialize(c.Filter))
	}
	keys := make([]string, 0, len(c.SVG))
	for k, v := range c.SVG {
		if up == nil || up.SVG[k] != v {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(";" + k + ":" + c.SVG[k])
	}
	return b.String()
}

// SVGText is <text> n as an SVG document of its own, with what it refers
// to, styled as the page has it: the elements in it follow the root in n's
// order.
func SVGText(n *dom.Node) string {
	markup := n.XML(func(x *dom.Node) string { return strings.TrimPrefix(svgStyle(x, nil, nil, nil), ";") })
	defs := svgElsewhere(n, markup)
	return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` + markup + "<defs>" + defs + "</defs></svg>"
}

// svgRefs finds what an SVG's markup refers to in its document: a <use>'s
// or a gradient's href, a url() in an attribute or a style.
var svgRefs = regexp.MustCompile(`href="#([^"]+)"|url\((?:&#34;|&quot;|&#39;|'|")?#([^)"'&]+)`)

// undisplayed says whether n or what it's in is display: none.
func undisplayed(n *dom.Node) bool {
	for ; n != nil && n.Type == dom.ElementNode; n = n.Parent {
		if c := style.Of(n); c == nil || c.Display.Kind == style.DisplayNone {
			return true
		}
	}
	return false
}

// svgElsewhere is the markup of the elements <svg> n (whose own is markup)
// refers to that are elsewhere in the page: a sprite's <symbol>s, another
// <svg>'s gradients, and what those refer to in turn.
func svgElsewhere(n *dom.Node, markup string) string { return svgRefd(n, markup, false) }

// svgWhole is svgElsewhere for what isn't in an <svg> of its own: what the
// elements inherit where they are is in their styles.
func svgWhole(n *dom.Node, markup string) string { return svgRefd(n, markup, true) }

func svgRefd(n *dom.Node, markup string, whole bool) string {
	var out strings.Builder
	var have map[string]bool
	note := func(e *dom.Node) {
		e.Walk(func(x *dom.Node) bool {
			if id := x.Attr("id"); id != "" {
				have[id] = true
			}
			return true
		})
	}
	todo := svgRefs.FindAllStringSubmatch(markup, -1)
	for i := 0; i < len(todo) && i < 1000; i++ {
		id := todo[i][1] + todo[i][2]
		if have == nil {
			have = map[string]bool{}
			note(n)
		}
		if have[id] {
			continue
		}
		have[id] = true
		var e *dom.Node
		if root := n.RootOf(); root == n.Doc().Root {
			e = n.Doc().ByID(id)
		} else {
			e = root.Find(func(x *dom.Node) bool { return x.Type == dom.ElementNode && x.Attr("id") == id })
		}
		if e == nil || e.Namespace != "svg" || e.Contains(n) || todo[i][2] != "" && e.Tag != "filter" && undisplayed(e) {
			continue // (a gradient, say, in an <svg> not displayed paints nothing, as in Chrome)
		}
		m := e.XML(func(x *dom.Node) string {
			if x == e && x.Tag == "filter" && undisplayed(e) {
				return "-zp-unstyled:1" // (its colours aren't known: svg.styled)
			}
			c := style.Of(x)
			if c == nil || x.Parent == nil {
				return ""
			}
			up := style.Of(x.Parent)
			if up == nil {
				return ""
			}
			if whole && x == e {
				return strings.TrimPrefix(svgStyle(x, n, nil, nil), ";")
			}
			return strings.TrimPrefix(svgStyle(x, n, nil, up.Style), ";")
		})
		note(e)
		out.WriteString(m)
		todo = append(todo, svgRefs.FindAllStringSubmatch(m, -1)...)
	}
	return out.String()
}

// mathToken are MathML's token elements: those whose text is rendered.
var mathToken = map[string]bool{"mi": true, "mn": true, "mo": true, "mtext": true, "ms": true, "annotation": true}
