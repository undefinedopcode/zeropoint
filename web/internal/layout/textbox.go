package layout

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// text-box-trim (CSS Inline 3 §6): a block's first line starts at a metric
// of its font, not at the top of its leading, and its last ends at one.
// What a block asks is passed on to the first (last) box in it, till one
// has lines; whose text-box-edge says which metrics.

const (
	trimStart uint8 = 1 << iota
	trimEnd
)

// trimsOf is what s asks to be trimmed.
func trimsOf(s *style.Style) uint8 {
	switch s.SaidValue("text-box-trim") {
	case "trim-start":
		return trimStart
	case "trim-end":
		return trimEnd
	case "trim-both":
		return trimStart | trimEnd
	}
	return 0
}

// edgeMetrics are how far above and below the baseline s's text-box-edge
// is.
func (l *Layout) edgeMetrics(s *style.Style) (over, under float32) {
	m := l.metrics(s)
	over, under = m.a, m.d
	first, second, _ := strings.Cut(s.SaidValue("text-box-edge"), " ")
	switch first {
	case "cap":
		over = m.tm.CapHeight
	case "ex":
		over = m.tm.XHeight
	case "ideographic", "ideographic-ink":
		over, under = m.tm.EmAscent, m.tm.EmDescent
	}
	switch second {
	case "alphabetic":
		under = 0
	case "text":
		under = m.d
	case "ideographic", "ideographic-ink":
		under = m.tm.EmDescent
	}
	if s.Standing != "" { // (from the central baseline, not the letters')
		off := round(m.tm.Ascent) - m.a
		if first == "cap" || first == "ex" {
			over -= off
		}
		if second == "alphabetic" {
			under += off
		}
	}
	return over, under
}

// passTrims gives each of b's blocks what's asked of its first and last
// line: the first (last) one is, whatever's in it, unless its border or
// padding is between.
func passTrims(b *Box) {
	var first, last *Box
	for _, c := range b.Children {
		if c.Kind != Block || outOfFlow(c) || c.legend {
			continue
		}
		c.given = 0
		if b.trims != 0 && c.Anonymous && c.Pseudo == "" && splitEnds(c.Children) {
			continue // (an inline box's ends, round a block in it)
		}
		if first == nil {
			first = c
		}
		last = c
	}
	if b.trims == 0 || first == nil {
		return
	}
	edge := func(c *Box, i int) bool {
		return c.Style.Border[i].Width > 0 && c.Style.Border[i].Visible() || c.Style.Padding[i].Kind == style.Fixed && (c.Style.Padding[i].HasPct() || c.Style.Padding[i].Px > 0)
	}
	if b.trims&trimStart != 0 && !edge(first, 0) {
		first.given |= trimStart
	}
	if b.trims&trimEnd != 0 && !edge(last, 2) {
		last.given |= trimEnd
	}
}

// splitEnds says whether bs are only ends of inline boxes split round a
// block, with nothing in them.
func splitEnds(bs []*Box) bool {
	cut := false
	for _, c := range bs {
		cut = cut || c.Kind == Inline && (c.NoStart || c.NoEnd)
	}
	return cut && collapsible(bs)
}

// trimInline lays out b's lines, l.inline's way, trimming the first and
// last as it's asked.
func (l *Layout) trimInline(b *Box, w, ownH float32, fc *floats, cx, cy float32) float32 {
	if b.trims == 0 {
		return l.inline(b, w, ownH, fc, cx, cy)
	}
	mark := 0
	if fc != nil {
		mark = len(fc.list)
	}
	h := l.inline(b, w, ownH, fc, cx, cy)
	up := l.trimAt(b, trimStart)
	if up != 0 && fc != nil && len(fc.list) > 0 {
		// (the floats too go where the lines do)
		fc.list = fc.list[:mark]
		h = l.inline(b, w, ownH, fc, cx, cy-up)
	}
	if up != 0 {
		for _, ln := range b.Lines {
			ln.Y -= up
		}
		if fc != nil && len(fc.list) > mark {
			b.eachFloat(func(f *Box) { f.Y -= up })
		}
	}
	off := l.trimAt(b, trimEnd)
	if off != 0 && fc != nil && len(fc.list) > mark {
		// (those after the last line are where it ends now)
		_, last := b.endLines()
		end := last.bottom() - 0.01
		b.eachFloat(func(f *Box) {
			if f.Y-f.M[0] >= end {
				f.Y -= off
			}
		})
		for i := range fc.list[mark:] {
			if f := &fc.list[mark+i]; f.y0 >= cy-b.B[0]-b.P[0]+end {
				f.y0, f.y1 = f.y0-off, f.y1-off
			}
		}
	}
	if n := len(b.Lines); off != 0 && n > 0 {
		if at := b.Lines[n-1].clearTo; at > 0 { // (it clears floats all the same)
			return max(min(h, b.Lines[n-1].bottom())-off, at-up)
		}
	}
	return h - up - off
}

// eachFloat gives f the floats on b's lines.
func (b *Box) eachFloat(f func(*Box)) {
	for _, c := range b.Children {
		switch {
		case isFloat(c):
			f(c)
		case c.Kind == Inline:
			c.eachFloat(f)
		}
	}
}

// startsUnder says whether b's lines start at their undersides:
// vertical-lr's, turned over yet to be.
func startsUnder(b *Box) bool {
	if b.vwrap {
		return b.Parent.Style.WritingMode == "vertical-lr"
	}
	return inLR(b)
}

// endLines are b's first line and its last, but for those with nothing in
// them.
func (b *Box) endLines() (first, last *Line) {
	for _, ln := range b.Lines {
		if !ln.Empty {
			if last = ln; first == nil {
				first = ln
			}
		}
	}
	return first, last
}

func (ln *Line) bottom() float32 { return ln.Y + ln.H }

// columnTrims says which sides of b's lines, in columns box root's flow,
// are trimmed where a column breaks: a block's own trims are for the ends
// it has there only if its box-decoration-break is clone, and what's
// round it's isn't for that side then.
func columnTrims(root, b *Box) uint8 {
	if b == root || b.Parent == nil {
		return b.trims
	}
	t := columnTrims(root, b.Parent)
	if own := trimsOf(b.Style); own != 0 {
		if t &^= own; clones(b) {
			t |= own
		}
	}
	return t
}

// trimAt is how much b's first or last line loses (side), if it's asked.
func (l *Layout) trimAt(b *Box, side uint8) float32 {
	if b.trims&side == 0 {
		return 0
	}
	at, last := b.endLines()
	if side == trimEnd {
		at = last
	}
	if at == nil {
		return 0
	}
	off := l.trimOff(b, at, side)
	if side == trimStart {
		off += at.pushed
	}
	return off
}

// trimOff is how much of b's line ln is past the metric on that side.
func (l *Layout) trimOff(b *Box, ln *Line, side uint8) float32 {
	s := b.Style
	if b.line != nil && b.line.Line != nil && ln == b.Lines[0] {
		s = b.line.Line
	}
	over, under := l.edgeMetrics(s)
	if ln.scale > 0 {
		over, under = over*ln.scale, under*ln.scale
	}
	if (side == trimStart) != startsUnder(b) { // (vertical-lr is turned over yet: its lines start at their undersides)
		return ln.Baseline - over
	}
	return ln.H - ln.Baseline - under
}
