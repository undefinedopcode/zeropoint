package layout

import (
	"unicode"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Places in the DOM (a text node and a UTF-16 offset in it, as ranges
// have them) and where they are laid out: for editing's caret, and the
// place a click puts it.

// allTexts are the page's text fragments and where they are in the
// document (unscrolled), with their source mapped.
func (pg *Page) allTexts() []hitFrag {
	if pg.Root == nil {
		return nil
	}
	pt := &painter{pg: pg, vw: 1e9, vh: 1e9, hit: &hitState{texts: true, all: true}}
	pt.root()
	out := pt.hit.frags[:0]
	for _, h := range pt.hit.frags {
		if h.f.Src != nil && h.f.Box.Node != nil && h.f.Box.Node.Type == dom.TextNode {
			out = append(out, h)
		}
	}
	return out
}

// runeOf is the rune of f's text at UTF-16 offset off in its node (the
// first at or after it; len for its end).
func runeOf(f *Frag, off int32) int {
	for i, s := range f.Src {
		if s >= off {
			return i
		}
	}
	return len(f.Src)
}

// runeX is where rune i of f's text starts, from f's left (right to
// left, its right edge). One inside a glyph (a ligature's) is at its
// share of it.
func runeX(f *Frag, i int) float32 {
	start, end := float32(0), f.W
	if f.RTL {
		start, end = end, start
	}
	if i <= 0 {
		return start
	}
	if i >= len(f.Src) {
		return end
	}
	if i = letterStart(f.Text, i, false); i == 0 {
		return start
	}
	c0, x0 := 0, start // the cluster before, and where it starts
	left := f.W        // right to left: the left of the glyphs before
	for _, g := range f.Glyphs {
		c := g.Cluster - int(f.C0)
		x := g.Start()
		if f.RTL {
			if x, left = left, min(left, x); c == c0 {
				continue
			}
		}
		if c == i {
			return x
		}
		if c > i {
			return x0 + (x-x0)*share(f, c0, i, c)
		}
		if c > c0 {
			c0, x0 = c, x
		}
	}
	return x0 + (end-x0)*share(f, c0, i, len(f.Src))
}

// letterStart is i if rune i of str starts a letter, else where the one
// it's in does (or, after, the next): marks are part of what they're on.
func letterStart(str string, i int, after bool) int {
	k, start := 0, 0
	for _, r := range str {
		if !extends(r) {
			if k >= i && after {
				return k
			}
			start = k
		}
		if k == i && !after {
			return start
		}
		k++
	}
	return max(i, k)
}

// extends says whether r is part of the letter before it.
func extends(r rune) bool {
	return r >= 0x300 && (r == 0x200d || unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) || r >= 0x1f3fb && r <= 0x1f3ff)
}

// share is how much of runes a to c of f's text those before b are,
// counting only what can take room.
func share(f *Frag, a, b, c int) float32 {
	var n, all float32
	k := 0
	for _, r := range f.Text {
		if k >= a && k < c && !invisible(r) && r != 0xad && r != 0x200b && !extends(r) {
			all++
			if k < b {
				n++
			}
		}
		k++
	}
	if all == 0 {
		return 0
	}
	return n / all
}

// CaretRect is where the caret is at offset off in text node n, in the
// document (unscrolled): x, and the line's top and height. ok is false
// when n's text isn't laid out (none of it shows).
func (pg *Page) CaretRect(n *dom.Node, off int) (x, y, h float32, ok bool) {
	pg.settled()
	hf, i := pg.caretFrag(n, off)
	if hf == nil {
		return 0, 0, 0, false
	}
	return hf.x + runeX(hf.f, i), hf.y0, hf.y1 - hf.y0, true
}

// caretFrag is the piece of text the caret's in at offset off in text
// node n, and the rune of it that it's before (nil: it isn't shown).
func (pg *Page) caretFrag(n *dom.Node, off int) (*hitFrag, int) {
	var first, last, end *hitFrag
	o := int32(off)
	hs := pg.allTexts()
	for i := range hs {
		hf := &hs[i]
		f := hf.f
		if f.Box.Node != n || len(f.Src) == 0 {
			continue
		}
		if first == nil {
			first = hf
		}
		last = hf
		if o >= f.Src[0] && o < f.SrcEnd {
			return hf, runeOf(f, o)
		}
		if o == f.SrcEnd {
			end = hf
		}
	}
	switch {
	case end != nil:
		return end, len(end.f.Src)
	case first == nil:
		return nil, 0
	case o < first.f.Src[0]:
		return first, 0
	}
	return last, len(last.f.Src)
}

// PointAt is the place in the text nearest (x, y) in the document
// (unscrolled) among the text nodes in accepts (nil: any): a text node
// and an offset in it.
func (pg *Page) PointAt(x, y float32, accepts func(*dom.Node) bool) (*dom.Node, int, bool) {
	pg.settled()
	var best *hitFrag
	var bestD float32
	hs := pg.allTexts()
	for i := range hs {
		h := &hs[i]
		if accepts != nil && !accepts(h.f.Box.Node) {
			continue
		}
		dy := float32(0)
		if y < h.y0 {
			dy = h.y0 - y
		} else if y > h.y1 {
			dy = y - h.y1
		}
		dx := float32(0)
		if x < h.x {
			dx = h.x - x
		} else if x > h.x+h.f.W {
			dx = x - h.x - h.f.W
		}
		d := dy*1e4 + dx
		if best == nil || d < bestD {
			best, bestD = h, d
		}
	}
	if best == nil {
		return nil, 0, false
	}
	f := best.f
	lx := x - best.x
	// the rune boundary nearest lx
	r := len(f.Src)
	for i := range f.Src {
		x0, x1 := runeX(f, i), runeX(f, letterStart(f.Text, i+1, true))
		if mid := (x0 + x1) / 2; f.RTL && lx > mid || !f.RTL && lx < mid {
			r = i
			break
		}
	}
	if r < len(f.Src) {
		return f.Box.Node, int(f.Src[r]), true
	}
	return f.Box.Node, int(f.SrcEnd), true
}

// TextPosOf is the text place (for highlighting) of offset off in text
// node n.
func (pg *Page) TextPosOf(n *dom.Node, off int) (TextPos, bool) {
	pg.settled()
	ts := pg.texts()
	o := int32(off)
	if pg.textOf == nil {
		pg.textOf = map[*dom.Node]int{}
		for i, t := range ts {
			if _, ok := pg.textOf[t.f.Box.Node]; !ok {
				pg.textOf[t.f.Box.Node] = i
			}
		}
	}
	first, ok := pg.textOf[n]
	if !ok {
		return TextPos{}, false
	}
	for i := first; i < len(ts); i++ {
		f := ts[i].f
		if f.Box.Node != n || len(f.Src) == 0 {
			continue
		}
		if o < f.SrcEnd || o <= f.Src[0] {
			r := runeOf(f, o)
			g := 0
			for g < len(f.Glyphs) && int(f.Glyphs[g].Cluster-int(f.C0)) < r {
				g++
			}
			return TextPos{i, g}, true
		}
		if i+1 >= len(ts) || ts[i+1].f.Box.Node != n {
			return TextPos{i, glyphEnd(f)}, true
		}
	}
	return TextPos{}, false
}

// DOMPointOf is the place in the DOM a text place is: a text node and a
// UTF-16 offset in it.
func (pg *Page) DOMPointOf(p TextPos) (*dom.Node, int, bool) {
	pg.settled()
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return nil, 0, false
	}
	f := ts[p.F].f
	if f.Src == nil || f.Box.Node == nil || f.Box.Node.Type != dom.TextNode {
		return nil, 0, false
	}
	if p.G >= len(f.Glyphs) {
		return f.Box.Node, int(f.SrcEnd), true
	}
	r := f.Glyphs[max(p.G, 0)].Cluster - int(f.C0)
	if r < 0 {
		r = 0
	}
	for r < len(f.Src) && f.Src[r] < 0 {
		r++
	}
	if r >= len(f.Src) {
		return f.Box.Node, int(f.SrcEnd), true
	}
	return f.Box.Node, int(f.Src[r]), true
}

