package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll states: what @container scroll-state() asks. Once a frame, with
// the page laid out, each container that has them (container-type:
// scroll-state) is looked at; what's in those with another state than
// before is styled and laid out again, once.

// scrollStates brings d's containers' scroll states up to date.
func (z *Zero) scrollStates(d *zeroDoc, v laidFor) {
	if z.page == nil || z.cur != d || d.styler == nil || !d.styler.AsksScrollState() {
		return
	}
	if d.styler.ScrollStates(z.scrollStatesNow()) {
		z.layoutDoc(d, v)
	}
}

func (z *Zero) scrollStatesNow() map[*dom.Node]style.ScrollState {
	out := map[*dom.Node]style.ScrollState{}
	root, body := z.cur.dom.DocumentElement(), z.cur.dom.Body()
	view := z.page.View(z.page, z.scrollX, z.scrollY, z.laid.h)
	for _, n := range z.page.StateContainers() {
		var s style.ScrollState
		if dx, dy := view.Stuck(n); dx != 0 || dy != 0 {
			s.Stuck = towards(dx, -1, style.Left, style.Right) | towards(dy, -1, style.Top, style.Bottom)
		}
		at, r := z.page.ScrollAt(n), [2]float32{}
		if n == root {
			at = [2]float32{z.scrollX, z.scrollY}
			px, py := z.pinned()
			if !px {
				r[0] = z.maxX()
			}
			if !py {
				r[1] = max(0, z.page.Height-z.laid.h)
			}
			if left := z.page.Left; left > 0 && !px {
				at[0], r[0] = at[0]+left, r[0]+left
			}
			s.Scrolled = z.scrolledWay[nil]
		} else if n != body || !z.page.ScrollsView() {
			r = z.page.ScrollableBy(n)
			s.Scrolled = z.scrolledWay[n]
		}
		s.Scrollable = room(at[0], r[0], style.Left, style.Right) | room(at[1], r[1], style.Top, style.Bottom)
		if s.Scrollable == 0 {
			s.Scrolled = 0
		}
		out[n] = s
	}
	was := z.snappedTo
	z.snappedTo = nil
	for _, c := range z.page.Snappers() {
		at := z.offsetOf(c)
		to := z.page.SnapTargets(c, at, was[c], z.focusEl, z.target.el)
		if z.snappedTo == nil {
			z.snappedTo = map[*dom.Node][2]*dom.Node{}
		}
		z.snappedTo[c] = to
		for i, axis := range [2]uint8{style.AxisY, style.AxisX} {
			if n := to[i]; n != nil {
				if s, ok := out[n]; ok {
					s.Snapped |= axis
					out[n] = s
				}
			}
		}
	}
	return out
}

// towards is the edge d is towards (sign: -1, away from): near for less
// than 0.
func towards(d, sign float32, near, far uint8) uint8 {
	switch d *= sign; {
	case d < 0:
		return near
	case d > 0:
		return far
	}
	return 0
}

// room is which way there's more to scroll to, at at of most (below 0: it
// goes the other way).
func room(at, most float32, near, far uint8) (e uint8) {
	if most == 0 {
		return 0 // (wherever a script's put it)
	}
	lo, hi := min(0, most), max(0, most)
	if at-lo >= 0.5 {
		e |= near
	}
	if hi-at >= 0.5 {
		e |= far
	}
	return e
}

// wentBy notes that container n (nil: the viewport) was scrolled from a to
// b by so much, not to a place: by its reader, or scrollBy().
func (z *Zero) wentBy(n *dom.Node, a, b [2]float32) {
	x, y := towards(b[0]-a[0], 1, style.Left, style.Right), towards(b[1]-a[1], 1, style.Top, style.Bottom)
	if x == 0 && y == 0 {
		return
	}
	if z.cur != nil && n == z.cur.dom.DocumentElement() {
		n = nil
	}
	if z.scrolledWay == nil {
		z.scrolledWay = map[*dom.Node]uint8{}
	}
	w := z.scrolledWay[n]
	if x != 0 {
		w = w&^(style.Left|style.Right) | x
	}
	if y != 0 {
		w = w&^(style.Top|style.Bottom) | y
	}
	z.scrolledWay[n] = w
}
