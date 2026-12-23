package web

import (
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
	if z.page != nil {
		most := max(0, z.page.Height-z.laidH)
		if s, ok := z.page.SnapViewport(z.scrollY, max(0, min(y, most)), most, directional); ok {
			y = s
		}
	}
	return z.scrollTo(y)
}

// scrollElTo scrolls element n's box to (x, y), as a script does,
// snapped if it snaps.
func (z *Zero) scrollElTo(n *dom.Node, x, y float32, directional bool) {
	if z.scrolls == nil {
		return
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
	z.scrolls[n] = [2]float32{x, max(0, y)}
	if z.page != nil && z.page.SnapType(n).Axis != "" {
		z.page.SnapScroll(n, from, directional)
	}
	z.restyled()
}

// intoView scrolls element n into view (block and inline: start, end,
// center or nearest), its scroll containers and the viewport.
func (z *Zero) intoView(n *dom.Node, block, inline string) {
	z.scriptLayout()
	if z.page == nil {
		return
	}
	if y, ok := z.page.IntoView(n, block, inline, z.scrollY); ok {
		z.scrollTo(y)
		z.restyled()
	}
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
	time.AfterFunc(snapIdle, func() {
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
	z.snapping = nil
	if g.n == nil {
		most := max(0, z.page.Height-z.laidH)
		if y, ok := z.page.SnapViewport(g.from[1], z.scrollY, most, true); ok {
			z.scrollTo(y)
		}
		return
	}
	if z.page.SnapScroll(g.n, g.from, true) {
		z.restyled()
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
