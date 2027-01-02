package layout

import (
	"fmt"
	"math"
	"slices"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The box tree kept from layout to layout (Layout.Lay), so that a small
// change to a big page costs what the change does and not what the page
// does.
//
// An element that isn't marked (dom.BoxDirty), nor anything under it, has
// the very box it had, with all that's in it: the builder hands it back,
// and makes anew only the elements that changed and those they're in.
// Laying out, a box remembers what it was last laid out in (layKey) and
// what came of it (layOut): asked for the same again, there's nothing to
// do. Measured at another size, it says what it was at that size if it
// remembers (laid), its content left as it is.
//
// What a box remembers is so only while nothing in it is laid out
// otherwise: laying a box out, or measuring what's in it, makes those
// it's in forget (forget). Placing (place) keeps the positions relative
// to the box they're in beside those in the document, and what hasn't
// moved isn't placed again.
//
// Vertical writing modes turn the tree itself about (vertical.go): a page
// with any is made afresh each time.

// era is a stretch of a Memo's layouts that a box can be kept through.
type era struct{ _ byte }

// origin is what a kept box was made of, besides its element.
type origin struct {
	marks   int  // (note)
	grouped bool // they were in a group
	era     *era
	round   int // the last Lay that made or used it
	styles  [8]*style.Style
	deco    []Deco
	// in is the counters it was made among (hashed), and out what it left
	// them as, if that's otherwise (left).
	in   uint64
	out  []scope
	quot int
	left bool
	// rep is what it showed when made (replaced elements), images what
	// the sizes of its pictures were.
	rep    Replaced
	images [6]int
	// shown are the images styles put in it, as they were.
	shown  []shownImage
	shaped int // its shape's picture (shapeReady)
}

// scope is a counter's values, outermost first.
type scope struct {
	name string
	st   []counter
}

// layKey is what laying a box out depends on, besides what's in it.
type layKey struct {
	style      *style.Style
	ctx        uint64
	cbW, cbH   float32
	fw, fh     float32 // forced (-1: not)
	room       float32 // roomH (-1: none)
	beside     float32 // (-1: none)
	over       float32 // the room above it its first line's marks may use (-1: it has none)
	hang       uint64  // hangKey
	tables     int
	root, free bool // free: forced to a height that isn't definite
	sizing     bool // it's a cell being sized, or in one
	given      uint8
}

// layOut is what laying it out made of the box itself.
type layOut struct {
	w, h, base, last float32
	up               float32
	across           [2]float32
	m, b, p          [4]float32
	rel              [2]float32
	top, bottom      mstrut
	alone            mstrut
	through          bool
	maths            *mathMade
	below            float32
}

type laid struct {
	key layKey
	out layOut
}

// kept is what a box remembers of its layouts.
type kept struct {
	last laid
	ok   bool // what's in the box is laid out as last says
	full bool // with its text's glyphs, not only measured
	// sizes are what it was, measured or laid out, at the last few keys.
	sizes  []laid
	pref   [2]float32
	prefOK bool
	want   colw // what it wants of its column, a cell in wantOf
	wantOf *style.Style
	tall   []tallAt // an item's heights, at the last few widths it was asked for
}

// tallAt is how tall an item of signature sig is, w wide in what cbUsed
// says.
type tallAt struct {
	sig          uint64
	w, cw, ch, h float32
}

const keptTalls = 3

// tallWas is how tall b was at at, if it's remembered.
func (b *Box) tallWas(at tallAt) (float32, bool) {
	if b.kept != nil {
		for _, t := range b.kept.tall {
			if t.sig == at.sig && t.w == at.w && t.cw == at.cw && t.ch == at.ch {
				return t.h, true
			}
		}
	}
	return 0, false
}

// tallIs remembers it.
func (b *Box) tallIs(at tallAt) {
	if b.kept == nil {
		b.kept = &kept{}
	}
	r := b.kept
	if len(r.tall) < keptTalls {
		r.tall = append(r.tall, tallAt{})
	}
	copy(r.tall[1:], r.tall)
	r.tall[0] = at
}

const keptSizes = 6

func (b *Box) layOut() layOut {
	return layOut{b.W, b.H, b.Baseline, b.LastBaseline, b.lineUp, b.across, b.M, b.B, b.P, b.rel, b.top, b.bottom, b.topAlone, b.selfCollapse, b.maths, b.below}
}

func (b *Box) setOut(o *layOut) {
	b.W, b.H, b.Baseline, b.LastBaseline, b.lineUp, b.across, b.M, b.B, b.P, b.rel = o.w, o.h, o.base, o.last, o.up, o.across, o.m, o.b, o.p, o.rel
	b.top, b.bottom, b.topAlone, b.selfCollapse = o.top, o.bottom, o.alone, o.through
	b.maths, b.below = o.maths, o.below
}

// layKeyOf is what laying b out goes by; false if that can't be told.
func (l *Layout) layKeyOf(b *Box, cbW, cbH float32, root bool, fc *floats, by float32) (layKey, bool) {
	if !l.signed || l.turned || l.whole > 0 || b.sig == 0 || b.Replaced != nil || b.coll != nil || b.foreign != nil || isSubgrid(b) {
		return layKey{}, false
	}
	if fc != nil && !bfcRoot(b, root) && (b.meets != 0 || b.leaks || len(fc.list) > 0 && (b.neg || fc.bottom() > by)) {
		return layKey{}, false // (floats beside it, or its own reach out)
	}
	k := layKey{style: b.Style, cbW: cbW, cbH: cbH, fw: -1, fh: -1, room: -1, beside: -1, over: -1, root: root, free: b.indefH, sizing: b.sizing || b.Parent != nil && b.Parent.sizing, given: b.given, tables: l.tables, hang: l.hangKey(b)}
	if b.forced != nil {
		k.fw, k.fh = b.forced[0], b.forced[1]
	}
	if b.roomH != nil {
		k.room = *b.roomH
	}
	if b.marksUp {
		if b.Parent != nil && !b.ahead {
			b.Parent.marksUp = true // (it may be another than it was)
		}
		k.over = max(0, b.above) + b.before
	}
	if b.beside != nil {
		k.beside = *b.beside
	}
	if p := b.Parent; p != nil && p.Style != nil {
		k.ctx = mix(mixStr(mixStr(mixStr(1, p.Style.TextAlign), p.Style.Direction), p.Style.JustifyItems), uint64(p.Style.Display.Kind))
	}
	k.ctx = l.mathCtx(b, mixB(tableCtx(b, k.ctx), b.legend))
	return k, true
}

// tableCtx is h, with what a table in b (if there's one) looks at of what
// it's in to size its columns: scalesColumns.
func tableCtx(b *Box, h uint64) uint64 {
	if !b.tabs {
		return h
	}
	for x := b.Parent; x != nil; x = x.Parent {
		if s := x.Style; s != nil {
			h = mixB(mix(mix(h, uint64(s.Display.Kind)), uint64(s.Width.Kind)), s.Width.HasPct())
			h = mix(mixStr(mixStr(h, s.Float), s.Position), uint64(attrSpan(x, "colspan", 1)))
		}
	}
	return h
}

// recall says whether b, with what's in it, needn't be laid out by k:
// it's so already, or it's only measured, and what it comes to is known.
func (l *Layout) recall(b *Box, k layKey) bool {
	r := b.kept
	if r == nil {
		return false
	}
	if r.ok && r.last.key == k && (r.full || l.measuring > 0) {
		b.setOut(&r.last.out)
		forgetUp(b)
		return true
	}
	if l.measuring > 0 && dk(b) != style.DisplayTableCell {
		// (a cell's content is looked at, once measured)
		for i := range r.sizes {
			if r.sizes[i].key == k {
				b.setOut(&r.sizes[i].out)
				forgetUp(b)
				return true
			}
		}
	}
	return false
}

// remember notes that b's laid out by k.
func (l *Layout) remember(b *Box, k layKey) {
	r := b.kept
	if r == nil {
		r = &kept{}
		b.kept = r
	}
	r.last, r.ok, r.full = laid{k, b.layOut()}, true, l.measuring == 0
	for i := range r.sizes {
		if r.sizes[i].key == k {
			r.sizes[i] = r.last
			return
		}
	}
	if len(r.sizes) >= keptSizes {
		copy(r.sizes, r.sizes[1:])
		r.sizes = r.sizes[:keptSizes-1]
	}
	r.sizes = append(r.sizes, r.last)
}

// forget: b, or what's in it, is about to be laid out or measured some
// other way, so that what b and those it's in were isn't so.
func forget(b *Box) {
	if b.kept != nil {
		b.kept.ok = false
	}
	forgetUp(b)
}

func forgetUp(b *Box) {
	for !b.ahead && !isAbs(b) { // (what's in one is laid out on its own, after)
		if b = b.Parent; b == nil {
			return
		}
		if b.kept != nil {
			b.kept.ok = false
		}
	}
}

// unlay readies a box laid out and placed for laying out again: what its
// layout sets of its children is as it was before any.
func (b *Box) unlay() {
	if !b.placed {
		return
	}
	b.placed, b.late, b.lateIn = false, false, false
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			c.X, c.Y, c.staticLine = 0, 0, nil
			c.sub, c.subLines, c.shims = [2]*subgridTracks{}, [2]int{}, nil
			if c.Kind == Inline {
				kids(c)
			}
		}
	}
	kids(b)
}

