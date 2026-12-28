package text

import (
	"golang.org/x/image/math/fixed"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Row is a line of a text field, laid out by who has the field (a web
// page: zeropoint.Typeset). Its Line's X are from the field's left edge.
type Row struct {
	Line        *Line
	Top, Height float32 // from the top of the text it's given for
	// CaretTop and CaretHeight are where the caret goes, from Top.
	CaretTop, CaretHeight float32
	// Adorn draws what goes with the text (shadows and underlines before
	// it; over: what strikes it through), the row's top left at x, y.
	Adorn func(l *render.List, x, y, opacity float32, over bool)
}

// Cell is the room a character has on a row: from where it starts to
// where it ends, which is to the left of that for one right to left.
type Cell struct {
	From, To float32
	RTL      bool
}

// Compose makes a line of glyphs that have been placed: cells are its
// characters', and the glyphs' clusters count them. end is where the
// caret is after the last. All are scaled by scale; ascent and height, of
// the line at that scale, are as they are.
func Compose(cells []Cell, end float32, glyphs []Glyph, scale, ascent, height float32) *Line {
	n := len(cells)
	l := &Line{Runes: n, Ascent: ascent, Descent: height - ascent,
		carets: make([]float32, n+1), trail: make([]float32, n), rtl: make([]bool, n), Glyphs: make([]Glyph, len(glyphs))}
	for i, c := range cells {
		l.carets[i], l.trail[i], l.rtl[i] = c.From*scale, c.To*scale, c.RTL
		l.Width = max(l.Width, l.carets[i], l.trail[i])
	}
	l.carets[n] = end * scale
	l.Width = max(l.Width, l.carets[n])
	for i, g := range glyphs {
		g.X, g.Y, g.pen, g.adv, g.in = g.X*scale, g.Y*scale, g.pen*scale, g.adv*scale, g.in*scale
		g.size = fixed.Int26_6(float32(g.size)*scale + 0.5)
		l.Glyphs[i] = g
	}
	return l
}

// Left is how far to the left its text goes (0, or less).
func (l *Line) Left() float32 {
	var x float32
	for _, c := range l.carets {
		x = min(x, c)
	}
	for _, c := range l.trail {
		x = min(x, c)
	}
	return x
}
