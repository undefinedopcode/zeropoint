package layout

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Where scroll containers snap: Snap is what one goes by, measured as the
// page is laid out, everything as it's seen (transforms and writing modes
// taken in) and as offsets the container may be scrolled to.

// SnapArea is an element's scroll snap area in a container.
type SnapArea struct {
	of SnapTarget
	// at is where the area starts (as the offset that would put that at
	// the snapport's start) and size how big it is, across and down.
	at, size [2]float32
	align    [2]string // across and down: start, end, center or ""
	stop     bool      // scroll-snap-stop: always
}

// SnapTarget is what has a snap area: an element, or a pseudo-element of
// one.
type SnapTarget struct {
	El     *dom.Node
	pseudo string
}

// Snap is how a scroll container snaps.
type Snap struct {
	on        [2]bool // the axes it snaps on: across, down
	block     int     // which its block axis is
	pair      bool    // on both at once, to one area
	mandatory bool
	port      [2]float32 // its snapport's size
	lo, hi    [2]float32 // how far it scrolls
	areas     []SnapArea // in the tree's order
}

// Same says whether o's areas and all are where s's are.
func (s *Snap) Same(o *Snap) bool {
	return s != nil && o != nil && s.on == o.on && s.block == o.block && s.pair == o.pair && s.mandatory == o.mandatory && s.port == o.port &&
		s.lo == o.lo && s.hi == o.hi && slices.Equal(s.areas, o.areas)
}

// SnapOf is how element n's box (nil: the viewport) snaps (nil: it
// doesn't).
func (pg *Page) SnapOf(n *dom.Node) *Snap {
	pg.settled()
	t := pg.SnapType(n)
	if t.Axis == "" {
		return nil
	}
	return pg.snapBy(n, t, nil)
}

// Start is where a container (nil: the viewport) is to be to start with.
type Start struct {
	In *dom.Node
	At [2]float32
}

// Starts are the containers with scroll-initial-targets, which they start
// at (their first), in the order of those.
func (pg *Page) Starts() []Start {
	pg.settled()
	var out []Start
	pg.eachBox(func(b *Box) bool {
		if b.Node == nil || b.Anonymous || b.Pseudo != "" || b.Style == nil || seenStyle(b).SaidValue("scroll-initial-target") != "nearest" {
			return true
		}
		c, ok := pg.scroller(b)
		if !ok {
			return true
		}
		var in *dom.Node
		if c != nil {
			in = c.Node
		}
		if slices.ContainsFunc(out, func(s Start) bool { return s.In == in }) {
			return true
		}
		if s := pg.snapBy(in, style.SnapType{Axis: "both"}, b); s != nil && len(s.areas) > 0 {
			out = append(out, Start{in, [2]float32{s.rests(&s.areas[0], 0), s.rests(&s.areas[0], 1)}})
		}
		return true
	})
	return out
}

