package web

import (
	"golang.org/x/net/html/atom"
	"maps"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll snapping: a container (or the viewport) whose scroll-snap-type
// says so comes to rest at a snap position, after a wheel's done
// (snapIdle without another turn) and at once after a key or a script
// scrolls it.

const snapIdle = 150 * time.Millisecond

// snapGesture is a wheel's scrolling of one container (n nil: the
// viewport), from where it started.
type snapGesture struct {
	n    *dom.Node
	from [2]float32
}

// scrollPageTo scrolls the viewport to y, snapped if it snaps
// (directional: to the next snap position the way it went, as a key
// goes).
func (z *Zero) scrollPageTo(y float32, directional bool) bool {
	if !z.smoothing {
		z.stopGlide(nil)
	}
	if z.page != nil {
		most := max(0, z.page.Height-z.laid.h)
		if s, ok := z.page.SnapViewport(z.scrollY, max(0, min(y, most)), most, directional); ok {
			y = s
		}
	}
	if z.smoothing {
		return z.glideTo(nil, [2]float32{z.bound(nil)[0], y}, smoothTime)
	}
	if !z.scrollTo(y) {
		return false
	}
	z.scrollEnded(nil)
	return true
}

// scrollEnd is further than the page can be scrolled.
func (z *Zero) scrollEnd() float32 {
	if z.page == nil {
		return 0
	}
	return z.page.Height
}

// keyScroll scrolls the viewport by (dx, dy), as a key does: on from
// where it's going.
func (z *Zero) keyScroll(dx, dy float32) {
	if z.page == nil {
		return
	}
	if dx, dy = z.unpinned(dx, dy); dx == 0 && dy == 0 {
		return
	}
	to := z.bound(nil)
	from := to[1]
	to = z.inReach(nil, [2]float32{to[0] + dx, to[1] + dy}, false)
	if dy != 0 {
		if s, ok := z.page.SnapViewport(from, to[1], max(0, z.page.Height-z.laid.h), true); ok {
			to[1] = s
		}
	}
	z.glideTo(nil, to, glideTime)
}

// scrollElTo scrolls element n's box to (x, y), as a script does,
// snapped if it snaps.
func (z *Zero) scrollElTo(n *dom.Node, x, y float32, directional bool) {
	if z.scrolls == nil {
		return
	}
	if !z.smoothing {
		z.stopGlide(n)
	}
	from := z.scrolls[n]
	z.scriptLayout()
	if z.page != nil {
		if b := z.page.BoxOf(n); b != nil && b.Kind != layout.Inline && b.Replaced == nil {
			// As far as it goes (a script scrolls overflow: hidden too).
			mx, my := layout.Reach(b)
			if !layout.ScrollsOn(b, true) {
				mx = 0 // (what's visible or clip isn't scrolled)
			}
			if !layout.ScrollsOn(b, false) {
				my = 0
			}
			x, y = layout.Within(x, mx), layout.Within(y, my)
		}
	}
	z.scrolls[n] = [2]float32{x, y}
	if z.page != nil && z.page.SnapType(n).Axis != "" {
		z.page.SnapScroll(n, from, directional)
	}
	if to := z.scrolls[n]; z.smoothing {
		z.scrolls[n] = from
		z.glideTo(n, to, smoothTime)
		return
	} else if to != from {
		z.scrolledIn(n)
		z.scrollEnded(n)
	}
	z.restyled()
}

// intoView scrolls element n into view (block and inline: start, end,
// center or nearest), its scroll containers and the viewport.
func (z *Zero) intoView(n *dom.Node, aim layout.Aim) {
	z.scriptLayout()
	if z.page == nil || skippedIn(dom.FlatParent(n)) {
		return
	}
	if n.Is(atom.Area) && n.AreaImage() != nil {
		n = n.AreaImage()
	}
	if z.page.BoxOf(n) == nil && n.Namespace == "svg" && z.js != nil {
		// (a part of an <svg>: where it's drawn in that)
		if r, ok := z.js.svgRect(n); ok {
			root := n
			for p := n.Parent; p != nil && p.Namespace == "svg"; p = p.Parent {
				root = p
			}
			b := z.page.BoxOf(root)
			o, shown := z.js.viewRect(root)
			if b == nil || !shown {
				return
			}
			x, y, _, _ := b.ContentBox()
			r[0], r[1] = r[0]-o[0]-(x-b.X), r[1]-o[1]-(y-b.Y)
			z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) {
				return z.page.InnerIntoView(root, r, aim, at)
			})
		}
		return
	}
	z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) {
		return z.page.IntoView(n, aim, at)
	})
}

