package layout

import (
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Table layout (CSS 2.1 §17): the cells are put in a grid by their row
// and column spans; columns are as wide as their cells need, between
// their min- and max-content widths as the room allows (automatic
// layout), or as the first row says (table-layout: fixed); rows are as
// tall as their tallest cell, and each cell is aligned in its row by
// vertical-align. Borders are separate (spaced by border-spacing) or
// collapsed (each edge shared by the cells and the table either side of
// it, the widest winning, half of it in each).

type tcell struct {
	b                *Box
	row, col, rs, cs int
	// natural is the cell's content height, laid out at its width.
	natural float32
	// need is the border-box height it needs: content or height.
	need float32
	// laidH is the border-box height the measuring pass left it.
	laidH float32
}

type tgrid struct {
	rows   []*Box   // in order: header groups first, footer groups last
	groups []*Box   // each row's group (nil: a row of the table itself)
	cells  []*tcell // in row order
	ncols  int
	cols   []colSpec
	caps   []*Box
	// outer are a collapsed table's half outer borders.
	outer [4]float32

	// The last layout: the grid's top inside the table's box and its
	// height (border box).
	top, h float32
}

type colSpec struct {
	width style.Length // from <col>
	box   *Box
}

func attrSpan(b *Box, name string, def int) int {
	if b.Node == nil || b.Anonymous {
		return def
	}
	v := strings.TrimSpace(b.Node.Attr(name))
	if v == "" {
		return def
	}
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(v[:end])
	if err != nil {
		return def
	}
	return n
}

// tableGrid is b's grid, made once per box tree.
func tableGrid(b *Box) *tgrid {
	if b.tg != nil {
		return b.tg
	}
	tg := &tgrid{}
	b.tg = tg
	var heads, bodies, foots []*Box
	addCol := func(c *Box, w style.Length) {
		n := min(max(attrSpan(c, "span", 1), 1), 1000)
		for range n {
			tg.cols = append(tg.cols, colSpec{width: w, box: c})
		}
	}
	for _, c := range b.Children {
		k := dk(c)
		switch {
		case c.Kind != Block || outOfFlow(c):
		case k == style.DisplayTableCaption:
			tg.caps = append(tg.caps, c)
		case k == style.DisplayTableColumnGroup:
			if len(c.Children) == 0 {
				addCol(c, c.Style.Width)
			}
			for _, col := range c.Children {
				w := col.Style.Width
				if w.Kind != style.Fixed {
					w = c.Style.Width
				}
				addCol(col, w)
			}
		case k == style.DisplayTableColumn:
			addCol(c, c.Style.Width)
		case k == style.DisplayTableHeaderGroup && heads == nil:
			heads = append(heads, c)
		case k == style.DisplayTableFooterGroup && foots == nil:
			foots = append(foots, c)
		default:
			bodies = append(bodies, c)
		}
	}
	// Slots taken by row spans from rows above: by row, then column.
	taken := map[[2]int]bool{}
	for _, g := range append(append(heads, bodies...), foots...) {
		var rows []*Box
		group := g
		if dk(g) == style.DisplayTableRow {
			rows, group = []*Box{g}, nil
		} else {
			for _, r := range g.Children {
				if r.Kind == Block && dk(r) == style.DisplayTableRow {
					rows = append(rows, r)
				}
			}
		}
		first := len(tg.rows)
		var spans []*tcell
		for _, r := range rows {
			ri := len(tg.rows)
			tg.rows = append(tg.rows, r)
			tg.groups = append(tg.groups, group)
			col := 0
			for _, c := range r.Children {
				if c.Kind != Block || dk(c) != style.DisplayTableCell {
					continue
				}
				for taken[[2]int{ri, col}] {
					col++
				}
				cs := min(max(attrSpan(c, "colspan", 1), 1), 1000)
				rs := min(max(attrSpan(c, "rowspan", 1), 0), 65534)
				cell := &tcell{b: c, row: ri, col: col, rs: max(rs, 1), cs: cs}
				if rs == 0 {
					spans = append(spans, cell) // to the end of the group
				}
				tg.cells = append(tg.cells, cell)
				for y := range cell.rs {
					for x := range cs {
						taken[[2]int{ri + y, col + x}] = true
					}
				}
				col += cs
				tg.ncols = max(tg.ncols, col)
			}
		}
		// Row spans past the group's end stop at it.
		last := len(tg.rows)
		for _, c := range tg.cells {
			if c.row >= first && c.row < last && c.row+c.rs > last {
				c.rs = last - c.row
			}
		}
		for _, c := range spans {
			c.rs = last - c.row
		}
	}
	tg.ncols = max(tg.ncols, len(tg.cols))
	if b.Style.BorderCollapse {
		tg.collapse(b)
	}
	return tg
}

// ------------------------------------------------- collapsed borders --

// stronger says which of two borders wins an edge (CSS 2.1 §17.6.2.1):
// hidden, then the wider, then by style.
func stronger(a, c style.BorderSide) style.BorderSide {
	rank := map[string]int{"double": 8, "solid": 7, "dashed": 6, "dotted": 5, "ridge": 4, "outset": 3, "groove": 2, "inset": 1}
	switch {
	case a.Style == "hidden":
		return a
	case c.Style == "hidden":
		return c
	case a.Style == "none" || a.Style == "" || a.Width == 0:
		return c
	case c.Style == "none" || c.Style == "" || c.Width == 0:
		return a
	case c.Width > a.Width:
		return c
	case a.Width > c.Width:
		return a
	case rank[c.Style] > rank[a.Style]:
		return c
	}
	return a
}

// collapse resolves each cell's edges, and the table's outer half
// borders.
func (tg *tgrid) collapse(b *Box) {
	at := map[[2]int]*tcell{}
	for _, c := range tg.cells {
		for y := range c.rs {
			for x := range c.cs {
				at[[2]int{c.row + y, c.col + x}] = c
			}
		}
	}
	side := func(x *Box, i int) style.BorderSide {
		if x == nil || x.Style == nil {
			return style.BorderSide{}
		}
		return x.Style.Border[i]
	}
	nrows := len(tg.rows)
	// Which side a column's start and end are on.
	st, en := 3, 1
	if b.Style.Direction == "rtl" {
		st, en = 1, 3
	}
	for _, c := range tg.cells {
		var e [4]style.BorderSide
		for i := range 4 {
			e[i] = side(c.b, i)
		}
		top, bot := c.row, c.row+c.rs-1
		// Rows' and groups' borders where the cell meets them.
		e[0] = stronger(e[0], side(tg.rows[top], 0))
		e[2] = stronger(e[2], side(tg.rows[bot], 2))
		if top == 0 || tg.groups[top] != tg.groups[top-1] {
			e[0] = stronger(e[0], side(tg.groups[top], 0))
		}
		if bot == nrows-1 || tg.groups[bot] != tg.groups[bot+1] {
			e[2] = stronger(e[2], side(tg.groups[bot], 2))
		}
		if c.col == 0 {
			e[st] = stronger(e[st], side(tg.rows[top], st))
		}
		if c.col+c.cs == tg.ncols {
			e[en] = stronger(e[en], side(tg.rows[top], en))
		}
		// Neighbours'.
		if n := at[[2]int{top - 1, c.col}]; n != nil {
			e[0] = stronger(e[0], side(n.b, 2))
		}
		if n := at[[2]int{bot + 1, c.col}]; n != nil {
			e[2] = stronger(e[2], side(n.b, 0))
		}
		if n := at[[2]int{top, c.col - 1}]; n != nil {
			e[st] = stronger(e[st], side(n.b, en))
		}
		if n := at[[2]int{top, c.col + c.cs}]; n != nil {
			e[en] = stronger(e[en], side(n.b, st))
		}
		// The table's, at its edges.
		if top == 0 {
			e[0] = stronger(e[0], side(b, 0))
		}
		if bot == nrows-1 {
			e[2] = stronger(e[2], side(b, 2))
		}
		if c.col == 0 {
			e[st] = stronger(e[st], side(b, st))
		}
		if c.col+c.cs == tg.ncols {
			e[en] = stronger(e[en], side(b, en))
		}
		for i := range 4 {
			if e[i].Style == "hidden" || e[i].Style == "none" || e[i].Style == "" {
				e[i].Width = 0
			}
		}
		c.b.coll = &e
		if top == 0 {
			tg.outer[0] = max(tg.outer[0], e[0].Width/2)
		}
		if bot == nrows-1 {
			tg.outer[2] = max(tg.outer[2], e[2].Width/2)
		}
		if c.col == 0 {
			tg.outer[st] = max(tg.outer[st], e[st].Width/2)
		}
		if c.col+c.cs == tg.ncols {
			tg.outer[en] = max(tg.outer[en], e[en].Width/2)
		}
	}
	if len(tg.cells) == 0 {
		for i := range 4 {
			if s := side(b, i); s.Style != "none" && s.Style != "hidden" {
				tg.outer[i] = s.Width / 2
			}
		}
	}
}

// --------------------------------------------------------- columns --

// spacing is the table's border spacing: none when collapsed.
func spacing(b *Box) (h, v float32) {
	if b.Style.BorderCollapse {
		return 0, 0
	}
	return b.Style.BorderSpacing[0], b.Style.BorderSpacing[1]
}

type colw struct {
	mn, mx float32
	fixed  bool    // has a specified width
	pct    float32 // a percentage width (0: none)
}

// cellSpec is a cell's width: specified, in pixels (border box), or a
// percentage.
func cellSpec(c *Box, hz float32) (px, pct float32) {
	w := c.Style.Width
	if w.Kind != style.Fixed {
		return -1, 0
	}
	if w.HasPct() {
		if w.Px == 0 {
			return -1, w.Pct
		}
		return -1, 0
	}
	v := w.Resolve(0)
	if c.Style.BoxSizing != "border-box" {
		v += hz
	}
	return v, 0
}

// columns works out each column's min and max widths from its cells.
func (l *Layout) columns(b *Box, tg *tgrid) []colw {
	cols := make([]colw, tg.ncols)
	hs, _ := spacing(b)
	for i, cs := range tg.cols {
		if w := cs.width; w.Kind == style.Fixed {
			if w.HasPct() {
				cols[i].pct = w.Pct
			} else {
				v := w.Resolve(0)
				cols[i].mn, cols[i].mx, cols[i].fixed = 0, v, true
			}
		}
	}
	measure := func(c *tcell) (mn, mx, px, pct float32) {
		edges(c.b, 0)
		hz := c.b.B[1] + c.b.B[3] + c.b.P[1] + c.b.P[3]
		mn, mx = l.preferred(c.b)
		mn, mx = mn+hz, mx+hz
		px, pct = cellSpec(c.b, hz)
		if px >= 0 {
			mn = max(mn, l.minWidth(c.b, hz))
			mx = max(mn, px)
		}
		limit := func(v style.Length) (float32, bool) {
			if v.Kind != style.Fixed || v.HasPct() || v.IsCalcSize() {
				return 0, false
			}
			return contentSize(c.b, v, -1, true) + hz, true
		}
		if v, ok := limit(c.b.Style.MaxWidth); ok {
			mx = max(mn, min(mx, v))
		}
		if v, ok := limit(c.b.Style.MinWidth); ok {
			mn, mx = max(mn, v), max(mx, v)
		}
		if px >= 0 {
			px = mx
		}
		return mn, mx, px, pct
	}
	for _, c := range tg.cells {
		if c.cs != 1 {
			continue
		}
		mn, mx, px, pct := measure(c)
		k := &cols[c.col]
		if px >= 0 {
			if k.fixed {
				k.mx = max(k.mx, px)
			} else {
				k.mx = px
			}
			k.fixed = true
		}
		k.mn = max(k.mn, mn)
		if !k.fixed || px < 0 {
			k.mx = max(k.mx, mx)
		}
		k.mx = max(k.mx, k.mn)
		k.pct = max(k.pct, pct)
	}
	// Spanning cells, narrowest span first, spread what they need over
	// the columns they span.
	for span := 2; span <= tg.ncols; span++ {
		for _, c := range tg.cells {
			if c.cs != span {
				continue
			}
			mn, mx, _, _ := measure(c)
			gaps := hs * float32(span-1)
			var smn, smx float32
			for x := c.col; x < c.col+span; x++ {
				smn, smx = smn+cols[x].mn, smx+cols[x].mx
			}
			if d := mn - gaps - smn; d > 0 {
				spread(cols[c.col:c.col+span], d, func(k *colw) float32 { return k.mx }, func(k *colw, v float32) { k.mn += v; k.mx = max(k.mx, k.mn) })
			}
			smx = 0
			for x := c.col; x < c.col+span; x++ {
				smx += cols[x].mx
			}
			if d := mx - gaps - smx; d > 0 {
				spread(cols[c.col:c.col+span], d, func(k *colw) float32 { return k.mx }, func(k *colw, v float32) { k.mx += v })
			}
		}
	}
	return cols
}

// minWidth is a cell's min-content width (border box).
func (l *Layout) minWidth(c *Box, hz float32) float32 {
	mn, _ := l.preferred(c)
	return mn + hz
}

// spread adds d to columns in proportion to weight (evenly if they all
// weigh nothing).
func spread(cols []colw, d float32, weight func(*colw) float32, add func(*colw, float32)) {
	var total float32
	for i := range cols {
		total += weight(&cols[i])
	}
	for i := range cols {
		if total > 0 {
			add(&cols[i], d*weight(&cols[i])/total)
		} else {
			add(&cols[i], d/float32(len(cols)))
		}
	}
}

// tablePreferred is a table's min- and max-content widths (its grid's,
// or its captions' min if wider).
func (l *Layout) tablePreferred(b *Box) (mn, mx float32) {
	tg := tableGrid(b)
	hs, _ := spacing(b)
	gaps := hs * float32(tg.ncols+1)
	if tg.ncols == 0 {
		gaps = 0
	}
	if fixedLayout(b) {
		// Only the specified widths count.
		w := l.fixedColumns(b, tg, -1)
		for _, v := range w {
			mn += v
		}
		mn += gaps
		if b.Style.Width.Pct != 0 {
			// A percentage of what it's in: as wide as it's let be
			// (Blink's, as Gecko's: a box that fits its content, a
			// flex item, a float, fills what it's given).
			return mn, max(mn, tableMaxWidth)
		}
		return mn, mn
	}
	cols := l.columns(b, tg)
	for _, c := range cols {
		mn, mx = mn+c.mn, mx+c.mx
	}
	if scalesColumns(b) {
		// Wide enough that its percentage columns get their
		// percentages and the rest what's left (Blink's: a 50% column
		// that wants 100px wants a table of 200px).
		var maxPct, nonPct float32
		left := float32(100)
		for _, c := range cols {
			if c.pct > 0 {
				p := min(c.pct, left)
				maxPct = max(maxPct, c.mx*100/max(p, 0.01))
				left -= p
			} else {
				nonPct += c.mx
			}
		}
		nonPct = nonPct * 100 / max(left, 0.01)
		mx = min(max(mx, nonPct, maxPct), tableMaxWidth)
	}
	mn, mx = mn+gaps, mx+gaps
	for _, c := range tg.caps {
		cmn, _ := l.contribution(c)
		mn = max(mn, cmn-(b.B[1]+b.B[3]+b.P[1]+b.P[3]))
	}
	return mn, max(mn, mx)
}

// scalesColumns says whether table t's max-content width is widened for
// its percentage columns (Blink's ShouldScaleColumnsForSelf): not when
// it's in a cell of an auto-width table, or one spanning columns, where
// the outer table's columns would take the widening on.
func scalesColumns(t *Box) bool {
	if inFlexOrGridItem(t) {
		return false
	}
	for t != nil {
		if w := t.Style.Width; w.Kind == style.Fixed && !w.HasPct() {
			return true // (as wide as it says)
		}
		cb := t.Parent
		for cb != nil && dk(cb) != style.DisplayTableCell && (cb.Style == nil || cb.Style.Width.Kind == style.Auto) &&
			!(cb.Style != nil && (cb.Style.Position == "absolute" || cb.Style.Position == "fixed")) {
			cb = cb.Parent
		}
		t = nil
		if cb != nil && dk(cb) == style.DisplayTableCell && (cb.Style.Width.Kind == style.Auto || cb.Style.Width.HasPct()) {
			tbl := cb.Parent
			for tbl != nil && dk(tbl) != style.DisplayTable && dk(tbl) != style.DisplayInlineTable {
				tbl = tbl.Parent
			}
			if tbl == nil || attrSpan(cb, "colspan", 1) > 1 || tbl.Style.Width.Kind == style.Auto {
				return false
			}
			t = tbl
		}
	}
	return true
}

// inFlexOrGridItem says whether box b sizes to fit a flex or grid item
// (it, or what it's in up to one, of auto width), which takes a table's
// max-content as its columns' sum, unwidened for percentages (Chrome's;
// floats, inline-blocks and absolute boxes widen it).
func inFlexOrGridItem(b *Box) bool {
	for x := b; x != nil; x = x.Parent {
		if p := x.Parent; p != nil {
			switch dk(p) {
			case style.DisplayFlex, style.DisplayInlineFlex, style.DisplayGrid, style.DisplayInlineGrid:
				return true
			}
		}
		if x == b {
			continue
		}
		s := x.Style
		if s == nil {
			continue
		}
		if s.Float != "" && s.Float != "none" || s.Position == "absolute" || s.Position == "fixed" ||
			dk(x) == style.DisplayInlineBlock || dk(x) == style.DisplayTableCell || s.Width.Kind != style.Auto {
			return false
		}
	}
	return false
}

// tableMaxWidth is the max-content width of a fixed-layout table with a
// percentage width (Blink's kTableMaxWidth).
const tableMaxWidth = 1_000_000

func fixedLayout(b *Box) bool {
	return b.Style.TableLayout == "fixed" && b.Style.Width.Kind == style.Fixed
}

// fixedColumns are a fixed-layout table's column widths, from the
// columns and the first row, in avail (< 0: only the specified widths).
func (l *Layout) fixedColumns(b *Box, tg *tgrid, avail float32) []float32 {
	w := make([]float32, tg.ncols)
	set := make([]bool, tg.ncols)
	pct := make([]bool, tg.ncols) // (a percentage's)
	base := max(avail, 0)
	for i, cs := range tg.cols {
		if cs.width.Kind == style.Fixed {
			w[i], set[i], pct[i] = max(0, cs.width.Resolve(base)), true, cs.width.Pct != 0
		}
	}
	for _, c := range tg.cells {
		if c.row != 0 {
			continue
		}
		edges(c.b, base)
		hz := c.b.B[1] + c.b.B[3] + c.b.P[1] + c.b.P[3]
		sw := c.b.Style.Width
		if sw.Kind != style.Fixed || set[c.col] {
			continue
		}
		v := sw.Resolve(base)
		if c.b.Style.BoxSizing != "border-box" {
			v += hz
		}
		for x := c.col; x < c.col+c.cs; x++ {
			w[x], set[x], pct[x] = v/float32(c.cs), true, sw.Pct != 0
		}
	}
	if avail < 0 {
		return w
	}
	// Percentages get what the lengths leave, shared in proportion if
	// they'd take more (as Blink's: the table stays as wide as it's
	// asked to be, unless the lengths alone are wider).
	var px, pc float32
	for i := range w {
		switch {
		case set[i] && pct[i]:
			pc += w[i]
		case set[i]:
			px += w[i]
		}
	}
	if pc > 0 && px+pc > avail {
		k := max(0, avail-px) / pc
		for i := range w {
			if set[i] && pct[i] {
				w[i] *= k
			}
		}
	}
	var used float32
	var free int
	for i := range w {
		if set[i] {
			used += w[i]
		} else {
			free++
		}
	}
	switch {
	case free > 0:
		each := max(0, avail-used) / float32(free)
		for i := range w {
			if !set[i] {
				w[i] = each
			}
		}
	case used < avail && used > 0:
		for i := range w {
			w[i] += (avail - used) * w[i] / used
		}
	case used < avail && len(w) > 0:
		for i := range w {
			w[i] = avail / float32(len(w))
		}
	}
	return w
}

// widths fits the columns into avail (the grid's width less spacing).
func widths(cols []colw, avail float32) []float32 {
	w := make([]float32, len(cols))
	var smn, smx float32
	for i, c := range cols {
		w[i] = c.mn
		smn, smx = smn+c.mn, smx+c.mx
	}
	if avail <= smn {
		return w
	}
	// Percentage columns first, as far as they can go.
	rest := avail - smn
	for i, c := range cols {
		if c.pct > 0 {
			want := max(c.mn, c.pct*avail/100)
			d := min(want-w[i], rest)
			if d > 0 {
				w[i] += d
				rest -= d
			}
		}
	}
	// Then towards each column's max: fixed ones first, then the rest in
	// proportion to how far they have to go.
	var need, needFixed float32
	for i, c := range cols {
		if c.pct > 0 {
			continue
		}
		if c.fixed {
			needFixed += c.mx - w[i]
		} else {
			need += c.mx - w[i]
		}
	}
	grow := func(fixed bool, total float32) {
		if total <= 0 || rest <= 0 {
			return
		}
		f := min(1, rest/total)
		for i, c := range cols {
			if c.pct > 0 || c.fixed != fixed {
				continue
			}
			w[i] += (c.mx - w[i]) * f
		}
		rest -= total * f
	}
	grow(true, needFixed)
	grow(false, need)
	if rest <= 0.001 {
		return w
	}
	// More room than they want: auto columns share it by their widths,
	// or else the fixed ones, or else the percentage ones.
	for _, pick := range []func(colw) bool{
		func(c colw) bool { return !c.fixed && c.pct == 0 },
		func(c colw) bool { return c.fixed && c.pct == 0 },
		func(c colw) bool { return c.pct > 0 },
	} {
		var total float32
		n := 0
		for i, c := range cols {
			if pick(c) {
				total += w[i]
				n++
			}
		}
		if n == 0 {
			continue
		}
		for i, c := range cols {
			if !pick(c) {
				continue
			}
			if total > 0 {
				w[i] += rest * w[i] / total
			} else {
				w[i] += rest / float32(n)
			}
		}
		return w
	}
	return w
}

// ------------------------------------------------------------ layout --

// table lays out a table's captions and grid in its content box w wide
// (ownH: its specified height, < 0 auto), and returns the height of its
// content with the captions, which sit outside its borders.
func (l *Layout) table(b *Box, w, ownH float32) float32 {
	l.tables++
	defer func() { l.tables-- }()
	b.unlayParts()
	tg := tableGrid(b)
	hs, vs := spacing(b)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]

	// The grid is at least as wide as its columns need.
	var cw []float32
	if fixedLayout(b) {
		gaps := hs * float32(tg.ncols+1)
		cw = l.fixedColumns(b, tg, max(0, w-gaps))
	} else {
		cols := l.columns(b, tg)
		gaps := hs * float32(tg.ncols+1)
		if tg.ncols == 0 {
			gaps = 0
		}
		var smn float32
		for _, c := range cols {
			smn += c.mn
		}
		w = max(w, smn+gaps)
		cw = widths(cols, w-gaps)
	}
	var gridW float32 = hs
	for _, v := range cw {
		gridW += v + hs
	}
	if tg.ncols == 0 {
		gridW = 0
	}
	w = max(w, gridW)
	b.W = w + hz
	colX := make([]float32, tg.ncols+1)
	colX[0] = hs
	for i, v := range cw {
		colX[i+1] = colX[i] + v + hs
	}
	cellW := func(c *tcell) float32 {
		return colX[c.col+c.cs] - hs - colX[c.col]
	}

	// Rows: as tall as their cells.
	nr := len(tg.rows)
	rowH := make([]float32, nr)
	says := make([]rowSays, nr)
	for i, r := range tg.rows {
		edges(r, w)
		says[i].add(r.Style.Height)
		if definite(r.Style.Height, -1) {
			rowH[i] = r.Style.Height.Resolve(0)
		}
	}
	base := make([]float32, nr) // baselines of baseline-aligned cells
	below := make([]float32, nr)
	for i := range base {
		base[i], below[i] = -1, 0
	}
	for _, c := range tg.cells {
		cb := c.b
		edges(cb, w)
		chz := cb.B[1] + cb.B[3] + cb.P[1] + cb.P[3]
		cvt := cb.B[0] + cb.B[2] + cb.P[0] + cb.P[2]
		cb.forced = &[2]float32{max(0, cellW(c)-chz), -1}
		l.block(cb, w, -1, true, nil, 0, 0)
		cb.forced = nil
		c.laidH = cb.H
		// What's in it, without a height it was given.
		c.natural = max(0, l.contentBottom(cb)-(cb.B[0]+cb.P[0]))
		natural := c.natural + cvt
		h := max(cb.H, natural)
		if definite(cb.Style.Height, -1) {
			sh := cb.Style.Height.Resolve(0)
			if cb.Style.BoxSizing != "border-box" && !l.Quirks {
				sh += cvt
			}
			h = max(h, sh)
		}
		c.need = h
		if c.rs == 1 {
			says[c.row].add(cb.Style.Height)
			rowH[c.row] = max(rowH[c.row], h)
			if valign(cb) == "baseline" {
				bl := cb.Baseline
				if bl < 0 {
					bl = cb.B[0] + cb.P[0] + c.natural
				}
				base[c.row] = max(base[c.row], bl)
				below[c.row] = max(below[c.row], natural-bl)
			}
		}
	}
	for i := range rowH {
		if base[i] >= 0 {
			rowH[i] = max(rowH[i], base[i]+below[i])
		}
	}
	// Row-spanning cells: the last row they span grows to hold them.
	for _, c := range tg.cells {
		if c.rs == 1 {
			continue
		}
		var span float32
		for y := c.row; y < c.row+c.rs; y++ {
			span += rowH[y]
		}
		span += vs * float32(c.rs-1)
		if need := c.need - span; need > 0 {
			var total float32
			for y := c.row; y < c.row+c.rs; y++ {
				total += rowH[y]
			}
			for y := c.row; y < c.row+c.rs; y++ {
				if total > 0 {
					rowH[y] += need * rowH[y] / total
				} else {
					rowH[y] += need / float32(c.rs)
				}
			}
		}
	}
	// A row group with a height: its rows share what's over.
	var secs []rowSec
	for i := 0; i < nr; {
		sec := rowSec{from: i, h: -vs}
		g := tg.groups[i]
		for ; i < nr && tg.groups[i] == g; i++ {
			sec.h += rowH[i] + vs
		}
		if sec.to = i; g != nil {
			sec.says.add(g.Style.Height)
			k := g.Style.Display.Kind
			sec.end = k == style.DisplayTableHeaderGroup || k == style.DisplayTableFooterGroup
			if definite(g.Style.Height, -1) {
				sec.grow(rowH, says, g.Style.Height.Resolve(0), vs)
			}
		}
		secs = append(secs, sec)
	}
	gridH := vs
	for _, h := range rowH {
		gridH += h + vs
	}
	if nr == 0 {
		gridH = 0
	}
	// A specified height is a minimum: the rows share what's over.
	// Stretched or flexed to a height, that's with its captions.
	var caps float32
	for _, c := range tg.caps {
		l.block(c, b.W, -1, true, nil, 0, 0)
		caps += c.M[0] + c.H + c.M[2]
	}
	want := ownH
	if b.forced != nil && b.forced[1] >= 0 {
		want -= caps
	}
	if want > gridH {
		growSecs(secs, rowH, says, want-gridH, want-2*vs, vs)
		gridH = want
	}
	rowY := make([]float32, nr+1)
	rowY[0] = vs
	for i, h := range rowH {
		rowY[i+1] = rowY[i] + h + vs
	}

	// Captions above and below.
	var capTop, capBot float32
	for _, c := range tg.caps {
		if c.Style.CaptionSide == "bottom" {
			continue
		}
		c.X, c.Y = c.M[3], capTop+c.M[0]
		capTop += c.M[0] + c.H + c.M[2]
	}
	gx, gy := b.B[3]+b.P[3], capTop+b.B[0]+b.P[0]
	for _, c := range tg.caps {
		if c.Style.CaptionSide != "bottom" {
			continue
		}
		c.X, c.Y = c.M[3], capTop+vt+gridH+capBot+c.M[0]
		capBot += c.M[0] + c.H + c.M[2]
	}
	tg.top, tg.h = capTop, gridH+vt

	// Groups and rows: boxes round their cells, inside the spacing.
	innerW := max(0, gridW-2*hs)
	rtl := b.Style.Direction == "rtl"
	// Columns and column groups: boxes round their columns' cells.
	span := map[*Box][2]int{}
	for i, cs := range tg.cols {
		for _, x := range []*Box{cs.box, cs.box.Parent} {
			if x == nil || !isColumn(dk(x)) {
				continue
			}
			if r, ok := span[x]; ok {
				span[x] = [2]int{min(r[0], i), max(r[1], i)}
			} else {
				span[x] = [2]int{i, i}
			}
		}
	}
	for _, c := range b.Children {
		if c.Kind != Block || !isColumn(dk(c)) {
			continue
		}
		place := func(x *Box, ox, oy float32) {
			r, ok := span[x]
			x.Lines, x.Baseline, x.LastBaseline = nil, -1, -1
			if !ok || nr == 0 {
				x.X, x.Y, x.W, x.H = gx-ox, gy-oy, 0, 0
				return
			}
			x.X, x.Y = gx+colX[r[0]]-ox, gy+rowY[0]-oy
			x.W, x.H = colX[r[1]+1]-hs-colX[r[0]], rowY[nr]-vs-rowY[0]
			if rtl {
				x.X = gx + gridW - colX[r[0]] - x.W - ox
			}
		}
		place(c, 0, 0)
		for _, k := range c.Children {
			place(k, c.X, c.Y)
		}
	}
	for i, r := range tg.rows {
		g := tg.groups[i]
		r.W, r.H = innerW, rowH[i]
		r.Lines, r.Baseline, r.LastBaseline = nil, -1, -1
		r.rel[0], r.rel[1] = relOffset(r.Style, innerW, -1)
		if g == nil {
			r.X, r.Y = gx+hs, gy+rowY[i]
			continue
		}
		// The group spans its first row to its last.
		first, last := i, i
		for first > 0 && tg.groups[first-1] == g {
			first--
		}
		for last < nr-1 && tg.groups[last+1] == g {
			last++
		}
		if i == first {
			g.X, g.Y, g.W = gx+hs, gy+rowY[first], innerW
			g.H = rowY[last] + rowH[last] - rowY[first]
			g.Lines, g.Baseline, g.LastBaseline = nil, -1, -1
			g.rel[0], g.rel[1] = relOffset(g.Style, w, ownH)
		}
		r.X, r.Y = 0, rowY[i]-rowY[first]
	}
	for _, c := range b.Children {
		if c.Kind == Block && isRowGroup(dk(c)) && !hasRows(c) {
			c.X, c.Y, c.W, c.H = gx+hs, gy+rowY[len(rowY)-1], innerW, 0
		}
	}

	// Cells: laid out at their full height, their content aligned in it.
	b.Baseline, b.LastBaseline = -1, -1
	based := false
	for _, c := range tg.cells {
		cb := c.b
		chz := cb.B[1] + cb.B[3] + cb.P[1] + cb.P[3]
		cvt := cb.B[0] + cb.B[2] + cb.P[0] + cb.P[2]
		h := rowY[c.row+c.rs] - vs - rowY[c.row]
		// Laid out again at the row's height, unless that's the height
		// it has (and nothing in it goes by it), or tables are nested
		// so deep that twice at each level would be forever.
		//
		// What's in a cell is only a percentage of its height if the cell
		// has a height of its own or the table has one, whatever its row
		// or its neighbours make of it, as Chrome has it; and with only
		// the table's, not if that's no more than the cell had anyway.
		own := fixedHeight(cb)
		if same := abs32(h-c.laidH) < 0.01; same && !(own && pctHeights(cb)) || l.tables > 16 {
			cb.H = h
		} else {
			cb.indefH = !own && b.Style.Height.IsAuto()
			cb.forced = &[2]float32{max(0, cellW(c)-chz), max(0, h-cvt)}
			l.block(cb, w, -1, true, nil, 0, 0)
			cb.forced, cb.indefH = nil, false
		}
		var off float32
		free := h - cvt - c.natural
		switch valign(cb) {
		case "middle":
			off = free / 2
		case "bottom":
			off = free
		case "baseline":
			if c.rs == 1 && base[c.row] >= 0 {
				bl := cb.Baseline
				if bl < 0 {
					bl = cb.B[0] + cb.P[0] + c.natural
				}
				off = base[c.row] - bl
			}
		}
		if off > 0 {
			shiftContent(cb, off)
		}
		cb.X = colX[c.col] - hs
		if rtl { // (the first column's on the right)
			cb.X = innerW - cb.X - cb.W
		}
		cb.Y = rowY[c.row] - rowY[c.row]
		// The first row's: its cells' aligned by theirs, or else the bottom
		// of what's in them.
		if c.row == 0 {
			if valign(cb) == "baseline" && base[0] >= 0 && cb.Baseline >= 0 {
				b.Baseline = gy + rowY[0] + base[0]
				based = true
			} else if !based {
				b.Baseline = max(b.Baseline, gy+rowY[0]+cb.H-cb.P[2]-cb.B[2])
			}
		}
	}
	if b.Baseline < 0 && nr > 0 {
		b.Baseline = gy + rowY[0] + rowH[0]
	}
	b.LastBaseline = b.Baseline
	for _, c := range b.Children {
		if isAbs(c) {
			c.staticX, c.staticY = gx, gy
		}
	}
	b.top, b.bottom = b.strut(0), b.strut(2)
	b.selfCollapse = false
	return capTop + gridH + capBot
}