// snapBy is SnapOf for a container that snaps as t has it, or (only) how
// it would to only's box, aligned at its start if it doesn't say.
func (pg *Page) snapBy(n *dom.Node, t style.SnapType, only *Box) *Snap {
	s := &Snap{pair: t.Axis == "pair", mandatory: t.Mandatory}
	var c *Box
	st := pg.rootStyle()
	view := pg.document()
	origin, scale := [2]float32{}, [2]float32{1, 1}
	if n == nil {
		s.port = [2]float32{pg.W, pg.H}
		s.lo, s.hi = [2]float32{-pg.Left, 0}, [2]float32{max(0, pg.Width-pg.W), max(0, pg.Height-pg.H)}
		if b := pg.body(); b != nil && b.Style != nil {
			w := *st
			w.WritingMode, w.Direction = seenStyle(b).WritingMode, seenStyle(b).Direction
			st = &w
		}
	} else {
		if c = pg.BoxOf(n); c == nil || c.Kind == Inline || c.Replaced != nil {
			return nil
		}
		st = seenStyle(c)
		s.port[0], s.port[1] = Client(c)
		var m [2]float32
		m[0], m[1] = Reach(c)
		for i := range m {
			if !ScrollsOn(c, i == 0) {
				m[i] = 0
			}
			s.lo[i], s.hi[i] = min(0, m[i]), max(0, m[i])
		}
		x, y, w, h := paddingBox(c)
		r := view.pt.where(c, false, c.Y).rect(x, y, w, h)
		origin = [2]float32{r[0], r[1]}
		for i := range scale {
			if r[2+i] > 0 && s.port[i] > 0 {
				scale[i] = r[2+i] / s.port[i]
			}
		}
	}
	flat := turn(st.WritingMode) == 0
	if flat {
		s.block = 1
	}
	switch t.Axis {
	case "x":
		s.on[0] = true
	case "y":
		s.on[1] = true
	case "inline":
		s.on = [2]bool{flat, !flat}
	case "block":
		s.on = [2]bool{!flat, flat}
	default:
		s.on = [2]bool{true, true}
	}
	pad := func(i int, of float32) float32 {
		l := st.ScrollPadding[i]
		if l.Kind == style.Auto {
			return 0
		}
		return max(0, l.Resolve(of))
	}
	top, right, bottom, left := pad(0, s.port[1]), pad(1, s.port[0]), pad(2, s.port[1]), pad(3, s.port[0])
	s.port = [2]float32{max(0, s.port[0]-left-right), max(0, s.port[1]-top-bottom)}
	seen := map[SnapTarget]bool{}
	add := func(b *Box) {
		if b.Node == nil || b.Anonymous || b.Style == nil || seen[SnapTarget{b.Node, b.Pseudo}] {
			return
		}
		bs := seenStyle(b)
		to := bs.SnapAlign
		if only != nil {
			for i := range to {
				to[i] = cmp.Or(to[i], "start")
			}
		}
		if to == [2]string{} {
			return
		}
		if in, ok := pg.scroller(b); !ok || in != c {
			return
		}
		of := SnapTarget{b.Node, b.Pseudo}
		seen[of] = true
		r, ok := [4]float32{}, b.Kind != Inline
		if b.Pseudo == "" {
			r, ok = view.Rect(b.Node)
		} else if ok {
			r = view.pt.where(b, false, b.Y).rect(b.X, b.Y, b.W, b.H)
		}
		if !ok {
			return
		}
		m := bs.ScrollMargin
		a := SnapArea{of: of, stop: bs.SnapStop,
			at:   [2]float32{tidy((r[0]-origin[0])/scale[0] - m[3] - left), tidy((r[1]-origin[1])/scale[1] - m[0] - top)},
			size: [2]float32{tidy(r[2]/scale[0] + m[1] + m[3]), tidy(r[3]/scale[1] + m[0] + m[2])},
		}
		by := st
		if a.size[0] > s.port[0] || a.size[1] > s.port[1] {
			by = bs // (one that's larger than the port goes by its own writing mode)
		}
		a.align[0], a.align[1] = Aim{Block: to[0], Inline: to[1]}.physical(by)
		if s.pair && (a.align[0] == "" || a.align[1] == "") {
			return
		}
		s.areas = append(s.areas, a)
	}
	if only != nil {
		add(only)
		return s
	}
	columns := func(b *Box) { // (those of what's in b, but not itself)
		if b.Node == nil || b.Anonymous || b.Pseudo != "" || !style.CarouselSaid.Load() {
			return
		}
		e := style.Of(b.Node)
		if e == nil || e.Extras == nil || e.Extras.Column == nil || e.Extras.Column.SnapAlign == [2]string{} {
			return
		}
		cs := e.Extras.Column
		for k := range columnsOf(b) {
			r, _ := view.column(b.Node, k+1)
			a := SnapArea{of: SnapTarget{b.Node, "column(" + strconv.Itoa(k+1) + ")"}, stop: cs.SnapStop,
				at:   [2]float32{tidy((r[0]-origin[0])/scale[0] - left), tidy((r[1]-origin[1])/scale[1] - top)},
				size: [2]float32{tidy(r[2] / scale[0]), tidy(r[3] / scale[1])}}
			a.align[0], a.align[1] = Aim{Block: cs.SnapAlign[0], Inline: cs.SnapAlign[1]}.physical(st)
			if !s.pair || a.align[0] != "" && a.align[1] != "" {
				s.areas = append(s.areas, a)
			}
		}
	}
	been := map[*Box]bool{} // (an atomic inline's in its line, and its parent's children)
	var walk func(b *Box)
	walk = func(b *Box) {
		if been[b] {
			return
		}
		been[b] = true
		add(b)
		if _, _, scrolls := Clips(b); !scrolls {
			if in, ok := pg.scroller(b); ok && in == c {
				columns(b)
			}
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if f := &ln.Frags[i]; f.Kind == FragAtomic {
					walk(f.Box)
				}
			}
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
	if c == nil {
		walk(pg.Root)
	} else {
		columns(c)
		for _, ln := range c.Lines {
			for i := range ln.Frags {
				if f := &ln.Frags[i]; f.Kind == FragAtomic {
					walk(f.Box)
				}
			}
		}
		for _, k := range c.Children {
			walk(k)
		}
	}
	return s
}

// tidy is v without what its sums have added to it.
func tidy(v float32) float32 { return float32(math.Round(float64(v)*64) / 64) }

func (s *Snap) within(i int, v float32) float32 { return max(s.lo[i], min(v, s.hi[i])) }

// rests is where area a has the container rest on axis i.
func (s *Snap) rests(a *SnapArea, i int) float32 {
	return s.within(i, align(a.at[i], a.size[i], 0, s.port[i], a.align[i], 0))
}

// covers says whether a covers the port on axis i, scrolled to at.
func (s *Snap) covers(a *SnapArea, i int, at float32) bool {
	return a.size[i] > s.port[i] && at >= a.at[i]-0.5 && at <= a.at[i]+a.size[i]-s.port[i]+0.5
}

// shows says whether any of a can be seen on axis i, scrolled to at, or
// (touches) it's at the port's edge.
func (s *Snap) shows(a *SnapArea, i int, at float32, touches bool) bool {
	by := float32(-0.01)
	if touches || a.size[i] <= 0 {
		by = 0.5
	}
	return at > a.at[i]-s.port[i]-by && at < a.at[i]+a.size[i]+by
}

// each gives f the areas that snap on axis i, and can be seen with the
// other at cross.
func (s *Snap) each(i int, cross float32, f func(a *SnapArea)) {
	for k := range s.areas {
		if a := &s.areas[k]; a.align[i] != "" && s.shows(a, 1-i, cross, true) {
			f(a)
		}
	}
}

// roams is where in area a, larger than the port on axis i, that may rest
// nearest to to: anywhere, but for where others in it are, if there's more
// than a port between them.
func (s *Snap) roams(a *SnapArea, i int, to, cross float32) (float32, bool) {
	if a.size[i] <= s.port[i] {
		return 0, false
	}
	lo, hi := a.at[i], a.at[i]+a.size[i]-s.port[i]
	at, first, last := max(lo, min(to, hi)), lo, hi
	before, after := float32(math.Inf(-1)), float32(math.Inf(1))
	s.each(i, cross, func(o *SnapArea) {
		switch {
		case o == a || s.covers(o, i, at):
		case o.at[i] <= at:
			before, first = max(before, o.at[i]), max(first, o.at[i]+o.size[i])
		default:
			after, last = min(after, o.at[i]), min(last, o.at[i]-s.port[i])
		}
	})
	if at = max(first, min(at, last)); at < lo || at > hi || after-before <= s.port[i] {
		return 0, false
	}
	return s.within(i, at), true
}

// snappedTo says whether a is one the container's snapped to on axis i, scrolled
// to at.
func (s *Snap) snappedTo(a *SnapArea, i int, at [2]float32) bool {
	if abs(s.rests(a, i)-at[i]) < 1 {
		return true
	}
	r, ok := s.roams(a, i, at[i], at[1-i])
	if !ok || abs(r-at[i]) >= 1 {
		return false
	}
	s.each(i, at[1-i], func(o *SnapArea) { // (the smallest of those round it)
		ok = ok && !(o.size[i] < a.size[i] && o.at[i] >= a.at[i] && o.at[i]+o.size[i] <= a.at[i]+a.size[i] && s.covers(o, i, at[i]))
	})
	return ok
}

// spot is somewhere to rest on an axis, and the area it's for.
type spot struct {
	at float32
	a  *SnapArea
}

// find is where to rest on axis i, sent from from to to with the other
// axis at cross: at the snap position nearest to that's seen there; if by
// (it's sent some way, not to a place), one past from, and no further
// than one that must stop it. with, if any, is to be seen too.
func (s *Snap) find(i int, from, to, cross float32, by bool, with *SnapArea) (best spot, ok bool) {
	way := float32(0)
	if by {
		way = to - from
	}
	near := float32(math.Inf(1))
	try := func(at float32, a *SnapArea) {
		if with != nil && !s.shows(with, i, at, false) {
			return
		}
		if way != 0 && (at-from)*way <= 0 {
			return
		}
		if d := abs(at - to); d < near || d == near && at < best.at {
			near, best, ok = d, spot{at, a}, true
		}
	}
	each := func(f func(a *SnapArea)) { s.each(i, cross, f) }
	look := func() {
		each(func(a *SnapArea) {
			try(s.rests(a, i), a)
			if at, may := s.roams(a, i, to, cross); may {
				try(at, a)
			}
		})
	}
	look()
	if !ok && way != 0 {
		way = 0
		look()
		way = to - from
	}
	if ok && !s.mandatory && abs(best.at-to) > s.port[i]/3 {
		best, ok = spot{}, false
	}
	if way != 0 {
		each(func(a *SnapArea) {
			at := s.rests(a, i)
			if a.stop && (at-from)*way > 0 && (to-at)*way >= 0 && (!ok || (best.at-at)*way > 0) {
				best, ok = spot{at, a}, true
			}
		})
	}
	return best, ok
}

// To is where the container rests, sent from from to to on the axes on
// (by: it's sent some way, as a wheel or a key does, not to a place), and
// whether that's a snap position on any.
func (s *Snap) To(from, to [2]float32, by bool, on [2]bool) ([2]float32, bool) {
	for i := range to {
		to[i] = s.within(i, to[i])
	}
	if s.pair {
		if !on[0] && !on[1] || by && from == to {
			return to, false
		}
		return s.toPair(from, to, by)
	}
	var at [2]spot
	var ok [2]bool
	for i := range to {
		if s.on[i] && on[i] && !(by && from[i] == to[i]) {
			at[i], ok[i] = s.find(i, from[i], to[i], to[1-i], by, nil)
		}
	}
	at, ok = s.settle(at, ok, from, to, by, -1)
	for i := range to {
		if ok[i] {
			to[i] = at[i].at
		}
	}
	return to, ok[0] || ok[1]
}

// settle sees that what's found on each axis is seen with the other where
// it's found: if not, the one that moves less is kept (or keep), and the
// other found again.
func (s *Snap) settle(at [2]spot, ok [2]bool, from, to [2]float32, by bool, keep int) ([2]spot, [2]bool) {
	if !ok[0] || !ok[1] {
		return at, ok
	}
	// (any that rest there will do)
	var there [2]bool
	for i := range at {
		o := 1 - i
		there[i] = s.shows(at[i].a, o, at[o].at, false)
		s.each(i, to[o], func(a *SnapArea) {
			there[i] = there[i] || abs(s.rests(a, i)-at[i].at) < 0.01 && s.shows(a, o, at[o].at, false)
		})
	}
	if there[0] && there[1] {
		return at, ok
	}
	if keep < 0 {
		keep = 1
		if abs(at[0].at-to[0]) < abs(at[1].at-to[1]) {
			keep = 0
		}
	}
	o := 1 - keep
	at[o], ok[o] = s.find(o, from[o], to[o], at[keep].at, by, at[keep].a)
	return at, ok
}

// toPair is To for one that snaps on both axes at once.
func (s *Snap) toPair(from, to [2]float32, by bool) ([2]float32, bool) {
	best, ok := to, false
	like, near := math.Inf(-1), math.Inf(1)
	look := func(by bool) {
		for k := range s.areas {
			a, at := &s.areas[k], [2]float32{}
			for i := range at {
				if at[i] = s.rests(a, i); s.covers(a, i, to[i]) {
					at[i] = to[i]
				}
				if !s.mandatory && abs(at[i]-to[i]) > s.port[i]/3 {
					at[i] = float32(math.NaN())
				}
			}
			if at != at {
				continue
			}
			d, l := math.Hypot(float64(at[0]-to[0]), float64(at[1]-to[1])), 0.0
			if by { // (what's most the way it's sent)
				g, w := sub2(at, from), sub2(to, from)
				if l = float64(g[0]*w[0] + g[1]*w[1]); l <= 0 {
					continue
				}
				l /= math.Hypot(float64(g[0]), float64(g[1])) * math.Hypot(float64(w[0]), float64(w[1]))
			}
			if !ok || l > like+1e-6 || l > like-1e-6 && d < near {
				best, ok, like, near = at, true, l, d
			}
		}
	}
	look(by)
	if !ok && by {
		look(false)
	}
	return best, ok
}

func sub2(a, b [2]float32) [2]float32 { return [2]float32{a[0] - b[0], a[1] - b[1]} }

// Aligned are the elements whose areas the container's snapped to,
// scrolled to at: on each axis, in the tree's order.
func (s *Snap) Aligned(at [2]float32) (out [2][]SnapTarget) {
	for k := range s.areas {
		a := &s.areas[k]
		var is [2]bool
		for i := range is {
			is[i] = s.on[i] && a.align[i] != "" && s.shows(a, 1-i, at[1-i], true) && s.snappedTo(a, i, at)
		}
		if s.pair && (!is[0] || !is[1]) {
			continue
		}
		for i := range is {
			if is[i] {
				out[i] = append(out[i], a.of)
			}
		}
	}
	return out
}

// Pick chooses which of what a container's aligned to it follows, across
// and down: what has the focus or is :target (first, in that order), then
// one in another, one on both axes, and the tree's first.
func Pick(al [2][]SnapTarget, first ...*dom.Node) (out [2]SnapTarget) {
	for i, ns := range al {
		out[i] = pickOf(ns, al[1-i], first)
	}
	return out
}

// hosts says whether n is or has in it, as the page is shown, f.
func (t SnapTarget) hosts(f *dom.Node) bool {
	if t.pseudo != "" {
		return false
	}
	for ; f != nil; f = dom.FlatParent(f) {
		if f == t.El {
			return true
		}
	}
	return false
}

func pickOf(ts, other []SnapTarget, first []*dom.Node) SnapTarget {
	in := func(o, t SnapTarget) bool { return o != t && t.hosts(o.El) } // (a pseudo-element's in its own)
	for _, f := range first {
		var best SnapTarget
		for _, t := range ts {
			if f != nil && t.hosts(f) && (best.El == nil || best.hosts(t.El)) {
				best = t
			}
		}
		if best.El != nil {
			return best
		}
	}
	var inner []SnapTarget
	for _, t := range ts {
		if !slices.ContainsFunc(ts, func(o SnapTarget) bool { return in(o, t) }) {
			inner = append(inner, t)
		}
	}
	for _, t := range inner {
		if slices.Contains(other, t) {
			return t
		}
	}
	if len(inner) > 0 {
		return inner[0]
	}
	return SnapTarget{}
}

// Follow is where the container goes, scrolled to at and laid out again,
// was what it was aligned to: with what it follows of that (as Pick has
// it), or to the nearest snap position. kept: it's all followed.
func (s *Snap) Follow(at [2]float32, was [2][]SnapTarget, first ...*dom.Node) (to [2]float32, kept bool) {
	for i := range at {
		at[i] = s.within(i, at[i])
	}
	for i := range was {
		was[i] = slices.DeleteFunc(was[i], func(n SnapTarget) bool { return s.areaOf(n, i) == nil })
	}
	to = at
	if s.pair {
		if n := Pick(was, first...)[0]; n.El != nil {
			a := s.areaOf(n, 0)
			for i := range to {
				if !s.covers(a, i, at[i]) {
					to[i] = s.rests(a, i)
				}
			}
			return to, true
		}
		to, _ = s.toPair(at, at, false)
		return to, false
	}
	n := Pick(was, first...)
	kept = true
	var sp [2]spot
	var ok [2]bool
	for i := range to {
		if !s.on[i] {
			continue
		}
		if n[i].El == nil {
			sp[i], ok[i] = s.find(i, at[i], at[i], at[1-i], false, nil)
			kept = kept && !ok[i]
			continue
		}
		a := s.areaOf(n[i], i)
		sp[i], ok[i] = spot{s.rests(a, i), a}, true
		if s.covers(a, i, at[i]) { // (that may still do, or others be in the way now)
			sp[i], ok[i] = s.find(i, at[i], at[i], at[1-i], false, nil)
		}
	}
	keep := -1
	if n[0].El != nil && n[1].El != nil { // (the one that counts for more, or what's along the block axis)
		keep = s.block
		for _, f := range first {
			if a, b := n[0].hosts(f), n[1].hosts(f); a != b {
				if keep = 1; a {
					keep = 0
				}
				break
			}
		}
	}
	sp, ok = s.settle(sp, ok, at, at, false, keep)
	for i := range to {
		if ok[i] {
			to[i] = sp[i].at
		}
	}
	return to, kept
}

func (s *Snap) areaOf(n SnapTarget, i int) *SnapArea {
	for k := range s.areas {
		if a := &s.areas[k]; a.of == n && a.align[i] != "" && s.on[i] {
			return a
		}
	}
	return nil
}

// SnapType is how the scroll container of element n's box (nil: the
// viewport) snaps: its scroll-snap-type, or none.
func (pg *Page) SnapType(n *dom.Node) style.SnapType {
	if n == nil {
		if s := pg.rootStyle(); s != nil {
			return s.SnapType
		}
		return style.SnapType{}
	}
	if b := pg.BoxOf(n); b != nil {
		return seenStyle(b).SnapType
	}
	return style.SnapType{}
}
