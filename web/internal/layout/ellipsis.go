package layout

import (
	"cmp"
	"slices"
	"strings"

	"github.com/go-text/typesetting/segmenter"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Lines cut short: text-overflow, and the last line of -webkit-line-clamp.
//
// As in Blink, what's cut stays where it is on the line, for whoever
// measures it (scrollWidth, client rects) or points at it, and isn't
// painted (Frag.hidden); what's painted in its place isn't measured
// (Frag.extra): the piece of text that's kept, and what the line ends in.

// lineEnd is what the lines of a block styled s end in where they're cut
// short: "…", or text-overflow's string, on one line.
func lineEnd(s *style.Style) string {
	v, ok := strings.CutPrefix(s.TextOverflow, "\"")
	if !ok {
		return "…"
	}
	if strings.ContainsAny(v, "\n\r\t\f") {
		words := strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(" \n\r\t\f", r) })
		return strings.Join(words, " ")
	}
	return v
}

// ellipsize cuts the lines of b that overflow it short, if it clips them
// and asks for that (text-overflow). (An anonymous block in it does as it
// does.)
func (l *Layout) ellipsize(b *Box) {
	of := b
	if b.Anonymous && b.Pseudo == "" && b.Kind == Block && b.Parent != nil && b.Parent.Style != nil && b.Parent.Kind != Inline &&
		!isFlex(b.Parent) && !isGrid(b.Parent) && !isTable(b.Parent) {
		of = b.Parent
	}
	s := of.Style
	if s.TextOverflow == "" || s.TextOverflow == "clip" || s.OverflowX == "visible" || l.measuring > 0 {
		return
	}
	for i, ln := range b.Lines {
		l.cutLine(b, ln, i == 0, 0, lineEnd(s), false)
	}
}

// uncut puts back what cutLine took from ln.
func (ln *Line) uncut() {
	if !ln.cut {
		return
	}
	ln.cut = false
	ln.Frags = slices.DeleteFunc(ln.Frags, func(f Frag) bool { return f.extra })
	for i := range ln.Frags {
		ln.Frags[i].hidden = false
	}
}

// cutLine cuts ln, one of b's lines, short where it goes past the room it
// has, or anyway: what doesn't fit beside end, which it then ends in, is
// hidden. The first thing on it stays (a letter of text), whatever the
// room. x0 is where b's content box is, from where the lines' X are
// measured.
func (l *Layout) cutLine(b *Box, ln *Line, first bool, x0 float32, end string, anyway bool) {
	ln.uncut()
	from := ln.from + x0 - ln.X // (of the fragments' X)
	room := ln.to - ln.from
	rtl := b.Style.Direction == "rtl"
	// off is how far f starts from the line's start.
	off := func(f *Frag) float32 {
		if rtl {
			return from + room - f.X - f.W
		}
		return f.X - from
	}
	var past float32
	var on []int // what can be hidden, from the line's start on
	for i := range ln.Frags {
		f := &ln.Frags[i]
		past = max(past, off(f)+f.W)
		if f.Kind == FragText || f.Kind == FragAtomic {
			on = append(on, i)
		}
	}
	if ln.hangs { // (spaces hanging past the line aren't cut)
		if past = min(past, ln.hi-from); rtl {
			past = from + room - ln.lo
		}
	}
	if past <= room+eps && !anyway {
		return
	}
	slices.SortStableFunc(on, func(i, j int) int { return cmp.Compare(off(&ln.Frags[i]), off(&ln.Frags[j])) })

	s, look := b.Style, (*Box)(nil)
	box := &Box{Kind: Text, Style: s, Parent: b}
	if first && b.line != nil && b.line.Line != nil {
		s = b.line.Line
		look = &Box{Kind: Text, Style: s, Parent: b}
	}
	m := l.metrics(s)
	mark := "\u200e"
	if rtl {
		mark = "\u200f"
	}
	var width float32
	var glyphs []text.Glyph
	if end != "" {
		str := end
		if strings.ContainsFunc(end, func(r rune) bool { return r > 0x2ff && r != '…' }) {
			str = mark + end // (laid out in the line's direction)
		}
		if blk := l.Text.Shape(str, l.font(s)); len(blk.Lines) > 0 {
			width, glyphs = blk.Lines[0].Width, blk.Lines[0].Glyphs
		}
	}

	at := float32(0) // where the end goes
	var kept Frag
	whole := -1 // what kept is a piece of
	for n := len(on) - 1; n >= 0; n-- {
		f := &ln.Frags[on[n]]
		space := room - off(f)
		if space <= 0 {
			f.hidden = n > 0
			if n == 0 {
				at = off(f) + f.W
			}
			continue
		}
		if space -= width; space >= f.W-eps {
			at = off(f) + f.W
			break
		}
		if f.Kind == FragText && (space > 0 || n == 0) {
			if k, ok := l.shorten(f, space, rtl, n == 0); ok {
				kept, whole = k, on[n]
				kept.extra = true
				f.hidden = true
				at = off(&kept) + kept.W
				break
			}
		}
		if n == 0 {
			at = off(f) + f.W
			break
		}
		f.hidden = true
	}
	ln.cut = true
	if whole >= 0 {
		ln.Frags = slices.Insert(slices.Clip(ln.Frags), whole+1, kept)
	}
	if len(glyphs) == 0 {
		return
	}
	x := from + at
	if rtl {
		x = from + room - at - width
	}
	ln.Frags = append(ln.Frags, Frag{Kind: FragText, Box: box, look: look, extra: true, X: x, W: width, Glyphs: glyphs, Text: end,
		Baseline: ln.Baseline, Y: ln.Baseline - m.a, H: m.a + m.d, Ascent: m.a, Metrics: m.tm})
}

