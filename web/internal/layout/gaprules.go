package layout

import (
	zl "github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Gap decorations (css-gaps-1): the rules in the gaps between a grid's
// tracks, a flexbox's items and lines, and columns.
//
// A gap is cut where others meet it into segments, between which are
// junctions as wide as the gaps that cross there. How the segments join
// up is the page's to say (rule-break), and how far from a junction, or
// from the end of the gap, a rule stops (rule-inset).

// gapMap is where a container's gaps are, from its border box: those
// between its columns, and those between its rows, in the order they get
// their rules in.
type gapMap struct {
	gaps   [2][]gutter
	flex   bool
	joined bool // it's columns, in rows
}

// gutter is a gap: from where to where it is across, and its segments.
type gutter struct {
	from, to float32
	flat     bool // it runs across the page, not down it
	back     bool // from right to left, or up (its segments are in order)
	line     int  // which of the rules it has
	segs     []gapSeg
}

// gapSeg is a segment of a gap, and the junction after it (up to where
// the next one starts).
type gapSeg struct {
	from, to   float32 // (to < from in one that's back)
	shut       bool    // something's across it
	near, far  bool    // there's something on its sides
	bridged    bool    // something's across the junction
	cut        bool    // that's a spanner, not a gap
	flanked    bool    // something goes past the junction on either side
	cross      int     // the gap that crosses at the junction (-1: none)
	at         int     // which of its segments is before this gap there
	crossFirst int     // for a flexbox: the gap that's at its start, and at
	crossLast  int     // its end (-1: none)
	pad        [2]float32
}

// noteGaps is container b's gaps, laid out as root in a content box w
// wide: nil if there are none, or nothing's drawn in them.
func noteGaps(b *Box, root *zl.Node, w float32) *gapMap {
	if !root.NoteGaps {
		return nil
	}
	mx, my := mirrored(b)
	org := [2]float32{b.B[3] + b.P[3], b.B[0] + b.P[0]}
	size := [2]float32{w, root.Layout.H}
	back := [2]bool{mx, my}
	// place is v along axis a, on the page.
	place := func(a int, v float32) float32 {
		if back[a] {
			v = size[a] - v
		}
		return org[a] + v
	}
	if isFlex(b) {
		return flexGaps(b, root, size, back, place)
	}
	turned := gridTurned(b)
	type track struct {
		from, to float32
		i        int
	}
	var ts [2][]track
	for a := range 2 {
		for i, s := range root.TrackStarts[a] {
			if i < len(root.Shut[a]) && root.Shut[a][i] {
				continue
			}
			ts[a] = append(ts[a], track{s, s + root.Tracks[a][i], i})
		}
	}
	nc, nr := len(ts[0]), len(ts[1])
	if nc == 0 || nr == 0 || nc*nr > 1<<20 {
		return nil
	}
	// What's in each cell, and whether it goes on into the next.
	const full, right, down, both = 1, 2, 4, 8
	cells := make([]uint8, nc*nr)
	for _, at := range root.Cells {
		var in [2][2]int // (without the collapsed ones)
		for a := range 2 {
			in[a] = [2]int{-1, -1}
			for k, t := range ts[a] {
				if t.i >= at[a][0] && t.i < at[a][1] {
					if in[a][0] < 0 {
						in[a][0] = k
					}
					in[a][1] = k
				}
			}
		}
		if in[0][0] < 0 || in[1][0] < 0 {
			continue
		}
		for r := in[1][0]; r <= in[1][1]; r++ {
			for c := in[0][0]; c <= in[0][1]; c++ {
				f := uint8(full)
				if c < in[0][1] {
					f |= right
				}
				if r < in[1][1] {
					f |= down
				}
				if c < in[0][1] && r < in[1][1] {
					f |= both
				}
				cells[r*nc+c] |= f
			}
		}
	}
	out := &gapMap{}
	for a := range 2 { // a: the axis the tracks are along
		o := 1 - a
		cell := func(t, along int) uint8 {
			if a == 0 {
				return cells[along*nc+t]
			}
			return cells[t*nc+along]
		}
		over, on := uint8(right), uint8(down)
		if a == 1 {
			over, on = down, right
		}
		var gs []gutter
		for g := 0; g+1 < len(ts[a]); g++ {
			gu := gutter{line: g, from: place(a, ts[a][g].to), to: place(a, ts[a][g+1].from), flat: a == 1, back: back[o]}
			for i, t := range ts[o] {
				x, y := cell(g, i), cell(g+1, i)
				sg := gapSeg{from: place(o, t.from), to: place(o, t.to), shut: x&over != 0, near: x&full != 0, far: y&full != 0,
					bridged: x&both != 0, cross: -1, crossFirst: -1, crossLast: -1}
				sg.flanked = x&on != 0 && y&on != 0
				if i+1 < len(ts[o]) {
					sg.cross, sg.at = i, g
				}
				gu.segs = append(gu.segs, sg)
			}
			gs = append(gs, gu)
		}
		row := a == 1
		if turned {
			row = !row
		}
		if row {
			out.gaps[1] = gs
		} else {
			out.gaps[0] = gs
		}
	}
	return out
}

// flexGaps are a flexbox's: those between each line's items, one line's
// after another's, and those between the lines.
func flexGaps(b *Box, root *zl.Node, size [2]float32, back [2]bool, place func(int, float32) float32) *gapMap {
	main := 0
	if flexColumn(b) {
		main = 1
	}
	cross := 1 - main
	out := &gapMap{flex: true}
	var items, lines []gutter
	between := func(p, q [2]float32, back bool) (from, to float32) { // (reversed, q's before p)
		if back {
			return q[1], p[0]
		}
		return p[1], q[0]
	}
	rev, up := root.Style.Reverse, root.Style.Wrap && root.Style.WrapReverse
	fl := root.FlexLines
	for i, l := range fl {
		before, after := -1, -1 // the gaps at its start and end
		if i > 0 {
			before = i - 1
		}
		if i+1 < len(fl) {
			after = i
		}
		if up {
			before, after = after, before
		}
		var pad [2]float32
		for k, g := range []int{before, after} {
			if g >= 0 {
				f, t := between([2]float32{fl[g].From, fl[g].To}, [2]float32{fl[g+1].From, fl[g+1].To}, up)
				pad[k] = max(0, t-f)
			}
		}
		for k := 0; k+1 < len(l.Items); k++ {
			f, t := between(l.Items[k], l.Items[k+1], rev)
			items = append(items, gutter{line: len(items), from: place(main, f), to: place(main, t), flat: main == 1, back: back[cross],
				segs: []gapSeg{{from: place(cross, l.From), to: place(cross, l.To), near: true, far: true, cross: -1,
					crossFirst: before, crossLast: after, pad: pad}}})
		}
		if i+1 == len(fl) {
			break
		}
		f, t := between([2]float32{l.From, l.To}, [2]float32{fl[i+1].From, fl[i+1].To}, up)
		gu := gutter{line: i, from: place(cross, f), to: place(cross, t), flat: main == 0, back: back[main]}
		// It's crossed where there's a gap in the line on either side.
		var cuts [][2]float32
		for _, ln := range fl[i : i+2] {
			for k := 0; k+1 < len(ln.Items); k++ {
				a, z := between(ln.Items[k], ln.Items[k+1], rev)
				cuts = append(cuts, [2]float32{a, z})
			}
		}
		sortCuts(cuts)
		at := float32(0)
		for k := 0; k < len(cuts); {
			c := cuts[k]
			for k++; k < len(cuts) && cuts[k][0] <= c[1]; k++ {
				c[1] = max(c[1], cuts[k][1])
			}
			gu.segs = append(gu.segs, gapSeg{from: place(main, at), to: place(main, c[0]), near: true, far: true, cross: 0, crossFirst: -1, crossLast: -1})
			at = c[1]
		}
		gu.segs = append(gu.segs, gapSeg{from: place(main, at), to: place(main, size[main]), near: true, far: true, cross: -1, crossFirst: -1, crossLast: -1})
		lines = append(lines, gu)
	}
	if columnish(b) {
		out.gaps[1], out.gaps[0] = items, lines
	} else {
		out.gaps[0], out.gaps[1] = items, lines
	}
	return out
}

func sortCuts(c [][2]float32) {
	for i := 1; i < len(c); i++ {
		for j := i; j > 0 && c[j][0] < c[j-1][0]; j-- {
			c[j], c[j-1] = c[j-1], c[j]
		}
	}
}

// columnish says whether a flexbox's direction is column, whichever way
// that is on the page.
func columnish(b *Box) bool { return flexColumn(b) != (turn(b.Style.WritingMode) != 0) }

// count is how many gaps there are of an axis.
func (m *gapMap) count(a int) int {
	if n := len(m.gaps[a]); n > 0 {
		return m.gaps[a][n-1].line + 1
	}
	return 0
}

// shown says whether a rule's drawn in a segment, going by what's beside
// it.
func (s *gapSeg) shown(items string) bool {
	switch items {
	case "around":
		return s.near || s.far
	case "between":
		return s.near && s.far
	}
	return true
}

// gapRules draws the rules in container b's gaps.
func (pt *painter) gapRules(b *Box) {
	r := b.Style.Rules
	if r == nil || b.Style.Hidden() || pt.hit != nil || pt.ink {
		return
	}
	m := b.gaps
	axes := [2]*style.GapRule{&r.Column, &r.Row}
	var lines [2][]style.RuleLine
	for a, gs := range m.gaps {
		if n := len(gs); n > 0 {
			lines[a] = b.Style.RuleLines(a == 1, gs[n-1].line+1)
		}
	}
	if lines[0] == nil && lines[1] == nil {
		return
	}
	order := [2]int{0, 1}
	if r.ColumnsOver {
		order = [2]int{1, 0}
	}
	for _, a := range order {
		if lines[a] == nil {
			continue
		}
		for i := range m.gaps[a] {
			if ln := lines[a][m.gaps[a][i].line]; ln.Visible() {
				pt.gapRule(b, m, a, i, axes, lines, ln)
			}
		}
	}
}

// meets says whether a rule of axis o, in the gap whose rule is line, is
// drawn on either side of where gap at of the other axis, among rows of
// columns, crosses it.
func (m *gapMap) meets(o, line, at int, axes [2]*style.GapRule) bool {
	for i := range m.gaps[o] {
		x := &m.gaps[o][i]
		if x.line != line {
			continue
		}
		if o == 1 {
			return x.segs[at].shown(axes[1].Items) || at+1 < len(x.segs) && x.segs[at+1].shown(axes[1].Items)
		}
		items := axes[0].Items
		if items == "" {
			items = "between"
		}
		for j := range x.segs {
			if s := &x.segs[j]; (s.crossFirst == at || s.crossLast == at) && s.shown(items) {
				return true
			}
		}
	}
	return false
}

// gapRule draws ln in gap i of axis a.
func (pt *painter) gapRule(b *Box, m *gapMap, a, i int, axes [2]*style.GapRule, lines [2][]style.RuleLine, ln style.RuleLine) {
	g, ax := &m.gaps[a][i], axes[a]
	brk, items, o := ax.Break, ax.Items, 1-a
	switch {
	case brk != "":
	case m.flex || m.joined && a == 1:
		brk = "none"
	case m.joined:
		brk = "intersection"
	}
	if m.joined && a == 0 && items == "" {
		items = "between"
	}
	on := func(k int) bool { return (brk == "none" || !g.segs[k].shut) && g.segs[k].shown(items) }
	// touched says whether another rule's segment meets junction k (after
	// segment k); mine is which side of it is asked for.
	touched := func(k int, mine int) bool {
		if m.flex {
			return true
		}
		other := k + 1
		if mine == k+1 {
			other = k
		}
		if on(other) {
			return true
		}
		sg := &g.segs[k]
		if m.joined {
			return m.meets(o, sg.cross, g.line, axes)
		}
		x := &m.gaps[o][sg.cross]
		for _, j := range []int{sg.at, sg.at + 1} {
			if s := &x.segs[j]; (axes[o].Break == "none" || !s.shut) && s.shown(axes[o].Items) {
				return true
			}
		}
		return false
	}
	thick := func(cross int) float32 {
		// (whether it's drawn or not)
		if cross < 0 {
			return 0
		}
		return b.Style.RuleWidth(o == 1, cross, max(cross+1, m.count(o)))
	}
	for k := 0; k < len(g.segs); k++ {
		if !on(k) {
			continue
		}
		e := k
		for e+1 < len(g.segs) && on(e+1) {
			if brk != "none" && (g.segs[e].bridged || brk == "intersection" && !g.segs[e].flanked) {
				break
			}
			e++
		}
		// How far in each end is.
		in := func(end int, seg int) float32 {
			var wide float32
			junction, cross := false, -1
			s := &g.segs[seg]
			switch {
			case end == 0 && seg > 0 && g.segs[seg-1].cut || end == 1 && s.cut:
				// (it ends at a spanner)
				if m.joined && end == 0 && s.crossFirst >= 0 {
					wide, junction, cross = s.pad[0], m.meets(o, s.crossFirst, g.line, axes), s.crossFirst
				} else if m.joined && end == 1 && s.crossLast >= 0 {
					wide, junction, cross = s.pad[1], m.meets(o, s.crossLast, g.line, axes), s.crossLast
				}
			case end == 0 && seg > 0:
				p := &g.segs[seg-1]
				wide, junction, cross = abs(s.from-p.to), touched(seg-1, seg), p.cross
			case end == 1 && seg+1 < len(g.segs):
				wide, junction, cross = abs(g.segs[seg+1].from-s.to), touched(seg, seg), s.cross
			case m.joined && end == 0 && s.crossFirst >= 0:
				wide, junction, cross = s.pad[0], m.meets(o, s.crossFirst, g.line, axes), s.crossFirst
			case m.joined && end == 1 && s.crossLast >= 0:
				wide, junction, cross = s.pad[1], m.meets(o, s.crossLast, g.line, axes), s.crossLast
			case s.crossFirst >= 0 && end == 0:
				wide, junction, cross = s.pad[0], true, s.crossFirst
			case s.crossLast >= 0 && end == 1:
				wide, junction, cross = s.pad[1], true, s.crossLast
			}
			n := end
			if junction {
				n += 2
			}
			if v := ax.Inset[n]; !v.Join {
				return v.By.Resolve(wide)
			} else if junction && (m.flex || m.joined && a == 1) && (end == 0 && seg > 0 || end == 1 && seg+1 < len(g.segs)) {
				return -wide / 2 // (the halves only meet, as Chrome has them)
			} else if junction {
				return -(wide + thick(cross)) / 2
			}
			return 0
		}
		from, to := g.segs[k].from, g.segs[e].to
		if g.back {
			from, to = from-in(0, k), to+in(1, e)
			from, to = to, from
		} else {
			from, to = from+in(0, k), to-in(1, e)
		}
		if to > from {
			pt.ruleLine(b, (g.from+g.to)/2, from, to, g.flat, ln)
		}
		k = e
	}
}

// ruleLine draws a rule round the line at at, from one end to the other
// (from b's border box).
func (pt *painter) ruleLine(b *Box, at, from, to float32, flat bool, ln style.RuleLine) {
	x, y, w, h := at-ln.Width/2, from, ln.Width, to-from
	if flat {
		x, y, w, h = y, x, h, w
	}
	x, y = b.X+x, b.Y+y
	if !pt.visible(x, y, w, h) {
		return
	}
	x, y, w, h = pt.snap(x, y, w, h)
	pt.tableLine(x+pt.dx, y+pt.dy, w, h, &style.BorderSide{Width: ln.Width, Style: ln.Style, Color: ln.Color}, flat)
}
