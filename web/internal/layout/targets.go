package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What scroll markers go by (CSS Overflow 5): which of the elements they're
// of is the one a scroll container shows. The rules are Chrome's, measured:
// they differ from the specification's example.

// Mark is what a scroll marker is for: an element, or (Col, from 1) one of
// its columns.
type Mark struct {
	El  *dom.Node
	Col int
}

// ScrollersOf are the scroll containers m is in, the nearest first
// and the viewport (nil) last; ok is false if it has no box.
func (pg *Page) ScrollersOf(m Mark) (cs []*dom.Node, ok bool) {
	pg.settled()
	b := pg.BoxOf(m.El)
	if b == nil {
		return nil, false
	}
	from := Holder(b)
	if m.Col > 0 {
		from = b // (it's in that)
	}
	for c := from; c != nil && c != pg.Root; c = Holder(c) {
		if c.Node == nil || c.Anonymous || c.Replaced != nil {
			continue
		}
		if _, _, scrolls := Clips(c); scrolls && pg.cutsOff(c) {
			cs = append(cs, c.Node)
		}
	}
	return append(cs, nil), true
}

// mark is where what m is shows.
func (v *View) mark(m Mark) ([4]float32, bool) {
	if m.Col > 0 {
		return v.column(m.El, m.Col)
	}
	return v.Rect(m.El)
}

// Scroller is a scroll container as what's current in it goes by: where
// it's scrolled to (or going to), and how far it goes, both ways.
type Scroller struct {
	El         *dom.Node // nil: the viewport
	At, Lo, Hi [2]float32
	View       [2]float32 // where the viewport is scrolled to now
}

// CurrentIn is which of ns, all in s, is the one it shows; -1 if none has a
// box.
func (pg *Page) CurrentIn(s Scroller, ns []Mark) int {
	pg.settled()
	view, whole, now := pg.portOf(nil), [2]float32{pg.W, pg.H}, s.View
	st := pg.rootStyle()
	v := pg.View(pg, s.View[0], s.View[1], pg.H)
	if s.El != nil {
		c := pg.BoxOf(s.El)
		if c == nil {
			return -1
		}
		_, _, w, h := paddingBox(c)
		p := pg.portOf(c)
		o := v.pt.where(c, false, c.Y).rect(p.x, p.y, p.w, p.h)
		view, whole = port{o[0], o[1], o[2], o[3]}, [2]float32{w, h}
		now[0], now[1] = pg.scrollOf(c)
		st = seenStyle(c)
	}
	// Along the lines and across them from where each starts.
	block, back := 1, [2]bool{}
	if st != nil {
		rtl := st.Direction == "rtl"
		if turn(st.WritingMode) != 0 {
			block = 0
			back = [2]bool{st.WritingMode == "vertical-rl" || st.WritingMode == "sideways-rl", rtl != (st.WritingMode == "sideways-lr")}
		} else {
			back[0] = rtl
		}
	}
	var in []int
	starts := make([][2]float32, len(ns)) // where it'd be scrolled to show each at its start
	for i, n := range ns {
		b := pg.BoxOf(n.El)
		if b == nil {
			continue
		}
		r, ok := v.mark(n)
		if !ok {
			continue
		}
		m := b.Style.ScrollMargin // (twice over, as Chrome has it)
		if b.vorig != nil {
			m = b.vorig.ScrollMargin
		}
		if n.Col > 0 {
			m = [4]float32{}
		}
		from := [2]float32{r[0] - 2*m[3] - view.x, r[1] - 2*m[0] - view.y}
		to := [2]float32{r[0] + r[2] + 2*m[1] - view.x - view.w, r[1] + r[3] + 2*m[2] - view.y - view.h}
		for a := range 2 {
			if back[a] {
				starts[i][a] = s.Hi[a] - (now[a] + to[a])
			} else {
				starts[i][a] = now[a] + from[a] - s.Lo[a]
			}
		}
		in = append(in, i)
	}
	if len(in) == 0 {
		return -1
	}
	for _, a := range [2]int{block, 1 - block} {
		reach := s.Hi[a] - s.Lo[a]
		if len(in) == 1 || reach <= 0 {
			continue
		}
		at := s.At[a] - s.Lo[a]
		if back[a] {
			at = s.Hi[a] - s.At[a]
		}
		ps := make([]float32, len(in))
		for k, i := range in {
			ps[k] = starts[i][a]
		}
		k, been := current(ps, at, reach, whole[a])
		var same []int
		for j, i := range in {
			if j == k || been && ps[j] == ps[k] {
				same = append(same, i)
			}
		}
		in = same
	}
	return in[len(in)-1]
}

// current is which of ps, places to be scrolled to, one scrolled to at
// shows: the furthest that's been reached, or that's nearer than the one
// before it and less than half the view (size) away; if none has (been is
// false), the first. The places at either end that can't be reached, or would hardly
// be, are spread over the last bit before it. ps is changed so.
func current(ps []float32, at, reach, size float32) (is int, been bool) {
	near := size / 8
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, p := range ps {
		if p < near {
			lo = min(lo, p)
		} else if p > reach-near {
			hi = max(hi, p)
		}
	}
	for i, p := range ps {
		if p < near {
			ps[i] = (p - lo) / (near - lo) * near
		} else if from := reach - near; p > from {
			ps[i] = from + (p-from)/(hi-from)*near
		}
	}
	order := make([]int, len(ps))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(ps[i], ps[j]) })
	is, been = order[0], ps[order[0]] <= at
	for k, i := range order[1:] {
		p, before := ps[i], ps[order[k]]
		if p <= at || p-at < at-before && p-at < size/2 {
			is, been = i, true
		}
	}
	return is, been
}
