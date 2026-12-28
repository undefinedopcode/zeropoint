package layout

import (
	"slices"
	"strings"

	zl "github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Grid containers: their templates are turned into the engine's track
// lists (repeat(auto-fill) counted against the container, areas giving
// lines their names), and items' placements into line numbers.

type gridSetup struct {
	flowColumn, dense  bool
	cols, rows         []zl.Track
	autoCols, autoRows []zl.Track
	colNames, rowNames [][]string // by line, from 0 (line 1)
}

// gridTrack is a track size for the engine; base is what percentages
// are of (< 0: unknown).
func gridTrack(t style.TrackSize, base float32) zl.Track {
	fn := func(f style.TrackFn) (zl.TrackKind, float32) {
		switch f.Kind {
		case style.TrackLen:
			l := f.Len
			switch {
			case !l.HasPct():
				return zl.TrackLength, max(0, l.Resolve(0))
			case l.Px == 0 && l.Resolve(100) == l.Pct:
				return zl.TrackPercent, l.Pct / 100
			case base >= 0:
				return zl.TrackLength, max(0, l.Resolve(base))
			}
			return zl.TrackAuto, 0
		case style.TrackFr:
			return zl.TrackFr, f.Fr
		case style.TrackMinContent:
			return zl.TrackMinContent, 0
		case style.TrackMaxContent:
			return zl.TrackMaxContent, 0
		}
		return zl.TrackAuto, 0
	}
	if t.Max.Kind == style.TrackFitContent {
		_, v := fn(style.TrackFn{Kind: style.TrackLen, Len: t.Max.Len})
		return zl.Track{Kind: zl.TrackFitContent, MaxValue: v}
	}
	mk, mv := fn(t.Min)
	xk, xv := fn(t.Max)
	if mk == xk && mv == xv {
		return zl.Track{Kind: mk, Value: mv}
	}
	if t.Min.Kind == style.TrackAuto && xk == zl.TrackFr {
		return zl.Track{Kind: zl.TrackFr, Value: xv}
	}
	return zl.Track{Kind: mk, Value: mv, HasMax: true, MaxKind: xk, MaxValue: xv}
}

// fixedSize is a track's size for counting auto repeats: its max if
// definite, else its min if that is (0: neither).
func fixedSize(t style.TrackSize, base float32) float32 {
	def := func(f style.TrackFn) (float32, bool) {
		if f.Kind != style.TrackLen || f.Len.HasPct() && base < 0 {
			return 0, false
		}
		return max(0, f.Len.Resolve(base)), true
	}
	mx, okx := def(t.Max)
	mn, okn := def(t.Min)
	switch {
	case okx && okn:
		return max(mx, mn)
	case okx:
		return mx
	case okn:
		return mn
	}
	return 0
}

// expand is a track list with its auto repeat counted out in avail
// (< 0: indefinite: once), with n items to fill (for auto-fit; < 0: it
// isn't known).
func expand(tl style.TrackList, avail, gap float32, n int) ([]zl.Track, [][]string) {
	tracks, names, _ := expandReps(tl, avail, gap, n)
	return tracks, names
}

// expandReps is expand, and how many times the auto repeat was repeated.
func expandReps(tl style.TrackList, avail, gap float32, n int) ([]zl.Track, [][]string, int) {
	var tracks []zl.Track
	names := [][]string{nil}
	add := func(ts []style.TrackSize, ns [][]string) {
		if len(ns) > 0 {
			names[len(names)-1] = append(names[len(names)-1], ns[0]...)
		}
		for i, t := range ts {
			tracks = append(tracks, gridTrack(t, avail))
			var nn []string
			if i+1 < len(ns) {
				nn = append(nn, ns[i+1]...)
			}
			names = append(names, nn)
		}
	}
	if tl.AutoAt < 0 {
		add(tl.Tracks, tl.Names)
		return tracks, names, 0
	}
	reps := 1
	if avail >= 0 {
		var fixed, unit float32
		for _, t := range tl.Tracks {
			fixed += fixedSize(t, avail)
		}
		for _, t := range tl.Auto {
			unit += fixedSize(t, avail)
		}
		others := len(tl.Tracks)
		fixed += gap * float32(max(0, others))
		per := unit + gap*float32(len(tl.Auto))
		if unit > 0 {
			reps = max(1, int((avail-fixed+gap)/per))
		}
		reps = min(reps, 1000)
	}
	if tl.AutoFit && n >= 0 {
		// Empty repeated tracks collapse: as many as there are items.
		reps = min(reps, (n+len(tl.Auto)-1)/len(tl.Auto))
	}
	before := tl.Tracks[:tl.AutoAt]
	after := tl.Tracks[tl.AutoAt:]
	add(before, tl.Names[:tl.AutoAt+1])
	for range reps {
		add(tl.Auto, tl.AutoNames)
	}
	// The lines after the repeat: the template's from there on.
	names[len(names)-1] = append(names[len(names)-1], tl.AutoAfter...)
	add(after, append([][]string{nil}, tl.Names[tl.AutoAt+1:]...))
	return tracks, names, reps
}

func newGridSetup(b *Box, w, h float32) *gridSetup {
	g := b.Style.Grid
	gs := &gridSetup{}
	if g == nil {
		return gs
	}
	gs.flowColumn, gs.dense = g.FlowColumn, g.Dense
	n := len(items(b))
	gs.cols, gs.colNames = expand(g.Columns, w, gapOf(b.Style.ColumnGap, w), n)
	gs.rows, gs.rowNames = expand(g.Rows, h, gapOf(b.Style.RowGap, h), rowItems(n))
	for _, t := range g.AutoColumns {
		gs.autoCols = append(gs.autoCols, gridTrack(t, w))
	}
	for _, t := range g.AutoRows {
		gs.autoRows = append(gs.autoRows, gridTrack(t, h))
	}
	// A subgrid's tracks, given it, are as they are: no others.
	for a, on := range subgrid(b) {
		t := b.sub[a]
		if !on || t == nil {
			continue
		}
		tracks, names, auto := &gs.cols, &gs.colNames, &gs.autoCols
		if a == 1 {
			tracks, names, auto = &gs.rows, &gs.rowNames, &gs.autoRows
		}
		*tracks, *names, *auto = nil, make([][]string, len(t.sizes)+1), nil
		for _, v := range t.sizes {
			*tracks = append(*tracks, zl.Track{Kind: zl.TrackLength, Value: v})
		}
	}
	// Areas make the explicit grid at least as big as they are, and name
	// their lines.
	auto := func(a []zl.Track) zl.Track {
		if len(a) > 0 {
			return a[0]
		}
		return zl.Track{}
	}
	for len(gs.cols) < g.AreaCols {
		gs.cols = append(gs.cols, auto(gs.autoCols))
		gs.colNames = append(gs.colNames, nil)
	}
	for len(gs.rows) < g.AreaRows {
		gs.rows = append(gs.rows, auto(gs.autoRows))
		gs.rowNames = append(gs.rowNames, nil)
	}
	for name, a := range g.Areas {
		gs.colNames[a.ColStart-1] = append(gs.colNames[a.ColStart-1], name+"-start")
		gs.colNames[a.ColEnd-1] = append(gs.colNames[a.ColEnd-1], name+"-end")
		gs.rowNames[a.RowStart-1] = append(gs.rowNames[a.RowStart-1], name+"-start")
		gs.rowNames[a.RowEnd-1] = append(gs.rowNames[a.RowEnd-1], name+"-end")
	}
	return gs
}

func (gs *gridSetup) apply(st *zl.Style) {
	st.Columns, st.Rows = gs.cols, gs.rows
	st.AutoColumns, st.AutoRows = gs.autoCols, gs.autoRows
	st.FlowColumn, st.FlowDense = gs.flowColumn, gs.dense
}

// line is a grid line's number (1-based; 0: auto) from a placement end:
// by number, counting from the end if negative, or by name.
func line(l style.GridLine, names [][]string, end bool) int {
	explicit := len(names) - 1
	if l.Name == "" {
		switch {
		case l.Line > 0:
			return l.Line
		case l.Line < 0 && explicit+2+l.Line > 0:
			return explicit + 2 + l.Line
		}
		return 0
	}
	find := func(name string) int {
		nth := l.Line
		if nth == 0 {
			nth = 1
		}
		if nth > 0 {
			for i, ns := range names {
				if slices.Contains(ns, name) {
					if nth--; nth == 0 {
						return i + 1
					}
				}
			}
			return 0
		}
		for i := len(names) - 1; i >= 0; i-- {
			if slices.Contains(names[i], name) {
				if nth++; nth == 0 {
					return i + 1
				}
			}
		}
		return 0
	}
	suffix := "-start"
	if end {
		suffix = "-end"
	}
	if n := find(l.Name + suffix); n > 0 {
		return n
	}
	return find(l.Name)
}

// place resolves an item's placement against the grid's lines.
func (gs *gridSetup) place(c *Box, st *zl.Style) {
	g := c.Style.Grid
	if g == nil {
		return
	}
	st.Column = resolvePlacement(g.ColumnStart, g.ColumnEnd, gs.colNames)
	st.Row = resolvePlacement(g.RowStart, g.RowEnd, gs.rowNames)
}

func resolvePlacement(start, end style.GridLine, names [][]string) zl.Placement {
	var p zl.Placement
	s, e := 0, 0
	if !start.Auto && start.Span == 0 {
		s = line(start, names, false)
	}
	if !end.Auto && end.Span == 0 {
		e = line(end, names, true)
	}
	switch {
	case s > 0 && e > 0:
		if s == e {
			e = s + 1
		}
		if e < s {
			s, e = e, s
		}
		p.Start, p.Span = s, e-s
	case s > 0:
		p.Start = s
		if end.Span > 0 {
			p.Span = end.Span
		}
	case e > 0:
		p.End = e
		if start.Span > 0 {
			p.Span = start.Span
		}
		if e-max(1, p.Span) < 1 {
			// It would start before line 1: the engine's negative
			// tracks; keep it simple and start at 1.
			p = zl.Placement{Start: 1, Span: max(1, e-1)}
		}
	default:
		p.Span = max(start.Span, end.Span)
	}
	return p
}

// gridLines are a grid's lines in an axis: where each track starts and
// how big it is (from the container's border box), in the order they're
// numbered in, and their names. back: they go from right to left, or up.
type gridLines struct {
	starts, sizes []float32
	names         [][]string
	back          bool
	rows          bool // these are the grid's rows
}

// linesOf are grid container b's lines, laid out as root with a content
// box w by ownH, if it has absolutely positioned children (else nil).
func linesOf(b *Box, root *zl.Node, w, ownH float32) *[2]gridLines {
	if !slices.ContainsFunc(b.Children, isAbs) {
		return nil
	}
	turned := gridTurned(b)
	gw, gh := w, ownH
	if turned {
		gw, gh = ownH, w
	}
	gs := newGridSetup(b, gw, gh)
	mx, my := mirrored(b)
	out := &[2]gridLines{}
	for a := range 2 {
		g := &out[a]
		g.rows = (a == 1) != turned
		g.names = gs.colNames
		if g.rows {
			g.names = gs.rowNames
		}
		g.sizes = slices.Clone(root.Tracks[a])
		org, size := b.B[3]+b.P[3], w
		g.back = mx
		if a == 1 {
			org, size, g.back = b.B[0]+b.P[0], root.Layout.H, my
		}
		for i, s := range root.TrackStarts[a] {
			if g.back {
				s = size - s - g.sizes[i]
			}
			g.starts = append(g.starts, org+s)
		}
	}
	return out
}

// tracksAt is from where to where grid container b's tracks are, across
// and down, from its border box: laid out as root, its content box w wide.
func tracksAt(b *Box, root *zl.Node, w float32) (at [2][2]float32) {
	mx, my := mirrored(b)
	for a := range 2 {
		org, size, back := b.B[3]+b.P[3], w, mx
		if a == 1 {
			org, size, back = b.B[0]+b.P[0], root.Layout.H, my
		}
		for i, s := range root.TrackStarts[a] {
			t := root.Tracks[a][i]
			if back {
				s = size - s - t
			}
			if i == 0 {
				at[a] = [2]float32{org + s, org + s + t}
			}
			at[a] = [2]float32{min(at[a][0], org+s), max(at[a][1], org+s+t)}
		}
	}
	return at
}

// span is where absolutely positioned child c goes in an axis (0: across)
// of a grid container at org, whose padding box is there from at, size
// long: from its start line to its end line, those it doesn't say (or
// that aren't there) being the padding box's edges.
func (g *gridLines) span(c *Box, axis int, org, at, size float32) (float32, float32) {
	cg := c.Style.Grid
	if cg == nil || len(g.starts) == 0 {
		return at, size
	}
	from, to := cg.ColumnStart, cg.ColumnEnd
	if g.rows {
		from, to = cg.RowStart, cg.RowEnd
	}
	s, e := 0, 0
	if !from.Auto && from.Span == 0 {
		s = line(from, g.names, false)
	}
	if !to.Auto && to.Span == 0 {
		e = line(to, g.names, true)
	}
	switch {
	case s > 0 && e > 0 && s == e:
		e = s + 1
	case s > 0 && e > 0 && e < s:
		s, e = e, s
	case s > 0 && e == 0 && to.Span > 0:
		e = s + to.Span
	case e > 0 && s == 0 && from.Span > 0:
		s = e - from.Span
	}
	n := len(g.starts)
	x0, x1 := at, at+size
	// near is track i's edge towards line 1, far its other.
	near := func(i int) float32 {
		if g.back {
			return org + g.starts[i] + g.sizes[i]
		}
		return org + g.starts[i]
	}
	far := func(i int) float32 {
		if g.back {
			return org + g.starts[i]
		}
		return org + g.starts[i] + g.sizes[i]
	}
	if g.back {
		x0, x1 = x1, x0
	}
	if s >= 1 && s <= n+1 {
		if s <= n {
			x0 = near(s - 1)
		} else {
			x0 = far(n - 1)
		}
	}
	if e >= 1 && e <= n+1 {
		if e >= 2 {
			x1 = far(e - 2)
		} else {
			x1 = near(0)
		}
	}
	if g.back {
		x0, x1 = x1, x0
	}
	return x0, max(0, x1-x0)
}

// rowItems is how many of a grid's n items its rows are to fit (expand),
// if that's known: they go across first.
func rowItems(n int) int {
	if n > 0 {
		return -1
	}
	return 0
}

// TrackText is grid container b's grid-template-columns (or -rows) as laid
// out: its tracks' sizes, with their lines' names ("" if it has none).
func (b *Box) TrackText(rows bool, px func(float32) string) string {
	ts, g := b.Tracks[0], b.Style.Grid
	if rows {
		ts = b.Tracks[1]
	}
	if g == nil {
		g = &style.Grid{Columns: style.TrackList{AutoAt: -1}, Rows: style.TrackList{AutoAt: -1}}
	}
	tl, gap, avail, n := g.Columns, b.Style.ColumnGap, b.W-boxEdges(b, true), len(items(b))
	if rows {
		tl, gap, avail, n = g.Rows, b.Style.RowGap, b.H-boxEdges(b, false), rowItems(n)
		if b.Style.Height.IsAuto() {
			avail = -1
		}
	}
	_, names, all := expandReps(tl, avail, gapOf(gap, avail), -1)
	gone0, gone1 := 0, 0 // the collapsed tracks
	if tl.AutoAt >= 0 {
		_, _, kept := expandReps(tl, avail, gapOf(gap, avail), n)
		gone0, gone1 = tl.AutoAt+kept*len(tl.Auto), tl.AutoAt+all*len(tl.Auto)
	}
	if len(ts)+gone1-gone0 < len(names)-1 || tl.Subgrid {
		names, gone0, gone1 = nil, 0, 0 // (not the tracks it says)
	}
	var out []string
	line := func(i int) {
		if i < len(names) && len(names[i]) > 0 {
			out = append(out, "["+strings.Join(names[i], " ")+"]")
		}
	}
	at := 0
	for i := 0; i < gone1 || at < len(ts); i++ {
		line(i)
		if i >= gone0 && i < gone1 {
			out = append(out, px(0))
			continue
		}
		if at == len(ts) {
			break
		}
		out = append(out, px(ts[at]))
		at++
	}
	if len(out) > 0 {
		line(at + gone1 - gone0)
	}
	return strings.Join(out, " ")
}

// boxEdges is the size of b's borders and padding across (or down).
func boxEdges(b *Box, across bool) float32 {
	if across {
		return b.B[1] + b.B[3] + b.P[1] + b.P[3]
	}
	return b.B[0] + b.B[2] + b.P[0] + b.P[2]
}
