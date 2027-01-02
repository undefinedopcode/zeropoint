package layout

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// How wide an auto-layout table's columns are (CSS Tables 3's width
// distribution, as Blink has it): what each column's cells want makes its
// min and max widths, cells that span columns spread theirs over them, and
// the table's width is shared out between them all.

// colw is what a column wants.
type colw struct {
	mn, mx float32
	fixed  bool    // it, or a cell in it, says how wide
	pct    float32 // a percentage width (0: none)
	merged bool    // no cell starts in it: it's no width, nor spacing
}

// add has k hold a cell that wants c.
func (k *colw) add(c colw) {
	k.merged = false
	k.mn = max(k.mn, c.mn)
	switch {
	case k.fixed && c.fixed, !k.fixed && !c.fixed:
		k.mx = max(k.mx, c.mx)
	case k.fixed:
		k.mx = max(k.mx, c.mn)
	default:
		k.mx = max(k.mn, c.mx)
	}
	k.mx = max(k.mx, k.mn)
	k.fixed = k.fixed || c.fixed
	k.pct = max(k.pct, c.pct)
}

// ofPct is how wide a percentage column is of w.
func (k *colw) ofPct(w float32) float32 { return max(k.mn, k.pct*w/100) }

// cellWants is what cell b wants of its column (or columns), its border box:
// what it did, if it's as it was.
func (l *Layout) cellWants(b *Box) colw {
	keep := l.signed && !l.turned && !b.tabs && b.coll == nil && !isSubgrid(b) && l.hangKey(b) == 0
	if r := b.kept; keep && r != nil && r.prefOK && r.wantOf == b.Style {
		return r.want
	}
	c := l.cellWidths(b)
	if r := b.kept; keep && r != nil && r.prefOK {
		r.want, r.wantOf = c, b.Style
	}
	return c
}

// cellWidths is cellWants, worked out.
func (l *Layout) cellWidths(b *Box) colw {
	edges(b, 0)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	mn, mx := l.preferred(b)
	c := colw{mn: mn + hz, mx: mx + hz}
	// (its sizes' as border boxes)
	said := func(v style.Length) (float32, bool) {
		if v.Kind != style.Fixed || v.HasPct() || v.IsCalcSize() {
			return 0, false
		}
		return contentSize(b, v, -1, true) + hz, true
	}
	if v, ok := said(b.Style.Width); ok {
		c.mx, c.fixed = v, true
	} else if w := b.Style.Width; w.Kind == style.Fixed && w.HasPct() && w.Px == 0 && w.Pct > 0 {
		c.pct = w.Pct
	}
	if v, ok := said(b.Style.MaxWidth); ok {
		c.mn, c.mx = min(c.mn, v), min(c.mx, v)
	}
	if v, ok := said(b.Style.MinWidth); ok {
		c.mn = max(c.mn, v)
	}
	if l.Quirks && c.fixed && b.Node != nil && b.Node.HasAttr("nowrap") {
		c.mn = max(c.mn, c.mx) // (quirks mode's: a width said is the least, too)
	}
	c.mx = max(c.mx, c.mn)
	return c
}

// columns is what each column of table b wants, worked out once in a layout:
// it's asked for the table's width, then to lay it out.
func (l *Layout) columns(b *Box, tg *tgrid) []colw {
	at := widthKey{b, l.hangKey(b)}
	cols, ok := l.wants[at]
	if !ok {
		cols = l.columnsWant(b, tg)
		if l.wants == nil {
			l.wants = map[widthKey][]colw{}
		}
		l.wants[at] = cols
	}
	return slices.Clone(cols)
}

// columnsWant works out what each column wants from its cells.
func (l *Layout) columnsWant(b *Box, tg *tgrid) []colw {
	cols := make([]colw, tg.ncols)
	hs, _ := spacing(b)
	for i := range cols {
		cols[i].merged = true
	}
	for i, cs := range tg.cols {
		if w := cs.width; w.Kind == style.Fixed {
			if k := &cols[i]; w.HasPct() {
				k.pct = w.Pct
			} else {
				k.mx, k.fixed = w.Resolve(0), true
			}
			cols[i].merged = false
		}
	}
	var spans []*tcell
	for _, c := range tg.cells {
		if c.cs != 1 {
			spans = append(spans, c)
			cols[c.col].merged = false
			continue
		}
		cols[c.col].add(l.cellWants(c.b))
	}
	// Spanning cells, narrowest span first, spread what they want over the
	// columns they span.
	slices.SortStableFunc(spans, func(a, b *tcell) int {
		if a.cs != b.cs {
			return a.cs - b.cs
		}
		return a.col - b.col
	})
	for _, c := range spans {
		in := cols[c.col : c.col+c.cs]
		spanWants(in, l.cellWants(c.b), hs)
	}
	// Percentages come to 100 at most, the first columns' first.
	left := float32(100)
	for i := range cols {
		cols[i].pct = min(cols[i].pct, left)
		left -= cols[i].pct
	}
	return cols
}

