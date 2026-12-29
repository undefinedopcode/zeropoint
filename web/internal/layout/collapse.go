package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A collapsed table's borders. Each edge of its grid, a cell long, is
// given the strongest of the borders that meet there: of the cells beside
// it, their rows, row groups, columns, column groups, and the table. The
// table paints them, over its cells' backgrounds.

// gridEdge is one edge's border: nil, or whose it is (the lower, the
// earlier; it wins where two alike cross).
type gridEdge struct {
	s     *style.BorderSide
	order int32
	in    bool // it's inside a cell that spans it: nobody's
}

var borderRank = map[string]int{"double": 8, "solid": 7, "dashed": 6, "dotted": 5, "ridge": 4, "outset": 3, "groove": 2, "inset": 1}

// beats says whether border c wins an edge from a (CSS 2.1 §17.6.2.1):
// hidden, then the wider, then by style.
func beats(c, a *style.BorderSide) bool {
	switch {
	case c == nil || c.Style == "none" || c.Style == "":
		return false
	case a == nil:
		return true
	case a.Style == "hidden" || c.Style == "hidden":
		return a.Style != "hidden"
	case c.Width != a.Width:
		return c.Width > a.Width
	}
	return borderRank[c.Style] > borderRank[a.Style]
}

// cellSides are a cell's sides, as wide as their edges' widest, and where
// it is in its table.
type cellSides struct {
	b  [4]style.BorderSide
	at *tcell
}

// paints says whether there's a line at e.
func (e gridEdge) paints() bool { return e.s != nil && e.s.Style != "hidden" && e.s.Width > 0 }

func (e gridEdge) width() float32 {
	if !e.paints() {
		return 0
	}
	return e.s.Width
}

// over says whether e's line goes on through where it meets o's.
func (e gridEdge) over(o gridEdge) bool {
	switch {
	case !o.paints() || e.s == o.s:
		return true
	case e.s.Width != o.s.Width:
		return e.s.Width > o.s.Width
	case e.s.Style != o.s.Style:
		return borderRank[e.s.Style] > borderRank[o.s.Style]
	}
	return e.order <= o.order
}

// across is the edge along the top of slot (row, col), down the one along
// its start: none outside the grid.
func (tg *tgrid) across(row, col int) *gridEdge {
	if row < 0 || row > len(tg.rows) || col < 0 || col >= tg.ncols {
		return &gridEdge{}
	}
	return &tg.hz[row*tg.ncols+col]
}

func (tg *tgrid) down(row, col int) *gridEdge {
	if row < 0 || row >= len(tg.rows) || col < 0 || col > tg.ncols {
		return &gridEdge{}
	}
	return &tg.vt[row*(tg.ncols+1)+col]
}

// column is column i's <col>, or nil.
func (tg *tgrid) column(i int) *Box {
	if i < 0 || i >= len(tg.cols) || dk(tg.cols[i].box) != style.DisplayTableColumn {
		return nil
	}
	return tg.cols[i].box
}

// colGroup is the <colgroup> column i is in, or nil.
func (tg *tgrid) colGroup(i int) *Box {
	if i < 0 || i >= len(tg.cols) {
		return nil
	}
	b := tg.cols[i].box
	if dk(b) == style.DisplayTableColumn {
		b = b.Parent
	}
	if b == nil || dk(b) != style.DisplayTableColumnGroup {
		return nil
	}
	return b
}

