package web

// The Pointer Lock API (w3c.github.io/pointerlock): an element has the
// pointer, hidden and kept where it is, and every mouse event with how
// far it moved, for games and 3D views. The page asks the toolkit
// (zp.WebPointerLock), which answers PointerLock; Escape, the window
// losing the focus or the element leaving its document ends it. The lock
// is the page's (its top engine's), whichever frame's element has it.
//
// And keeping the screen on: navigator.wakeLock, and a video playing.

import (
	_ "embed"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

//go:embed zscript_pointerlock.js
var scriptPointerLock string

// ptrLock is a page's pointer lock.
type ptrLock struct {
	el      *dom.Node  // what has it (nil: nothing)
	env     *scriptEnv // el's document's
	pending []lockAsk  // asked for, the toolkit's answer to come
	freed   *dom.Document
	// (the document that had it last and let go of it itself: it may
	// have it back without a press)
	x, y float32    // the pointer's place, for moves told as places
	rem  [2]float32 // what of the moves told so far wasn't a whole pixel
	down *dom.Node  // what the button was pressed on
}

// lockAsk is a requestPointerLock waiting.
type lockAsk struct {
	n    *dom.Node
	env  *scriptEnv
	done func(name, msg string)
}

// setupPointerLock runs zscript_pointerlock.js with its operations.
func (e *scriptEnv) setupPointerLock() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("plRequest", 3, func(c js.Call) js.Value {
		fn := c.Arg(2)
		if n := e.nodeOf(c.Arg(0)); n != nil {
			e.lockRequest(n, c.Arg(1).Truthy(), func(name, msg string) {
				if name == "" {
					e.call(fn, js.Undefined)
				} else {
					e.call(fn, js.Undefined, js.Str(name), js.Str(msg))
				}
			})
		}
		return js.Undefined
	})
	host.SetOperation("plExit", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if o := e.envOf(n); o != nil {
				o.lockExit()
			}
		}
		return js.Undefined
	})
	host.SetOperation("plElement", 1, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			if l := &e.z.fsTop().lock; l.el != nil && l.el.Doc() == e.docOf(n) {
				return e.wrap(l.el)
			}
		}
		return js.Null
	})
	host.SetOperation("wakeAllowed", 0, func(c js.Call) js.Value { return js.Str(e.wakeAllowed(c.Arg(0).Truthy())) })
	host.SetOperation("wakeState", 0, func(js.Call) js.Value {
		if e.z.perms != nil && e.z.perms.State(e.captureOrigin(), "screen-wake-lock") == "denied" || !e.z.featureAllowed("screen-wake-lock", false) {
			return js.Str("denied")
		}
		return js.Str("granted")
	})
	host.SetOperation("wakeSet", 1, func(c js.Call) js.Value {
		n := int32(c.Arg(0).ToInteger())
		top := e.z.fsTop()
		top.wakes.Add(n - e.wakes)
		e.wakes = n
		top.restyled()
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	vm.MarkBuiltin("pointerlock")
	e.builtin("pointerlock", scriptPointerLock)
}

// lockRequest is requestPointerLock on n.
func (e *scriptEnv) lockRequest(n *dom.Node, raw bool, done func(name, msg string)) {
	o := e.envOf(n)
	top := e.z.fsTop()
	l := &top.lock
	fail := func(name, msg string) { e.lockFailed(lockAsk{n, o, done}, name, msg) }
	switch {
	case o == nil || !n.Connected() || !o.fsActive():
		fail("WrongDocumentError", "The root document of this element is not valid for pointer lock.")
	case o.z.sandboxed("allow-pointer-lock"):
		fail("SecurityError", "Blocked pointer lock on an element because the element's frame is sandboxed and the 'allow-pointer-lock' permission is not set.")
	case l.el != nil && l.env != o:
		fail("InUseAttributeError", "Pointer is already locked.")
	case l.el == nil && l.freed != n.Doc() && !o.z.activatedHere():
		fail("NotAllowedError", "A user gesture is required to request Pointer Lock.")
	default:
		l.pending = append(l.pending, lockAsk{n, o, done})
		top.lockTell(true, raw)
	}
}

// lockFailed tells of a request that came to nothing.
func (e *scriptEnv) lockFailed(a lockAsk, name, msg string) {
	o := a.env
	if o == nil {
		o = e
	}
	o.post(func() {
		o.fire(o.d.dom.Root, newEvent("pointerlockerror", false, false))
		a.done(name, msg)
	})
}

// lockTell asks the toolkit for the lock, or lets it go.
func (z *Zero) lockTell(on, raw bool) {
	z.mu.Lock()
	z.effects = append(z.effects, zp.WebPointerLock{On: on, Raw: raw})
	z.mu.Unlock()
	z.restyled()
	z.notify()
}

// PointerLock is the toolkit's answer to a WebPointerLock
// (zp.WebLocker).
func (z *Zero) PointerLock(a zp.WebLockAnswer) { z.post(func() { z.doPointerLock(a) }) }

func (z *Zero) doPointerLock(a zp.WebLockAnswer) {
	l := &z.lock
	if a == zp.WebLockGone {
		z.lockGone(false)
		return
	}
	if len(l.pending) == 0 {
		if a == zp.WebLocked && l.el == nil {
			z.lockTell(false, false) // (no longer wanted)
		}
		return
	}
	ask := l.pending[0]
	l.pending = l.pending[1:]
	switch {
	case a == zp.WebLockNotAsRaw:
		ask.env.lockFailed(ask, "NotSupportedError", "The options asked for in this request are not supported on this platform.")
	case a == zp.WebLockRefused:
		ask.env.lockFailed(ask, "WrongDocumentError", "The root document of this element is not valid for pointer lock.")
	case ask.env.closed || !ask.n.Connected():
		if l.el == nil {
			z.lockTell(false, false)
		}
		ask.env.lockFailed(ask, "WrongDocumentError", "The root document of this element is not valid for pointer lock.")
	default:
		if l.el == nil {
			z.mu.Lock()
			k := z.zoomed()
			z.mu.Unlock()
			l.x, l.y, l.rem, l.down = z.px*k, z.py*k, [2]float32{}, nil
			ask.env.z.sel.dragging = false
		}
		l.el, l.env, l.freed = ask.n, ask.env, nil
		ask.env.lockChanged()
		ask.done("", "")
	}
}

// lockChanged fires pointerlockchange, in a task.
func (e *scriptEnv) lockChanged() {
	e.post(func() { e.fire(e.d.dom.Root, newEvent("pointerlockchange", false, false)) })
}

// lockGone ends the lock: let go of by its document itself (own), or not.
func (z *Zero) lockGone(own bool) {
	l := &z.lock
	if l.el == nil {
		return
	}
	env, doc := l.env, l.el.Doc()
	l.el, l.env, l.down, l.freed = nil, nil, nil, nil
	if own {
		l.freed = doc
	}
	if !env.closed {
		env.lockChanged()
	}
}

// lockExit is exitPointerLock on e's document.
func (e *scriptEnv) lockExit() {
	top := e.z.fsTop()
	l := &top.lock
	if l.el != nil && l.env == e {
		top.lockGone(true)
		top.lockTell(false, false)
	}
}

// lockRemoved ends the lock if what has it has left its document.
func (e *scriptEnv) lockRemoved() {
	if l := &e.z.fsTop().lock; l.el != nil && l.env == e && !l.el.Connected() {
		e.lockExit()
	}
}

// lockClosed ends e's document's lock, as it goes.
func (e *scriptEnv) lockClosed() {
	top := e.z.fsTop()
	if top.lock.env == e {
		top.lockGone(false)
		top.lockTell(false, false)
	}
	if e.wakes != 0 {
		top.wakes.Add(-e.wakes)
		e.wakes = 0
	}
}

// lockedHere is the engine whose element has the pointer locked, if it's
// z or z is the page's.
func (z *Zero) lockedHere() *Zero {
	l := &z.fsTop().lock
	if l.el == nil || z.host != nil && l.env.z != z {
		return nil
	}
	return l.env.z
}

// lockKey is Escape while the pointer's locked: it lets it go. (Whether
// it's done with: a page that's fullscreen leaves that too.)
func (z *Zero) lockKey(k zp.WebKey) bool {
	if k.Key != zp.KeyEscape || !k.Pressed || z.lock.el == nil {
		return false
	}
	z.lockGone(false)
	z.lockTell(false, false)
	return !z.fsOn
}

// lockedPointer gives the pointer's doings to the element that has it.
func (z *Zero) lockedPointer(e zp.WebPointer) {
	l := &z.lock
	el, w := l.el, l.env.z
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	if e.Action == zp.WebPress || e.Action == zp.WebRelease {
		z.userActivated()
		if w != z {
			w.userActivated()
		}
	}
	x, y := w.px, w.py
	switch e.Action {
	case zp.WebMove:
		ms := z.merged
		if len(ms) < 2 {
			ms = []zp.WebPointer{e}
		}
		w.lockMoves = w.lockMoves[:0]
		var sum [2]float32
		for _, m := range ms {
			d := [2]float32{m.DX, m.DY}
			if !m.Relative { // (told as places: by a test, or before the lock was the window's)
				d = [2]float32{m.X - l.x, m.Y - l.y}
				l.x, l.y = m.X, m.Y
			}
			var whole [2]float32
			for i := range d {
				t := d[i]/k + l.rem[i]
				whole[i] = float32(int(t))
				l.rem[i] = t - whole[i]
				sum[i] += whole[i]
			}
			if whole != ([2]float32{}) {
				w.lockMoves = append(w.lockMoves, whole)
			}
		}
		if len(w.lockMoves) == 0 {
			return
		}
		w.moveX, w.moveY = sum[0], sum[1]
		w.tellsMove = true
		w.mouse(el, "mousemove", x, y, zp.ButtonLeft, e.Mods)
		w.tellsMove = false
		w.lockMoves = w.lockMoves[:0]
	case zp.WebPress:
		w.countPress(zp.WebPointer{Button: e.Button, X: x, Y: y, Time: e.Time})
		w.held |= buttonBit(e.Button)
		l.down = el
		w.mouse(el, "mousedown", x, y, e.Button, e.Mods)
		if e.Button == zp.ButtonRight && z.lock.el != nil {
			w.mouse(el, "contextmenu", x, y, e.Button, e.Mods)
		}
	case zp.WebRelease:
		w.held &^= buttonBit(e.Button)
		down := l.down
		if a := w.activeEl; a != nil { // (pressed before the lock)
			w.setChain(w.activeHit, nil, dom.Active)
			w.activeEl, w.activeHit = nil, nil
			w.restyled()
			down = a
		}
		l.down = nil
		w.mouse(el, "mouseup", x, y, e.Button, e.Mods)
		switch {
		case down != el || !el.Connected():
		case e.Button == zp.ButtonLeft:
			w.mouse(el, "click", x, y, e.Button, e.Mods)
			if w.presses.n == 2 {
				w.mouse(el, "dblclick", x, y, e.Button, e.Mods)
			}
		default:
			w.mouse(el, "auxclick", x, y, e.Button, e.Mods)
		}
	}
}

// ------------------------------------------------ keeping the screen on --

// fullyActive says whether e's document is its window's, and so on up:
// each iframe it's in, in an active document.
func (e *scriptEnv) fullyActive() bool {
	for {
		if !e.fsActive() || e.left {
			return false
		}
		h := e.z.host
		if h == nil {
			return true
		}
		if h.el == nil || !h.el.Connected() || h.parent == nil {
			return false
		}
		p := h.parent.js
		if p == nil || p.d.dom != h.el.Doc() {
			return false
		}
		e = p
	}
}

// wakeAllowed is why the document can't have a screen wake lock, or ""
// (asked: a script asks now, and it's told of).
func (e *scriptEnv) wakeAllowed(asked bool) string {
	switch {
	case !e.fullyActive():
		return "The document is not active"
	case asked && !e.useFeature("screen-wake-lock", false) || !asked && !e.z.featureAllowed("screen-wake-lock", false):
		return "Access to Screen Wake Lock features is disallowed by permissions policy"
	case e.z.fsTop().unseen:
		return "The requesting page is not visible"
	case e.z.perms != nil && e.z.perms.State(e.captureOrigin(), "screen-wake-lock") == "denied":
		return "Wake Lock permission request denied"
	}
	return ""
}

// videoShown notes a video painted at w×h: while one's playing that's a
// fifth of the view or more (as Chrome has it), the screen's kept on.
func (z *Zero) videoShown(p *mediaPlayer, w, h int) {
	p.mu.Lock()
	on := p.playing
	p.mu.Unlock()
	if v := z.fsTop().viewed; on && float32(w)*float32(h) >= v.w*v.h/5 {
		z.fsTop().videoLit.Store(time.Now().UnixNano())
	}
}

// awakeFor is how long after a playing video's last painted the screen's
// still kept on for it.
const awakeFor = 2 * time.Second

// awake says in s whether the page wants the screen kept on.
func (z *Zero) awake(s *zp.WebState) {
	s.KeepAwake, s.Wake = z.wakes.Load() > 0, time.Time{}
	if at := z.videoLit.Load(); at != 0 {
		if end := time.Unix(0, at).Add(awakeFor); time.Now().Before(end) {
			s.KeepAwake = true
			s.Wake = end.Add(10 * time.Millisecond) // (looked at again then)
		} else {
			z.videoLit.CompareAndSwap(at, 0)
		}
	}
}
