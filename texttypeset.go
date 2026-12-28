package zeropoint

import (
	"math"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// typesetText is a text field's text as its El's Typesetting lays it out:
// its rows, all of them, each line's kept by its text, so an edit lays
// out only the line it's in.
type typesetText struct {
	by    *Typesetting
	ts    *text.System
	scale float32

	lines map[laidLine][]text.Row
	rows  []text.Row
	at    int // the edit's version rows are of
	ok    bool
	mask  bool
	// lo and hi are how far the rows go, left and right.
	lo, hi float32
}

type laidLine struct {
	s     string
	first bool
}

// use has the text laid out by t (nil: by the toolkit).
func (l *typesetText) use(t *Typesetting, ts *text.System, scale float32) {
	if t == nil {
		*l = typesetText{}
		return
	}
	if l.by == nil || l.by.Key != t.Key || l.scale != scale || l.ts != ts {
		l.lines, l.ok = nil, false
	}
	l.by, l.ts, l.scale = t, ts, scale
}

// typeset says whether the app lays the text out.
func (e *textEdit) typeset() bool { return e.laid.by != nil }

// typesetRows are the text's rows as laid out, with the preedit in its
// place, and sets starts, soft and para.
func (e *textEdit) typesetRows() []text.Row {
	l := &e.laid
	if l.ok && l.at == e.version && l.mask == e.masked {
		return l.rows
	}
	if l.lines == nil || len(l.lines) > 4096 {
		l.lines = map[laidLine][]text.Row{}
	}
	str := string(e.text)
	if len(e.preedit) > 0 {
		str = string(e.text[:e.caret]) + string(e.preedit) + string(e.text[e.caret:])
	}
	if e.masked {
		str = strings.Repeat("•", len(e.text)+len(e.preedit))
	}
	l.rows, l.lo, l.hi = l.rows[:0], 0, 0
	e.starts, e.soft, e.para = e.starts[:0], e.soft[:0], e.para[:0]
	var y float32
	from, para := 0, 0 // (from: in runes, as shown)
	for {
		line, rest, more := str, "", false
		if e.multiline {
			line, rest, more = strings.Cut(str, "\n")
		}
		k := laidLine{line, para == 0}
		rows, ok := l.lines[k]
		if !ok {
			rows = l.by.Rows(l.ts, line, k.first, l.scale)
			l.lines[k] = rows
		}
		n := 0
		for i, r := range rows {
			r.Top += y
			l.rows = append(l.rows, r)
			l.lo, l.hi = min(l.lo, r.Line.Left()), max(l.hi, r.Line.Width)
			e.starts, e.soft, e.para = append(e.starts, e.textIndex(from+n)), append(e.soft, i > 0), append(e.para, para)
			n += r.Line.Runes
		}
		if len(rows) > 0 {
			y += rows[len(rows)-1].Top + rows[len(rows)-1].Height
		}
		if !more {
			break
		}
		str, from, para = rest, from+n+1, para+1
	}
	l.at, l.ok, l.mask = e.version, true, e.masked
	return l.rows
}

// rowTop is where line k's top is, from the first's (past the last: the
// end of the text).
func (e *textEdit) rowTop(k int) float32 {
	if !e.typeset() {
		return float32(k) * e.lineH()
	}
	rows := e.typesetRows()
	if k >= len(rows) {
		return rows[len(rows)-1].Top + rows[len(rows)-1].Height
	}
	return rows[max(0, k)].Top
}

// rowH is line k's height.
func (e *textEdit) rowH(k int) float32 {
	if !e.typeset() {
		return e.lineH()
	}
	rows := e.typesetRows()
	return rows[max(0, min(k, len(rows)-1))].Height
}

// rowAt is the line at y, from the first's top (it may be past them).
func (e *textEdit) rowAt(y float32) int {
	if !e.typeset() {
		return int(math.Floor(float64(y / e.lineH())))
	}
	rows := e.typesetRows()
	return sort.Search(len(rows), func(k int) bool { return rows[k].Top > y }) - 1
}

// left is how far left of the field's edge its text goes (0, or less).
func (e *textEdit) left() float32 {
	if !e.typeset() {
		return 0
	}
	e.typesetRows()
	return e.laid.lo
}

// drawRow draws line k of the text, the first's top at ty.
func (n *node) drawRow(l *render.List, c *frameCtx, k int, ty float32, color func(int) render.Color, plain render.Color, op float32) {
	e := n.edit
	if !e.typeset() {
		c.text.DrawLine(l, e.line(k), n.textX, ty+float32(k)*e.lineH(), color, plain, op)
		return
	}
	paintRow(l, c, e.typesetRows()[k], n.textX, ty, color, plain, op)
}

func paintRow(l *render.List, c *frameCtx, r text.Row, x, y float32, color func(int) render.Color, plain render.Color, op float32) {
	y += r.Top
	if r.Adorn != nil {
		r.Adorn(l, x, y, op, false)
	}
	c.text.DrawLine(l, r.Line, x, y, color, plain, op)
	if r.Adorn != nil {
		r.Adorn(l, x, y, op, true)
	}
}

// drawLaid draws str, all of it, as rows lays it out.
func (n *node) drawLaid(l *render.List, c *frameCtx, rows func(*text.System, string, bool, float32) []text.Row, str string, ty float32, col Color, op float32) {
	for i, line := range strings.Split(str, "\n") {
		var h float32
		for _, r := range rows(c.text, line, i == 0, c.scale) {
			paintRow(l, c, r, n.textX, ty, nil, col.r(), op)
			h = r.Top + r.Height
		}
		ty += h
	}
}