// collapse resolves the grid's edges, each cell's sides from them, and
// the table's outer half borders.
func (tg *tgrid) collapse(b *Box) {
	nr, nc := len(tg.rows), tg.ncols
	tg.hz, tg.vt = make([]gridEdge, (nr+1)*nc), make([]gridEdge, nr*(nc+1))
	// Which side a column's start and end are on.
	st, en := 3, 1
	if b.Style.Direction == "rtl" {
		st, en = 1, 3
	}
	order := int32(0)
	// round gives box x's sides to the edges round rows [r0, r1) and
	// columns [c0, c1).
	round := func(x *Box, r0, r1, c0, c1 int) {
		order++
		if x == nil || x.Style == nil {
			return
		}
		give := func(e *gridEdge, i int) {
			if s := &x.Style.Border[i]; !e.in && beats(s, e.s) {
				e.s, e.order = s, order
			}
		}
		for c := c0; c < c1; c++ {
			give(tg.across(r0, c), 0)
			give(tg.across(r1, c), 2)
		}
		for r := r0; r < r1; r++ {
			give(tg.down(r, c0), st)
			give(tg.down(r, c1), en)
		}
	}
	for _, c := range tg.cells {
		r1, c1 := min(c.row+c.rs, nr), min(c.col+c.cs, nc)
		for r := c.row; r < r1; r++ {
			for x := c.col; x < c1; x++ {
				if r > c.row {
					tg.across(r, x).in = true
				}
				if x > c.col {
					tg.down(r, x).in = true
				}
			}
		}
		round(c.b, c.row, r1, c.col, c1)
	}
	for i, r := range tg.rows {
		round(r, i, i+1, 0, nc)
	}
	for i := 0; i < nr; {
		from, g := i, tg.groups[i]
		for i++; i < nr && tg.groups[i] == g; i++ {
		}
		round(g, from, i, 0, nc)
	}
	if nr > 0 {
		for i := range tg.cols {
			round(tg.column(i), 0, nr, i, i+1)
		}
		for i := 0; i < len(tg.cols); {
			from, g := i, tg.colGroup(i)
			for i++; i < len(tg.cols) && tg.colGroup(i) == g; i++ {
			}
			round(g, 0, nr, from, i)
		}
		round(b, 0, nr, 0, nc)
	}

	side := func(e *gridEdge, s *style.BorderSide) {
		if w := e.width(); w > s.Width {
			*s = *e.s
		}
	}
	for _, c := range tg.cells {
		var e [4]style.BorderSide
		r1, c1 := min(c.row+c.rs, nr), min(c.col+c.cs, nc)
		for x := c.col; x < c1; x++ {
			side(tg.across(c.row, x), &e[0])
			side(tg.across(r1, x), &e[2])
		}
		for r := c.row; r < r1; r++ {
			side(tg.down(r, c.col), &e[st])
			side(tg.down(r, c1), &e[en])
		}
		c.b.coll = &cellSides{e, c}
	}
	for x := range nc {
		tg.outer[0] = max(tg.outer[0], tg.across(0, x).width()/2)
		tg.outer[2] = max(tg.outer[2], tg.across(nr, x).width()/2)
	}
	for r := range nr {
		tg.outer[st] = max(tg.outer[st], tg.down(r, 0).width()/2)
		tg.outer[en] = max(tg.outer[en], tg.down(r, nc).width()/2)
	}
	if len(tg.cells) == 0 {
		for i := range 4 {
			if s := b.Style.Border[i]; s.Style != "none" && s.Style != "hidden" {
				tg.outer[i] = s.Width / 2
			}
		}
	}
}

// collapsedOver paints the borders round b, a cell, row or group of a
// collapsed table that's painted after the table's own were (it's
// positioned, say): over it, where they're its.
func (pt *painter) collapsedOver(b *Box) {
	t := b.Parent
	for t != nil && t.tg == nil {
		if k := dk(t); k != style.DisplayTableRow && !isRowGroup(k) {
			return
		}
		t = t.Parent
	}
	if t == nil || t.tg.hz == nil {
		return
	}
	tg := t.tg
	r0, r1, c0, c1 := 0, 0, 0, tg.ncols
	if b.coll != nil {
		c := b.coll.at
		r0, r1, c0, c1 = c.row, min(c.row+c.rs, len(tg.rows)), c.col, min(c.col+c.cs, tg.ncols)
	} else {
		in := func(i int) bool { return tg.rows[i] == b || tg.groups[i] == b }
		for r0 < len(tg.rows) && !in(r0) {
			r0++
		}
		for r1 = r0; r1 < len(tg.rows) && in(r1); r1++ {
		}
	}
	pt.pushClip(pt.snap(b.X, b.Y, b.W, b.H))
	pt.collapsed(t, r0, r1, c0, c1)
	pt.popClip()
}

