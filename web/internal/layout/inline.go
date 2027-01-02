package layout

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/segmenter"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/casing"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Line is a line box.
type Line struct {
	// X, Y are the line box's top left (the content box's left edge), W
	// the width lines have, H the line's height.
	X, Y, W, H float32
	// Baseline is the root inline box's baseline below the line's top.
	Baseline float32
	Frags    []Frag
	// Empty marks a line with nothing on it: no height, and it doesn't
	// count as content (margins collapse past it).
	Empty bool
	// Forced marks a line that ends at a forced break (a new line kept,
	// a <br>), not where its text wrapped.
	Forced bool

	from, to float32 // where the room it has is, across the block's content box
	cut      bool    // it's cut short (cutLine)
	// Where what's on it ends, from X, if spaces hang past that (hangs):
	// at lo on the left, or hi on the right.
	hangs  bool
	lo, hi float32

	rx, ry float32    // X and Y in the block, once it's placed
	shifts bool       // something on it is moved by a relatively positioned inline box
	notes  []rubySpot // the ruby annotations on it
	clear  float32    // the room below it to clear floats (a <br>'s clear)
	// pushed is how far down what's over it (ruby) put it, the first.
	pushed float32
	used   float32 // the width that's aligned
	shift  float32 // how far from the left its alignment put what's on it
	// clearTo is where the floats that clears end (as Y is).
	clearTo float32
	room    lineRoom
	scale   float32 // what its text is scaled by (text-fit), 0 for nothing
}

// FragKind is what a fragment shows.
type FragKind uint8

const (
	// FragText is text: Glyphs on Baseline.
	FragText FragKind = iota
	// FragBox is an inline box's piece on a line: its background and
	// borders (Start and End say whether its edges are on this line).
	FragBox
	// FragAtomic is an atomic inline, laid out as Box.
	FragAtomic
	// FragBreak is a <br>, or a new line that's kept (it has Src), where
	// its line ends: no width, and nothing to draw.
	FragBreak
)

// Frag is a piece of a line.
type Frag struct {
	Kind FragKind
	Box  *Box
	// X, Y, W, H: text's content area, an inline box's border box on the
	// line, or an atomic inline's border box.
	X, Y, W, H float32
	Baseline   float32
	rx, ry, rb float32      // X, Y and Baseline on the line, once it's placed
	Glyphs     []text.Glyph // X relative to the fragment's
	Text       string
	// Src is where each rune of Text is in its box's text (UTF-16 units:
	// DOM offsets), SrcEnd where its last ends; C0 is the cluster its
	// first rune is (Glyphs' Cluster - C0 is a rune of Text).
	Src        []int32
	SrcEnd, C0 int32
	// Start and End: an inline box's left and right edges are on this piece.
	Start, End bool
	// RTL: text laid out right to left. Its glyphs are still in the order
	// of its text.
	RTL     bool
	Ascent  float32 // text: its font's, and the decorations' metrics
	Metrics text.Metrics
	mark    *emphasisMark
	hidden  bool    // cut off its line (cutLine): measured, not painted
	extra   bool    // painted in the place of what's hidden, not measured
	look    *Box    // on a ::first-line, Box as it is there (or nil)
	scale   float32 // text-fit: how much larger its font is than its style's (0: it isn't)
}

// lm are a font's line metrics as browsers round them.
type lm struct {
	a, d, normal float32
	tm           textMetrics
}

type textMetrics = text.Metrics

func (l *Layout) metrics(s *style.Style) lm {
	if m, ok := l.lms[s]; ok {
		return m
	}
	tm := l.Text.Metrics(l.font(s))
	a, d := round(tm.Ascent), round(tm.Descent)
	m := lm{a: a, d: d, normal: a + d + round(tm.Gap), tm: tm}
	if s.Standing != "" { // (round the line's central baseline)
		m.a, m.d = centred(a + d)
		em := (tm.EmAscent + tm.EmDescent) / 2
		m.tm.EmAscent, m.tm.EmDescent = em, em
	}
	if l.lms == nil {
		l.lms = map[*style.Style]lm{}
	}
	l.lms[s] = m
	return m
}

// font is a style's font, for the text system (kept: styles are shared,
// and it's asked for often).
func (l *Layout) font(s *style.Style) text.Style {
	if f, ok := l.fonts[s]; ok {
		return f
	}
	f := fontStyleWith(s.Font, l.WebFont)
	if a := s.Font.SizeAdjust; a.Metric != "" && l.Text != nil && f.Size > 0 {
		// font-size-adjust: each font's sized so its metric is Value times
		// the size, or what the first's is of it.
		of := a.Value
		if a.FromFont {
			m := l.Text.Metrics(f)
			switch a.Metric {
			case "ex-height":
				of = m.XHeight / f.Size
			case "cap-height":
				of = m.CapHeight / f.Size
			case "ch-width":
				of = m.Zero / f.Size
			default:
				of = 1
			}
		}
		f.Adjust = text.Adjust{By: map[string]text.Metric{"ex-height": text.AdjustX, "cap-height": text.AdjustCap, "ch-width": text.AdjustZero,
			"ic-width": text.AdjustEm, "ic-height": text.AdjustEm}[a.Metric], Of: of}
	}
	if s.LetterSpacing != 0 || s.SaidValue("text-rendering") == "optimizespeed" {
		f.Features = s.Font.SpacedFeatures()
	}
	switch s.Standing {
	case "mixed":
		f.Vert = text.VertMixed
	case "upright":
		f.Vert = text.VertUpright
	}
	if l.fonts == nil {
		l.fonts = map[*style.Style]text.Style{}
	}
	l.fonts[s] = f
	return f
}

func (m lm) lineHeight(s *style.Style) float32 {
	switch s.LineHeight.Kind {
	case style.LineNumber:
		return s.LineHeight.V * s.Font.Size
	case style.LinePx:
		return s.LineHeight.V
	}
	return m.normal
}

func fontWeight(w float32) font.Weight { return font.Weight(w) }

// measure is the width of s in st's font, on one line.
func (l *Layout) measure(s string, st *style.Style) float32 {
	if s == "" {
		return 0
	}
	b := l.Text.Shape(s, l.font(st))
	return b.Width
}

// --------------------------------------------------------- the content --

type itemKind uint8

const (
	itText itemKind = iota
	itAtomic
	itOpen
	itClose
	itBreak
	itOOF
	itRuby // a ruby column (pair: which), its box the annotation
)

type item struct {
	ends   []int32 // where in the source each rune ends, if its case was changed
	kind   itemKind
	box    *Box
	s      *style.Style
	from   int // text and atomics: their runes
	to     int
	line   *text.Line
	gx0    []float32 // per rune: its first glyph's x in line (for slicing)
	nat    []float32 // natural advance per rune
	adv    []float32 // with letter and word spacing
	edge   float32   // open, close: the inline edge's width (margin, border, padding)
	wrap   bool
	pre    bool       // preserves spaces
	whole  bool       // it's one character of a vertical line (text-combine-upright)
	hang   bool       // its spaces hang at line ends (collapsed or pre-wrap)
	all    bool       // word-break: break-all
	any    bool       // overflow-wrap: anywhere or break-word
	each   bool       // it may break between any two characters (line-break: anywhere)
	hyphen *text.Line // what a soft hyphen in it that ends a line shows
	anyMC  bool       // ... and anywhere for min-content
	m      lm
	aw     float32 // atomic: margin box width for the current pass
	tab    float32 // how far apart tab stops are
	tabMin float32 // the least a tab takes: a nearer stop is passed over
	pair   int     // close: its open item
	// ordered: 1 if line's glyphs are in cluster order (so a range of
	// runes' glyphs can be found by bisection), 2 if not, 0 not known.
	ordered uint8
	rtl     bool // text, atomics: at a right-to-left level
	// tall is where its text is in fonts whose lines are taller than its
	// style's own font's, with line-height: normal.
	tall []tallRun
	// ems are the em boxes of the fonts it's in (emsOf).
	ems  []tallRun
	isol bool // an inline box's edge that isolates it, at level lv
	lv   int8
}

// tallRun is a run of a text item's runes in a font whose lines have more
// above the baseline or below it than its style's first font's.
type tallRun struct {
	from, to int
	up, down float32
}

// centred is what text h high (whole pixels) has above a vertical line's
// central baseline and below it.
func centred(h float32) (a, d float32) {
	d = float32(math.Floor(float64(h / 2)))
	return h - d, d
}

// tallRuns are those of in, shaped: what a line with them in it, of
// normal height, is to have room for.
func (l *Layout) tallRuns(it *ifc, in *item) []tallRun {
	if k := in.s.LineHeight.Kind; k == style.LineNumber || k == style.LinePx {
		return nil
	}
	up, down := leaded(in.m.a, in.m.d, in.m.normal)
	var out []tallRun
	var face *font.Face
	var u, d float32
	for i := range in.line.Glyphs {
		g := &in.line.Glyphs[i]
		if g.Advance() == 0 && g.Cluster >= 0 && in.from+g.Cluster < len(it.runes) && neverDrawn(it.runes[in.from+g.Cluster]) {
			continue // (whatever font has it: nothing's drawn)
		}
		if g.Face != face && g.Face != nil {
			face = g.Face
			a, b, gap := l.Text.FaceBox(face, g.Size())
			a, b = round(a), round(b)
			lh := a + b + round(gap)
			if in.s.Standing != "" {
				a, b = centred(a + b)
			}
			u, d = leaded(a, b, lh)
		}
		if u <= up && d <= down || g.Cluster < 0 {
			continue
		}
		if n := len(out) - 1; n >= 0 && out[n].up == u && out[n].down == d && g.Cluster >= out[n].from && g.Cluster <= out[n].to {
			out[n].to = max(out[n].to, g.Cluster+1)
			continue
		}
		out = append(out, tallRun{from: g.Cluster, to: g.Cluster + 1, up: u, down: d})
	}
	return out
}