// unlayParts is unlay for the rows, columns and their groups in table (or
// group) b, which it lays out itself.
func (b *Box) unlayParts() {
	for _, c := range b.Children {
		if k := dk(c); c.Kind == Block && (isRowGroup(k) || isColumn(k) || k == style.DisplayTableRow) {
			c.unlay()
			c.unlayParts()
		}
	}
}

// unplace makes the positions of what's in b relative to it again.
func (b *Box) unplace() {
	if !b.placed {
		return
	}
	b.placed, b.late, b.lateIn = false, false, false
	lines := func(ls []*Line) {
		for _, ln := range ls {
			ln.X, ln.Y = ln.rx, ln.ry
			for i := range ln.Frags {
				f := &ln.Frags[i]
				f.X, f.Y, f.Baseline = f.rx, f.ry, f.rb
			}
		}
	}
	lines(b.Lines)
	if b.Marker != nil {
		lines(b.Marker.Lines)
	}
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			if c.Kind == Block && !isAbs(c) {
				c.X, c.Y = c.rx, c.ry
			} else if c.Kind == Inline {
				kids(c)
			}
		}
	}
	kids(b)
}

// kidAt is where child c is in b, and lineAt where line ln is, before b's
// placed or after.
func (b *Box) kidAt(c *Box) (x, y float32) {
	if b.placed {
		return c.rx, c.ry
	}
	return c.X, c.Y
}

