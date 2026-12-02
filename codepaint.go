package zeropoint

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// kinds is line k's syntax kind per rune (nil when it has no syntax),
// highlighted as it's first asked for since the text changed.
func (e *textEdit) kinds(k int) []SyntaxKind {
	if e.syntax == nil {
		e.synDoc, e.lineKinds, e.synOf = nil, nil, nil
		return nil
	}
	if !sameSyntax(e.syntax, e.synOf) { // another language: from scratch
		e.synDoc, e.synOf = nil, e.syntax
	}
	if e.synDoc == nil || e.synAt != e.version {
		e.synLines = strings.Split(string(e.text), "\n")
		e.synDoc = e.syntax.Highlight(e.synDoc, e.synLines)
		e.synAt = e.version
		e.lineKinds = make([][]SyntaxKind, len(e.synLines))
	}
	if k < 0 || k >= len(e.lineKinds) {
		return nil
	}
	if e.lineKinds[k] == nil {
		line := e.synLines[k]
		ks := make([]SyntaxKind, 0, utf8.RuneCountInString(line))
		spans := e.synDoc.Line(k)
		si := 0
		for i := range line { // i: each rune's first byte
			for si < len(spans) && spans[si].End <= i {
				si++
			}
			kind := SyntaxPlain
			if si < len(spans) && spans[si].Start <= i {
				kind = spans[si].Kind
			}
			ks = append(ks, kind)
		}
		e.lineKinds[k] = ks
	}
	return e.lineKinds[k]
}

// codeColors are the colours a code editor draws its syntax in: its own,
// its scheme's, or the theme's.
func (n *node) codeColors(c *frameCtx) SyntaxColors {
	switch {
	case n.el.code.colors != nil:
		return *n.el.code.colors
	case n.el.termScheme != nil:
		return SchemeSyntax(*n.el.termScheme)
	}
	return c.theme.Syntax()
}

