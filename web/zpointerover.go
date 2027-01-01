package web

import (
	"slices"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// pointed is what the pointer's events (or the mouse's) last said they
// were over. What's taken out of the page leaves it to what it was in,
// which hears that it's over it again when the pointer next does
// something, and nothing of what was there leaving (gone).
type pointed struct {
	n    *dom.Node
	gone bool
}

// pointChain is n and all it's in, as shown, up to the document.
func pointChain(n *dom.Node) []*dom.Node {
	var l []*dom.Node
	for x := n; x != nil; x = dom.FlatParent(x) {
		if x.Type == dom.ElementNode || x.Type == dom.DocumentNode {
			l = append(l, x)
		}
	}
	return l
}

// hovered tells the page that the pointer's over n (nil: it's left),
// where it wasn't: out, leave, over and enter, all of the pointer's events
// and then the mouse's (or only those of one: pointerOnly, mouseOnly).
func (z *Zero) hovered(n *dom.Node, only int) {
	e := z.scriptsOn()
	if e == nil {
		return
	}
	was := e.over[1].n
	for i, pass := range []int{pointerOnly, mouseOnly} {
		if only != 0 && only != pass {
			continue
		}
		p := &e.over[i]
		old := *p
		if *p = (pointed{n: n}); old.n == n && !old.gone {
			continue
		}
		tell := func(at, related *dom.Node, typ string) {
			z.related, z.mousePass = related, pass
			z.mouse(at, typ, z.px, z.py, z.edgeButton(), z.edgeMods)
			z.related, z.mousePass = nil, 0
		}
		var leave, enter []*dom.Node
		if e.wantsMouse("mouseenter") || e.wantsMouse("mouseleave") {
			from, to := pointChain(old.n), pointChain(n)
			if n != nil && !n.Connected() {
				to = nil
			}
			in, had := map[*dom.Node]bool{}, map[*dom.Node]bool{}
			for _, x := range to {
				in[x] = true
			}
			for _, x := range from {
				if had[x] = true; !in[x] {
					leave = append(leave, x)
				}
			}
			for _, x := range slices.Backward(to) {
				if !had[x] {
					enter = append(enter, x)
				}
			}
		}
		if old.n != nil && old.n.Connected() {
			if !old.gone {
				tell(old.n, n, "mouseout")
			}
			for _, x := range leave {
				tell(x, n, "mouseleave")
			}
		}
		if n != nil && n.Connected() {
			tell(n, old.n, "mouseover")
			for _, x := range enter {
				tell(x, old.n, "mouseenter")
			}
		}
		if z.scriptsOn() != e {
			return
		}
	}
	if only != pointerOnly && was != n {
		e.interested("hover", was, n)
	}
}

// repoint has the pointer, still since it last moved, be over what's under
// it now: the page has been scrolled or laid out anew. The page hears of
// what it's left and come over, but of no move.
func (z *Zero) repoint() {
	top := z.top()
	if !z.inside || z.bar != nil || z.page == nil || z.cur == nil || z.carry != nil || top.carry != nil || z.frameHeld != nil ||
		top.lock.el != nil || z.grip != nil || z.pointerTied() || z.capturing() != nil || z.gesture != nil && z.gesture.moved ||
		top.still || z.inYield() || z.pick.sel != nil {
		return
	}
	if h := z.host; h != nil && (h.parent == nil || h.parent.frameOver == nil || h.parent.frameOver.child != z) {
		return
	}
	if f := z.frameAt(z.px, z.py); f == z.frameOver {
		if f != nil {
			return
		}
		n, b := z.hitAt(z.px, z.py)
		gone := false
		if e := z.scriptsOn(); e != nil {
			gone = e.over[0].gone || e.over[1].gone
		}
		if element(n) == z.hoverHit && layout.PartAt(b) == z.hoverPart && !gone {
			return
		}
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	top.still = true
	z.doPointer(zp.WebPointer{Action: zp.WebMove, X: z.px * k, Y: z.py * k, Mods: z.edgeMods, Time: time.Now()})
	top.still = false
}

// edgeButton is the button the events of hovered are said to be of: that
// pressed or let go, if it's that that has them sent.
func (z *Zero) edgeButton() zp.MouseButton {
	if z.edging {
		return z.edgeBy
	}
	return 0
}

// overRemoved has what's pointed at, or pressed, be what n was taken out
// of, if it was in n.
func (e *scriptEnv) overRemoved(n, from *dom.Node) {
	z := e.z
	if e.over == [2]pointed{} && e.aimed == nil && z.hoverHit == nil && z.activeHit == nil {
		return
	}
	in := func(x *dom.Node) bool {
		for ; x != nil; x = dom.FlatParent(x) {
			if x == n {
				return true
			}
		}
		return false
	}
	to := from
	if to.IsShadowRoot() {
		to = to.Host()
	}
	for i := range e.over {
		if p := &e.over[i]; in(p.n) {
			*p = pointed{n: to, gone: true}
		}
	}
	if in(e.aimed) {
		e.aimed = to
	}
	if z.cur == nil || e.d != z.cur || to.Type != dom.ElementNode {
		return
	}
	if in(z.hoverFor) {
		z.hoverGone = to // (the move that's under way is there, unless it's put back)
	}
	if in(z.hoverHit) {
		z.setChain(z.hoverHit, to, dom.Hover)
		z.hoverHit, z.hoverEl = to, to
	}
	if in(z.activeHit) { // (still pressed, but there'll be no click)
		z.setChain(z.activeHit, to, dom.Active)
		z.activeHit, z.activeEl = to, nil
	}
}