func hasRows(g *Box) bool {
	for _, r := range g.Children {
		if r.Kind == Block && dk(r) == style.DisplayTableRow {
			return true
		}
	}
	return false
}

// valign is a cell's vertical alignment: top, middle, bottom or
// baseline (what else there is aligns as baseline). Its align-content,
// if it has one, says so instead.
func valign(c *Box) string {
	switch v := c.Style.AlignContent; {
	case v == "", v == "normal", strings.Contains(v, "baseline"):
	case alignContent(v, 1) == 0:
		return "top"
	case alignContent(v, 1) == 1:
		return "bottom"
	default:
		return "middle"
	}
	switch k := c.Style.VerticalAlign.Keyword; k {
	case "top", "middle", "bottom":
		return k
	}
	return "baseline"
}

// shiftContent moves what's in a block down by dy.
func shiftContent(b *Box, dy float32) {
	b.unplace()
	forget(b)
	for _, ln := range b.Lines {
		ln.Y += dy
	}
	for _, c := range b.Children {
		switch {
		case isAbs(c):
			c.staticY += dy
		case c.Kind == Block:
			c.Y += dy
		}
	}
	if b.Baseline >= 0 {
		b.Baseline += dy
	}
	if b.LastBaseline >= 0 {
		b.LastBaseline += dy
	}
	if b.Marker != nil {
		for _, ln := range b.Marker.Lines {
			ln.Y += dy
		}
	}
}