// collapsed paints collapsed table b's borders, round and in rows [r0,
// r1) and columns [c0, c1).
func (pt *painter) collapsed(b *Box, r0, r1, c0, c1 int) {
	tg := b.tg
	if len(tg.xs) != tg.ncols+1 || len(tg.ys) != len(tg.rows)+1 || b.Style.Hidden() || pt.hit != nil || pt.ink || pt.offSheet(b.Y, b.H) {
		return
	}
	rtl := b.Style.Direction == "rtl"
	nr := len(tg.rows)
	// line paints e's, from one crossing to the next: at each it goes on
	// through half of what crosses it, or gives way as much.
	line := func(e *gridEdge, flat bool, from, to, at float32, a, z [3]*gridEdge) {
		if !e.paints() {
			return
		}
		ends := [2]float32{from, to}
		for k, o := range [2][3]*gridEdge{a, z} {
			by := max(o[1].width(), o[2].width()) / 2
			if e.over(*o[0]) && e.over(*o[1]) && e.over(*o[2]) {
				by = -by
			}
			if k == 1 {
				by = -by
			}
			if !flat || !rtl {
				ends[k] += by
			} else {
				ends[k] -= by
			}
		}
		if ends[0] > ends[1] {
			ends[0], ends[1] = ends[1], ends[0]
		}
		w := e.s.Width
		x, y, dx, dy := ends[0], at-w/2, ends[1]-ends[0], w
		if !flat {
			x, y, dx, dy = y, x, dy, dx
		}
		x, y = b.X+x, b.Y+y
		if !pt.visible(x, y, dx, dy) {
			return
		}
		x, y, dx, dy = pt.snap(x, y, dx, dy)
		pt.tableLine(x+pt.dx, y+pt.dy, dx, dy, e.s, flat)
	}
	for r := r0; r <= r1; r++ {
		if y := b.Y + tg.ys[r]; nr > 50 && !pt.visible(b.X, y-20, b.W, tg.ys[min(r+1, nr)]-tg.ys[r]+40) {
			continue
		}
		for c := c0; c < c1; c++ {
			line(tg.across(r, c), true, tg.xs[c], tg.xs[c+1], tg.ys[r],
				[3]*gridEdge{tg.across(r, c-1), tg.down(r-1, c), tg.down(r, c)},
				[3]*gridEdge{tg.across(r, c+1), tg.down(r-1, c+1), tg.down(r, c+1)})
		}
		if r < r1 {
			for c := c0; c <= c1; c++ {
				line(tg.down(r, c), false, tg.ys[r], tg.ys[r+1], tg.xs[c],
					[3]*gridEdge{tg.down(r-1, c), tg.across(r, c-1), tg.across(r, c)},
					[3]*gridEdge{tg.down(r+1, c), tg.across(r+1, c-1), tg.across(r+1, c)})
			}
		}
	}
}

// tableLine paints one: inset looks as ridge does, outset as groove.
func (pt *painter) tableLine(x, y, w, h float32, s *style.BorderSide, flat bool) {
	thick, i := w, 3
	if flat {
		thick, i = h, 0
	}
	d := side{style: s.Style, w: thick, c: s.Color}
	switch s.Style {
	case "inset":
		d.style = "ridge"
	case "outset":
		d.style = "groove"
	}
	// part is a strip of it, from at, as thick as wide.
	part := func(at, wide float32, c style.Color) {
		if flat {
			pt.p.Rect(x, y+at, w, wide, zc(c))
		} else {
			pt.p.Rect(x+at, y, wide, h, zc(c))
		}
	}
	px := pt.pixel()
	switch {
	case d.style == "dashed" || d.style == "dotted":
		pt.dashSide([4]float32{x, y, w, h}, d, flat, zc(s.Color))
	case d.style == "double" && thick >= 3*px:
		third := doubled(thick, px)
		part(0, third, s.Color)
		part(thick-third, third, s.Color)
	case (d.style == "groove" || d.style == "ridge") && thick >= 2*px:
		half := ceilTo(thick/2, px)
		part(0, half, shade(d, i, true))
		part(half, thick-half, shade(d, i, false))
	default:
		part(0, thick, s.Color)
	}
}

// ceilTo is v up to a whole number of px.
func ceilTo(v, px float32) float32 { return float32(math.Ceil(float64(v/px)-0.01)) * px }

// floorTo is v down to a whole number of px.
func floorTo(v, px float32) float32 { return float32(math.Floor(float64(v/px)+0.01)) * px }
