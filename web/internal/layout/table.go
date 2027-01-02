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
	// A collapsed table's edges, along rows' tops and down columns' starts,
	// and where its rows and columns are in its box.
	hz, vt []gridEdge
	xs, ys []float32
}

type colSpec struct {
	width style.Length // from <col>
	box   *Box
}

func attrSpan(b *Box, name string, def int) int {
	if b.Node == nil || b.Anonymous {
		return def
	}
	if name == "colspan" && b.Node.Namespace == "math" {
		name = "columnspan"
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
	apart := map[*Box]bool{} // rows with a caption or columns before them
	split := false
	for _, c := range b.Children {
		k := dk(c)
		if c.Kind == Block && !outOfFlow(c) {
			if split && k == style.DisplayTableRow {
				apart[c] = true
			}
			split = k != style.DisplayTableRow
		}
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
	parts := append(append(heads, bodies...), foots...)
	for i := 0; i < len(parts); i++ {
		g := parts[i]
		var rows []*Box
		group := g
		if dk(g) == style.DisplayTableRow {
			// Rows in no group: those together are as if in one.
			rows, group = []*Box{g}, nil
			for i+1 < len(parts) && dk(parts[i+1]) == style.DisplayTableRow && !apart[parts[i+1]] {
				i++
				rows = append(rows, parts[i])
			}
		} else {
			for _, r := range g.Children {
				if r.Kind == Block && dk(r) == style.DisplayTableRow {
					rows = append(rows, r)
				}
			}
		}
		first := len(tg.rows)
		for _, r := range rows {
			ri := len(tg.rows)
			tg.rows = append(tg.rows, r)
			tg.groups = append(tg.groups, group)
			col := 0
			for _, c := range r.Children {
				if c.Kind != Block || dk(c) != style.DisplayTableCell {
					continue
				}
				for len(taken) > 0 && taken[[2]int{ri, col}] {
					col++
				}
				cs := min(max(attrSpan(c, "colspan", 1), 1), 1000)
				rs := attrSpan(c, "rowspan", 1)
				if left := first + len(rows) - ri; rs <= 0 || rs > left {
					rs = left // (0: to the end of the group, where any stops)
				}
				cell := &tcell{b: c, row: ri, col: col, rs: rs, cs: cs}
				tg.cells = append(tg.cells, cell)
				for y := 1; y < cell.rs; y++ { // (this row's are behind it)
					for x := range cs {
						taken[[2]int{ri + y, col + x}] = true
					}
				}
				col += cs
				tg.ncols = max(tg.ncols, col)
			}
		}
	}
	tg.ncols = max(tg.ncols, len(tg.cols))
	if b.Style.BorderCollapse {
		tg.collapse(b)
	}
	return tg
}

// --------------------------------------------------------- columns --

// spacing is the table's border spacing: none when collapsed.
func spacing(b *Box) (h, v float32) {
	if b.Style.BorderCollapse {
		return 0, 0
	}
	return b.Style.BorderSpacing[0], b.Style.BorderSpacing[1]
}

// captionsNeed is how wide table b's border box must be at least for its
// captions: whatever width it's given, it's no narrower. 0 if b has none.
func (l *Layout) captionsNeed(b *Box) (w float32) {
	if !isTable(b) {
		return 0
	}
	for _, c := range tableGrid(b).caps {
		mn, _ := l.contribution(c)
		w = max(w, mn)
	}
	return w
}

// tableNeeds is the least content width table b has, whatever it's given:
// its columns' and its captions'. 0 for what isn't a table.
func (l *Layout) tableNeeds(b *Box) float32 {
	switch {
	case !isTable(b):
		return 0
	case fixedLayout(b):
		return max(0, l.captionsNeed(b)-(b.B[1]+b.B[3]+b.P[1]+b.P[3]))
	}
	mn, _ := l.preferred(b)
	return mn
}

// tablePreferred is a table's min- and max-content widths (its grid's,
// or its captions' min if wider).
func (l *Layout) tablePreferred(b *Box) (mn, mx float32) {
	tg := tableGrid(b)
	hs, _ := spacing(b)
	if fixedLayout(b) {
		gaps := hs * float32(tg.ncols+1)
		if tg.ncols == 0 {
			gaps = 0
		}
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
	around := gaps(cols, hs)
	mn, mx = mn+around, mx+around
	mn = max(mn, l.captionsNeed(b)-(b.B[1]+b.B[3]+b.P[1]+b.P[3]))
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

	// The grid is at least as wide as its columns and its captions need.
	w = max(w, l.captionsNeed(b)-hz)
	var cw []float32
	shut := make([]bool, tg.ncols) // the columns that are no width, nor spacing
	if fixedLayout(b) {
		gaps := hs * float32(tg.ncols+1)
		cw = l.fixedColumns(b, tg, max(0, w-gaps))
	} else {
		cols := l.columns(b, tg)
		around := gaps(cols, hs)
		for i := range cols {
			shut[i] = cols[i].merged
		}
		var smn float32
		for _, c := range cols {
			smn += c.mn
		}
		w = max(w, smn+around)
		cw = shareOut(cols, w-around, false)
	}
	var gone float32 // how wide the columns with visibility: collapse would be
	for i := range min(len(tg.cols), tg.ncols) {
		if tg.cols[i].box.Style.Visibility == "collapse" && !shut[i] {
			shut[i], gone = true, gone+cw[i]+hs
		}
	}
	colX, colE, gridW := tracks(cw, shut, hs)
	if tg.ncols == 0 {
		gridW = 0
	}
	w = max(w-gone, gridW)
	b.W = w + hz
	inW := max(0, w-2*hs) // (what a cell's percentage padding is of)
	cellW := func(c *tcell) float32 {
		return colE[c.col+c.cs-1] - colX[c.col]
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
		edges(cb, inW)
		chz := cb.B[1] + cb.B[3] + cb.P[1] + cb.P[3]
		cvt := cb.B[0] + cb.B[2] + cb.P[0] + cb.P[2]
		cb.forced = &[2]float32{max(0, cellW(c)-chz), -1}
		cb.sizing = fixedHeight(cb) || !b.Style.Height.IsAuto()
		l.block(cb, inW, -1, true, nil, 0, 0)
		cb.forced, cb.sizing = nil, false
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
			// (one with no lines has no say in where the row's is)
			if bl := cb.Baseline; valign(cb) == "baseline" && bl >= 0 {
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
	// Rows with visibility: collapse are taken out, once they've had their
	// share.
	shutR := make([]bool, nr)
	for i, r := range tg.rows {
		if r.Style.Visibility == "collapse" {
			shutR[i] = true
			gridH -= rowH[i] + vs
			rowH[i] = 0
		}
	}
	rowY, rowE, _ := tracks(rowH, shutR, vs)
	for _, sec := range secs { // (a group's spacing stays when all its rows go)
		if sec.from < sec.to && !slices.Contains(shutR[sec.from:sec.to], false) {
			gridH += vs
			for i := sec.to; i <= nr; i++ {
				if rowY[i] += vs; i < nr {
					rowE[i] += vs
				}
			}
		}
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
	if b.Style.BorderCollapse && len(colX) == tg.ncols+1 {
		tg.xs, tg.ys = make([]float32, tg.ncols+1), make([]float32, nr+1)
		for i, x := range colX {
			if tg.xs[i] = gx + x; rtl {
				tg.xs[i] = gx + gridW - x
			}
		}
		for i, y := range rowY {
			tg.ys[i] = gy + y
		}
	}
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
			x.W, x.H = colE[r[1]]-colX[r[0]], rowE[nr-1]-rowY[0]
			if rtl {
				x.X = gx + gridW - colX[r[0]] - x.W - ox
			}
			if x.Style.Visibility == "collapse" {
				x.H = 0
			}
		}
		place(c, 0, 0)
		for _, k := range c.Children {
			place(k, c.X, c.Y)
		}
	}
	first := 0 // of the group's rows
	for i, r := range tg.rows {
		g := tg.groups[i]
		r.W, r.H = innerW, rowH[i]
		r.Lines, r.Baseline, r.LastBaseline = nil, -1, -1
		in := float32(-1)
		if g != nil {
			in = saidHeight(g)
		}
		r.rel[0], r.rel[1] = relOffset(r, innerW, in)
		if g == nil {
			r.X, r.Y = gx+hs, gy+rowY[i]
			continue
		}
		// The group spans its first row to its last.
		if i == 0 || tg.groups[i-1] != g {
			first = i
			last := i
			for last < nr-1 && tg.groups[last+1] == g {
				last++
			}
			g.X, g.Y, g.W = gx+hs, gy+rowY[first], innerW
			g.H = rowE[last] - rowY[first]
			g.Lines, g.Baseline, g.LastBaseline = nil, -1, -1
			g.rel[0], g.rel[1] = relOffset(g, w, ownH)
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
		h := rowE[c.row+c.rs-1] - rowY[c.row]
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
			l.block(cb, inW, -1, true, nil, 0, 0)
			cb.forced, cb.indefH = nil, false
			c.natural = max(0, l.contentBottom(cb)-(cb.B[0]+cb.P[0]))
		}
		var off float32
		free := h - cvt - c.natural
		switch valign(cb) {
		case "middle":
			off = free / 2
		case "bottom":
			off = free
		case "baseline":
			if c.rs == 1 && base[c.row] >= 0 && cb.Baseline >= 0 {
				off = base[c.row] - cb.Baseline
			}
		}
		if off > 0 {
			shiftContent(cb, off)
			if valign(cb) == "baseline" {
				for _, x := range cb.Children { // (what's placed in it isn't on it)
					if isAbs(x) {
						x.staticY -= off
					}
				}
			}
		}
		cb.W = cellW(c) // (whatever its padding)
		cb.X = colX[c.col] - hs
		if rtl { // (the first column's on the right)
			cb.X = innerW - cb.X - cb.W
		}
		cb.Y = rowY[c.row] - rowY[c.row]
		if cb.Style.Position == "relative" {
			cb.rel[0], cb.rel[1] = relOffset(cb, innerW, saidHeight(tg.rows[c.row]))
		}
		// The first row's: its cells' aligned by theirs, or else the bottom
		// of what's in them.
		if c.row == 0 {
			if valign(cb) == "baseline" && base[0] >= 0 && cb.Baseline >= 0 {
				b.Baseline = gy + rowY[0] + base[0]
				based = true
			} else if !based && (c.rs == 1 || nr == 1) {
				b.Baseline = max(b.Baseline, gy+rowY[0]+cb.H-cb.P[2]-cb.B[2])
			}
		}
	}
	if b.Baseline < 0 && nr > 0 {
		b.Baseline = gy + rowY[0] + rowH[0]
	}
	if b.Kind == Atomic {
		b.LastBaseline = b.Baseline // (a block one has no last, only a first)
	}
	for _, c := range b.Children {
		if isAbs(c) {
			c.staticX, c.staticY = gx, gy
		}
	}
	b.top, b.bottom = b.strut(0), b.strut(2)
	b.selfCollapse = false
	return capTop + gridH + capBot
}

// tracks is where columns (or rows) size big start and end, gap apart, and
// where the one after would end, for as many as there are and one after:
// those that are shut are nothing, at the end of the one before.
func tracks(size []float32, shut []bool, gap float32) (at, end []float32, all float32) {
	at, end = make([]float32, len(size)+1), make([]float32, len(size))
	next, last := gap, gap
	for i, v := range size {
		if shut[i] {
			at[i], end[i] = last, last
			continue
		}
		at[i], end[i] = next, next+v
		last, next = next+v, next+v+gap
	}
	at[len(size)] = next
	return at, end, next
}

func hasRows(g *Box) bool {
	for _, r := range g.Children {
		if r.Kind == Block && dk(r) == style.DisplayTableRow {
			return true
		}
	}
	return false
}

// saidHeight is the height a table's part says it has, which percentages of
// how far what's in it is moved are of, however tall it gets (-1: none).
func saidHeight(b *Box) float32 {
	if h := b.Style.Height; h.Kind == style.Fixed && !h.HasPct() {
		return h.Px
	}
	return -1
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
	if len(b.Lines) > 0 {
		end = 0
	}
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
		}
	}
	if bare {
		under = under.said()
	}
	y = max(y, end+under.v())
	if len(b.Lines) > 0 {
		y -= l.trimAt(b, trimEnd)
	}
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