func (b *Box) lineAt(ln *Line) (x, y float32) {
	if b.placed {
		return ln.rx, ln.ry
	}
	return ln.X, ln.Y
}

// about works out, from b's children, what's said of all that's in it.
func (b *Box) about() {
	b.abs, b.neg, b.leaks, b.tabs, b.count = false, false, false, b.Style != nil && isTable(b), 1
	b.firsts = b.line != nil
	for _, c := range b.Children {
		b.count += c.count
		b.abs = b.abs || c.abs || isAbs(c)
		b.tabs = b.tabs || c.tabs
		b.firsts = b.firsts || c.firsts
		b.neg = b.neg || c.neg || c.Kind == Block && c.Style != nil && negative(c.Style)
		switch c.Kind {
		case Inline:
			b.leaks = b.leaks || c.leaks
		case Block:
			b.leaks = b.leaks || isFloat(c) || c.leaks && !outOfFlow(c) && !bfcRoot(c, false)
		}
	}
}

// negative says whether a margin above or below may be.
func negative(s *style.Style) bool {
	for _, m := range [2]*style.Length{&s.Margin[0], &s.Margin[2]} {
		if !m.IsAuto() && (m.Resolve(0) < 0 || m.Resolve(100) < 0 || m.Resolve(1e5) < 0) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ building --

// Lay builds doc's box tree and lays it out in a viewport w by h, as
// BuildWith and Run do, keeping (with a Memo) the boxes of the last Lay
// that are as they were. The page before shouldn't be used after: its
// boxes are this one's.
func (l *Layout) Lay(doc *dom.Document, resolve func(string) string, env css.Env, value func(*dom.Node) (string, bool), w, h float32) *Page {
	m := l.Memo
	root := doc.DocumentElement()
	l.viewUnits(doc, root, w, h)
	if m == nil || root == nil {
		return l.Run(buildFor(l, doc, resolve, env, value), w, h)
	}
	m.resizing.lay(w)
	check := m.Check
	m.Check = false // (the whole is compared instead)
	defer func() { m.Check = check }()
	defer l.holdImages()()
	if resolve == nil {
		resolve = func(s string) string { return s }
	}
	l.laying = true
	defer func() { l.laying = false }()
	var pg *Page
	for {
		if m.era == nil {
			m.era = &era{}
		}
		m.round++
		m.reused, m.held = 0, 0
		b := &builder{doc: doc, counters: map[string][]counter{}, resolve: resolve, env: env, valueOf: value, keep: m, l: l}
		b.refresh()
		r := b.root(root)
		pg = l.Run(r, w, h)
		if !l.turned && (r == nil || r.vprin == nil) {
			break
		}
		// (turned about: of use to no other layout, nor this one if it
		// has boxes that weren't)
		m.era = nil
		if m.reused == 0 {
			break
		}
	}
	doc.Root.ClearBoxes(func(n *dom.Node) {
		if o, _ := n.Box.(*Box); o != nil && o.made.round != m.round {
			n.Box, o.Parent = nil, nil // (it changed unseen: made when it's shown)
		}
	})
	for i, o := range m.olds {
		o.Parent, m.olds[i] = nil, nil // (it would hold on to the tree it was in)
	}
	m.olds = m.olds[:0]
	pg.unlettered = !m.letters
	pg.nodes, pg.check = !l.turned && pg.Root != nil, check
	if check {
		l.checkLay(pg, buildFor(l, doc, resolve, env, value))
	}
	return pg
}

// root is the root element's box, normalized.
func (b *builder) root(n *dom.Node) *Box {
	boxes := b.element(n, nil)
	if len(boxes) == 0 {
		return nil
	}
	r := boxes[0]
	r.Parent = nil
	if r.Kind != Block {
		r.Kind = Block
	}
	normalize(r)
	return r
}

// kept is n's box from the last layout, if it's as it would be made now.
func (b *builder) kept(n *dom.Node, c *style.Computed, deco []Deco) *Box {
	if n.Dirty&dom.BoxDirty != 0 || b.letter != nil || b.line != nil { // (what it's in may have its first letter or line in it)
		return nil
	}
	o, _ := n.Box.(*Box)
	if o == nil || o.made.era != b.keep.era || o.made.styles != stylesOf(c) || !slices.Equal(o.made.deco, deco) {
		return nil
	}
	if o.made.in != b.counts() {
		return nil
	}
	if o.made.marks > 0 && (b.group != nil || o.made.grouped) {
		return nil // (its ::scroll-markers are for the group to have)
	}
	b.marks += o.made.marks
	if o.made.left {
		clear(b.counters)
		for _, s := range o.made.out {
			b.counters[s.name] = slices.Clone(s.st)
		}
		b.quotes = o.made.quot
	}
	o.made.round = b.keep.round
	// As a box just made is, to what puts it in its parent.
	o.Parent, o.inInline, o.inPieces, o.staticLine = nil, nil, nil, nil
	o.X, o.Y, o.sub, o.subLines, o.shims = 0, 0, [2]*subgridTracks{}, [2]int{}, nil
	o.setOut(&layOut{})
	b.keep.reused++
	b.keep.held += o.count
	return o
}

func stylesOf(c *style.Computed) [8]*style.Style {
	return [...]*style.Style{c.Style, c.Before, c.After, c.Marker, c.Check, c.Icon, c.Letter, c.Line}
}

// note keeps what n's made of for the next layout; in is what the
// counters were (counts) before it; lettered says it was made with a
// first letter or line to find for what it's in; marks is how many
// ::scroll-markers in it went to a group outside it (or had none).
func (b *builder) note(n *dom.Node, c *style.Computed, deco []Deco, in uint64, lettered bool, marks int, out []*Box) {
	if o, _ := n.Box.(*Box); o != nil {
		b.keep.olds = append(b.keep.olds, o)
		n.Box = nil
	}
	if len(out) != 1 || lettered {
		return
	}
	o := out[0]
	if o.Node != n || o.Pseudo != "" || o.Kind != Block && o.Kind != Atomic {
		return
	}
	o.made = &origin{era: b.keep.era, round: b.keep.round, styles: stylesOf(c), deco: deco, in: in, marks: marks, grouped: b.group != nil}
	if b.counts() != in {
		o.made.left, o.made.quot = true, b.quotes
		for name, st := range b.counters {
			if len(st) > 0 {
				o.made.out = append(o.made.out, scope{name, slices.Clone(st)})
			}
		}
	}
	n.Box = o
	if s := o.Style.Outside; s != nil && s.Image != nil && s.Image.URL != "" {
		b.sized(s.Image.URL)
		o.made.shaped = b.l.shapeReady(o)
	}
	o.made.shown = b.pictures
	if r := o.Replaced; r != nil {
		o.made.rep = *r
		if r.URL != "" && !IsCanvasURL(r.URL) || r.Held || n.Is(atom.Video) || n.Is(atom.Img) || fieldSized(o.Style) {
			b.keep.watched = append(b.keep.watched, o)
			return
		}
	}
	if len(b.pictures) > 0 {
		b.keep.watched = append(b.keep.watched, o)
	}
}

// counts is a hash of the counters, and how deep in quotes it is.
func (b *builder) counts() uint64 {
	h := uint64(b.quotes) + uint64(b.scope)<<32
	if b.shut {
		h++
		h <<= 1
	}
	for name, st := range b.counters {
		if len(st) == 0 {
			continue
		}
		x := mixStr(1, name)
		for _, c := range st {
			x = mix(mix(x, uint64(int64(c.v))), uint64(c.depth))
		}
		h += x
	}
	return h
}

// refresh marks the replaced elements that show something else than they
// did, or as big, which nothing marked: an image came, or another of its
// srcset's is right now, or a field is as wide as what's in it.
func (b *builder) refresh() {
	was := b.keep.watched
	b.keep.watched = was[:0]
	for _, o := range was {
		n := o.Node
		if n.Box != any(o) || o.made.era != b.keep.era {
			continue
		}
		if !displayed(n) {
			n.MarkBox() // (nobody's watching it now: made again when it is)
			continue
		}
		if o.Replaced != nil && (o.made.rep != b.now(o) || o.made.images != b.l.imageSizes(o)) || b.imagesMoved(o.made.shown) || o.made.shaped != 0 && o.made.shaped != b.l.shapeReady(o) {
			n.MarkBox()
			continue // (watched again once it's made)
		}
		b.keep.watched = append(b.keep.watched, o)
	}
	clear(was[len(b.keep.watched):])
}

// now is what a replaced element shows now.
func (b *builder) now(o *Box) Replaced {
	n := o.Node
	if n.Namespace == "svg" && !o.svgRefs {
		return o.made.rep // (it's all in it, and it isn't marked)
	}
	if r := b.replaced(n, o.Style); r != nil {
		return *r
	}
	return Replaced{}
}

// displayed says whether n is in the document, and in nothing that isn't
// displayed.
func displayed(n *dom.Node) bool {
	for x := n; x != nil; x = dom.FlatParent(x) {
		if x.Type == dom.DocumentNode {
			return true
		}
		if x.Type == dom.ElementNode {
			if c := style.Of(x); c == nil || c.Display.Kind == style.DisplayNone {
				return false
			}
		}
	}
	return false
}

// imageSizes are the sizes of what a replaced box shows, as they're known
// (its image's and its video's), which its layout goes by.
func (l *Layout) imageSizes(b *Box) (s [6]int) {
	one := func(at, w, h int, ok bool) {
		s[at], s[at+1] = w, h
		if ok {
			s[at+2] = 1
		}
	}
	if r := b.Replaced; r.URL != "" && !r.Held && l.Images != nil && !IsCanvasURL(r.URL) {
		w, h, ok := l.Images(r.URL)
		one(0, w, h, ok)
	}
	w, h, ok := l.videoSize(b)
	one(3, w, h, ok)
	return s
}

// ------------------------------------------------------------ checking --

// Differ says how pages a and b of the same document, laid out apart,
// differ ("": they don't, by more than by).
func Differ(a, b *Page, by float32) string {
	a.settled()
	b.settled()
	if s := differ([]float32{a.W, a.H, a.Width, a.Height, a.Left}, []float32{b.W, b.H, b.Width, b.Height, b.Left}, by); s != "" {
		return "page: " + s
	}
	if (a.Root == nil) != (b.Root == nil) {
		return "a root, or none"
	}
	if a.Root == nil {
		return ""
	}
	return boxDiffers(a.Root, b.Root, by)
}

func differ(a, b []float32, by float32) string {
	for i := range a {
		if d := abs32(a[i] - b[i]); d > by || math.IsNaN(float64(d)) && a[i] != b[i] {
			return fmt.Sprintf("%v, not %v", a, b)
		}
	}
	return ""
}

func boxDiffers(a, b *Box, by float32) string {
	who := func(s string) string {
		name := "-"
		if n := a.Element(); n != nil {
			name = n.Tag + "#" + n.Attr("id") + "." + n.Attr("class")
		}
		return fmt.Sprintf("%s %s (kind %d): %s", name, a.Pseudo, a.Kind, s)
	}
	if a.Kind != b.Kind || a.Node != b.Node || a.Pseudo != b.Pseudo || a.Anonymous != b.Anonymous || a.Text != b.Text || len(a.Children) != len(b.Children) ||
		len(a.inInline) != len(b.inInline) || !slices.Equal(a.Deco, b.Deco) {
		return who(fmt.Sprintf("another box: kind %d, %d children, not %d; decorations %v, not %v", b.Kind, len(a.Children), len(b.Children), a.Deco, b.Deco))
	}
	shows := func(r *Replaced) (v Replaced) {
		if r != nil {
			v = *r
			v.Loaded = false // (whether its size was asked for)
		}
		return v
	}
	if (a.Replaced == nil) != (b.Replaced == nil) || shows(a.Replaced) != shows(b.Replaced) {
		return who(fmt.Sprintf("shows %+v, not %+v", a.Replaced, b.Replaced))
	}
	if b.placed {
		if s := differ(a.numbers(), b.numbers(), by); s != "" {
			return who("x y w h, baselines, margins, borders, padding: " + s)
		}
		if s := linesApart(a.Lines, b.Lines, by); s != "" {
			return who(s)
		}
		if a.Marker != nil && b.Marker != nil {
			if s := linesApart(a.Marker.Lines, b.Marker.Lines, by); s != "" {
				return who("marker: " + s)
			}
		}
	} else if b.Kind == Atomic && b.Replaced == nil {
		return "" // (cut off its line: nowhere)
	}
	for i := range a.Children {
		if s := boxDiffers(a.Children[i], b.Children[i], by); s != "" {
			return s
		}
	}
	return ""
}

// linesApart is linesDiffer for lines of two trees.
func linesApart(a, b []*Line, by float32) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d lines, not %d", len(a), len(b))
	}
	for i, x := range a {
		y := b[i]
		if s := differ([]float32{x.X, x.Y, x.W, x.H, x.Baseline}, []float32{y.X, y.Y, y.W, y.H, y.Baseline}, by); s != "" {
			return fmt.Sprintf("line %d: %s", i, s)
		}
		if x.Empty != y.Empty || x.Forced != y.Forced || len(x.Frags) != len(y.Frags) {
			return fmt.Sprintf("line %d: %d pieces, not %d", i, len(x.Frags), len(y.Frags))
		}
		for j := range x.Frags {
			p, q := &x.Frags[j], &y.Frags[j]
			s := differ([]float32{p.X, p.Y, p.W, p.H, p.Baseline, p.Ascent}, []float32{q.X, q.Y, q.W, q.H, q.Baseline, q.Ascent}, by)
			if s == "" && (p.Kind != q.Kind || p.Box.Node != q.Box.Node || p.Text != q.Text || p.SrcEnd != q.SrcEnd || p.C0 != q.C0 ||
				p.Start != q.Start || p.End != q.End || p.RTL != q.RTL || !slices.Equal(p.Src, q.Src) || !sameGlyphs(*p, *q)) {
				s = fmt.Sprintf("%q, not %q", p.Text, q.Text)
			}
			if s != "" {
				return fmt.Sprintf("line %d, piece %d: %s", i, j, s)
			}
		}
	}
	return ""
}

func (b *Box) numbers() []float32 {
	return append(append(append([]float32{b.X, b.Y, b.W, b.H, b.Baseline, b.LastBaseline}, b.M[:]...), b.B[:]...), b.P[:]...)
}

// checkLay lays the document out afresh and says where pg isn't that.
func (l *Layout) checkLay(pg *Page, fresh *Box) {
	m, turned := l.Memo, l.turned
	l.Memo = nil
	defer func() { l.Memo, l.turned = m, turned }()
	if s := Differ(pg, l.Run(fresh, pg.W, pg.H), 0.02); s != "" {
		mismatch(fmt.Sprintf("page %d (%d boxes kept)", m.round, m.reused), pg.Root, s, "")
	}
	pg.settled()
	if s := pg.stale(); s != "" {
		mismatch(fmt.Sprintf("page %d, painting (%d boxes kept)", m.round, m.reused), pg.Root, s, "")
	}
}