// contentBottom is how far down a laid-out block's content reaches, from
// its border box's top.
func (l *Layout) contentBottom(b *Box) float32 {
	_, bare := l.quirky(b)
	y := b.B[0] + b.P[0]
	for _, ln := range b.Lines {
		_, ly := b.lineAt(ln)
		y = max(y, ly+ln.H)
	}
	// Its blocks end with their bottom margins, what's empty after them
	// collapsed into those.
	end, under := y, mstrut{}
	for _, c := range b.Children {
		if c.Kind != Block || isAbs(c) {
			continue
		}
		_, cy := b.kidAt(c)
		switch {
		case isFloat(c):
			y = max(y, cy+c.H+max(0, c.M[2]))
		case c.selfCollapse:
			under = under.join(c.top)
		default:
			end, under = cy+c.H, c.bottom
			y = max(y, end)
		}
	}
	if bare {
		under = under.said()
	}
	y = max(y, end+under.v())
	return y
}

// rowSays is what a row (by itself or its cells) or a row group says of
// its height: that it's a length, or a fraction of what it's in.
type rowSays struct {
	fixed bool
	pct   float32
}

func (r *rowSays) add(h style.Length) {
	switch {
	case h.Kind != style.Fixed:
	case h.HasPct():
		r.pct = max(r.pct, h.Pct/100)
	default:
		r.fixed = true
	}
}

