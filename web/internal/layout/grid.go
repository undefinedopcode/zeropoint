package layout

import (
	"maps"
	"math"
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
	colNames, rowNames [][]string           // by line, from 0 (line 1)
	fit                [2][2]int            // the auto-fit tracks (Style.AutoFit)
	areas              [2]map[string][2]int // the named areas' lines, from 0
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
		if t.Max.Len.HasPct() && base < 0 {
			return zl.Track{Kind: zl.TrackFitContent, MaxValue: float32(math.Inf(1))}
		}
		if t.Max.Len.HasPct() {
			return zl.Track{Kind: zl.TrackFitContent, MaxValue: max(0, t.Max.Len.Resolve(base))}
		}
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
// (< 0: indefinite: as many as it takes to be least long, or once), and
// which tracks (from, to) are the repeated ones, if they're auto-fit's.
// base is what percentages are of (< 0: unknown).
func expand(tl style.TrackList, base, avail, least, gap float32) ([]zl.Track, [][]string, [2]int) {
	var tracks []zl.Track
	names := [][]string{nil}
	if tl.Subgrid {
		return nil, names, [2]int{}
	}
	add := func(ts []style.TrackSize, ns [][]string) {
		if len(ns) > 0 {
			names[len(names)-1] = append(names[len(names)-1], ns[0]...)
		}
		for i, t := range ts {
			tracks = append(tracks, gridTrack(t, base))
			var nn []string
			if i+1 < len(ns) {
				nn = append(nn, ns[i+1]...)
			}
			names = append(names, nn)
		}
	}
	if tl.AutoAt < 0 {
		add(tl.Tracks, tl.Names)
		return tracks, names, [2]int{}
	}
	reps := 1
	if avail >= 0 || least > 0 {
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
			if avail >= 0 {
				reps = max(1, int((avail-fixed+gap)/per+1e-4))
			} else {
				reps = max(1, int(math.Ceil(float64((least-fixed+gap)/per-1e-4))))
			}
		}
		reps = min(reps, 1000)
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
	var fit [2]int
	if tl.AutoFit {
		fit = [2]int{tl.AutoAt, tl.AutoAt + reps*len(tl.Auto)}
	}
	return tracks, names, fit
}

// repeatRoom is what grid container b's auto repeats are counted out in,
// its content box being size long (< 0: indefinite) across (or down): that,
// or as long as it can be; or else, at least how long it is.
func repeatRoom(b *Box, size float32, across bool) (avail, least float32) {
	if size >= 0 {
		return size, 0
	}
	lo, hi := b.Style.MinHeight, b.Style.MaxHeight
	if across {
		lo, hi = b.Style.MinWidth, b.Style.MaxWidth
	}
	add := -boxAdd(b, across)
	if hi.Kind == style.Fixed && !hi.HasPct() {
		size = max(0, hi.Resolve(0)+add)
	}
	if lo.Kind == style.Fixed && !lo.HasPct() {
		least = max(0, lo.Resolve(0)+add)
		if size >= 0 {
			size = max(size, least)
		}
	}
	return size, least
}

func newGridSetup(b *Box, w, h float32) *gridSetup {
	g := b.Style.Grid
	gs := &gridSetup{}
	if g == nil {
		return gs
	}
	gs.flowColumn, gs.dense = g.FlowColumn, g.Dense
	turned := gridTurned(b)
	aw, lw := repeatRoom(b, w, !turned)
	ah, lh := repeatRoom(b, h, turned)
	gs.cols, gs.colNames, gs.fit[0] = expand(g.Columns, w, aw, lw, gapOf(b.Style.ColumnGap, w))
	gs.rows, gs.rowNames, gs.fit[1] = expand(g.Rows, h, ah, lh, gapOf(b.Style.RowGap, h))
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
		gs.fit[a] = [2]int{}
		*tracks, *auto = nil, nil
		tl := g.Columns
		if a == 1 {
			tl = g.Rows
		}
		*names = tl.SubgridLines(len(t.names))
		for i, ns := range t.names {
			(*names)[i] = append((*names)[i], ns...)
		}
		gs.areas[a] = maps.Clone(t.areas)
		for _, v := range t.sizes {
			*tracks = append(*tracks, zl.Track{Kind: zl.TrackLength, Value: v})
		}
	}
	given := func(a int) bool { return subgrid(b)[a] && b.sub[a] != nil }
	// Areas make the explicit grid at least as big as they are, and name
	// their lines.
	auto := func(a []zl.Track) zl.Track {
		if len(a) > 0 {
			return a[0]
		}
		return zl.Track{}
	}
	for len(gs.cols) < g.AreaCols && !given(0) {
		gs.cols = append(gs.cols, auto(gs.autoCols))
		gs.colNames = append(gs.colNames, nil)
	}
	for len(gs.rows) < g.AreaRows && !given(1) {
		gs.rows = append(gs.rows, auto(gs.autoRows))
		gs.rowNames = append(gs.rowNames, nil)
	}
	for name, ar := range g.Areas {
		for a, at := range [2][2]int{{ar.ColStart - 1, ar.ColEnd - 1}, {ar.RowStart - 1, ar.RowEnd - 1}} {
			names := gs.colNames
			if a == 1 {
				names = gs.rowNames
			}
			if last := len(names) - 1; at[0] >= last {
				continue // (past a subgrid's end)
			} else {
				at[1] = min(at[1], last)
			}
			names[at[0]] = append(names[at[0]], name+"-start")
			names[at[1]] = append(names[at[1]], name+"-end")
			if gs.areas[a] == nil {
				gs.areas[a] = map[string][2]int{}
			}
			gs.areas[a][name] = at
		}
	}
	return gs
}