// CaretStop is a place the caret can be: a text node and an offset in
// it, and where that's drawn (in the document, unscrolled).
type CaretStop struct {
	Node    *dom.Node
	Off     int
	X, Y, H float32
}

// CaretStops are the places the caret can be in the text of the nodes
// accepts takes, in order (by line, then along it); a place two nodes
// share (one's end, the next one's start) is one stop.
func (pg *Page) CaretStops(accepts func(*dom.Node) bool) []CaretStop {
	pg.settled()
	var out []CaretStop
	for _, h := range pg.allTexts() {
		f := h.f
		if len(f.Src) == 0 || accepts != nil && !accepts(f.Box.Node) {
			continue
		}
		add := func(off int32, x float32) {
			s := CaretStop{f.Box.Node, int(off), h.x + x, h.y0, h.y1 - h.y0}
			if n := len(out); n > 0 && abs32(out[n-1].X-s.X) < 0.5 && abs32(out[n-1].Y-s.Y) < 0.5 {
				return // (the same place)
			}
			out = append(out, s)
		}
		for i, s := range f.Src {
			if s >= 0 && (i == 0 || f.Src[i-1] != s) {
				add(s, runeX(f, i))
			}
		}
		add(f.SrcEnd, runeX(f, len(f.Src)))
	}
	return out
}