// toShow scrolls the page, and what's in it, to where show (layout's
// IntoView, given where the viewport is) says; then what the page is in,
// if that's its own site's.
func (z *Zero) toShow(aim layout.Aim, show func(at [2]float32) ([2]float32, [4]float32, bool)) bool {
	was := maps.Clone(z.scrolls)
	to, area, ok := show([2]float32{z.scrollX, z.scrollY})
	if !ok {
		return false
	}
	to[0] = max(-z.page.Left, min(to[0], z.maxX()))
	if !aim.Nearest {
		defer z.frameToShow(to, area, aim)
	}
	for c, to := range z.scrolls {
		if from := was[c]; from != to {
			if z.smoothing {
				z.scrolls[c] = from
				z.glideTo(c, to, smoothTime)
				continue
			}
			z.stopGlide(c)
			z.scrolledIn(c)
			z.scrollEnded(c)
		}
	}
	if z.smoothing {
		z.glideTo(nil, to, smoothTime)
	} else {
		z.stopGlide(nil)
		x := z.scrollToX(to[0])
		if z.scrollTo(to[1]) || x {
			z.scrollEnded(nil)
		}
	}
	z.restyled()
	return true
}

// frameToShow goes on with scrolling area into view, the page scrolled to
// at, in the page z is a frame of.
func (z *Zero) frameToShow(at [2]float32, area [4]float32, aim layout.Aim) {
	p := z.parentEngine()
	if p == nil || p.docOrigin() != z.docOrigin() || z.docOrigin() == "null" {
		return
	}
	el := z.host.el
	area[0], area[1] = area[0]-at[0], area[1]-at[1]
	p.scriptLayout()
	if p.page == nil {
		return
	}
	p.scrolling(nil, "", func() {
		p.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) {
			return p.page.InnerIntoView(el, area, aim, at)
		})
	})
}

// scrolling runs f, a script's scrolling of container n (nil: the
// viewport), which takes its time if behavior says so, or (auto) its
// scroll-behavior does.
func (z *Zero) scrolling(n *dom.Node, behavior string, f func()) {
	if behavior == "" || behavior == "auto" {
		behavior = ""
		z.scriptLayout() // (as it's styled now)
		if n == nil && z.cur != nil {
			n = z.cur.dom.DocumentElement()
		}
		if c := style.Of(n); c != nil {
			behavior = c.ScrollBehavior
		}
	}
	was := z.smoothing
	z.smoothing = behavior == "smooth" && z.eases()
	f()
	z.smoothing = was
}

// wheeled notes a wheel's scrolling container n (nil: the viewport) from
// from, to snap it when the wheel stops.
func (z *Zero) wheeled(n *dom.Node, from [2]float32) {
	if z.page == nil || z.page.SnapType(n).Axis == "" {
		return
	}
	if g := z.snapping; g == nil || g.n != n {
		z.snapping = &snapGesture{n: n, from: from}
	}
	z.snapGen++
	gen := z.snapGen
	z.waits.after(snapIdle, func() {
		if z.th != nil {
			z.post(func() { z.endSnap(gen) })
			return
		}
		// (the UI thread snaps it when it paints)
		z.snapDue.Store(int64(gen))
		z.mu.Lock()
		wake := z.wake
		z.mu.Unlock()
		if wake != nil {
			wake()
		}
	})
}

// endSnap snaps what the wheel scrolled, if it's stopped (no turn since
// gen).
func (z *Zero) endSnap(gen int) {
	g := z.snapping
	if gen != z.snapGen || g == nil || z.page == nil {
		return
	}
	if z.glideOf(g.n) != nil {
		z.wheeled(g.n, g.from) // (still on its way)
		return
	}
	z.snapping = nil
	if g.n == nil {
		most := max(0, z.page.Height-z.laid.h)
		if y, ok := z.page.SnapViewport(g.from[1], z.scrollY, most, true); ok {
			z.glideTo(nil, [2]float32{z.scrollX, y}, glideTime)
		}
		return
	}
	was := z.offsetOf(g.n)
	if z.page.SnapScroll(g.n, g.from, true) {
		to := z.offsetOf(g.n)
		z.page.ScrollPut(g.n, was, false)
		z.glideTo(g.n, to, glideTime)
	}
}

// intoViewMode is a ScrollLogicalPosition, or def if v isn't one.
func intoViewMode(v, def string) string {
	switch v {
	case "start", "center", "end", "nearest":
		return v
	}
	return def
}

// zoomOf is element n's effective zoom (1 if it has no style): its
// geometry's lengths for scripts are in its own CSS px, divided by it.
func zoomOf(n *dom.Node) float32 {
	if c := style.Of(n); c != nil {
		return c.EffectiveZoom()
	}
	return 1
}