// neverDrawn says whether r is a character that's never drawn (Unicode's
// Default_Ignorable_Code_Point, those text has).
func neverDrawn(r rune) bool {
	switch {
	case r < 0xad:
		return false
	case r == 0xad, r == 0x34f, r == 0x61c, r >= 0x180b && r <= 0x180f, r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e,
		r >= 0x2060 && r <= 0x206f, r >= 0xfe00 && r <= 0xfe0f, r == 0xfeff, r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return false
}

// leaded is what a font with a above the baseline and d below has there
// in a line lh high: the leading's split as Blink does, the half above
// the text rounded down to whole pixels.
func leaded(a, d, lh float32) (up, down float32) {
	up = a + float32(math.Floor(float64((lh-(a+d))/2)+1e-3)) // (text-fit's aren't whole)
	return up, lh - up
}

type unitKind uint8

const (
	uRune unitKind = iota
	uOpen
	uClose
	uBreak
	uOOF
	uRubyOpen
	uRubyClose
)

type unit struct {
	kind unitKind
	it   int32
	r    int32 // uRune: the rune
}

// ifc is an inline formatting context's content.
type ifc struct {
	root   *Box
	quirks bool   // the page is in quirks mode
	sig    uint64 // root's signature
	self   bool
	runes  []rune
	// src is where each rune is in its box's text, in UTF-16 units (as
	// the DOM's offsets are); -1 for one not from it.
	src   []int32
	ritem []int32
	items []item
	units []unit
	chars []bool // where characters start, in items that break between them
	brk   []bool
	// edgesIn is the room its boxes' edges were measured for (edgeOf).
	edgesIn float32
	// levels are the runes' bidi levels, and base each unit's paragraph's;
	// nil if it's all left to right (bidiline.go).
	levels, base []int8
	trims        *trims // its fullwidth marks (nil: none)
	cols         []rubyCol
	first        *ifc          // its first line's content, on a ::first-line (firstline.go)
	tree         map[*Box]*Box // that's: the boxes its own are of
	spread       filled        // what fills its columns, or it, an annotation
	onlySpaces   bool
	clones       []cloned        // its boxes whose edges are on each of their lines
	tabs         map[int]float32 // how wide its tabs are, by rune, where they're not to go by where they are (textfit.go)
	whole        *ifc            // what it's some items of, as they're shaped again
}

// cloned is an inline box with box-decoration-break: clone: its items, and
// the units they're at.
type cloned struct {
	open, close int
	from, to    int
}

// clones says whether an inline box's every piece has all its edges.
func clones(b *Box) bool { return b.Style.SaidValue("box-decoration-break") == "clone" }

// findClones finds those of it's boxes that are cloned.
func (it *ifc) findClones() {
	var at map[int]int // the open ones' units, by item
	for u, un := range it.units {
		switch in := &it.items[un.it]; {
		case un.kind == uOpen && clones(in.box):
			if at == nil {
				at = map[int]int{}
			}
			at[int(un.it)] = u
		case un.kind == uClose && at != nil:
			if from, ok := at[in.pair]; ok {
				it.clones = append(it.clones, cloned{in.pair, int(un.it), from, u})
			}
		}
	}
}

// again is what the boxes that go on past a line's break before unit u take
// at that line's end, and at the next one's start, with their edges there.
func (it *ifc) again(u int) (end, start float32) {
	for _, c := range it.clones {
		if c.from < u && u <= c.to {
			end += it.items[c.close].edge
			start += it.items[c.open].edge
		}
	}
	return end, start
}

// ifcOf collects the inline content of b (or, self, b as an inline box).
// room makes room for what's in b, as much as it may come to (all but what
// changing its case, or ruby, adds).
func (it *ifc) room(b *Box, self bool) {
	runes, items := 0, 0
	var count func(c *Box)
	count = func(c *Box) {
		items++
		switch c.Kind {
		case Text:
			runes += len(c.Text)
		case Atomic:
			runes++
		case Inline:
			items++
			for _, k := range c.Children {
				count(k)
			}
		}
	}
	if self {
		count(b)
	} else {
		for _, c := range b.Children {
			count(c)
		}
	}
	if runes > 4096 {
		return // (its white space may be most of it: as it grows)
	}
	at := make([]int32, 3*runes)
	it.runes, it.src, it.ritem = at[:0:runes], at[runes:runes:2*runes], at[2*runes:2*runes]
	it.items, it.units = make([]item, 0, items), make([]unit, 0, runes+items)
}

func (l *Layout) ifcOf(b *Box, self bool) *ifc {
	if m := l.Memo; m != nil && l.laying {
		if r := uint32(m.round); b.texted != r {
			if b.texted != 0 {
				l.again++
			}
			b.texted = r
		}
	}
	if b.ifc != nil && b.ifc.self == self && b.ifc.sig == b.sig {
		return b.ifc
	}
	it := &ifc{root: b, self: self, sig: b.sig, quirks: l.Quirks}
	it.room(b, self)
	prevSpace := true
	last := rune(0) // the character before
	var add func(c *Box)
	add = func(c *Box) {
		switch c.Kind {
		case Text:
			if c.wbr { // (white space and words go on past it)
				space, none := true, rune(0)
				l.addText(it, c, &space, &none)
				break
			}
			l.addText(it, c, &prevSpace, &last)
		case Break:
			it.items = append(it.items, item{kind: itBreak, box: c, s: c.Style})
			it.units = append(it.units, unit{kind: uBreak, it: int32(len(it.items) - 1)})
			prevSpace, last = true, 0
		case Inline:
			// (its edges are atomics': percentages are of the lines' width)
			openIdx := len(it.items)
			it.items = append(it.items, item{kind: itOpen, box: c, s: c.Style, m: l.metrics(c.Style)})
			it.units = append(it.units, unit{kind: uOpen, it: int32(len(it.items) - 1)})
			if rubyBox(c) {
				it.addRuby(c, add)
			} else {
				for _, k := range c.Children {
					add(k)
				}
			}
			it.items = append(it.items, item{kind: itClose, box: c, s: c.Style, pair: openIdx})
			it.units = append(it.units, unit{kind: uClose, it: int32(len(it.items) - 1)})
		case Atomic:
			r := len(it.runes)
			it.runes = append(it.runes, '￼')
			it.src = append(it.src, -1)
			it.items = append(it.items, item{kind: itAtomic, box: c, s: c.Style, from: r, to: r + 1,
				wrap: c.Parent == nil || c.Parent.Style.Wraps()})
			it.ritem = append(it.ritem, int32(len(it.items)-1))
			it.units = append(it.units, unit{kind: uRune, it: int32(len(it.items) - 1), r: int32(r)})
			prevSpace, last = false, lastIn(c)
		case Block:
			it.items = append(it.items, item{kind: itOOF, box: c, s: c.Style})
			it.units = append(it.units, unit{kind: uOOF, it: int32(len(it.items) - 1)})
		}
	}
	if self {
		add(b)
	} else {
		for _, c := range b.Children {
			add(c)
		}
	}
	it.findBreaks()
	l.bidi(it)
	l.shapeAll(it)
	l.trimMarks(it)
	it.findClones()
	b.ifc = it
	l.ifcs = append(l.ifcs, b)
	return it
}

// inlineEdge is an inline box's margin, border and padding on one side
// (1 right, 3 left), percentages of nothing.
func (l *Layout) inlineEdge(b *Box, side int, w float32) float32 {
	s := b.Style
	e := s.Margin[side].Resolve(w) + max(0, s.Padding[side].Resolve(w))
	if s.Border[side].Style != "none" && s.Border[side].Style != "hidden" {
		e += s.Border[side].Width
	}
	return e
}

// lastIn is the last character of the text in b, 0 if there's none.
func lastIn(b *Box) rune {
	if b.Kind == Text {
		return casing.Last([]rune(b.Text), 0)
	}
	for i := len(b.Children) - 1; i >= 0; i-- {
		if r := lastIn(b.Children[i]); r != 0 {
			return r
		}
	}
	return 0
}

// addText adds a text box's text, its white space processed.
func (l *Layout) addText(it *ifc, b *Box, prevSpace *bool, last *rune) {
	s := b.Style
	collapse := !s.PreservesSpaces()
	breaks := s.PreservesBreaks()
	cur, curSrc := l.txRunes[:0], l.txSrcs[:0] // (textItem copies them)
	emit := func() {
		if len(cur) > 0 {
			l.textItem(it, b, cur, curSrc, last)
		}
		cur, curSrc = cur[:0], curSrc[:0]
	}
	defer func() { l.txRunes, l.txSrcs = cur[:0], curSrc[:0] }()
	src := []rune(b.Text)
	at := b.at // (src[i]'s UTF-16 offset)
	for i := 0; i < len(src); i, at = i+1, at+int32(max(1, utf16.RuneLen(src[i]))) {
		r := src[i]
		if r == '\r' {
			if i+1 < len(src) && src[i+1] == '\n' {
				continue
			}
			r = '\n'
		}
		switch {
		case r == '\n' && breaks:
			emit()
			it.items = append(it.items, item{kind: itBreak, box: b, s: s})
			it.units = append(it.units, unit{kind: uBreak, it: int32(len(it.items) - 1), r: at})
			*prevSpace = true // (what's collapsible after it is gone)
			*last = 0
		case collapse && isSpace(r):
			if *prevSpace {
				continue
			}
			// A new line beside a zero-width space is nothing, with the
			// white space around it.
			j, line := i, false
			for ; j < len(src) && isSpace(src[j]); j++ {
				line = line || src[j] == '\n' || src[j] == '\r'
			}
			if line && (j < len(src) && src[j] == '\u200b' || len(cur) > 0 && cur[len(cur)-1] == '\u200b' ||
				len(cur) == 0 && len(it.runes) > 0 && it.runes[len(it.runes)-1] == '\u200b') {
				at += int32(j - i - 1)
				i = j - 1
				continue
			}
			cur = append(cur, ' ')
			curSrc = append(curSrc, at)
			*prevSpace = true
		default:
			if r == '\f' {
				r = ' '
			}
			cur = append(cur, r)
			curSrc = append(curSrc, at)
			*prevSpace = false
		}
	}
	emit()
}

// textItem shapes a run of processed text.
func (l *Layout) textItem(it *ifc, b *Box, rs []rune, srcs []int32, last *rune) {
	s := b.Style
	var ends []int32 // where in the source each ends, its case changed
	switch s.TextTransform {
	case "uppercase", "lowercase", "capitalize":
		out, of := casing.Transform(rs, s.TextTransform, langOf(b), *last)
		*last = casing.Last(rs, *last)
		// (one can become two, and two one)
		from := make([]int32, len(of))
		ends = make([]int32, len(of))
		for i, k := range of {
			from[i] = srcs[k]
			for k+1 < len(rs) && (i+1 == len(of) || k+1 < of[i+1]) {
				k++
			}
			ends[i] = srcs[k] + int32(max(1, utf16.RuneLen(rs[k])))
		}
		rs, srcs = out, from
		if len(rs) == 0 {
			return
		}
	default:
		*last = casing.Last(rs, *last)
		if s.TextTransform == "math-auto" && len(rs) == 1 && len(b.Text) == utf8.RuneLen(rs[0]) {
			if r := casing.Math(rs[0]); r != rs[0] {
				ends = []int32{srcs[0] + int32(max(1, utf16.RuneLen(rs[0])))}
				rs[0] = r
			}
		}
	}
	from := len(it.runes)
	it.runes = append(it.runes, rs...)
	it.src = append(it.src, srcs...)
	idx := int32(len(it.items))
	for range rs {
		it.ritem = append(it.ritem, idx)
	}
	m := l.metrics(s)
	in := item{kind: itText, box: b, s: s, from: from, to: len(it.runes), m: m, ends: ends,
		wrap: s.Wraps(), pre: s.PreservesSpaces(),
		hang: !s.PreservesSpaces() || s.WhiteSpaceCollapse == "preserve" && s.Wraps(),
		all:  s.WordBreak == "break-all",
		each: s.SaidValue("line-break") == "anywhere",
		any:  s.OverflowWrap == "anywhere" || s.OverflowWrap == "break-word" || s.WordBreak == "break-word",
	}
	in.anyMC = s.OverflowWrap == "anywhere" || s.WordBreak == "break-word"
	if !in.wrap {
		// (where text doesn't wrap, nothing breaks it: white-space:
		// nowrap with an inherited overflow-wrap: break-word, as
		// Google's chips have, stays on one line)
		in.all, in.each, in.any, in.anyMC = false, false, false, false
	}
	if s.Hyphens != "none" && slices.Contains(rs, 0xad) {
		in.hyphen = l.hyphen(s)
	}
	tab := s.TabSize
	bs := it.root.Style // (stops go by the block's font and spacing)
	space := l.metrics(bs).tm.Space
	in.tabMin = space / 2
	if !s.TabSizePx {
		tab *= space + bs.LetterSpacing + bs.WordSpacing
	}
	in.tab = tab
	it.items = append(it.items, in)
	for i := range rs {
		it.units = append(it.units, unit{kind: uRune, it: idx, r: int32(from + i)})
	}
}

// shapeItem shapes a text item in ts, if it isn't already (line), and
// measures its runes.
func (l *Layout) shapeItem(it *ifc, in *item, ts text.Style, line *text.Line) {
	s, rs := in.s, it.runes[in.from:in.to]
	in.line, in.ordered, in.tall, in.ems = nil, 0, nil, nil
	str := string(rs)
	if s.Font.Size > 0 {
		in.whole = false
		if s.Standing != "" && s.SaidValue("text-combine-upright") == "all" {
			if in.line = l.Text.Combine(str, ts); in.line != nil {
				in.whole = true
			}
		}
		if in.line == nil {
			if in.line = line; line == nil {
				if blk := l.Text.Shape(strings.ReplaceAll(str, "\t", " "), ts); len(blk.Lines) > 0 {
					in.line = blk.Lines[0]
				}
			}
			if in.line != nil {
				in.tall = l.tallRuns(it, in)
			}
		}
	}
	n := len(rs)
	all := make([]float32, 3*n)
	in.nat, in.adv, in.gx0 = all[:n:n], all[n:2*n:2*n], all[2*n:]
	if in.line != nil {
		for i := range n {
			in.nat[i] = abs(in.line.CaretX(i+1) - in.line.CaretX(i))
			in.gx0[i] = min(in.line.CaretX(i), in.line.CaretX(i+1))
		}
	}
	autospace := s.SaidValue("text-autospace") == "normal"
	joined := false // (letters that join, and what's among them, aren't spaced)
	for i, r := range rs {
		if r == '­' || r == '​' || invisible(r) {
			in.nat[i] = 0
		}
		if s.LetterSpacing != 0 {
			if unicode.IsLetter(r) {
				joined = r >= 0x600 && cursive(r)
			} else if i == 0 && in.from > 0 && it.levels != nil {
				joined = cursive(it.lastLetter(in.from))
			}
		}
		a := in.nat[i]
		if (!joined && a > 0 || r == ' ') && !in.whole {
			a += s.LetterSpacing
		}
		if (r == ' ' || r == ' ') && !in.whole {
			a += s.WordSpacing
		}
		if autospace && it.meets(in.from+i) {
			a += s.Font.Size / 8
		}
		in.adv[i] = a
	}
}

// cursive says whether r's script joins its letters.
func cursive(r rune) bool {
	return unicode.In(r, unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mongolian, unicode.Mandaic, unicode.Phags_Pa, unicode.Hanifi_Rohingya)
}

// lastLetter is the last letter before rune i (0 for none).
func (it *ifc) lastLetter(i int) rune {
	for i--; i >= 0; i-- {
		if unicode.IsLetter(it.runes[i]) {
			return it.runes[i]
		}
	}
	return 0
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// findBreaks finds where lines may break (UAX #14).
func (it *ifc) findBreaks() {
	n := len(it.runes)
	it.brk = it.broken()
	var seg segmenter.Segmenter
	for i := range it.items {
		if in := &it.items[i]; in.kind == itText && (in.each || in.all) && in.to > in.from {
			// (between characters as they're seen)
			if it.chars == nil {
				it.chars = make([]bool, n+1)
			}
			seg.Init(it.runes[in.from:in.to])
			for g := seg.GraphemeIterator(); g.Next(); {
				it.chars[in.from+g.Grapheme().Offset] = true
			}
			if in.to < n && !unicode.Is(unicode.Mn, it.runes[in.to]) {
				it.chars[in.to] = true
			}
		}
	}
}

// hyphen is what a word broken in text styled s ends with.
func (l *Layout) hyphen(s *style.Style) *text.Line {
	h := "-"
	if c := s.SaidValue("hyphenate-character"); c != "auto" && c != "" {
		if h = css.Tokenize(c)[0].Value; h == "" {
			return nil
		}
	}
	if blk := l.Text.Shape(h, l.font(s)); len(blk.Lines) > 0 {
		return blk.Lines[0]
	}
	return nil
}

// softEnd is the soft hyphen that shows as one at the end of a line of the
// units from from to u: its rune, or -1 (a line that ends the text, or
// that's ended, doesn't show it).
func (it *ifc) softEnd(from, u int) int {
	if u >= len(it.units) {
		return -1
	}
	for u--; u >= from; u-- {
		switch un := it.units[u]; un.kind {
		case uClose:
			continue
		case uRune:
			if r := int(un.r); it.runes[r] == 0xad && it.items[un.it].hyphen != nil {
				return r
			}
		}
		return -1
	}
	return -1
}

// Punctuation that stays with what's before it, or after it, where words
// break anywhere (word-break: break-all), as in Chrome.
const (
	staysAfter  = "\u00a0\u202f\u2060\ufeff.,:;!?)]}/%\"'…”’»、。，．：；！？）」』】〉》"
	staysBefore = "\u00a0\u202f\u2060\ufeff([{$\"'\\“‘«（「『【〈《"
)

// stuck says whether what's either side of rune i is kept together in the
// least width of a table cell: an image and what it touches, in quirks
// mode, in a cell without a width (pages of sliced pictures go by it).
func (it *ifc) stuck(i int) bool {
	if !it.quirks || dk(it.root) != style.DisplayTableCell || !it.root.Style.Width.IsAuto() || isSpace(it.runes[i-1]) || it.items[it.ritem[i-1]].box.wbr {
		return false
	}
	img := func(in *item) bool {
		return in.kind == itAtomic && in.box.Node != nil && in.box.Node.Is(atom.Img) && in.box.Pseudo == ""
	}
	return img(&it.items[it.ritem[i-1]]) || img(&it.items[it.ritem[i]])
}

// inWord says whether r is part of a word, where those of any script are
// kept whole (word-break: keep-all).
func inWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == 'ー'
}

// canBreak says whether a line may break before rune i.
func (it *ifc) canBreak(i int) bool {
	if i <= 0 || i >= len(it.runes) {
		return false
	}
	a, b := &it.items[it.ritem[i-1]], &it.items[it.ritem[i]]
	if a.box.wbr && !it.inCol(i) {
		return !isSpace(it.runes[i])
	}
	if it.inCol(i) || a == b && a.whole {
		return false
	}
	if !a.wrap {
		s := it.closing(i)
		if s == nil {
			return false
		}
		if it.brk[i] {
			return true
		}
		return !isSpace(it.runes[i]) && !unicode.Is(unicode.Mn, it.runes[i]) && (s.WordBreak == "break-all" || s.SaidValue("line-break") == "anywhere")
	}
	if r := it.runes[i-1]; (r == ' ' || r == '\t' || r == '\u3000') && a.s.WhiteSpaceCollapse == "break-spaces" {
		return true
	}
	if r := it.runes[i]; a.each {
		return it.chars[i] && (!isSpace(r) || b.s.WhiteSpaceCollapse == "break-spaces")
	}
	if a.s.WordBreak == "keep-all" && b.s.WordBreak == "keep-all" && inWord(it.runes[i-1]) && inWord(it.runes[i]) {
		return false
	}
	if it.runes[i-1] == 0xad && a.s.Hyphens == "none" {
		return false
	}
	if r := it.runes[i]; a.all && it.chars[i] && !isSpace(r) && !b.box.wbr && !unicode.Is(unicode.Zs, r) && !strings.ContainsRune(staysAfter, r) &&
		(r != '‐' && r != '–' || a.s.SaidValue("line-break") == "loose") &&
		!strings.ContainsRune(staysBefore, it.runes[i-1]) {
		return true
	}
	if a.all && b.all && it.runes[i-1] != ' ' && strings.ContainsRune(staysBefore, it.runes[i-1]) {
		return false
	}
	return it.brk[i]
}

// closing is the style lines may break by before rune i, where one box's
// text ends that doesn't wrap: that of the box around it that does, if
// what's closed there leaves it in one. (A space that ends it doesn't.)
func (it *ifc) closing(i int) *style.Style {
	a, b := it.ritem[i-1], it.ritem[i]
	if a == b || isSpace(it.runes[i-1]) {
		return nil
	}
	to := it.items[b].box
	for p := it.items[a].box.Parent; p != nil; p = p.Parent {
		if p.Style.Wraps() {
			return p.Style
		}
		if p == it.root {
			break
		}
		for q := to; q != nil; q = q.Parent {
			if q == p {
				return nil
			}
			if q == it.root {
				break
			}
		}
	}
	return nil
}

// anywhere says whether a line that has no better place may break before
// rune i (min: for the least width).
func (it *ifc) anywhere(i int, min bool) bool {
	in := &it.items[it.ritem[i]]
	if i > 0 && it.ritem[i-1] != it.ritem[i] {
		if a := &it.items[it.ritem[i-1]]; !a.wrap && a.kind == itText {
			s := it.closing(i)
			return s != nil && (s.OverflowWrap == "anywhere" || s.WordBreak == "break-word" || !min && s.OverflowWrap == "break-word")
		} else if a.wrap && !in.wrap {
			in = a
		}
	}
	return in.any && !min || in.anyMC && min
}

// breakPoint is where a break before rune unit u goes: before the boxes
// that open just before it (they move to the next line with it).
func (it *ifc) breakPoint(u int) int {
	for u > 0 && (it.units[u-1].kind == uOpen || it.units[u-1].kind == uOOF || it.units[u-1].kind == uRubyOpen) {
		u--
	}
	return u
}

// width is unit u's width when it starts at x.
func (it *ifc) width(u int, x float32) float32 {
	un := it.units[u]
	in := &it.items[un.it]
	switch un.kind {
	case uRune:
		if in.kind == itAtomic {
			return in.aw
		}
		i := int(un.r) - in.from
		if it.runes[un.r] == '\t' && in.pre {
			if w, ok := it.tabs[int(un.r)]; ok {
				return w
			}
			if in.tab <= 0 {
				return 0
			}
			next := float32(math.Floor(float64(x/in.tab+1e-3))+1) * in.tab
			if next-x < in.tabMin {
				next += in.tab
			}
			return next - x
		}
		if it.spread.after != nil {
			return in.adv[i] + it.spread.after[int(un.r)] + it.spread.lead[int(un.r)]
		}
		return in.adv[i]
	case uOpen, uClose:
		return in.edge
	case uRubyOpen:
		c := &it.cols[in.pair]
		return c.lead - c.hs
	case uRubyClose:
		c := &it.cols[in.pair]
		return c.trail - c.he
	}
	return 0
}

// up64 is a run of text's width as it's laid out: letters' widths aren't
// rounded, but what they come to is, up to a 64th of a pixel (as Chrome's
// are: where lines break goes by it).
func up64(w float32) float32 {
	return float32(math.Ceil(float64(w)*64-0.02)) / 64
}

// keptSpace says whether unit u is white space that's kept, though it may
// hang.
func (it *ifc) keptSpace(u int) bool {
	un := it.units[u]
	return un.kind == uRune && it.items[un.it].kind == itText &&
		(it.runes[un.r] == '\u3000' || it.items[un.it].box.wbr || it.items[un.it].pre && (it.runes[un.r] == ' ' || it.runes[un.r] == '\t'))
}

// isHangSpace says whether unit u is a space that hangs at a line's end.
func (it *ifc) isHangSpace(u int) bool {
	un := it.units[u]
	if un.kind != uRune {
		return false
	}
	in := &it.items[un.it]
	r := it.runes[un.r]
	return in.kind == itText && (in.box.wbr || in.hang && (r == ' ' || r == '\t' && in.pre || r == '\u3000'))
}

// lineRange is a line's units.
type lineRange struct {
	from, to int
	forced   bool    // ends at a forced break
	cut      float32 // taken off the closing mark that ends it, for it to fit
}

// breakLines breaks the content into lines avail wide (the first
// indented); minContent breaks wherever it may.
func (it *ifc) breakLines(avail, indent float32, minContent bool) []lineRange {
	var out []lineRange
	for start := 0; start < len(it.units); {
		lr := it.breakLine(start, avail, it.indentAt(start, indent), minContent)
		out = append(out, lr)
		start = lr.to
	}
	return out
}

// indentAt is how far the line from unit start is indented, by a
// text-indent of v.
func (it *ifc) indentAt(start int, v float32) float32 {
	s := it.root.Style
	if v == 0 || (start == 0 && !it.root.goesOn || start > 0 && s.IndentEach && it.units[start-1].kind == uBreak) == s.IndentHangs {
		return 0
	}
	return v
}

// breakLine is the line starting at unit start, avail wide. (The ends that
// cloned boxes repeat at a break aren't counted, as in Chrome: such a line
// can stick out by them.)
func (it *ifc) breakLine(start int, avail, indent float32, minContent bool) lineRange {
	n := len(it.units)
	{
		_, x := it.again(start)
		x += indent
		lastOpp, end, forced := -1, -1, false
		anyAt := -1 // where it may break for want of a better place
		var trail float32
		content, first := false, true
		cut, lastCut := float32(0), float32(0) // off the mark it ends with; and if it's at lastOpp
		u := start
		// (a 64th over is let by, as in Chrome: width: 4ch holds four)
		const slack = 1.0/64 + 1e-3
		in, x0 := int32(-1), x // the text it's in, and where that began
		for ; u < n && end < 0; u++ {
			un := it.units[u]
			if i := int32(un.it); i != in || un.kind != uRune {
				if in >= 0 {
					x = x0 + up64(x-x0)
				}
				if in, x0 = i, x; un.kind != uRune || it.items[un.it].kind != itText {
					in = -1
				}
			}
			if un.kind == uBreak {
				if off := it.atEnd(start, u); x-trail > avail+slack && lastOpp > start && (trail > 0 || x-off > avail+slack) {
					end, cut = lastOpp, lastCut
				} else {
					if x-trail > avail+slack && trail == 0 {
						cut = off
					}
					end, forced = u+1, true
					// (what closes right after it does so on its line)
					for it.levels == nil && end < n && it.units[end].kind == uClose {
						end++
					}
				}
				break
			}
			if un.kind == uRune {
				if u > start && it.canBreak(int(un.r)) && !(minContent && it.stuck(int(un.r))) {
					bp := it.breakPoint(u)
					if bp > start {
						wbp := x
						for k := bp; k < u; k++ {
							wbp -= it.width(k, 0)
						}
						off := float32(0)
						wbp += it.hangEnd(start, bp)
						if wbp-trail > avail+slack && trail == 0 && !minContent {
							off = it.atEnd(start, bp)
						}
						if wbp-trail-off > avail+slack || minContent && content {
							if lastOpp > start {
								end, cut = lastOpp, lastCut
							} else {
								end = bp
							}
							break
						}
						lastOpp, lastCut = bp, off
					}
				}
				in := &it.items[un.it]
				w := it.width(u, x)
				if first && in.kind == itText && !it.isHangSpace(u) {
					w += it.atStart(int(un.r))
				}
				first = first && it.isHangSpace(u)
				if content && lastOpp <= start {
					hangs := it.isHangSpace(u)
					if it.anywhere(int(un.r), minContent) && !it.inCol(int(un.r)) && (!hangs || !in.wrap) {
						if bp := it.breakPoint(u); bp > start {
							anyAt = bp
						}
					}
					if anyAt > start && x+w > avail+slack && !hangs {
						end = anyAt
						break
					}
				}
				if it.isHangSpace(u) {
					trail += w
				} else {
					trail = 0
					content = true
				}
				x += w
				continue
			}
			x += it.width(u, x)
			if first && un.kind == uRubyOpen {
				x += it.colAt(u).hs
			}
		}
		if end < 0 {
			x += it.hangEnd(start, n)
			end = n
			if x-trail > avail+slack && lastOpp > start {
				if off := it.atEnd(start, n); trail == 0 && x-off <= avail+slack {
					cut = off
				} else {
					end, cut = lastOpp, lastCut
				}
			}
		}
		if end <= start {
			end = start + 1
		}
		return lineRange{start, end, forced, cut}
	}
}

// rangeWidth is a line's width, its hanging spaces left out (but for
// those kept, if kept: they're content at a paragraph's end, if there's
// room).
func (it *ifc) rangeWidth(lr lineRange, indent float32, kept bool) float32 {
	_, x := it.again(lr.from)
	first := true
	x += indent
	var trail float32
	in, x0 := int32(-1), x // the text it's in, and where that began
	for u := lr.from; u < lr.to; u++ {
		if un := it.units[u]; int32(un.it) != in || un.kind != uRune {
			if in >= 0 {
				x = x0 + up64(x-x0)
			}
			if in, x0 = int32(un.it), x; un.kind != uRune || it.items[un.it].kind != itText {
				in = -1
			}
		}
		w := it.width(u, x)
		if it.units[u].kind == uRune && it.items[it.units[u].it].box.wbr {
			continue
		}
		if it.isHangSpace(u) && !(kept && it.keptSpace(u)) {
			trail += w
		} else if it.units[u].kind == uRune {
			if trail = 0; first {
				w += it.atStart(int(it.units[u].r))
				first = false
			}
		}
		x += w
		if first && it.units[u].kind == uRubyOpen {
			x += it.colAt(u).hs
		}
	}
	end, _ := it.again(lr.to)
	if in >= 0 {
		x = x0 + up64(x-trail-x0) + trail
	}
	return x - trail - lr.cut + it.hangEnd(lr.from, lr.to) + end
}

// ---------------------------------------------------------- the lines --

// inline lays out b's inline content in lines w wide and returns their
// height. fc are the floats beside it, its content box at cx, cy among
// them.
func (l *Layout) inline(b *Box, w, ownH float32, fc *floats, cx, cy float32) float32 {
	k, keep := l.lineKeyOf(b, w)
	if keep && !l.Memo.Check {
		if h, ok := l.reuseLines(k, b, ownH, fc, cx, cy); ok {
			return h
		}
	}
	keep = keep && b.line == nil
	it := l.ifcOf(b, false)
	lines := l.fitLines(it, w, ownH, fc, cx, cy)
	var y float32
	for _, ln := range lines {
		y = max(y, ln.Y+ln.H+ln.clear)
	}
	b.Lines = lines
	if keep && l.Memo.Check {
		if h, ok := l.reuseLines(k, b, ownH, fc, cx, cy); ok {
			checkLines(b, b.Lines, lines, l.measuring == 0)
			return h
		}
	}
	if keep && l.measuring == 0 && len(it.cols) == 0 {
		l.keepLines(k, b, y, fc, cx, cy)
	}
	return y
}

// edgeOf gives in, where an inline box opens or closes, the width of its
// edge there, in w of room (< 0: for min or max content).
func (l *Layout) edgeOf(in *item, w float32) {
	b := in.box
	of := max(0, w) // (percentages count for nothing in min and max content)
	if w >= 1e8 {
		of = 0
	} else if w >= 0 {
		edges(b, w) // (for what's painted in its pieces)
	}
	side := 3
	if (in.kind == itClose) != (b.Style.Direction == "rtl") {
		side = 1
	}
	if in.edge = 0; in.kind == itOpen && !b.NoStart || in.kind == itClose && !b.NoEnd {
		in.edge = l.inlineEdge(b, side, of)
	}
}

// atomics lays out (or, w < 0, sizes for min or max content) the atomic
// inlines (cbH: the height of their containing block, if definite, else -1),
// and gives the inline boxes their edges.
func (l *Layout) atomics(it *ifc, w, cbH float32, minContent bool) {
	for i := range it.items {
		in := &it.items[i]
		b := in.box
		if in.kind == itOpen || in.kind == itClose {
			it.edgesIn = w
			l.edgeOf(in, w)
			continue
		}
		if in.kind != itAtomic {
			continue
		}
		if w < 0 {
			mn, mx := l.contribution(b)
			in.aw = mx
			if minContent {
				in.aw = mn
			}
			continue
		}
		l.atomic(b, w, cbH)
		in.aw = b.W + b.M[1] + b.M[3]
	}
	l.rubies(it, w, cbH, minContent)
}

// controlBaseline sets replaced element b's baselines, its content ch high:
// a control's are its text's, an image has none.
func (l *Layout) controlBaseline(b *Box, ch float32) {
	b.Baseline, b.LastBaseline = -1, -1
	if b.Replaced.Control != "" && b.Replaced.Control != "checkbox" && b.Replaced.Control != "radio" &&
		b.Replaced.Control != "range" && b.Replaced.Control != "color" && b.Replaced.Control != "textarea" {
		// Text controls' baseline is their text's.
		m := l.metrics(b.Style)
		lh := m.lineHeight(b.Style)
		if b.Replaced.Control == "input" && b.inputType() == "file" {
			_, ch = l.controlSize(b) // (at its top, however tall it is)
		}
		b.LastBaseline = b.B[0] + b.P[0] + (ch-lh)/2 + (lh-(m.a+m.d))/2 + m.a
		b.Baseline = b.LastBaseline
	}
	switch b.Replaced.Control { // (a textarea's is its bottom margin's edge, as an image's is)
	case "checkbox", "radio", "range":
		b.LastBaseline = b.H
		b.Baseline = b.H
	case "color":
		b.LastBaseline = b.H - 6
		b.Baseline = b.LastBaseline
	}
}

// atomic lays out an atomic inline in lines w wide.
func (l *Layout) atomic(b *Box, w, cbH float32) {
	if b.Replaced != nil {
		if b.Replaced.Symbol != "" {
			l.sizeSymbol(b)
		}
		edges(b, w)
		cw, ch := l.replacedSize(b, w, cbH) // (percentages of a definite height resolve)
		b.W = cw + b.B[1] + b.B[3] + b.P[1] + b.P[3]
		b.H = ch + b.B[0] + b.B[2] + b.P[0] + b.P[2]
		l.controlBaseline(b, ch)
	} else {
		l.block(b, w, cbH, false, nil, 0, 0)
	}
	if b.lr {
		flipAtomic(b)
	}
	// Relatively positioned, it moves by percentages of its
	// containing block's height too, when that's definite.
	b.rel[0], b.rel[1] = relOffset(b, w, realH(b, cbH))
}

// lines breaks and builds the line boxes of content w wide, each as
// wide as the room the floats in fc leave it (fc nil: none), the content
// box at cx, cy among them. A float in the content goes on the line it's
// met on if it fits there, and below it if not.
func (l *Layout) lines(it *ifc, w, ownH float32, fc *floats, cx, cy float32) []*Line {
	return l.linesFit(it, w, ownH, fc, cx, cy, nil)
}

// linesFit is lines, their text fitted to them as ft says (nil: not).
func (l *Layout) linesFit(it *ifc, w, ownH float32, fc *floats, cx, cy float32, ft *fitting) []*Line {
	l.atomics(it, w, ownH, false)
	root := it.root
	indent := root.Style.TextIndent.Resolve(w)
	if it.self {
		indent = 0
	}
	n := len(it.units)
	out := []*Line{}
	var stack []int // the items of the inline boxes open at the line's start
	placed := map[int32]bool{}
	bx, by := cx-root.B[3]-root.P[3], cy-root.B[0]-root.P[0]
	var letter *Box // the initial letter on the first line
	floatAt := func(i int32, y float32) {
		if fc == nil {
			return
		}
		if b := it.items[i].box; b.initial != nil && !b.initial.floated {
			l.layInitial(b, w)
			l.placeInitial(b, fc, y, cx, cx+w, bx, by, indent)
			letter, placed[i] = b, true
			return
		}
		l.float(it.items[i].box, w, ownH, fc, y, cx, cx+w, bx, by)
		placed[i] = true
	}
	floating := func(u int) bool {
		un := it.units[u]
		return un.kind == uOOF && isFloat(it.items[un.it].box) && !placed[un.it]
	}
	all := it
	if f := l.firstLine(it); f != nil {
		it = f // (till that's done)
	}
	var y float32
	var tall float32 // how tall the line turned out, if floats further down narrow it
	shrunk := false  // (tall is less than it was found to be)
	pushed, moved := false, float32(-1)
	for start := 0; start < n; {
		strut := l.metrics(it.root.Style).lineHeight(it.root.Style)
		ind := it.indentAt(start, indent)
		// Floats before anything else on the line go at its top.
		for u := start; u < n && fc != nil; u++ {
			un := it.units[u]
			if floating(u) {
				floatAt(un.it, cy+y)
				continue
			}
			if un.kind == uOOF || un.kind == uOpen && it.items[un.it].edge == 0 || it.leadSpace(u) {
				continue
			}
			break
		}
		if letter != nil && start == 0 {
			ind = 0 // (the letter's indented)
			if !pushed {
				pushed = true
				y = fc.list[len(fc.list)-1].y0 - cy + letter.initial.push
			}
		}
		left, right := fc.lineBand(cy+y, max(strut, tall), cx, cx+w)
		avail := right - left
		var lr lineRange
		if ft != nil && ft.scale > 0 {
			lr = ft.ranges[len(out)] // (as they were found)
		} else {
			lr = it.breakLine(start, avail, ind, false)
		}
		if fc != nil && len(fc.list) > 0 {
			narrowed := left > cx+eps || right < cx+w-eps
			if narrowed && it.root.Style.Wraps() && it.rangeWidth(lr, ind, false) > max(0, avail)+eps { // (beside a float wider than b, what has no width stays)
				if next := fc.lineNext(cy + y); next > cy+y {
					y, tall, shrunk = next-cy, 0, false // past the float, where there's more room
					continue
				}
			}
		}
		var later []int32
		again := false
		for u := lr.from; u < lr.to && fc != nil; u++ {
			if !floating(u) {
				continue
			}
			i := it.units[u].it
			f := it.items[i].box
			l.block(f, w, ownH, false, nil, 0, 0)
			// It fits if there's room for it beside what's before it, and
			// those before it did; and if it needn't go down to clear any.
			down := fc.clearY(f.Style.Clear) > cy+y+eps
			if len(later) == 0 && !down && f.W+f.M[1]+f.M[3] <= avail-it.rangeWidth(lineRange{from: lr.from, to: u}, ind, false)+eps {
				floatAt(i, cy+y)
				again = true // the line again, beside it
				break
			}
			later = append(later, i)
		}
		if again {
			continue
		}
		of, flr, scale := l.ofLine(ft, it, lr, stack, avail, ind)
		ln, st := l.buildLine(of, flr, stack, avail, ind, lr.to >= n)
		if scale != 1 {
			ln.scale = scale
			for i := range ln.Frags {
				ln.Frags[i].scale = scale
			}
		}
		if fc != nil && ln.H > max(strut, tall)+eps {
			if x0, x1 := fc.lineBand(cy+y, ln.H, cx, cx+w); x0 > left+eps || x1 < right-eps {
				tall = ln.H // (as tall as it is, others are beside it)
				continue
			}
		}
		if fc != nil && tall > 0 && !shrunk && ln.H < tall-eps {
			// What made it that tall didn't fit after all: without it
			// there may be more room.
			if x0, x1 := fc.lineBand(cy+y, max(strut, ln.H), cx, cx+w); x0 < left-eps || x1 > right+eps {
				tall, shrunk = ln.H, true
				continue
			}
		}
		// Emphasis marks reach into the lines beside it, or move it down.
		var down float32
		if len(out) == 0 {
			if ln.room.over > 0 {
				ln.pushed = max(0, ln.room.over-roomOver(root))
			}
			if down = ln.pushed; letter != nil {
				// (a raised one's room is there for it)
				in := letter.initial
				down = max(0, down-in.push)
				ln.pushed = in.push + down
				letter.Y += down
				f := fc.lastInitial()
				f.y0, f.y1 = f.y0+down, f.y1+down
			}
		} else if last := out[len(out)-1]; last.room.under > 0 || ln.room.over > 0 {
			down = max(0, last.room.under-last.clear-ln.room.above) + max(0, ln.room.over-last.room.below)
			if down > 0 && moved < 0 && fc != nil && len(fc.list) > 0 {
				if x0, x1 := fc.lineBand(cy+y+down, max(strut, ln.H), cx, cx+w); x0 != left || x1 != right {
					y, moved = y+down, down // (there's other room there)
					continue
				}
			}
			if moved >= 0 {
				down = max(0, down-moved)
			}
		}
		y += down
		moved = -1
		stack, tall, shrunk = st, 0, false
		if letter != nil && len(out) == 0 && ln.shift != 0 {
			// The letter's aligned with what's on its line.
			d := ln.shift
			f := fc.lastInitial()
			if letter.Style.Float == "right" {
				d -= avail - ln.used
				f.x0 += d
			} else {
				f.x1 += d
			}
			letter.X += d
		}
		if it != all {
			l.lookFirst(it, ln)
			it = all
		}
		ln.X, ln.Y = left-cx, y
		ln.from, ln.to = ln.X, right-cx
		y += ln.H
		if c := it.clears(lr); c != "" && fc != nil {
			ln.clearTo = fc.clearY(c) - cy
			ln.clear = max(0, ln.clearTo-y)
			y += ln.clear
		}
		out = append(out, ln)
		for _, i := range later {
			floatAt(i, cy+y)
		}
		start = lr.to
	}
	if len(it.cols) > 0 {
		l.placeLoose(it, out)
	}
	if len(out) > 0 {
		if ln := out[len(out)-1]; ln.room.under > 0 {
			ln.H += max(0, ln.room.under-ln.clear-root.P[2])
		}
	}
	return out
}

// clears is the clear of the <br> a line ends with ("": none).
func (it *ifc) clears(lr lineRange) string {
	if !lr.forced {
		return ""
	}
	for u := lr.to - 1; u >= lr.from; u-- {
		if un := it.units[u]; un.kind == uBreak {
			if in := &it.items[un.it]; in.box.Kind == Break && in.s.Clear != "none" {
				return in.s.Clear
			}
			break
		}
	}
	return ""
}

// leadSpace says whether unit u is a collapsible space, which is dropped
// at a line's start.
func (it *ifc) leadSpace(u int) bool {
	un := it.units[u]
	if un.kind != uRune {
		return false
	}
	in := &it.items[un.it]
	return in.kind == itText && !in.pre && it.runes[un.r] == ' '
}

// lbox is an inline box (or atomic inline) on one line, for vertical
// alignment.
type lbox struct {
	item     int // -1 for the root
	parent   int // index in the line's boxes
	s        *style.Style
	m        lm
	lh       float32
	atomic   bool
	shift    float32 // baseline below the root's
	top, bot float32 // the box's extent around the root baseline
	text     bool    // holds text directly
	tall     bool    // its text has fonts with more round the baseline than its own:
	up, down float32 // what they have, with their leading
	edges    bool    // has vertical padding or borders (quirks)
	aligned  string  // top or bottom: placed after the line's height is known
	frag     int     // its FragBox or FragAtomic, -1 for none
	x0, x1   float32
	open     bool // still open at the line's end
	cont     bool // opened on an earlier line
	note     bool // it's a ruby annotation, of column col: up and down are its text's reach
	col      int
	ems      [2]float32 // how far its text's fonts' em boxes reach
}

// buildLine makes the line box for a range of units. open are the items
// of the inline boxes open at its start; it returns those open at its end.
// linePiece is a piece of a line buildLine makes: text, an atomic, or an
// inline box's edge.
type linePiece struct {
	kind  FragKind
	box   int // the lbox: text's parent, or the atomic's or inline box's own
	item  int
	a, b  int       // text: its runes
	ws    []float32 // text: each rune's width on this line
	x, w  float32
	close bool
	oof   bool
	// before: there's content before it on the line (out of flow boxes).
	before bool
	vw     float32 // its width with justification (bidiLine)
	rtl    bool    // out of flow, among right-to-left text
	trail  bool    // white space ending the line, which goes the paragraph's way
}

func (l *Layout) buildLine(it *ifc, lr lineRange, open []int, avail, indent float32, last bool) (*Line, []int) {
	soft := it.softEnd(lr.from, lr.to) // (-1: none)
	root := it.root
	rs := root.Style
	ln := &Line{W: avail, Forced: lr.forced}

	// Hanging spaces at the end, collapsible ones at the start.
	// (Those collapsible at the end are gone, but not among ideographic
	// ones.)
	hung := map[int]bool{}
	wide := false
	for u := lr.to - 1; u >= lr.from; u-- {
		if it.units[u].kind != uRune {
			continue
		}
		if !it.isHangSpace(u) {
			break
		}
		hung[u] = true
		wide = wide || it.runes[it.units[u].r] == '\u3000'
	}
	starts := lr.from // (what's left of those at the start is before this)
	// The spaces that are kept at its end, and at its start if that's a
	// paragraph's (where they and what follows are apart).
	tail, end, cont := lr.to, lr.to, false // (tail: the first of them)
	for u := lr.to - 1; u >= lr.from; u-- {
		if it.keptSpace(u) {
			tail = u
		} else if it.units[u].kind == uRune && !hung[u] {
			break
		}
	}
	for end > lr.from && it.units[end-1].kind != uRune {
		end--
	}
	if tail < end && it.isHangSpace(tail) && it.units[tail].it == it.units[end-1].it {
		// (the line ends within their item, or they don't fit)
		cont = end < len(it.units) && it.units[end].kind == uRune && it.units[end].it == it.units[tail].it ||
			it.rangeWidth(lr, indent, true) > avail+eps
	}
	lead := lr.from
	if lr.from == 0 || it.units[lr.from-1].kind == uBreak {
		for u := lr.from; u < tail; u++ {
			if it.keptSpace(u) && it.items[it.units[u].it].wrap && it.runes[it.units[u].r] != '\u3000' && !it.items[it.units[u].it].box.wbr {
				lead = u + 1
			} else if it.units[u].kind == uRune {
				break
			}
		}
	}
	for u := lr.from; u < lr.to; u++ {
		un := it.units[u]
		if un.kind != uRune {
			continue
		}
		in := &it.items[un.it]
		if in.kind == itText && !in.pre && it.runes[un.r] == ' ' {
			hung[u], starts = true, u+1
			continue
		}
		break
	}

	// The root inline box, and the boxes open at the start.
	// The scratch slices are the Layout's, kept between lines.
	boxes := append(l.lnBoxes[:0], lbox{item: -1, parent: -1, s: rs, m: l.metrics(rs), frag: -1})
	cur := 0
	if l.lnBoxOf == nil {
		l.lnBoxOf = map[int]int{}
	}
	boxOf := l.lnBoxOf // an open item → its lbox
	clear(boxOf)
	for _, i := range open {
		in := &it.items[i]
		boxes = append(boxes, lbox{item: i, parent: cur, s: in.s, m: in.m, frag: -1, open: true, cont: true})
		cur = len(boxes) - 1
		boxOf[i] = cur
	}

	started, lastRune := false, -1
	var opens map[int]float32 // the opening marks without their empty half
	for u := lr.to - 1; u >= lr.from && lr.cut > 0; u-- {
		if it.units[u].kind == uRune {
			lastRune = u
			break
		}
	}
	pieces, ws := l.lnPieces[:0], l.lnWs[:0] // (ws: the text pieces', one after another)
	x := indent
	for i := range it.cols { // (those broken before it)
		if c := &it.cols[i]; c.loose && c.open < lr.from && lr.from < c.close {
			if c.lines++; c.lines < len(c.note.Lines) {
				boxes = append(boxes, lbox{item: int(it.units[c.open].it), parent: cur, s: c.note.Style, atomic: true, note: true, col: i, frag: -1})
				ln.notes = append(ln.notes, rubySpot{col: i, x0: x, end: -1})
			}
		}
	}
	for bi := 1; bi < len(boxes) && len(it.clones) > 0; bi++ { // (what a line before opened)
		if bx := &boxes[bi]; !bx.note && clones(it.items[bx.item].box) {
			e := it.items[bx.item].edge
			pieces = append(pieces, linePiece{kind: FragBox, box: bi, item: bx.item, x: x, w: e})
			x += e
		}
	}
	spaces := 0
	just := rs.TextAlign == "justify" || rs.TextAlignLast == "justify"
	var gaps []uint8 // each rune's part of the line's justification
	if just {
		gaps, spaces = it.justify(lr, hung)
		for u := lr.to - 1; u >= lr.from && spaces > 0; u-- { // (the hanging ones have none)
			if it.units[u].kind == uRune {
				for n := int(it.units[u].r) - it.firstRune(lr); len(gaps) <= n; {
					gaps = append(gaps, 0)
				}
				break
			}
		}
	}
	var trail float32 // what hangs at the end
	hasContent := lr.forced
	brk, brkX, brkBox := -1, float32(0), 0 // the forced break: its unit, where it is, what it's in
	rounded := func() {                    // (the last piece, if it's text, is whole)
		if n := len(pieces); n > 0 && pieces[n-1].kind == FragText && !pieces[n-1].oof {
			p := &pieces[n-1]
			if d := up64(p.w) - p.w; d > 0 {
				ws[len(ws)-1] += d
				p.w, x = p.w+d, x+d
			}
		}
	}
	for u := lr.from; u < lr.to; u++ {
		un := it.units[u]
		in := &it.items[un.it]
		if n := len(pieces); un.kind != uRune || n > 0 && pieces[n-1].item != int(un.it) {
			rounded()
		}
		switch un.kind {
		case uBreak:
			brk, brkX, brkBox = u, x, cur
		case uOpen:
			boxes = append(boxes, lbox{item: int(un.it), parent: cur, s: in.s, m: in.m, frag: -1, open: true})
			cur = len(boxes) - 1
			boxOf[int(un.it)] = cur
			pieces = append(pieces, linePiece{kind: FragBox, box: cur, item: int(un.it), x: x, w: in.edge})
			if in.edge != 0 { // (borders above and below alone make no line)
				hasContent = true
			}
			x += in.edge
		case uClose:
			bi, ok := boxOf[in.pair]
			if !ok {
				bi = cur
			}
			pieces = append(pieces, linePiece{kind: FragBox, box: bi, item: int(un.it), x: x, w: in.edge, close: true})
			if in.edge != 0 {
				hasContent = true
			}
			x += in.edge
			boxes[bi].open = false
			if bi > 0 {
				cur = boxes[bi].parent
			}
		case uRubyOpen:
			c := &it.cols[in.pair]
			over := c.hs
			if !started {
				over = 0
			}
			x += c.lead - over
			if c.note.Style.Display.Kind != style.DisplayNone {
				hasContent = true
			}
			boxes = append(boxes, lbox{item: int(un.it), parent: cur, s: in.s, atomic: true, note: true, col: in.pair, frag: -1})
			pieces = append(pieces, linePiece{kind: FragAtomic, box: len(boxes) - 1, item: int(un.it), x: x - c.lead})
			ln.notes = append(ln.notes, rubySpot{col: in.pair, x0: x - c.lead, start: len(pieces) - 1, end: -1, in: c.lead - over, over: over})
		case uRubyClose:
			c := &it.cols[in.pair]
			x += c.trail
			var spot *rubySpot
			for i := range ln.notes {
				if ln.notes[i].col == in.pair {
					ln.notes[i].w = x - ln.notes[i].x0
					spot = &ln.notes[i]
				}
			}
			var past float32
			for v := u + 1; v < lr.to; v++ {
				if k := it.units[v].kind; k == uRune && !hung[v] || k == uRubyOpen {
					past = c.he
					x -= c.he
					break
				}
			}
			if spot != nil {
				spot.end, spot.out, spot.past = len(pieces), c.trail-past, past
			}
		case uOOF:
			pieces = append(pieces, linePiece{oof: true, item: int(un.it), x: x, before: x > indent})
		case uRune:
			if in.kind == itAtomic {
				boxes = append(boxes, lbox{item: int(un.it), parent: cur, s: in.s, atomic: true, frag: -1})
				if r := in.box.Replaced; r != nil && r.Symbol != "" {
					boxes[cur].text = true // (a bullet's as good as written)
				}
				pieces = append(pieces, linePiece{kind: FragAtomic, box: len(boxes) - 1, item: int(un.it), x: x, w: in.aw})
				x += in.aw
				hasContent = true
				continue
			}
			if hung[u] && !it.keptSpace(u) && (!wide || u < starts) {
				continue
			}
			w := it.width(u, x)
			if hung[u] {
				trail += w
			}
			whole := false
			if it.trims != nil {
				if !started {
					d := it.atStart(int(un.r))
					w += d
					whole = d > 0
				}
				if u == lastRune {
					w -= lr.cut
				}
				if it.trims.kind[un.r] == mkOpen && !whole && (it.trims.cut[un.r] || !started && it.atStart(int(un.r)) < 0) {
					if opens == nil {
						opens = map[int]float32{}
					}
					opens[int(un.r)] = in.s.Font.Size / 2
				}
			}
			started = true
			if int(un.r) == soft {
				w += in.hyphen.Width
			}
			if n := len(pieces); n > 0 && pieces[n-1].kind == FragText && !pieces[n-1].oof && pieces[n-1].item == int(un.it) && pieces[n-1].b == int(un.r) &&
				(u != lead || lead == lr.from) && (it.runes[un.r] == '\t' && in.pre) == (it.runes[un.r-1] == '\t' && in.pre) &&
				!(u == tail && (cont || it.levels != nil && it.levels[un.r] != it.base[lr.from])) {
				pieces[n-1].b++
				pieces[n-1].w += w
				ws = append(ws, w)
				pieces[n-1].ws = ws[len(ws)-len(pieces[n-1].ws)-1:]
			} else {
				rounded()
				ws = append(ws, w)
				pieces = append(pieces, linePiece{kind: FragText, box: cur, item: int(un.it), a: int(un.r), b: int(un.r) + 1,
					ws: ws[len(ws)-1:], x: x, w: w, trail: u >= tail})
			}
			boxes[cur].text = true
			hasContent = true
			x += w
		}
	}
	rounded()
	var stillOpen []int
	for bi := cur; bi > 0; bi = boxes[bi].parent {
		stillOpen = append([]int{boxes[bi].item}, stillOpen...)
		for _, c := range it.clones {
			if c.open == boxes[bi].item {
				e := it.items[c.close].edge
				pieces = append(pieces, linePiece{kind: FragBox, box: bi, item: c.close, x: x, w: e, close: true})
				x += e
				boxes[bi].open = false
			}
		}
	}
	width := x
	used := x - trail // (what counts, aligning it)
	if last || lr.forced {
		// The spaces are content, but for those there's no room for.
		used = max(used, min(x, avail))
	}

	// Horizontal alignment.
	align := rs.TextAlign
	if last || lr.forced {
		if rs.TextAlignLast != "" && rs.TextAlignLast != "auto" {
			align = rs.TextAlignLast
		} else if align == "justify" {
			align = "start"
		}
	}
	bd := it.levels != nil && lr.from < len(it.base)
	rtl := rs.Direction == "rtl"
	if bd {
		rtl = it.base[lr.from]%2 == 1 // (unicode-bidi: plaintext's own)
	}
	switch align {
	case "start":
		align = "left"
		if rtl {
			align = "right"
		}
	case "end":
		align = "right"
		if rtl {
			align = "left"
		}
	case "-webkit-left":
		align = "left"
	case "-webkit-right":
		align = "right"
	case "-webkit-center":
		align = "center"
	}
	var shift, perSpace float32
	free := avail - used
	switch align {
	case "right":
		shift = max(0, free)
	case "center":
		shift = max(0, free/2)
	case "justify":
		if spaces > 0 && free > 0 {
			perSpace = free / float32(spaces)
		} else if rtl {
			shift = max(0, free)
		}
	}
	ln.shift, ln.used = shift, used
	if free < 0 && rtl {
		shift = free // (what doesn't fit sticks out at the line's end)
	}
	var segs []boxSeg
	if bd {
		at := shift
		if !rtl {
			at += indent
		} else {
			at -= width - used
		}
		segs = l.bidiLine(it, lr, pieces, boxes, at, perSpace, gaps, ln.notes)
	}

	// Horizontal positions.
	var extra float32 // justification so far
	frags := make([]Frag, 0, len(pieces))
	fragBox := l.lnFragBox[:0] // text fragments' lbox
	for _, sg := range segs {
		// (behind what's in them, outer boxes first)
		boxes[sg.box].frag = len(frags)
		frags = append(frags, Frag{Kind: FragBox, Box: it.items[boxes[sg.box].item].box, X: sg.x0, W: sg.x1 - sg.x0, Start: sg.left, End: sg.right})
		fragBox = append(fragBox, sg.box)
	}
	for _, p := range pieces {
		if p.oof || bd && p.kind == FragBox {
			continue
		}
		px := p.x + shift + extra
		if bd {
			px = p.x
		}
		switch p.kind {
		case FragText:
			in := &it.items[p.item]
			a, b := p.a-in.from, p.b-in.from
			off := slices.Grow(l.lnOff[:0], b-a+1)[:b-a+1] // the shift of each rune's glyphs
			l.lnOff, off[b-a] = off[:0], 0
			var run, w float32
			for i := a; i < b; i++ {
				off[i-a] = run
				d := p.ws[i-a] - in.nat[i]
				if perSpace > 0 {
					d += perSpace * float32(gaps[in.from+i-it.firstRune(lr)])
				}
				run += d
				w += in.nat[i] + d
			}
			if in.rtl {
				// Right to left, it moves by what's added to the clusters
				// after its own (its own goes on its right, as spacing does
				// left to right; a cluster's width is its last rune's).
				end, next := run, run // what's added before the cluster's end, and before rune i+1
				for i := b - a - 1; i >= 0; i-- {
					if in.nat[a+i] != 0 {
						end = next
					}
					next, off[i] = off[i], run-end
				}
			}
			for _, t := range in.tall {
				if t.from < b && t.to > a {
					bx := &boxes[p.box]
					if bx.tall {
						bx.up, bx.down = max(bx.up, t.up), max(bx.down, t.down)
					} else {
						bx.tall, bx.up, bx.down = true, t.up, t.down
					}
				}
			}
			f := Frag{Kind: FragText, Box: in.box, X: px, W: w, RTL: in.rtl, Ascent: in.m.a, Metrics: in.m.tm}
			f.H = in.m.a + in.m.d
			// Measuring, the text's glyphs aren't needed: it will be laid
			// out again where it goes.
			if l.measuring == 0 {
				f.Text = string(it.runes[p.a:p.b])
				f.Src, f.C0 = it.src[p.a:p.b], int32(a)
				if n := len(f.Src); n > 0 && f.Src[n-1] >= 0 {
					if in.ends != nil {
						f.SrcEnd = in.ends[p.b-1-in.from]
					} else {
						f.SrcEnd = f.Src[n-1] + int32(max(1, utf16.RuneLen(it.runes[p.b-1])))
					}
				}
			}
			if l.measuring == 0 && emphasized(in.s) {
				f.mark = l.markOf(in.s, in.m, in.box)
			}
			if in.line != nil && l.measuring == 0 {
				x0 := float32(math.MaxFloat32)
				for i := a; i < b; i++ {
					x0 = min(x0, in.gx0[i])
				}
				gs := in.line.Glyphs
				if in.ordered == 0 {
					in.ordered = 1
					for i := 1; i < len(gs); i++ {
						if gs[i].Cluster < gs[i-1].Cluster {
							in.ordered = 2
							break
						}
					}
				}
				if in.ordered == 1 {
					// Just this range's glyphs (else each line would look
					// at all of a paragraph's).
					i := sort.Search(len(gs), func(i int) bool { return gs[i].Cluster >= a })
					j := i + sort.Search(len(gs)-i, func(k int) bool { return gs[i+k].Cluster >= b })
					gs = gs[i:j]
					f.Glyphs = make([]text.Glyph, 0, len(gs))
				}
				for _, g := range gs {
					if g.Cluster < a || g.Cluster >= b {
						continue
					}
					if r := it.runes[in.from+g.Cluster]; invisible(r) || r == '\u00ad' || r == '\u200b' {
						continue
					}
					g.X = g.X - x0 + off[g.Cluster-a]
					if d := opens[in.from+g.Cluster]; d > 0 {
						g = g.Nudge(-d)
					}
					if d := it.spread.lead[in.from+g.Cluster]; d > 0 {
						g = g.Nudge(d)
					}
					f.Glyphs = append(f.Glyphs, g)
				}
				if in.rtl {
					slices.Reverse(f.Glyphs)
				}
				if p.b-1 == soft {
					hs := slices.Clone(in.hyphen.Glyphs)
					for k := range hs {
						if hs[k].Cluster = b - 1; !in.rtl {
							hs[k].X += w - in.hyphen.Width
						}
					}
					f.Glyphs = append(f.Glyphs, hs...)
				}
			}
			extra += w - p.w
			frags = append(frags, f)
			fragBox = append(fragBox, p.box)
		case FragAtomic:
			b := it.items[p.item].box
			frags = append(frags, Frag{Kind: FragAtomic, Box: b, X: px + b.M[3]})
			fragBox = append(fragBox, p.box)
			boxes[p.box].frag = len(frags) - 1
		case FragBox:
			bx := &boxes[p.box]
			b := it.items[p.item].box
			if !p.close {
				bx.x0 = px + b.M[3]
				bx.frag = len(frags)
				frags = append(frags, Frag{Kind: FragBox, Box: b, Start: !b.NoStart})
				fragBox = append(fragBox, p.box)
			} else {
				if bx.frag < 0 { // opened on an earlier line
					bx.frag = len(frags)
					frags = append(frags, Frag{Kind: FragBox, Box: b})
					fragBox = append(fragBox, p.box)
					bx.x0 = indent + shift
				}
				bx.x1 = px + p.w - b.M[1]
				frags[bx.frag].End = !b.NoEnd
			}
		}
	}
	for bi := 1; bi < len(boxes); bi++ {
		bx := &boxes[bi]
		if bx.atomic || bd {
			continue
		}
		if bx.frag < 0 { // open across the whole line
			bx.frag = len(frags)
			frags = append(frags, Frag{Kind: FragBox, Box: it.items[bx.item].box})
			fragBox = append(fragBox, bi)
			bx.x0 = indent + shift
		}
		if bx.open {
			bx.x1 = width + shift + extra
		}
	}

	// Vertical alignment.
	for bi := range boxes {
		bx := &boxes[bi]
		if bx.atomic {
			b := it.items[bx.item].box
			mh := b.H + b.M[0] + b.M[2]
			base := mh
			if at := b.lineBase(); at >= 0 {
				base = b.M[0] + at
			} else if rs.Standing != "" {
				base = mh / 2 // (centred on a vertical line)
			}
			bx.top, bx.bot = -base, mh-base
		} else {
			bx.lh = bx.m.lineHeight(bx.s)
			up, down := leaded(bx.m.a, bx.m.d, bx.lh)
			if bx.tall {
				up, down = max(up, bx.up), max(down, bx.down)
			}
			bx.top, bx.bot = -up, down
			if bi > 0 {
				bx.edges = hasEdgesH(it.items[bx.item].box)
			}
		}
		if bi == 0 {
			continue
		}
		p := &boxes[bx.parent]
		va := bx.s.VerticalAlign
		switch va.Keyword {
		case "":
			h := bx.lh
			if bx.atomic {
				h = l.metrics(bx.s).lineHeight(bx.s)
			}
			bx.shift = p.shift - va.Length.Resolve(h)
		case "sub":
			bx.shift = p.shift + p.s.Font.Size/5 + 1
		case "super":
			bx.shift = p.shift - (p.s.Font.Size/3 + 1)
		case "text-top":
			bx.shift = p.shift - p.m.a - bx.top
		case "text-bottom":
			bx.shift = p.shift + p.m.d - bx.bot
		case "middle":
			bx.shift = p.shift - p.m.tm.XHeight/2 - (bx.top+bx.bot)/2
		case "top", "bottom":
			bx.aligned = va.Keyword
		default:
			bx.shift = p.shift
		}
		if bx.aligned == "" && p.aligned != "" {
			bx.aligned = "in"
			bx.shift -= anchorShift(boxes, bx.parent)
		}
	}
	quirks := l.Quirks || l.LineQuirks
	// In quirks mode a line holding only a <br> is as tall as the
	// block's strut; one with something else in it isn't.
	onlyBreak := lr.forced
	for bi := range boxes {
		if boxes[bi].text || boxes[bi].atomic {
			onlyBreak = false
		}
	}
	broken := -1 // the box a <br> ends it in, which counts there as text does
	var br *style.Style
	if quirks && brk >= 0 {
		if in := &it.items[it.units[brk].it]; in.box.Kind == Break {
			broken, br = brkBox, in.s
			for i := range boxes { // (not with something else in it there)
				if !boxes[i].text && !boxes[i].atomic {
					continue
				}
				at := i
				for at > broken {
					at = boxes[at].parent
				}
				if at == broken {
					broken = -1
					break
				}
			}
		}
	}
	var top, bot float32
	first := true
	for bi := range boxes {
		bx := &boxes[bi]
		if bx.aligned != "" || bx.note {
			continue
		}
		if quirks && !bx.atomic && !bx.text && !bx.edges && bi != broken && !(bi == 0 && onlyBreak && br == nil) {
			continue
		}
		t, b := bx.shift+bx.top, bx.shift+bx.bot
		if bi == broken && onlyBreak { // (on a line by itself, it's as tall as it is)
			m := bx.m
			up, down := leaded(m.a, m.d, m.lineHeight(br))
			t, b = bx.shift-up, bx.shift+down
		}
		if first {
			top, bot, first = t, b, false
		} else {
			top, bot = min(top, t), max(bot, b)
		}
	}
	// Boxes aligned to the line's top or bottom (with what's in them).
	for bi := range boxes {
		bx := &boxes[bi]
		if bx.aligned != "top" && bx.aligned != "bottom" {
			continue
		}
		t, b := subtreeExtent(boxes, bi)
		h := b - t
		if first {
			top, bot, first = 0, h, false
		}
		if bot-top < h {
			if bx.aligned == "top" {
				bot = top + h
			} else {
				top = bot - h
			}
		}
	}
	for bi := range boxes {
		bx := &boxes[bi]
		if bx.aligned != "top" && bx.aligned != "bottom" {
			continue
		}
		t, b := subtreeExtent(boxes, bi)
		switch bx.aligned {
		case "top":
			moveSubtree(boxes, bi, top-t)
		case "bottom":
			moveSubtree(boxes, bi, bot-b)
		}
	}
	if first || !hasContent {
		top, bot = 0, 0
	}
	for i := range pieces {
		if p := &pieces[i]; p.kind == FragText && !p.oof {
			in, bx := &it.items[p.item], &boxes[p.box]
			u, d := l.emsOf(in, p.a-in.from, p.b-in.from)
			bx.ems = [2]float32{max(u, bx.ems[0]), max(d, bx.ems[1])}
		}
	}
	if len(ln.notes) > 0 {
		l.placeNotes(it, boxes, pieces)
	}
	ln.Empty = !hasContent
	baseline := -top
	ln.H = bot - top
	ln.Baseline = baseline
	if hasContent {
		ln.room = l.room(it, boxes, top, bot)
	}
	for i := range ln.notes {
		for bi := range boxes {
			if boxes[bi].note && boxes[bi].col == ln.notes[i].col {
				ln.notes[i].y = baseline + boxes[bi].shift
			}
		}
		if ln.notes[i].w == 0 { // (the column goes on)
			ln.notes[i].w = width - ln.notes[i].x0
		}
		if !bd {
			ln.notes[i].x0 += shift
		}
	}

	// Vertical positions.
	for i := range frags {
		f := &frags[i]
		bx := &boxes[fragBox[i]]
		switch f.Kind {
		case FragText:
			f.Baseline = baseline + bx.shift
			f.Y = f.Baseline - f.Ascent
		case FragAtomic:
			b := f.Box
			f.Y = baseline + bx.shift + bx.top + b.M[0]
			f.W, f.H = b.W, b.H
		case FragBox:
			s := f.Box.Style
			bt, bb := sideW(s, 0), sideW(s, 2)
			pt, pb := max(0, s.Padding[0].Resolve(avail)), max(0, s.Padding[2].Resolve(avail))
			if !bd {
				f.X = bx.x0
				f.W = bx.x1 - bx.x0
			}
			ma, md := bx.m.a, bx.m.d
			if t := trimsOf(s); t != 0 {
				over, under := l.edgeMetrics(bx.s)
				if startsUnder(f.Box) {
					t = t&trimStart<<1 | t&trimEnd>>1
				}
				if t&trimStart != 0 {
					ma = over
				}
				if t&trimEnd != 0 {
					md = under
				}
			}
			f.Y = baseline + bx.shift - ma - pt - bt
			f.H = ma + md + pt + pb + bt + bb
			if ln.Empty { // (no height)
				f.Y, f.H = 0, 0
			}
		}
	}
	for _, p := range pieces {
		if p.oof {
			b := it.items[p.item].box
			b.staticLine, b.lineX, b.staticBelow = ln, p.x+shift, false
			if bd {
				b.lineX = p.x
			}
			if !b.Style.WasInline && p.before {
				// A block: after what's on the line, it starts the next.
				b.lineX, b.staticBelow = 0, true
				if rtl {
					b.lineX = avail
				}
			}
			b.staticAlign, b.staticSpace, b.staticSafe = [2]float32{}, [2]float32{}, [2]uint8{}
			if p.rtl || rtl && b.staticBelow {
				b.staticAlign[0] = 1 // (its right edge is there)
			}
			b.lineAlign = b.staticAlign[0]
		}
	}
	if lr.forced && brk >= 0 {
		un := it.units[brk]
		b, bx := it.items[un.it].box, &boxes[brkBox]
		m, at := l.metrics(it.items[un.it].s), brkX+shift+extra
		if rtl {
			at = shift - (width - used)
		}
		f := Frag{Kind: FragBreak, Box: b, X: at, Y: baseline + bx.shift - m.a, H: m.a + m.d}
		if b.Kind == Text && l.measuring == 0 {
			f.Text, f.Src, f.SrcEnd = "\n", []int32{un.r}, un.r+1
		}
		frags = append(frags, f)
	}
	if width > used {
		ln.hangs, ln.lo, ln.hi = true, float32(math.Inf(-1)), shift+used+extra
		if rtl {
			ln.lo, ln.hi = shift, float32(math.Inf(1))
		}
	}
	ln.Frags = frags
	clear(pieces) // the widths they hold
	l.lnBoxes, l.lnPieces, l.lnFragBox, l.lnWs = boxes[:0], pieces[:0], fragBox[:0], ws[:0]
	return ln, stillOpen
}

// anchorShift is the shift of the top- or bottom-aligned box a box sits
// in, so its own shift can be made relative to it.
func anchorShift(boxes []lbox, i int) float32 {
	for i > 0 && boxes[i].aligned == "in" {
		i = boxes[i].parent
	}
	return boxes[i].shift
}

// subtreeExtent is the extent of box i with the boxes inside it.
func subtreeExtent(boxes []lbox, i int) (top, bot float32) {
	top, bot = boxes[i].shift+boxes[i].top, boxes[i].shift+boxes[i].bot
	for j := i + 1; j < len(boxes); j++ {
		if inside(boxes, j, i) && !boxes[j].note {
			top, bot = min(top, boxes[j].shift+boxes[j].top), max(bot, boxes[j].shift+boxes[j].bot)
		}
	}
	return top, bot
}

func moveSubtree(boxes []lbox, i int, d float32) {
	boxes[i].shift += d
	for j := i + 1; j < len(boxes); j++ {
		if inside(boxes, j, i) {
			boxes[j].shift += d
		}
	}
}

func inside(boxes []lbox, j, i int) bool {
	for p := boxes[j].parent; p >= 0; p = boxes[p].parent {
		if p == i {
			return true
		}
	}
	return false
}

func sideW(s *style.Style, i int) float32 {
	if s.Border[i].Style == "none" || s.Border[i].Style == "hidden" {
		return 0
	}
	return s.Border[i].Width
}

// hasEdgesH says whether an inline box has padding or borders at its
// ends (quirks mode lines count those, not the ones above and below).
func hasEdgesH(b *Box) bool {
	s := b.Style
	return sideW(s, 1) > 0 || sideW(s, 3) > 0 || s.Padding[1].Resolve(0) > 0 || s.Padding[3].Resolve(0) > 0
}
