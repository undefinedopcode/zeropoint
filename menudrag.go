package zeropoint

import (
	"math"
	"slices"
	"time"
)

// Menus the toolkit opens itself (a Select's, a DropdownMenu or PullDown,
// a context menu) open as the button goes down, so the pointer can carry
// on into the menu and let go over an item to choose it, as desktops'
// menus work. A press and release in place leaves the menu open, to
// choose from with another click.
//
// In the macOS looks a chosen item blinks before its menu closes and its
// Click is sent.

// menuDrag is a menu opened by a press, while the button's held.
type menuDrag struct {
	anchor *node
	x, y   float32 // where the press was (logical)
	closed bool    // the press closed the menu instead: the release does nothing
}

// dragSlop is how far the pointer moves before letting go chooses what's
// under it.
const dragSlop = 4

// menuPress opens t's menu on a press, if t has one the toolkit opens:
// it reports whether it did (or closed it, pressed again).
func (w *Window) menuPress(t *node, right bool) bool {
	h := t
	switch {
	case right:
		if h = contextHolder(w.hoverPath); h == nil {
			return false
		}
		w.showMenu(h, true, false)
	case t.el.role == roleSelect && !t.el.disabled():
		if t.selOpen {
			w.setSelectOpen(t, false)
			w.menuDrag = &menuDrag{anchor: t, closed: true}
			return true
		}
		w.setFocus(t)
		w.setSelectOpen(t, true)
	case t.el.ctxOnClick && t.el.ctxMenu != nil && !t.el.draggable:
		// (A Draggable's press may be a drag: its menu opens on a
		// click, a release in place.)
		if t.ctxOpen {
			w.dismissSelect(t)
			w.menuDrag = &menuDrag{anchor: t, closed: true}
			return true
		}
		if t.el.focusable {
			w.setFocus(t)
		}
		w.showMenu(t, false, false)
	default:
		return false
	}
	w.menuDrag = &menuDrag{anchor: h, x: w.ptrX, y: w.ptrY}
	return true
}

// menuRelease ends a menuDrag: over an item of the menu, once the
// pointer's moved, it's chosen; let go elsewhere after moving, the menu
// closes; in place, it stays open.
func (w *Window) menuRelease() {
	d := w.menuDrag
	w.menuDrag = nil
	w.setPressed(nil)
	if d.closed {
		return
	}
	moved := math.Hypot(float64(w.ptrX-d.x), float64(w.ptrY-d.y)) > dragSlop
	if !moved {
		return
	}
	if t := w.target(); t != nil && t != d.anchor && menuChoice(t) && w.within(d.anchor, w.hoverPath) {
		w.click(t, ButtonLeft, true)
		return
	}
	if !w.within(d.anchor, w.hoverPath) {
		w.dismissSelect(d.anchor)
	}
}

// menuChoice reports whether n is something a menu chooses: an item or
// a Select's option.
func menuChoice(n *node) bool {
	return n.el.role == roleOption || n.el.role != roleSubmenu && slices.Contains(n.el.classes, "menu-item")
}

// disabled reports whether e takes no input.
func (e *El) disabled() bool { return e.style.Inert }

// menuFlash is a chosen menu item blinking before it's acted on.
type menuFlash struct {
	n     *node
	b     MouseButton
	start time.Time
}

const (
	flashOff  = 70 * time.Millisecond  // unlit
	flashDone = 140 * time.Millisecond // lit again, then chosen
)

// startFlash blinks n, chosen from a menu by the pointer in a macOS look,
// and reports whether it did: the click is acted on once it's done.
func (w *Window) startFlash(n *node, b MouseButton, pointer bool) bool {
	if !pointer || w.flash != nil || !w.theme.spec().mac || !menuChoice(n) || w.overlayContaining(n) == nil || w.reducedMotion {
		return false
	}
	w.flash = &menuFlash{n: n, b: b} // starts with the next frame
	for _, m := range w.hoverPath {
		m.hovered = false
	}
	w.styleDirty, w.dirty = true, true
	return true
}

// stepFlash shows the flash at now, and acts on the click when it's
// done. The window calls it each frame while one's going.
func (w *Window) stepFlash(now time.Time) {
	f := w.flash
	if f == nil {
		return
	}
	if f.start.IsZero() {
		f.start = now
	}
	t := now.Sub(f.start)
	if t >= flashDone {
		w.flash = nil
		f.n.flashing = true // acted on now
		w.click(f.n, f.b, true)
		f.n.flashing = false
		w.hoverPath = nil // hover's found afresh
		w.rehover()
		return
	}
	lit := t >= flashOff
	for _, n := range w.hoverPath {
		n.hovered = false
	}
	f.n.hovered = lit
	w.styleDirty, w.dirty = true, true
	if lit {
		w.wakeBy(f.start.Add(flashDone))
	} else {
		w.wakeBy(f.start.Add(flashOff))
	}
}
