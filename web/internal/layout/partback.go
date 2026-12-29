package layout

import "github.com/undefinedopcode/zeropoint/web/internal/style"

// The backgrounds of a table's rows, row groups, columns and column groups
// are painted behind its cells (CSS 2 17.5.1), each cell showing its part of
// one as big as the row (or what it is) is: not in the spacing between
// cells, nor where a row has none.

// isTablePart says whether b is a row, a row group, a column or a column
// group.
func isTablePart(b *Box) bool {
	k := dk(b)
	return k == style.DisplayTableRow || isRowGroup(k) || isColumn(k)
}

// partBackground paints the background of b, a table's part.
func (pt *painter) partBackground(b *Box) {
	bg := b.Style.Background
	if bg.Color.A == 0 && len(bg.Layers) == 0 {
		return
	}
	x, y, w, h := pt.snap(b.X, b.Y, b.W, b.H)
	eachPartCell(b, func(c *Box) {
		if c.Style.Hidden() || !pt.visible(c.X, c.Y, c.W, c.H) {
			return
		}
		cx, cy, cw, ch := pt.snap(c.X, c.Y, c.W, c.H)
		text := func() { pt.inside(c, func() { pt.inked(c) }) } // (what background-clip: text keeps it to)
		if bg.Color.A > 0 {
			pt.clipped(cx, cy, cw, ch, c, bg.Clip, text, func() { pt.fillShape(cx, cy, cw, ch, corners{}, bg.Color) })
		}
		for i := len(bg.Layers) - 1; i >= 0; i-- {
			l := &bg.Layers[i]
			pt.clipped(cx, cy, cw, ch, c, l.Clip, text, func() {
				pt.bgLayerArea(l, b, x, y, w, h, corners{}, [4]float32{cx, cy, cw, ch})
			})
		}
	})
}

// eachPartCell calls f with each cell that shows table part b's background.
func eachPartCell(b *Box, f func(c *Box)) {
	switch k := dk(b); {
	case k == style.DisplayTableRow:
		for _, c := range b.Children {
			if c.Kind == Block && dk(c) == style.DisplayTableCell && !outOfFlow(c) {
				f(c)
			}
		}
	case isRowGroup(k):
		for _, r := range b.Children {
			if r.Kind == Block && dk(r) == style.DisplayTableRow {
				eachPartCell(r, f)
			}
		}
	default:
		t := b.Parent
		if t != nil && isColumn(dk(t)) {
			t = t.Parent
		}
		if t == nil || t.tg == nil {
			return
		}
		for _, c := range t.tg.cells {
			if c.col >= len(t.tg.cols) {
				continue
			}
			if x := t.tg.cols[c.col].box; x != nil && (x == b || x.Parent == b) {
				f(c.b)
			}
		}
	}
}
