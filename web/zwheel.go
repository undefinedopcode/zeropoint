package web

import (
	"math"
	"strings"
	"time"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// The wheel and the touchpad, as Chrome has them. Turns one after another
// are a gesture: what the first is over is what the rest are for, however
// the page moves under the pointer, till the wheel's been still a while
// or the pointer's gone elsewhere. So a page scrolled past a map goes on
// scrolling, and the map zooms when the gesture starts over it. The page
// hears of each turn (wheel), and may keep a gesture from scrolling, from
// its first turn on. While it scrolls, what's passing under the pointer
// isn't told of it: :hover and the mouse events for where it is then come
// once, when the gesture's over.

const (
	gestureRest = 500 * time.Millisecond // still this long, a gesture's over
	gestureSlop = 10                     // px the pointer may stray in one
)

// gesture is the wheel's turning now.
type gesture struct {
	x, y   float32 // the pointer, when it started
	last   time.Time
	frame  *zframe   // it's over a frame
	target *dom.Node // whose wheel events they are
	may    bool      // the page may still keep them from scrolling
	later  bool      // (past the first turn)
	n      *dom.Node // what it scrolls (has; nil: the viewport)
	has    bool
	from   [2]float32     // where that was
	moved  bool           // it's scrolled
	put    *zp.WebPointer // the pointer's last move, kept back
	gone   bool           // the pointer's left the view
	due    bool           // it's rested, but is still on its way
}

var _ zp.WebScroller = (*Zero)(nil)

// Wheel scrolls by (dx, dy), at once.
func (z *Zero) Wheel(dx, dy float32, mods zp.Mods) bool {
	return z.Scroll(zp.WebScroll{DX: dx, DY: dy, Mods: mods})
}

// Scroll is a wheel's or a touchpad's turn (zp.WebScroller).
func (z *Zero) Scroll(s zp.WebScroll) bool {
	th := z.th
	if th == nil {
		return z.doScroll(s)
	}
	// Turns the page hasn't got to yet are one, with this.
	th.mu.Lock()
	if p := th.scroll; p != nil && !p.Lift && !s.Lift && p.Mods == s.Mods && p.Wheel == s.Wheel {
		p.DX, p.DY = p.DX+s.DX, p.DY+s.DY
		th.mu.Unlock()
		return true
	}
	p := &s
	th.scroll = p
	th.mu.Unlock()
	z.postAs(func() {
		th.mu.Lock()
		if th.scroll == p {
			th.scroll = nil
		}
		s := *p
		th.mu.Unlock()
		z.doScroll(s)
	}, true)
	return true
}

func (z *Zero) doWheel(dx, dy float32, mods zp.Mods) bool {
	return z.doScroll(zp.WebScroll{DX: dx, DY: dy, Mods: mods})
}

// doScroll takes a turn; it reports whether the page used it (if not,
// what's round it may).
func (z *Zero) doScroll(s zp.WebScroll) bool {
	locked := z.lockedHere()
	if locked != nil && locked != z {
		return locked.doScroll(s) // (the frame's whose element has the pointer)
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	s.DX, s.DY, s.VX, s.VY = s.DX/k, s.DY/k, s.VX/k, s.VY/k
	now := z.clock()
	g := z.gesture
	if s.Lift {
		// The fingers left the touchpad.
		if g == nil {
			return false
		}
		if g.frame != nil && g.frame.child.doScroll(s) {
			return true
		}
		if g.has {
			v := [2]float32{s.VX, s.VY}
			if g.n == nil {
				v[0], v[1] = z.unpinned(v[0], v[1])
			}
			z.fling(g.n, v)
		}
		return g.has
	}
	if g == nil || locked != nil && g.target != z.fsTop().lock.el || now.Sub(g.last) >= gestureRest || z.strayed(g, z.px, z.py) || g.target != nil && !g.target.Connected() ||
		g.frame != nil && !z.holdsFrame(g.frame) {
		if g != nil {
			z.endGesture()
		}
		g = &gesture{x: z.px, y: z.py, frame: z.frameAt(z.px, z.py)}
		if locked != nil {
			g.frame = nil
		}
		if g.frame == nil {
			n, _ := z.hitAt(z.px, z.py)
			g.target = element(n)
			if locked != nil {
				g.target = z.fsTop().lock.el
			}
			g.may = z.keepsWheel(g.target)
		}
		z.gesture = g
	}
	if g.may && z.inYield() {
		// A task's running, and the page may want to keep it.
		z.afterYield(func() {
			s.DX, s.DY = s.DX*k, s.DY*k
			z.doScroll(s)
		})
		return true
	}
	g.last = now
	z.restGesture()
	if g.frame != nil {
		if g.frame.child.doScroll(s) {
			return true
		}
	} else if !z.wheelEvent(g, s) {
		return true // the page kept it
	}
	if s.Mods&zp.ModCtrl != 0 && s.Wheel && z.host == nil {
		z.zoomTurn(s.DY)
		return true
	}
	if !g.has {
		if !z.scrollsFor(g, s.DX, s.DY) {
			return false
		}
		g.from = z.offsetOf(g.n)
	}
	d := [2]float32{s.DX, s.DY}
	if g.n == nil {
		d[0], d[1] = z.unpinned(d[0], d[1])
	}
	if s.Wheel {
		to := z.bound(g.n)
		if z.glideTo(g.n, [2]float32{to[0] + d[0], to[1] + d[1]}, glideTime) {
			g.moved = true
			z.wheeled(g.n, g.from)
		}
		return true
	}
	z.stopGlide(g.n) // (a touchpad's: as the fingers go)
	at := z.offsetOf(g.n)
	if z.putAt(g.n, z.inReach(g.n, [2]float32{at[0] + d[0], at[1] + d[1]}, false), false) {
		g.moved = true
		z.wheeled(g.n, g.from)
	}
	return true
}

// strayed says whether (x, y) is too far from where g started for g.
func (z *Zero) strayed(g *gesture, x, y float32) bool {
	return math.Hypot(float64(x-g.x), float64(y-g.y)) >= gestureSlop
}

func (z *Zero) holdsFrame(f *zframe) bool {
	for _, x := range z.frames {
		if x == f {
			return true
		}
	}
	return false
}

// unpinned is (dx, dy) less what the page keeps its viewport from.
func (z *Zero) unpinned(dx, dy float32) (float32, float32) {
	x, y := z.pinned()
	if x {
		dx = 0
	}
	if y {
		dy = 0
	}
	return dx, dy
}

// scrollsFor finds what gesture g scrolls: the innermost container round
// what it's over that can go that way, or the viewport.
func (z *Zero) scrollsFor(g *gesture, dx, dy float32) bool {
	if z.page == nil {
		return false
	}
	_, b := z.hitAt(z.px, z.py)
	if z.lockedHere() == z {
		b = z.page.BoxOf(g.target)
	}
	if b != nil {
		if n := z.page.ScrollFor(b, dx, dy); n != nil {
			g.n, g.has = n, true
			return true
		}
	}
	dx, dy = z.unpinned(dx, dy)
	at := z.bound(nil)
	if z.inReach(nil, [2]float32{at[0] + dx, at[1] + dy}, false) == at {
		return false
	}
	g.n, g.has = nil, true
	return true
}

// wheelEvent tells the page of a turn; false: it keeps it from scrolling.
func (z *Zero) wheelEvent(g *gesture, s zp.WebScroll) bool {
	e := z.scriptsOn()
	if e == nil || g.target == nil || !e.wants("wheel") && !e.wants("mousewheel") {
		return true
	}
	init := z.mouseInit(z.px, z.py, zp.ButtonLeft, s.Mods, 0)
	init["deltaX"], init["deltaY"], init["deltaZ"], init["deltaMode"] = float64(s.DX), float64(s.DY), 0.0, 0
	init["which"] = 0
	may := g.may
	send := func() bool {
		return e.fire(g.target, &jsEvent{typ: "wheel", kind: "WheelEvent", bubbles: true, cancelable: may, trusted: true, init: init})
	}
	if z.inYield() {
		e.post(func() {
			if g.target.Connected() {
				send()
			}
		})
		return true
	}
	ok := send()
	if ok && !g.later {
		g.may = false // (left to scroll at the first, it does to the end)
	}
	g.later = true
	return ok
}

// keepsWheel says whether a listener on n's way up might keep the wheel
// from scrolling: one that isn't passive.
func (z *Zero) keepsWheel(n *dom.Node) bool {
	e := z.scriptsOn()
	if e == nil || n == nil || !e.wants("wheel") && !e.wants("mousewheel") {
		return false
	}
	at := func(t any) bool {
		for _, typ := range []string{"wheel", "mousewheel"} {
			for _, l := range e.listeners[t][typ] {
				if !l.passive {
					return true
				}
			}
			if e.handles(t, typ) {
				return true
			}
		}
		return false
	}
	for x := n; x != nil; x = eventParent(x, nil, true) {
		if at(x) {
			return true
		}
	}
	return at(windowKey{})
}

// rootPassive are the events whose listeners on a window, its document,
// html and body are passive unless they say otherwise.
func rootPassive(t any, typ string) bool {
	switch typ {
	case "wheel", "mousewheel", "touchstart", "touchmove":
	default:
		return false
	}
	switch t := t.(type) {
	case windowKey:
		return true
	case *dom.Node:
		return t.Type == dom.DocumentNode || t.Type == dom.ElementNode && (t.Is(bodyAtom) || t.Is(atom.Html))
	}
	return false
}

// zoomTurn asks the app to zoom the page, as Ctrl and the wheel do: once
// a notch.
func (z *Zero) zoomTurn(dy float32) {
	if z.zoomBy*dy < 0 {
		z.zoomBy = 0
	}
	z.zoomBy += dy
	if math.Abs(float64(z.zoomBy)) < zp.WebNotch*0.9 {
		return
	}
	in := z.zoomBy < 0
	z.zoomBy = 0
	z.mu.Lock()
	z.effects = append(z.effects, zp.WebZoomAsked{In: in})
	z.notify()
	z.mu.Unlock()
}

// restGesture ends the gesture once the wheel's been still a while.
func (z *Zero) restGesture() {
	z.gestureGen++
	gen := z.gestureGen
	z.waits.after(gestureRest, func() {
		z.gestureDue.Store(int64(gen))
		z.redrawWork()
	})
}

// redrawWork has the page's work run (workGesture).
func (z *Zero) redrawWork() {
	if th := z.top().th; th != nil {
		th.kick(false)
		return
	}
	z.redraw()
}

// gestureRest notes that something's come to rest: a gesture over but for
// that is over.
func (z *Zero) gestureRest() {
	if g := z.gesture; g != nil && g.due {
		z.gestureDue.Store(int64(z.gestureGen))
		z.redrawWork()
	}
}

// workGesture ends the gesture, if it's time (not while painting).
func (z *Zero) workGesture() {
	due := z.gestureDue.Swap(0)
	if due == 0 || due != int64(z.gestureGen) || z.gesture == nil {
		return
	}
	if z.gesture.has && z.glideOf(z.gesture.n) != nil {
		z.gesture.due = true // (still on its way: stepGlides says when it's there)
		return
	}
	z.endGesture()
}

// endGesture ends the gesture: the page hears it's over, and the pointer
// is where it is.
func (z *Zero) endGesture() {
	g := z.gesture
	z.gesture = nil
	if g == nil || !g.moved {
		return
	}
	z.fireScroll(g.n, "scrollend")
	if g.gone {
		return
	}
	if g.put != nil {
		z.doPointer(*g.put)
		return
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	t := z.top()
	t.still = true
	z.doPointer(zp.WebPointer{Action: zp.WebMove, X: z.px * k, Y: z.py * k, Time: time.Now()})
	t.still = false
}

// keepsBack says whether e, the pointer moving, waits till the gesture is
// over: a hand on the wheel isn't still, and a page going by under it
// isn't being pointed at.
func (z *Zero) keepsBack(e zp.WebPointer) bool {
	g := z.gesture
	if g == nil || !g.moved {
		return false
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	switch {
	case e.Action == zp.WebLeave:
		g.gone, g.put = true, nil
	case e.Action == zp.WebMove && !e.Held && z.held == 0 && z.clock().Sub(g.last) < gestureRest && !z.strayed(g, e.X/k, e.Y/k):
		g.put, g.gone = &e, false
		z.px, z.py = e.X/k, e.Y/k
		return true
	default:
		g.put, g.gone = nil, false
	}
	return false
}

// scrolledIn fires scroll at container n, in a task of its own (one for
// all its scrolling till then).
func (z *Zero) scrolledIn(n *dom.Node) {
	if z.page != nil {
		z.page.Eye(n)
	}
	z.strained()
	e := z.scriptsOn()
	if e == nil || !e.wants("scroll") && !e.vm.Running() || z.scrollTold[n] {
		return
	}
	if z.scrollTold == nil {
		z.scrollTold = map[*dom.Node]bool{}
	}
	z.scrollTold[n] = true
	e.post(func() {
		delete(z.scrollTold, n)
		z.fireScroll(n, "scroll")
	})
}

// strained has what's placed by anchors that have scrolled laid out again,
// if it has fallbacks and doesn't fit any more.
func (z *Zero) strained() {
	if z.page == nil || z.laying {
		return
	}
	for _, n := range z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h).Strained() {
		n.MarkLayout()
		if d := n.Doc(); d != nil {
			d.Shape++
		}
		z.need(dueLayout)
	}
}

// scrollEnded has scrollend fired at container n (nil: the viewport),
// whose scrolling by a script or a key is over.
func (z *Zero) scrollEnded(n *dom.Node) {
	if e := z.scriptsOn(); e != nil && (e.wants("scrollend") || e.vm.Running()) && !e.ending[n] {
		if e.ending == nil {
			e.ending = map[*dom.Node]bool{}
		}
		e.ending[n] = true // (across and down are one)
		e.post(func() {    // (after its scroll, and what it snapped to)
			if e.wants(snapChangeEvent) || e.wants(snapChanging) {
				e.viewEvents()
			}
			e.post(func() {
				delete(e.ending, n)
				z.fireScroll(n, "scrollend")
			})
		})
	}
}

// fireScroll fires scroll or scrollend at container n, or (nil) at the
// document, where they bubble to the window.
func (z *Zero) fireScroll(n *dom.Node, typ string) {
	e := z.scriptsOn()
	if e == nil || !e.wants(typ) {
		return
	}
	if typ == "scrollend" {
		z.nearTargets() // (what's current is so by then)
	}
	if n == nil {
		e.fire(e.d.dom.Root, &jsEvent{typ: typ, kind: "Event", bubbles: true, trusted: true})
	} else if n.Connected() {
		e.fire(n, &jsEvent{typ: typ, kind: "Event", trusted: true})
	}
}

// handles says whether t has an on<typ> handler.
func (e *scriptEnv) handles(t any, typ string) bool {
	if n, ok := t.(*dom.Node); ok {
		if n.Type == dom.ElementNode && strings.TrimSpace(n.Attr("on"+typ)) != "" {
			return true
		}
	}
	_, ok := e.handlers[t][typ]
	return ok
}