// shorten is as much of f, text, as fits in space from the line's start:
// from its left, or from the right on a line that's right to left. any: at
// least a letter.
func (l *Layout) shorten(f *Frag, space float32, rtl, any bool) (Frag, bool) {
	rs := []rune(f.Text)
	if len(rs) == 0 || len(f.Glyphs) == 0 {
		return Frag{}, false
	}
	// The letters (grapheme clusters) it has, and where they are.
	letter := make([]int, len(rs)) // where each rune's starts
	var seg segmenter.Segmenter
	seg.Init(rs)
	for g := seg.GraphemeIterator(); g.Next(); {
		gr := g.Grapheme()
		for i := range gr.Text {
			letter[gr.Offset+i] = gr.Offset
		}
	}
	for i := 1; i < len(rs); i++ {
		if rs[i] == 0x0e33 || rs[i] == 0x0eb3 { // (Thai and Lao am: extended grapheme clusters)
			letter[i] = letter[i-1]
		}
	}
	type spot struct {
		at     int // its first rune
		x0, x1 float32
	}
	spots := map[int]*spot{}
	var all []*spot
	of := func(g *text.Glyph) *spot {
		return spots[letter[min(max(0, g.Cluster-int(f.C0)), len(rs)-1)]]
	}
	for i := range f.Glyphs {
		g := &f.Glyphs[i]
		x0, x1 := g.Start(), g.Start()+g.Advance()
		if p := of(g); p != nil {
			p.x0, p.x1 = min(p.x0, x0), max(p.x1, x1)
			continue
		}
		at := letter[min(max(0, g.Cluster-int(f.C0)), len(rs)-1)]
		p := &spot{at, x0, x1}
		spots[at] = p
		all = append(all, p)
	}
	slices.SortFunc(all, func(p, q *spot) int {
		if rtl {
			return cmp.Compare(q.x1, p.x1)
		}
		return cmp.Compare(p.x0, q.x0)
	})
	n := 0
	for n < len(all) {
		to := all[n].x1
		if rtl {
			to = f.W - all[n].x0
		}
		if to > space+eps && !(any && n == 0) {
			break
		}
		n++
	}
	if n == 0 {
		return Frag{}, false
	}
	lo, hi, x0, x1 := len(rs), 0, all[0].x0, all[0].x1
	for _, p := range all[:n] {
		lo, hi = min(lo, p.at), max(hi, p.at)
		x0, x1 = min(x0, p.x0), max(x1, p.x1)
	}
	next := len(rs)
	for _, p := range all[n:] {
		if p.at > hi {
			next = min(next, p.at)
		}
	}
	hi = next
	if lo > 0 && !slices.ContainsFunc(all, func(p *spot) bool { return p.at < lo }) {
		lo = 0
	}
	k := *f
	k.Glyphs = nil
	for i := range f.Glyphs {
		g := f.Glyphs[i]
		if p := of(&g); p.at < lo || p.at >= hi {
			continue
		}
		g.X -= x0
		k.Glyphs = append(k.Glyphs, g)
	}
	if len(f.Src) == len(rs) {
		if hi < len(f.Src) {
			k.SrcEnd = f.Src[hi]
		}
		k.Src = f.Src[lo:hi]
	}
	k.Text, k.C0 = string(rs[lo:hi]), f.C0+int32(lo)
	k.X, k.W = f.X+x0, x1-x0
	return k, true
}