// Caret is the caret of what's being edited in the page, drawn with the
// text it's in.
type Caret struct {
	Shape string // caret-shape: bar, block or underscore
	Color style.Color

	f *Frag
	i int
}

// CaretColor is the colour a caret of a shape has in text styled s: a
// block lets what's behind it show, unless it's caret-color's.
func CaretColor(s *style.Style, shape string) style.Color {
	if s.CaretColor != nil {
		return *s.CaretColor
	}
	c := s.Color
	if shape == "block" {
		c.A /= 2
	}
	return c
}

// CaretShape is s's caret-shape as it's drawn: bar, block or underscore.
func CaretShape(s *style.Style) string {
	if v := s.SaidValue("caret-shape"); v == "block" || v == "underscore" {
		return v
	}
	return "bar"
}

// SetCaret has the page painted with the caret at offset off in text node
// n (nil: none); it says whether that's shown.
func (pg *Page) SetCaret(n *dom.Node, off int, c Caret) bool {
	pg.caret = nil
	if n == nil {
		return false
	}
	pg.settled()
	hf, i := pg.caretFrag(n, off)
	if hf == nil {
		return false
	}
	c.f, c.i = hf.f, i
	pg.caret = &c
	return true
}

// drawCaret draws the page's caret if it's in f: under says that the
// text is yet to be drawn.
func (pt *painter) drawCaret(f *Frag, under bool) {
	c := pt.pg.caret
	if c == nil || c.f != f || under != (c.Shape == "block") {
		return
	}
	at := runeX(f, c.i)
	x, x1 := at, at
	if c.i < len(f.Src) {
		x1 = runeX(f, letterEnd(f, c.i))
	}
	if x1 == x { // (nothing after it: as wide as a 0)
		x1 += f.Metrics.Zero
		if f.RTL {
			x1 = 2*x - x1
		}
	}
	x, x1 = min(x, x1), max(x, x1)
	px := 1 / max(pt.t.Scale, 0.01)
	left, y, w, h := f.X+x+pt.dx, f.Y+pt.dy, x1-x, f.H
	switch c.Shape {
	case "bar":
		left, w = f.X+at+pt.dx, max(1.5, px)
	case "underscore":
		t := max(1, px)
		y, h = y+h-t, t
	}
	if c.Shape != "bar" {
		x, y0, w0, h0 := pt.snap(left-pt.dx, y-pt.dy, w, h)
		left, y, w, h = x+pt.dx, y0+pt.dy, w0, h0
	}
	pt.p.Rect(left, y, w, h, zp.Color{R: c.Color.R, G: c.Color.G, B: c.Color.B, A: c.Color.A})
}

// letterEnd is where the letter that starts at rune i of f's text ends.
func letterEnd(f *Frag, i int) int {
	for j := i + 1; j < len(f.Src); j++ {
		if letterStart(f.Text, j, false) == j && runeX(f, j) != runeX(f, i) {
			return j
		}
	}
	return len(f.Src)
}

// editingHost says whether n is edited, and what it's in isn't.
func editingHost(n *dom.Node) bool {
	return n != nil && n.Type == dom.ElementNode && n.HasAttr("contenteditable") && css.Editable(n) && !css.Editable(n.ParentElement())
}
