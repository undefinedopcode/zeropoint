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

// both is every axis.
var both = [2]bool{true, true}

// scrollPageTo scrolls the viewport to to, across and down (on: the axes
// it's sent on), snapped if it snaps (by: to the next snap position the
// way it went).
func (z *Zero) scrollPageTo(to [2]float32, on [2]bool, by bool) bool {
	z.leftStart(nil)
	if !z.smoothing {
		z.stopGlide(nil)
	}
	at := z.offsetOf(nil)
	if z.smoothing {
		at = z.bound(nil)
	}
	for i := range to {
		if !on[i] {
			to[i] = at[i]
		}
	}
	if z.page != nil {
		if s := z.page.SnapOf(nil); s != nil {
			to, _ = s.To(at, to, by, on)
		}
	}
	if z.smoothing {
		return z.glideTo(nil, to, smoothTime)
	}
	x := on[0] && z.scrollToX(to[0])
	if !(on[1] && z.scrollTo(to[1])) && !x {
		return false
	}
	z.scrollEnded(nil)
	return true
}

// fromView is x, an offset across as pages see it, from the left.
func (z *Zero) fromView(x float32) float32 {
	if z.rightOrigin() {
		return x + z.maxX()
	}
	return x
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
	from := z.bound(nil)
	to := from
	to = z.inReach(nil, [2]float32{to[0] + dx, to[1] + dy}, false)
	if s := z.page.SnapOf(nil); s != nil {
		to, _ = s.To(from, to, true, [2]bool{dx != 0, dy != 0})
	}
	z.glideTo(nil, to, glideTime)
}

// scrollElTo scrolls element n's box to (x, y), as a script does,
// snapped if it snaps, on the axes on (by: sent so far, not to a place).
func (z *Zero) scrollElTo(n *dom.Node, x, y float32, on [2]bool, by bool) {
	if z.scrolls == nil {
		return
	}
	if f := z.fieldAt(n); f.typedIn() {
		z.scriptLayout()
		z.scrollField(f, [2]float32{x, y}, true)
		return
	}
	z.leftStart(n)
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
		} else {
			return // (it doesn't scroll)
		}
	}
	if z.page != nil {
		if s := z.page.SnapOf(n); s != nil {
			to, _ := s.To(from, [2]float32{x, y}, by, on)
			x, y = to[0], to[1]
		}
	}
	z.scrolls[n] = [2]float32{x, y}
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
	z.pinMarks(n)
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
	z.leftStart(nil)
	if !aim.Nearest && !aim.Here {
		defer z.frameToShow(to, area, aim)
	}
	for c, to := range z.scrolls {
		if from := was[c]; from != to {
			z.leftStart(c)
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
	snap := z.page.SnapOf(g.n)
	if snap == nil {
		return
	}
	at := z.offsetOf(g.n)
	if to, ok := snap.To(g.from, at, true, both); ok && to != at {
		z.glideTo(g.n, to, glideTime)
	}
}

// snapped is what a container snapped by as last laid out.
type snapped struct {
	by *layout.Snap
	// al is what it was aligned to, across and down.
	al [2][]layout.SnapTarget
}

// snapsWere is what each container that snaps is aligned to, before the
// page is laid out again and they're scrolled by that.
func (z *Zero) snapsWere(d *zeroDoc) map[*dom.Node]snapped {
	if z.snapsOf != d {
		z.snaps, z.snapsOf = nil, d
	}
	if len(z.snaps) == 0 {
		return nil
	}
	was := make(map[*dom.Node]snapped, len(z.snaps))
	for n, s := range z.snaps {
		was[n] = snapped{s, s.Aligned(z.scrolledTo2(n))}
	}
	return was
}

// scrolledTo2 is where container n is scrolled to, from the left.
func (z *Zero) scrolledTo2(n *dom.Node) [2]float32 {
	if n == nil {
		return [2]float32{z.scrollX, z.scrollY}
	}
	return z.scrolls[n]
}

// resnap snaps each container that does again, now the page is laid out
// afresh: to what it was snapped to, wherever that is now, or to what's
// nearest.
func (z *Zero) resnap(d *zeroDoc, was map[*dom.Node]snapped) {
	if !style.SnapSaid.Load() || z.page == nil {
		z.snaps = nil
		return
	}
	now := map[*dom.Node]*layout.Snap{}
	for _, n := range z.page.Snappers() {
		s, old := z.page.SnapOf(n), was[n]
		if s == nil {
			continue
		}
		if old.by.Same(s) {
			now[n] = s
			continue
		}
		if z.glideOf(n) != nil || z.snapping != nil && z.snapping.n == n || z.barHot.grip != 0 || z.gesture != nil && z.gesture.n == n {
			if old.by != nil {
				now[n] = old.by // (when it's come to rest)
			}
			continue
		}
		now[n] = s
		z.resnaps++
		at := z.offsetOf(n)
		to, kept := s.Follow(at, old.al, z.focusEl, z.target.el)
		if to == at {
			continue
		}
		el := n
		if el == nil {
			el = d.dom.DocumentElement()
		}
		if st := style.Of(el); !kept && old.by != nil && st != nil && st.ScrollBehavior == "smooth" && z.eases() {
			z.post(func() {
				if z.cur != d || !el.Connected() || z.glideOf(n) != nil {
					return
				}
				ease := z.smoothing
				z.smoothing = true
				z.glideTo(n, to, smoothTime)
				z.smoothing = ease
			})
			continue
		}
		if n == nil {
			x := z.scrollToX(to[0])
			if z.scrollTo(to[1]) || x {
				z.shifted(nil)
			}
			continue
		}
		z.scrolls[n] = to
		z.page.Scroll = z.scrolls
		z.scrolledIn(n)
		z.shifted(n)
	}
	if len(now) < len(z.snaps) {
		z.resnaps++
	}
	z.snaps = now
}

// leftStart notes that container n (nil: the viewport) has been scrolled, for
// good.
func (z *Zero) leftStart(n *dom.Node) {
	if !style.AimSaid.Load() || z.moved[n] {
		return
	}
	if z.moved == nil {
		z.moved = map[*dom.Node]bool{}
	}
	z.moved[n] = true
}

// startAt puts containers that haven't been scrolled yet at their
// scroll-initial-targets.
func (z *Zero) startAt() {
	if !style.AimSaid.Load() || z.page == nil {
		return
	}
	for _, s := range z.page.Starts() {
		n, to := s.In, s.At
		if z.moved[n] || z.glideOf(n) != nil || n == nil && (z.restoreSet || z.pending != "" || z.target.from != nil) || z.offsetOf(n) == to {
			continue
		}
		if n == nil {
			z.scrollToX(to[0])
			z.scrollTo(to[1])
			continue
		}
		z.scrolls[n] = to
		z.page.Scroll = z.scrolls
		z.scrolledIn(n)
	}
}

// snapRestyled is resnap for changes of style that laid nothing out.
func (z *Zero) snapRestyled(d *zeroDoc, changes []style.Change) {
	if !style.SnapSaid.Load() && !style.AimSaid.Load() {
		return
	}
	for _, c := range changes {
		if c.Old != nil && c.New != nil && c.Props == nil && style.SnapMoved(c.Old, c.New) {
			z.startAt()
			z.resnap(d, z.snapsWere(d))
			return
		}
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
