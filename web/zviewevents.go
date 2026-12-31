package web

import (
	"maps"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Events of what shows: contentvisibilityautostatechange, as
// content-visibility: auto elements come near the viewport and leave it,
// and scrollsnapchanging and scrollsnapchange, as what a scroll container
// has snapped to changes. They're kept up with only while something
// listens (what was there before is then as it was: no event for it).

const (
	cvAutoEvent     = "contentvisibilityautostatechange"
	snapChangeEvent = "scrollsnapchange"
	snapChanging    = "scrollsnapchanging"
	pageRevealEvent = "pagereveal"
	cvAutoMargin    = 1.5 // viewports past its edges that still count as near it, as Chrome has it
)

// viewState is what the page has been told of what shows.
type viewState struct {
	auto map[*dom.Node]bool // content-visibility: auto elements: skipped or not
	snap map[*dom.Node]*snapState
	// what they were last worked out for
	laid    int
	snapped int
	y       float32
	scrolls map[*dom.Node][2]float32
	moving  bool
}

// snapState is what a container is snapped to (nil key: the viewport),
// block and inline: as scrollsnapchange and scrollsnapchanging last said.
type snapState struct{ at, next [2]*dom.Node }

// viewWatch notes that something has begun to listen for typ: what shows
// already isn't news to it (but while the page loads, all of it is).
func (e *scriptEnv) viewWatch(typ string) {
	z := e.z
	if e.types[typ] != 1 || !e.revealed || z == nil || z.page == nil || z.cur != e.d {
		return
	}
	e.view.laid = -1
	switch typ {
	case cvAutoEvent:
		e.view.auto = e.cvStates()
	case snapChangeEvent, snapChanging:
		if e.types[snapChangeEvent]+e.types[snapChanging] == 1 {
			e.view.snap = map[*dom.Node]*snapState{}
			for n, at := range e.snapStates() {
				e.view.snap[n] = &snapState{at, at}
			}
		}
	}
}

// viewEvents has the page told of what's changed in what shows.
func (e *scriptEnv) viewEvents() {
	z, v := e.z, &e.view
	cv, snap := e.wants(cvAutoEvent), e.wants(snapChangeEvent) || e.wants(snapChanging)
	if !cv && !snap || z.page == nil || z.cur != e.d {
		return
	}
	moving := z.snapping != nil || len(z.glides) > 0
	if v.laid == e.laidTimes && v.snapped == z.resnaps && v.y == z.scrollY && v.moving == moving && maps.Equal(v.scrolls, z.scrolls) {
		return
	}
	v.laid, v.snapped, v.y, v.moving, v.scrolls = e.laidTimes, z.resnaps, z.scrollY, moving, maps.Clone(z.scrolls)
	if cv {
		now := e.cvStates()
		if e.wants(cvAutoEvent) {
			// (in the tree's order)
			for _, n := range z.page.AutoVisible() {
				skipped, ok := now[n]
				if was, had := v.auto[n]; !ok || had && was == skipped {
					continue
				}
				e.post(func() {
					if n.Connected() {
						e.fire(n, &jsEvent{typ: cvAutoEvent, kind: "ContentVisibilityAutoStateChangeEvent", bubbles: true, cancelable: true, trusted: true, init: map[string]any{"skipped": skipped}})
					}
				})
			}
		}
		v.auto = now
	}
	if snap {
		if v.snap == nil {
			v.snap = map[*dom.Node]*snapState{}
		}
		now := e.snapStates()
		for n, at := range now {
			s := v.snap[n]
			if s == nil {
				s = &snapState{}
				if s.next = at; at != [2]*dom.Node{} { // (newly there: it's snapped, not snapping)
					s.at = at
					e.fireSnap(n, snapChangeEvent, at)
				}
				v.snap[n] = s
				continue
			}
			if at != s.next {
				s.next = at
				e.fireSnap(n, snapChanging, at)
			}
			if at != s.at && !(moving && (z.glideOf(n) != nil || z.snapping != nil && z.snapping.n == n)) {
				s.at = at
				e.fireSnap(n, snapChangeEvent, at)
			}
		}
		for n, s := range v.snap {
			if _, ok := now[n]; !ok {
				delete(v.snap, n)
				if s.at != [2]*dom.Node{} && (n == nil || n.Connected()) { // (it doesn't snap any more)
					e.fireSnap(n, snapChangeEvent, [2]*dom.Node{})
				}
			}
		}
	}
}

func (e *scriptEnv) fireSnap(n *dom.Node, typ string, at [2]*dom.Node) {
	if !e.wants(typ) {
		return
	}
	el := func(t *dom.Node) any {
		if t == nil || !t.Connected() {
			return nil
		}
		return e.wrap(t)
	}
	e.post(func() {
		ev := &jsEvent{typ: typ, kind: "SnapEvent", trusted: true, init: map[string]any{"snapTargetBlock": el(at[0]), "snapTargetInline": el(at[1])}}
		if n == nil {
			ev.bubbles = true
			e.fire(e.d.dom.Root, ev)
		} else if n.Connected() {
			e.fire(n, ev)
		}
	})
}

// cvStates says of each content-visibility: auto element that shows
// whether it's too far from the viewport for what's in it to matter.
func (e *scriptEnv) cvStates() map[*dom.Node]bool {
	z := e.z
	out := map[*dom.Node]bool{}
	past := z.page.H * cvAutoMargin
	for _, n := range z.page.AutoVisible() {
		r, ok := z.page.RectOf(n)
		if !ok {
			continue
		}
		skipped := r[1]+r[3] < z.scrollY-past || r[1] > z.scrollY+z.page.H+past
		if skipped && z.focusEl != nil && n.Contains(z.focusEl) {
			skipped = false
		}
		out[n] = skipped
	}
	return out
}

// snapStates is what each container that snaps is snapped to, or (as it
// moves) would be.
func (e *scriptEnv) snapStates() map[*dom.Node][2]*dom.Node {
	z := e.z
	out := map[*dom.Node][2]*dom.Node{}
	for _, n := range z.page.Snappers() {
		var cur [2]*dom.Node
		if s := e.view.snap[n]; s != nil {
			cur = s.at
		}
		at := z.offsetOf(n)
		if n == nil {
			at = [2]float32{z.scrollX, z.scrollY}
		}
		out[n] = z.page.SnapTargets(n, at, cur, z.focusEl, z.target.el)
	}
	return out
}

// revealPage fires pagereveal, as the page is first to be shown.
func (e *scriptEnv) revealPage() {
	if e.revealed || e.ready == "loading" || e.d == nil || e.d != e.z.cur || e.worker != nil {
		return
	}
	e.revealed = true
	if e.wants(pageRevealEvent) {
		e.fire(windowKey{}, &jsEvent{typ: pageRevealEvent, kind: "PageRevealEvent", trusted: true})
	}
}
