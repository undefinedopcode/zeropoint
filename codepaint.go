package zeropoint

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// syntaxDoc is the highlighting of the text as it is (nil without a
// syntax).
func (e *textEdit) syntaxDoc() SyntaxDoc {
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
	return e.synDoc
}

// syntaxProgress is a SyntaxDoc that says how many lines it has worked
// out (package highlight's): a long way into a long file, the editor
// highlights a few milliseconds' worth a frame rather than stall, and
// shows lines not yet done plain.
type syntaxProgress interface{ Lexed() int }

// lexBudget is how long a frame may spend highlighting lines it hasn't
// reached.
const lexBudget = 6 * time.Millisecond

// lexTo highlights up to line last, for as long as lexBudget, and says
// how many lines are done (all, if the doc doesn't say).
func (e *textEdit) lexTo(last int) (ready int, more bool) {
	doc := e.syntaxDoc()
	p, ok := doc.(syntaxProgress)
	if !ok {
		return math.MaxInt, false
	}
	deadline := time.Now().Add(lexBudget)
	for j := p.Lexed(); j <= last && j < len(e.synLines); j++ {
		if j%16 == 0 && time.Now().After(deadline) {
			break
		}
		doc.Line(j)
	}
	ready = p.Lexed()
	return ready, ready <= last && ready < len(e.synLines)
}

// kinds is line k's syntax kind per rune (nil when it has no syntax),
// highlighted as it's first asked for since the text changed.
func (e *textEdit) kinds(k int) []SyntaxKind {
	if e.syntaxDoc() == nil {
		return nil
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

// codeColors are the colours an editor draws its syntax in: its own,
// its scheme's, or the theme's.
func (n *node) codeColors(c *frameCtx) SyntaxColors {
	switch {
	case n.el.syntaxColors != nil:
		return *n.el.syntaxColors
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
	e.syntax = n.el.syntax
	b := e.summary()
	n.block = b
	sc, lh := c.scale, b.LineHeight
	lines := e.lineCount()
	fg := n.fg.cur
	st := n.textStyle(c)

	// The gutter: room for the longest line number and a gap.
	gutter := float32(0)
	digitW := c.text.Shape("0", st).Width
	if n.el.code.lineNumbers {
		digits := max(2, len(strconv.Itoa(lines)))
		gutter = float32(math.Ceil(float64(float32(digits)*digitW + 2*digitW)))
	}
	view := render.Rect{X: content.X + gutter, Y: content.Y, W: max(0, content.W-gutter), H: content.H}
	e.viewW, e.viewH = view.W, view.H

	if e.goLine > 0 { // GoTo: the line a third of the way down
		k := min(e.goLine, lines) - 1
		e.goLine = 0
		e.moveTo(e.lineStartOf(k), false)
		e.scrollY, e.scrollX = float32(k)*lh-view.H/3, 0
		e.seenCaret, e.seenVersion = e.caret, e.version
	}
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
	last := min(lines-1, int((e.scrollY+view.H)/lh))
	focused := n.focused

	l.PushClip(render.Clip{Rect: render.Rect{X: content.X, Y: r0(content.Y), W: content.W, H: content.H}})
	if k := e.markLine - 1; k >= first && k <= last {
		l.AddQuad(render.Quad{
			Rect: render.Rect{X: content.X, Y: ty + float32(k)*lh, W: content.W, H: lh},
			Fill: c.theme.Accent.WithAlpha(0.16).r(), Opacity: op,
		})
	}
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
			line := e.line(k)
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
	ready, more := e.lexTo(last)
	if more {
		c.wantFrame = true
	}
	for k := first; k <= last; k++ {
		var kinds []SyntaxKind
		if k < ready {
			kinds = e.kinds(k)
		}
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
		c.text.DrawLine(l, e.line(k), tx, ty+float32(k)*lh, color, plain, op)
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

// drawProse draws a text area's lines first..last (rows, if it wraps),
// in its syntax's colours if it has one.
func (n *node) drawProse(l *render.List, c *frameCtx, first, last int, ty, op float32) {
	e := n.edit
	plain := n.fg.cur.r()
	lh := e.lineH()
	if e.syntax == nil || len(e.text) == 0 {
		for k := first; k <= last; k++ {
			var color func(int) render.Color
			if fg := n.el.selFg; fg != nil && n.focused && e.hasSelection() {
				a, z := e.selection()
				at := e.lineStartOf(k)
				color = func(i int) render.Color {
					if i += at; i >= a && i < z {
						return fg.r()
					}
					return plain
				}
			}
			c.text.DrawLine(l, e.line(k), n.textX, ty+float32(k)*lh, color, plain, op)
		}
		return
	}
	colors := n.codeColors(c)
	st := e.lineStarts()
	ready, more := e.lexTo(e.para[last])
	if more {
		c.wantFrame = true
	}
	caretRow, rowStart := e.lineOf(e.caret)
	pc, pn := e.caret-rowStart, len(e.preedit)
	para := e.para[first]
	paraStart := first // the row its text line starts on
	for paraStart > 0 && e.soft[paraStart] {
		paraStart--
	}
	for k := first; k <= last; k++ {
		if e.para[k] != para {
			para, paraStart = e.para[k], k
		}
		var color func(int) render.Color
		if para < ready {
			if kinds := e.kinds(para); kinds != nil {
				off := st[k] - st[paraStart] // the row's first rune in its line
				color = func(i int) render.Color {
					if pn > 0 && k == caretRow {
						switch {
						case i >= pc+pn:
							i -= pn
						case i >= pc:
							return plain
						}
					}
					if i += off; i < len(kinds) {
						if col := colors[kinds[i]]; col.A > 0 {
							return col.r()
						}
					}
					return plain
				}
			}
		}
		c.text.DrawLine(l, e.line(k), n.textX, ty+float32(k)*lh, color, plain, op)
	}
}