func (gs *gridSetup) apply(st *zl.Style) {
	st.Columns, st.Rows = gs.cols, gs.rows
	st.AutoColumns, st.AutoRows = gs.autoCols, gs.autoRows
	st.FlowColumn, st.FlowDense = gs.flowColumn, gs.dense
	st.AutoFit = gs.fit
}

// maxLine is as far as a grid's lines go, either way.
const maxLine = 5000

// line is the line a placement end that names or numbers one is, from 0
// at the explicit grid's first: where there's no such line, one past its
// end (or before its start), all of which have every name.
func line(l style.GridLine, names [][]string, end bool) int {
	last, n := len(names)-1, l.Line
	if l.Name == "" {
		if n < 0 {
			return max(last+1+n, -maxLine)
		}
		return min(n-1, maxLine)
	}
	if n == 0 {
		// An area's edge, if there's one called that.
		suffix := "-start"
		if end {
			suffix = "-end"
		}
		for i, ns := range names {
			if slices.Contains(ns, l.Name+suffix) {
				return i
			}
		}
		n = 1
	}
	if n > 0 {
		return named(l.Name, n, -1, 1, names)
	}
	return named(l.Name, -n, last+1, -1, names)
}

// named is the n'th line called name past line from, forwards (dir 1) or
// back (-1); those beyond the explicit grid that way are all called it.
func named(name string, n, from, dir int, names [][]string) int {
	last := len(names) - 1
	i := from + dir
	for ; i >= 0 && i <= last || dir > 0 && i < 0 || dir < 0 && i > last; i += dir {
		if i >= 0 && i <= last && slices.Contains(names[i], name) {
			if n--; n == 0 {
				return i
			}
		}
	}
	return min(max(i+dir*(n-1), -maxLine), maxLine)
}

// place resolves an item's placement against the grid's lines.
func (gs *gridSetup) place(c *Box, st *zl.Style) {
	g := c.Style.Grid
	if g == nil {
		return
	}
	st.Column = resolvePlacement(g.ColumnStart, g.ColumnEnd, gs.colNames)
	st.Row = resolvePlacement(g.RowStart, g.RowEnd, gs.rowNames)
	// A subgrid's as big as its tracks, whatever it says.
	for a, on := range subgrid(c) {
		if !on {
			continue
		}
		st.Size[a], st.MinSize[a], st.MaxSize[a] = zl.Auto, zl.Auto, zl.Auto
		if a == 0 {
			st.JustifySelf = zl.AlignStretch
		} else {
			st.AlignSelf = zl.AlignStretch
		}
	}
}

