package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/platform"

// Pointer lock, for a WebView's page (its requestPointerLock): the page
// asks with a WebPointerLock effect, the window locks the system's
// pointer (platform.PointerLocker), and the page has every move, press
// and turn of the wheel till it, the person (Escape, which the page's
// engine sees to) or the system ends it. And the screen kept on for a
// page (WebState.KeepAwake).

// WebPointerLock is a page's asking for the pointer to be locked (On:
// hidden, kept where it is, its moves told as WebPointers with Relative
// set) or let go. The toolkit does it, and answers a WebLocker; the app
// hears of it once it's so, to say how to get the pointer back (Escape).
type WebPointerLock struct {
	ID string
	On bool
	// Raw asks for moves without the system's acceleration.
	Raw bool
}

func (WebPointerLock) isEvent()                    {}
func (e WebPointerLock) withWebID(id string) Event { e.ID = id; return e }

// WebLockAnswer is what came of a WebPointerLock.
type WebLockAnswer uint8

const (
	WebLockGone     WebLockAnswer = iota // the lock's over (the window lost the focus…)
	WebLocked                            // the pointer's locked
	WebLockRefused                       // it can't be (now)
	WebLockNotAsRaw                      // not with raw moves, here
)

// WebLocker is a WebContent that can have the pointer locked.
type WebLocker interface {
	PointerLock(a WebLockAnswer)
}

// pointerLock is the pointer locked to a WebView.
type pointerLock struct {
	view *node
	raw  bool
	b    uint32 // the button held (0: none)
}

// webLock answers a page's WebPointerLock.
func (w *Window) webLock(n *node, e WebPointerLock) {
	c, ok := n.el.web.(WebLocker)
	if !ok {
		return
	}
	if !e.On {
		if w.lock.view == n {
			w.unlockPointer(false)
			w.emit(e.withWebID(n.el.id))
		}
		return
	}
	pl, ok := w.native.(platform.PointerLocker)
	if !ok || !w.mainFocused || !w.ptrIn && w.lock.view != n {
		c.PointerLock(WebLockRefused)
		return
	}
	if v := w.lock.view; v != nil && v != n {
		w.unlockPointer(true)
	}
	can, raw := pl.LockPointer(true)
	switch {
	case !can:
		c.PointerLock(WebLockRefused)
		return
	case e.Raw && !raw:
		if w.lock.view == nil {
			pl.LockPointer(false)
		}
		c.PointerLock(WebLockNotAsRaw)
		return
	}
	w.lock.view, w.lock.raw = n, e.Raw
	if w.drag.kind == dragWeb { // (asked for in a press: its release is the lock's)
		for _, b := range []uint32{platform.ButtonLeft, platform.ButtonMiddle, platform.ButtonRight} {
			if button(b) == w.drag.button {
				w.lock.b = b
			}
		}
		w.drag = dragState{}
	}
	w.webHeld = webCtlHeld{}
	w.hideTooltip()
	c.PointerLock(WebLocked)
	e.Raw = false
	w.emit(e.withWebID(n.el.id))
}

// unlockPointer lets the pointer go; tell: the page is told.
func (w *Window) unlockPointer(tell bool) {
	v := w.lock.view
	if v == nil {
		return
	}
	w.lock = pointerLock{}
	if pl, ok := w.native.(platform.PointerLocker); ok {
		pl.LockPointer(false)
	}
	if c, ok := v.el.web.(WebLocker); ok && tell {
		c.PointerLock(WebLockGone)
		w.emit(WebPointerLock{ID: v.el.id})
	}
}

// lockedPointer gives the page that has the pointer locked what it does.
func (w *Window) lockedPointer(e platform.PointerEvent) {
	v := w.lock.view
	ws := v.webOf(w)
	if ws == nil {
		w.unlockPointer(true)
		return
	}
	switch e.Kind {
	case platform.PointerUnlocked:
		w.unlockPointer(true)
	case platform.PointerRelative:
		p := w.webPointer(v, WebMove, button(w.lock.b), w.lock.b != 0)
		p.Relative, p.DX, p.DY = true, e.DX, e.DY
		if w.lock.raw {
			p.DX, p.DY = e.RawDX, e.RawDY
		}
		ws.content.Pointer(p)
	case platform.PointerMove, platform.PointerEnter:
		// (Before the lock's taken, or injected.)
		p := w.webPointer(v, WebMove, button(w.lock.b), w.lock.b != 0)
		p.Relative, p.DX, p.DY = true, e.X-w.ptrX, e.Y-w.ptrY
		w.ptrIn, w.ptrX, w.ptrY = true, e.X, e.Y
		if p.DX != 0 || p.DY != 0 {
			ws.content.Pointer(p)
		}
	case platform.PointerPress:
		w.lock.b = e.Button
		ws.content.Pointer(w.webPointer(v, WebPress, button(e.Button), false))
	case platform.PointerRelease:
		w.lock.b = 0
		ws.content.Pointer(w.webPointer(v, WebRelease, button(e.Button), false))
	case platform.PointerScroll:
		if e.ScrollX != 0 || e.ScrollY != 0 {
			v.webWheel(WebScroll{DX: e.ScrollX, DY: e.ScrollY, Mods: appMods(Mods(w.app.sys.Mods())), Wheel: e.Source == platform.SourceWheel})
		}
	}
	w.inputDirty(ws.content)
}

// checkLock ends the lock of a view that's gone from the window (after
// its tree's built).
func (w *Window) checkLock() {
	if v := w.lock.view; v != nil && pathTo(w.tree, v) == nil {
		w.unlockPointer(true)
	}
}

// syncAwake has the screen kept on while a page shown asks for it (after
// a frame's painted: w.wantAwake).
func (w *Window) syncAwake() {
	if w.wantAwake != w.awake {
		w.awake = w.wantAwake
		if k, ok := w.native.(platform.KeepAwaker); ok {
			k.KeepAwake(w.awake)
		}
	}
}