// rowSec is a table's rows from to to, a row group's, h tall with the gaps
// between; end: it's a header or footer.
type rowSec struct {
	from, to int
	h        float32
	says     rowSays
	end      bool
}

// grow makes sec h tall, if that's taller, and its rows.
func (sec *rowSec) grow(rowH []float32, says []rowSays, h, vs float32) {
	if h <= sec.h {
		return
	}
	growRows(rowH[sec.from:sec.to], says[sec.from:sec.to], h-sec.h, h)
	sec.h = h
}

// growSecs makes a table's row groups taller by extra in all, the rows
// between its header and footer if there are any; basis is what their
// percentages are of.
func growSecs(secs []rowSec, rowH []float32, says []rowSays, extra, basis, vs float32) {
	mid := slices.ContainsFunc(secs, func(s rowSec) bool { return !s.end })
	var at []int
	var hs []float32
	var ss []rowSays
	for i, s := range secs {
		if !mid || !s.end {
			at, hs, ss = append(at, i), append(hs, s.h), append(ss, s.says)
		}
	}
	growRows(hs, ss, extra, basis)
	for k, i := range at {
		secs[i].grow(rowH, says, hs[k], vs)
	}
}

// growRows makes rows taller by extra in all, as Chrome does: first those
// that are a fraction of basis up to that; then those that don't say how
// tall they are, by their share of their height, or if they're all empty
// alike; or if there are none, all of them so.
func growRows(rows []float32, says []rowSays, extra, basis float32) {
	if extra <= 0 {
		return
	}
	var lack float32
	for i, h := range rows {
		lack += max(0, says[i].pct*basis-h)
	}
	if lack > 0 {
		part := min(1, extra/lack)
		for i, h := range rows {
			rows[i] += part * max(0, says[i].pct*basis-h)
		}
		if extra -= lack; extra <= 0 {
			return
		}
	}
	free := func(i int) bool { return !says[i].fixed && says[i].pct == 0 }
	for _, in := range []func(i int) bool{
		func(i int) bool { return free(i) && rows[i] > 0 }, free,
		func(i int) bool { return rows[i] > 0 }, func(int) bool { return true },
	} {
		var total, n float32
		for i, h := range rows {
			if in(i) {
				total += h
				n++
			}
		}
		if n == 0 {
			continue
		}
		for i := range rows {
			switch {
			case total == 0 && in(i):
				rows[i] = extra / n
			case in(i):
				rows[i] += extra * rows[i] / total
			}
		}
		return
	}
}

// fixedHeight says whether cell b has a height of its own, not one in
// percent.
func fixedHeight(b *Box) bool {
	h := b.Style.Height
	return h.Kind == style.Fixed && !h.HasPct() && !h.IsCalcSize()
}

// ofCell is the height a percentage of replaced element b's is of, cbH
// being its container's: straight in a cell with a height of its own, an
// image's is of that, however tall its row's made the cell.
func ofCell(b *Box, cbH float32) float32 {
	if cbH < 0 || b.Replaced.Control != "" {
		return cbH
	}
	p := b.Parent
	for p != nil && (p.Kind == Inline || p.Anonymous && dk(p) != style.DisplayTableCell) {
		p = p.Parent
	}
	if p == nil || dk(p) != style.DisplayTableCell || !fixedHeight(p) {
		return cbH
	}
	return contentSize(p, p.Style.Height, -1, false)
}

// pctHeights says whether any of a box's children have a height in
// percent (of the box's, so they change with it).
func pctHeights(b *Box) bool {
	for _, c := range b.Children {
		if c.Style != nil && (c.Style.Height.HasPct() || c.Style.MinHeight.HasPct() || c.Style.MaxHeight.HasPct()) {
			return true
		}
	}
	return false
}