// inherited is what a subgrid's lines, n+1 of them from its parent's
// from'th in axis a, are called there: an area that's cut short ends (or
// starts) at its edge.
func (gs *gridSetup) inherited(a, from, n int) (names [][]string, areas map[string][2]int) {
	all := gs.colNames
	if a == 1 {
		all = gs.rowNames
	}
	names = make([][]string, n+1)
	for i := range names {
		if k := from + i; k >= 0 && k < len(all) {
			names[i] = slices.Clone(all[k])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(gs.areas[a])) {
		at := gs.areas[a][name]
		if at[1] <= from || at[0] >= from+n {
			continue
		}
		s, e := max(0, at[0]-from), min(n, at[1]-from)
		if s != at[0]-from {
			names[s] = append(names[s], name+"-start")
		}
		if e != at[1]-from {
			names[e] = append(names[e], name+"-end")
		}
		if areas == nil {
			areas = map[string][2]int{}
		}
		areas[name] = [2]int{s, e}
	}
	return names, areas
}

func resolvePlacement(start, end style.GridLine, names [][]string) zl.Placement {
	at := func(l style.GridLine) bool { return !l.Auto && l.Span == 0 }
	// past is the other end of a span from line i.
	past := func(l style.GridLine, i, dir int) int {
		switch {
		case l.Auto:
			return i + dir
		case l.Name != "":
			return named(l.Name, l.Span, i, dir, names)
		}
		return min(max(i+dir*l.Span, -maxLine), maxLine)
	}
	p := zl.Placement{Fixed: true}
	switch {
	case at(start) && at(end):
		p.From, p.To = line(start, names, false), line(end, names, true)
		if p.To < p.From {
			p.From, p.To = p.To, p.From
		}
		p.To = max(p.To, p.From+1)
	case at(start):
		p.From = line(start, names, false)
		p.To = past(end, p.From, 1)
	case at(end):
		p.To = line(end, names, true)
		p.From = past(start, p.To, -1)
	default:
		// (A span to a line by name is of nothing to go by.)
		l := start
		if l.Auto {
			l = end
		}
		n := max(1, min(l.Span, maxLine))
		if l.Name != "" {
			n = 1
		}
		return zl.Placement{Span: n}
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
	before        int  // how many tracks come before the explicit grid's
}

// linesOf are grid container b's lines, laid out as root with a content
// box w wide, if what's absolutely positioned in it goes by them (else
// nil).
func linesOf(b *Box, root *zl.Node, gs *gridSetup, w float32) *[2]gridLines {
	if !b.Style.Positioned() && !HoldsFixed(b.Style) {
		return nil
	}
	turned := gridTurned(b)
	mx, my := mirrored(b)
	out := &[2]gridLines{}
	for a := range 2 {
		g := &out[a]
		g.rows = (a == 1) != turned
		g.names = gs.colNames
		if g.rows {
			g.names = gs.rowNames
		}
		g.sizes, g.before = slices.Clone(root.Tracks[a]), root.Before[a]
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
	s, e := -1, -1 // the lines, from 0 at the first track's (-1: its padding's edge)
	p := resolvePlacement(from, to, g.names)
	if n := len(g.starts); p.Fixed {
		at := func(l style.GridLine) bool { return !l.Auto }
		if i := p.From + g.before; at(from) && i >= 0 && i <= n {
			s = i
		}
		if i := p.To + g.before; at(to) && i >= 0 && i <= n {
			e = i
		}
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
	if s >= 0 {
		if s < n {
			x0 = near(s)
		} else {
			x0 = far(n - 1)
		}
	}
	if e >= 0 {
		if e >= 1 {
			x1 = far(e - 1)
		} else {
			x1 = near(0)
		}
	}
	if g.back {
		x0, x1 = x1, x0
	}
	return x0, max(0, x1-x0)
}

// TrackText is grid container b's grid-template-columns (or -rows) as laid
// out: its tracks' sizes, with their lines' names ("" if it has none).
func (b *Box) TrackText(rows bool, px func(float32) string) string {
	ts, g, before := b.Tracks[0], b.Style.Grid, b.tracksBefore[0]
	if rows {
		ts, before = b.Tracks[1], b.tracksBefore[1]
	}
	if g == nil {
		g = &style.Grid{Columns: style.TrackList{AutoAt: -1}, Rows: style.TrackList{AutoAt: -1}}
	}
	tl, gap, size := g.Columns, b.Style.ColumnGap, b.W-boxEdges(b, true)
	across := rows == gridTurned(b)
	if !across {
		size = b.H - boxEdges(b, false)
	}
	if rows {
		tl, gap = g.Rows, b.Style.RowGap
	}
	if tl.Subgrid {
		a := 0
		if rows {
			a = 1
		}
		if b.sub[a] == nil && b.subLines[a] == 0 {
			return ""
		}
		out := "subgrid"
		for _, ns := range tl.SubgridLines(b.subLines[a]) {
			out += " [" + strings.Join(ns, " ") + "]"
		}
		return out
	}
	if !across && b.Style.Height.IsAuto() {
		size = -1
	}
	avail, least := repeatRoom(b, size, across)
	_, names, _ := expand(tl, size, avail, least, gapOf(gap, size))
	if len(ts) < len(names)-1+before {
		names = nil // (not the tracks it says)
	}
	var out []string
	line := func(i int) {
		if i -= before; i >= 0 && i < len(names) && len(names[i]) > 0 {
			out = append(out, "["+strings.Join(names[i], " ")+"]")
		}
	}
	for i, t := range ts {
		line(i)
		out = append(out, px(t))
	}
	if len(out) > 0 {
		line(len(ts))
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

// AreaWidth is the width of the area b, an item of a grid, is in, which
// its percentages are of (ok: it's one, laid out).
func (b *Box) AreaWidth() (float32, bool) {
	if p := b.Parent; p == nil || p.Style == nil || !isGrid(p) || isAbs(b) {
		return 0, false
	}
	return b.inArea, b.inArea > 0
}
