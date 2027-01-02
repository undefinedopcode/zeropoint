package layout

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/style"

	zl "github.com/undefinedopcode/zeropoint/internal/layout"
)

// Baselines across the page: a vertical flow's lines', which items of a
// grid (or of a vertical one's rows) are aligned by from side to side, and
// which side of its area an item aligned by a baseline goes to.

// linesAcross are how far the baselines of vertical block b's first and
// last lines are from its left, wr being its turned block.
func (l *Layout) linesAcross(b, wr *Box) [2]float32 {
	first, ok := edgeLine(wr, false)
	if !ok {
		return [2]float32{-1, -1}
	}
	last, _ := edgeLine(wr, true)
	out := [2]float32{first, last}
	for i := range out {
		if wr.clockwise() {
			out[i] = wr.W - out[i] // (its block size)
		}
		out[i] += b.B[3] + b.P[3]
	}
	return out
}

// edgeLine is how far below b's top its first or last line's baseline is.
func edgeLine(b *Box, last bool) (float32, bool) {
	n := len(b.Lines)
	for i := range n {
		if last {
			i = n - 1 - i
		}
		if ln := b.Lines[i]; !ln.Empty {
			return ln.Y + ln.Baseline, true
		}
	}
	n = len(b.Children)
	for i := range n {
		if last {
			i = n - 1 - i
		}
		if c := b.Children[i]; c.Kind == Block && !outOfFlow(c) {
			if y, ok := edgeLine(c, last); ok {
				return c.Y + y, true
			}
		}
	}
	return 0, false
}

// baseFlow is the writing mode item c of b is aligned by a baseline in,
// from side to side (across) or from top to bottom.
func baseFlow(b, c *Box, across bool) string {
	s, cs := b.Style, c.Style
	switch {
	case !across:
		return "horizontal-tb"
	case turn(cs.WritingMode) != 0:
		return cs.WritingMode
	case turn(s.WritingMode) != 0:
		return s.WritingMode
	case s.Direction == "rtl":
		return "vertical-rl"
	}
	return "vertical-lr"
}

// baseEnd says whether an item aligned by its first baseline goes to the
// end of its area, as its container's laid out: its lines follow each
// other the other way.
func baseEnd(b, c *Box, across bool) bool {
	mx, my := mirrored(b)
	if !across {
		return my
	}
	switch baseFlow(b, c, true) {
	case "vertical-rl", "sideways-rl":
		return !mx
	}
	return mx
}

// baseAlign is how item c of grid b is aligned by v, if that's a baseline.
func baseAlign(b, c *Box, v string, across bool) (zl.Align, bool) {
	if lastWord(v) != "baseline" {
		return 0, false
	}
	if strings.HasPrefix(v, "last") != baseEnd(b, c, across) {
		return zl.AlignLastBaseline, true
	}
	return zl.AlignBaseline, true
}

// acrossAt is how far c's first or last baseline is from its left, and
// whether that's its own: else its edge, where letters would stand.
func acrossAt(b, c *Box, last bool) (at float32, own bool) {
	i := 0
	if last {
		i = 1
	}
	if turn(c.Style.WritingMode) != 0 && c.across[i] >= 0 {
		return c.across[i], true
	}
	if baseFlow(b, c, true) == "sideways-lr" {
		return c.W, false
	}
	return 0, false
}

// baseAt is zl.Node.BaseAt for item c of grid b.
func (l *Layout) baseAt(b, c *Box, cb *float32, ch float32) func(axis int, w, h float32, end bool) (float32, bool) {
	sizes := l.laidAt(c, cb, ch)
	return func(axis int, w, h float32, end bool) (float32, bool) {
		v := sizes(w, h)
		across := axis == 0
		i := 0
		if end != baseEnd(b, c, across) {
			i = 1 // (its last)
		}
		mx, my := mirrored(b)
		at, own, size, back := v.down[i], v.ownDown[i], h, my
		if across {
			at, own, size, back = v.across[i], v.ownAcross[i], w, mx
		}
		if back {
			at = size - at
		}
		if own {
			return at, false
		}
		// One with no baseline of its own is aligned only if its size
		// doesn't go by its tracks'.
		if across {
			s := c.Style
			return at, s.Width.HasPct() || s.MinWidth.HasPct() || s.MaxWidth.HasPct() || s.Width.Kind == style.Stretch
		}
		return at, pctHigh(c) || c.Style.Height.Kind == style.Stretch
	}
}

// basesAt are where a box's baselines are, and whether they're its own.
type basesAt struct {
	down, across       [2]float32
	ownDown, ownAcross [2]bool
}

// measureAcross is the content box of c, a vertical flow in a grid (or
// positioned): as
// wide as its lines take, each as long as the room down the page (or its
// height, kh, if that's known: NaN).
func (l *Layout) measureAcross(c *Box, kw, kh, cw float32, room zl.AvailableSpace) [2]float32 {
	r := float32(-1)
	switch {
	case !isNaN(kh):
	case room.IsDefinite() && finite(room.Value()):
		r = max(0, room.Value())
	case room.IsMinContent():
		r = 0 // (as short as its words let it be)
	}
	or := func(v float32) float32 {
		if isNaN(v) {
			return -1
		}
		return v
	}
	k := acrossKey{c, or(kw), or(kh), cw, r}
	if v, ok := l.acrossed[k]; ok {
		return v
	}
	hz, vt := c.B[1]+c.B[3]+c.P[1]+c.P[3], c.B[0]+c.B[2]+c.P[0]+c.P[2]
	own, m, forced := c.Style, c.M, c.forced
	st := *own
	st.Width, st.Height = style.Length{Kind: style.Auto}, style.Length{Kind: style.Auto} // (the grid's to see to)
	c.Style, c.forced, c.room = &st, &[2]float32{k.w, k.h}, r+1
	l.measuring++
	for a := c; a != nil; a = a.Parent {
		a.fullAt = nil
	}
	l.orthogonal(c, max(cw, 0), -1)
	l.measuring--
	c.Style, c.M, c.forced, c.room = own, m, forced, 0
	v := [2]float32{c.W - hz, c.H - vt}
	if l.acrossed == nil {
		l.acrossed = map[acrossKey][2]float32{}
	}
	l.acrossed[k] = v
	return v
}

type acrossKey struct {
	c              *Box
	w, h, cw, room float32
}