// spanWants has cols, which a cell that wants c spans, hold it, hs being
// between them.
func spanWants(cols []colw, c colw, hs float32) {
	n, pn, some := 0, 0, 0
	var pct, mx float32 // the columns' percentages, and the others' widths
	for _, k := range cols {
		if k.merged {
			continue
		}
		n++
		if k.pct > 0 {
			pn++
			pct += k.pct
		} else if k.mx > 0 {
			some++
			mx += k.mx
		}
	}
	gaps := hs * float32(n-1)
	c.mn, c.mx = max(0, c.mn-gaps), max(0, c.mx-gaps)
	if over := c.pct - pct; c.pct > 0 && over > 0 && n > pn {
		for i := range cols {
			switch k := &cols[i]; {
			case k.merged || k.pct > 0:
			case some == 0:
				k.pct = over / float32(n-pn)
			case k.mx > 0:
				k.pct = over * k.mx / mx
			}
		}
	}
	mins := shareOut(cols, c.mn, true)
	for i := range cols {
		cols[i].mn = max(cols[i].mn, mins[i])
	}
	maxs := shareOut(cols, c.mx, true)
	for i := range cols {
		if cols[i].mx = max(cols[i].mn, cols[i].mx); !cols[i].fixed || c.fixed {
			cols[i].mx = max(cols[i].mx, maxs[i])
		}
	}
}

// shareOut shares w out between cols: each its min width; then the percentage
// ones up to theirs, then the fixed ones, then the rest; then what's over
// goes to those that don't say, or else to the fixed ones, or else to the
// percentage ones (span: it's a cell's across them, and empty ones take none
// of it if there are any with percentages).
func shareOut(cols []colw, w float32, span bool) []float32 {
	const (
		least = iota
		percent
		said
		most
	)
	var at [4]float32 // the sum if all of each kind up to it are as wide as they want
	var up [4]float32 // what that kind adds
	var auto, fixed, pct float32
	autos, fixes, pcts := 0, 0, 0
	for i := range cols {
		k := &cols[i]
		if k.merged {
			continue
		}
		var widths [4]float32
		var kind int
		switch {
		case k.pct > 0:
			p := k.ofPct(w)
			widths, kind = [4]float32{k.mn, p, p, p}, percent
			pct += k.pct
			pcts++
		case k.fixed:
			widths, kind = [4]float32{k.mn, k.mn, k.mx, k.mx}, said
			fixed += k.mx
			fixes++
		default:
			widths, kind = [4]float32{k.mn, k.mn, k.mn, k.mx}, most
			auto += k.mx
			autos++
		}
		for j := range at {
			at[j] += widths[j]
		}
		up[kind] += widths[kind] - k.mn
	}
	out := make([]float32, len(cols))
	level := least // the first that's enough
	for level <= most && at[level] < w {
		level++
	}
	for i := range cols {
		k := &cols[i]
		if k.merged {
			continue
		}
		kind, want := most, k.mx
		switch {
		case k.pct > 0:
			kind, want = percent, k.ofPct(w)
		case k.fixed:
			kind = said
		}
		switch {
		case kind < level:
			out[i] = want
		case kind > level || level == least:
			out[i] = k.mn
		case up[kind] > 0:
			out[i] = k.mn + (want-k.mn)*(w-at[level-1])/up[kind]
		default:
			out[i] = k.mn
		}
	}
	over := w - at[most]
	if level <= most || over <= 0 {
		return out
	}
	grow := func(is func(k *colw) bool, by func(k *colw) float32, total float32, n int) {
		for i := range cols {
			if k := &cols[i]; !k.merged && is(k) {
				if total > 0 {
					out[i] += over * by(k) / total
				} else {
					out[i] += over / float32(n)
				}
			}
		}
	}
	mx := func(k *colw) float32 { return k.mx }
	switch {
	case auto > 0 || autos > 0 && (!span || pcts == 0):
		grow(func(k *colw) bool { return !k.fixed && k.pct == 0 }, mx, auto, autos)
	case fixed > 0:
		grow(func(k *colw) bool { return k.fixed && k.pct == 0 }, mx, fixed, fixes)
	case pcts > 0:
		grow(func(k *colw) bool { return k.pct > 0 }, func(k *colw) float32 { return k.pct }, pct, pcts)
	case autos > 0:
		grow(func(k *colw) bool { return !k.fixed }, mx, auto, autos)
	default:
		grow(func(k *colw) bool { return true }, mx, fixed, fixes)
	}
	return out
}

// gaps is the spacing round and between cols, hs each.
func gaps(cols []colw, hs float32) float32 {
	n := 0
	for i := range cols {
		if !cols[i].merged {
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return hs * float32(n+1)
}