// paintCode draws a code editor: line numbers in a gutter, the caret's
// line tinted, the selection, the lines in view in their syntax colours,
// and the caret. The view follows the caret when it moves or the text
// changes; otherwise it stays where it was scrolled.
func (n *node) paintCode(l *render.List, c *frameCtx, content render.Rect, op float32) {
	e := n.edit
	e.syntax = n.el.code.syntax
	b := e.layout()
	n.block = b
	sc, lh := c.scale, b.LineHeight
	fg := n.fg.cur
	st := n.textStyle(c)

	// The gutter: room for the longest line number and a gap.
	gutter := float32(0)
	digitW := c.text.Shape("0", st).Width
	if n.el.code.lineNumbers {
		digits := max(2, len(strconv.Itoa(len(b.Lines))))
		gutter = float32(math.Ceil(float64(float32(digits)*digitW + 2*digitW)))
	}
	view := render.Rect{X: content.X + gutter, Y: content.Y, W: max(0, content.W-gutter), H: content.H}
	e.viewW, e.viewH = view.W, view.H

	caretLine, caretX, caretShown := e.caretPos()
	if e.caret != e.seenCaret || e.version != e.seenVersion {
		e.seenCaret, e.seenVersion = e.caret, e.version
		margin := 2 * digitW
		if caretX+margin-e.scrollX > view.W {
			e.scrollX = caretX + margin - view.W
		}
		if caretX-margin < e.scrollX {
			e.scrollX = max(0, caretX-margin)
		}
		cy := float32(caretLine) * lh
		if cy+lh-e.scrollY > view.H {
			e.scrollY = cy + lh - view.H
		}
		if cy < e.scrollY {
			e.scrollY = cy
		}
	}
	e.scrollX = max(0, min(e.scrollX, max(0, b.Width+2*digitW-view.W)))
	e.scrollY = max(0, min(e.scrollY, max(0, b.Height-view.H)))
	n.textX = float32(math.Round(float64(view.X - e.scrollX)))
	n.textY = view.Y - e.scrollY
	tx, ty := n.textX, n.textY

	// The lines in view.
	first := max(0, int(e.scrollY/lh))
	last := min(len(b.Lines)-1, int((e.scrollY+view.H)/lh))
	focused := n.focused

	l.PushClip(render.Clip{Rect: render.Rect{X: content.X, Y: r0(content.Y), W: content.W, H: content.H}})
	if focused && !e.hasSelection() {
		l.AddQuad(render.Quad{
			Rect: render.Rect{X: content.X, Y: ty + float32(caretLine)*lh, W: content.W, H: lh},
			Fill: fg.WithAlpha(0.06).r(), Opacity: op,
		})
	}
	if gutter > 0 {
		for k := first; k <= last; k++ {
			num := c.text.Shape(strconv.Itoa(k+1), st)
			col := fg.WithAlpha(0.38)
			if k == caretLine {
				col = fg.WithAlpha(0.8)
			}
			c.text.Draw(l, num, content.X+gutter-1.5*digitW-num.Width, ty+float32(k)*lh, col.r(), op)
		}
	}

	l.PushClip(render.Clip{Rect: render.Rect{X: view.X, Y: r0(view.Y), W: view.W, H: view.H}})
	if e.hasSelection() {
		a, z := e.selection()
		start := e.lineStartOf(first)
		for k := first; k <= last; k++ {
			line := b.Lines[k]
			end := start + line.Runes
			if a <= end && z >= start {
				spans := line.Spans(max(a, start)-start, min(z, end)-start)
				if z > end {
					x := line.CaretX(line.Runes)
					spans = append(spans, [2]float32{x, x + lh/3})
				}
				for _, sp := range spans {
					l.AddQuad(render.Quad{
						Rect:    render.Rect{X: tx + sp[0], Y: ty + float32(k)*lh, W: sp[1] - sp[0], H: lh},
						Fill:    c.theme.Accent.WithAlpha(0.35).r(),
						Opacity: op,
					})
				}
			}
			start = end + 1
			if len(e.preedit) > 0 && k == caretLine {
				start -= len(e.preedit)
			}
		}
	}

	if len(e.text) == 0 && n.el.placeholder != "" {
		ph := c.text.Shape(n.el.placeholder, st)
		c.text.Draw(l, ph, tx, ty, c.theme.TextDim.r(), op)
	}
	colors := n.codeColors(c)
	pc, pn := 0, len(e.preedit) // the preedit's column on the caret's line, and length
	if pn > 0 {
		_, start := e.lineOf(e.caret)
		pc = e.caret - start
	}
	plain := fg.r()
	for k := first; k <= last; k++ {
		kinds := e.kinds(k)
		var color func(int) render.Color
		if kinds != nil {
			color = func(i int) render.Color {
				if pn > 0 && k == caretLine {
					switch {
					case i >= pc+pn:
						i -= pn
					case i >= pc:
						return plain
					}
				}
				if i < len(kinds) {
					if col := colors[kinds[i]]; col.A > 0 {
						return col.r()
					}
				}
				return plain
			}
		}
		c.text.DrawLine(l, b.Lines[k], tx, ty+float32(k)*b.LineHeight, color, plain, op)
	}
	if line, x0, x1, ok := e.preeditSpan(); ok && focused {
		th := max(1, float32(math.Round(float64(sc))))
		l.AddQuad(render.Quad{
			Rect: render.Rect{X: tx + x0, Y: r0(ty + float32(line+1)*lh - 2*th), W: x1 - x0, H: th},
			Fill: fg.r(), Opacity: op,
		})
	}
	if focused && c.caretOn && caretShown {
		l.AddQuad(render.Quad{
			Rect:    render.Rect{X: float32(math.Round(float64(tx + caretX))), Y: ty + float32(caretLine)*lh, W: max(1, float32(math.Round(float64(1.5*sc)))), H: lh},
			Fill:    c.theme.Accent.r(),
			Opacity: op,
		})
	}
	l.PopClip()
	l.PopClip()
}

// sameSyntax says whether a and b are the same Syntax (false if they
// can't be compared).
func sameSyntax(a, b Syntax) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}
