package layout

import (
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
			r := runeOf(f, o)
			return hf.x + runeX(f, r), hf.y0, hf.y1 - hf.y0, true
		}
		if o == f.SrcEnd {
			end = hf
		}
	}
	switch {
	case end != nil:
		return end.x + runeX(end.f, len(end.f.Src)), end.y0, end.y1 - end.y0, true
	case first == nil:
		return 0, 0, 0, false
	case o < first.f.Src[0]:
		return first.x + runeX(first.f, 0), first.y0, first.y1 - first.y0, true
	}
	return last.x + runeX(last.f, len(last.f.Src)), last.y0, last.y1 - last.y0, true
}

// PointAt is the place in the text nearest (x, y) in the document
// (unscrolled) among the text nodes in accepts (nil: any): a text node
// and an offset in it.
func (pg *Page) PointAt(x, y float32, accepts func(*dom.Node) bool) (*dom.Node, int, bool) {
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
