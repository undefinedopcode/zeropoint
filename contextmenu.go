package zeropoint

import (
	"slices"
	"time"
)

// Context menus: El.ContextMenu gives an element a menu the toolkit opens
// and closes itself, as it does a Select's.

// ContextMenu gives e a menu (usually a Menu of MenuItems), opened at the
// pointer by a right click on e or anything in it, or below e by
// Shift+F10 or the Menu key while it or something in it has the keyboard
// (then its first item takes the keyboard). menu is called only while
// the menu's open, so it can be built from what's current. Choosing an
// item sends its Click and closes the menu; Escape or a press elsewhere
// closes it without one; a nil one doesn't open. Opening it sends ContextMenuOpened, not the
// right click. e needs an ID.
func (e *El) ContextMenu(menu func() *El) *El { e.ctxMenu = menu; return e }

// DropdownMenu gives e (a button) a menu that a click on it opens below
// it, as a ContextMenu, which see; from the keyboard (Enter or Space)
// its first item takes the keyboard.
func (e *El) DropdownMenu(menu func() *El) *El {
	e.ctxMenu, e.ctxOnClick = menu, true
	return e
}

// syncContextMenu attaches n's context menu as its popover while it's
// open, and for a moment after, to fade out.
func (n *node) syncContextMenu(e *El) {
	if e.ctxMenu == nil {
		n.ctxOpen, n.ctxEl = false, nil
		return
	}
	// (A page's menu is as it was when it opened: asking the page takes
	// a while if it's busy.)
	if n.ctxOpen && (e.web == nil || n.ctxEl == nil || n.ctxNew) {
		n.ctxEl, n.ctxNew = e.ctxMenu(), false
		if n.ctxEl == nil { // (none after all: a page has one of its own)
			n.ctxOpen, n.ctxFocus = false, false
		}
	}
	if n.ctxEl != nil {
		e.PopoverAt(n.ctxOpen, n.ctxX, n.ctxY, n.ctxEl)
		if !n.ctxOpen && time.Since(n.ctxClosed) > 300*time.Millisecond {
			n.ctxEl = nil // faded out: built again when next opened
		}
	}
}

// contextHolder is the nearest element on path (from the root to n) with
// a context menu, or nil.
func contextHolder(path []*node) *node {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].el.ctxMenu != nil && !path[i].el.ctxOnClick && path[i].el.id != "" {
			return path[i]
		}
	}
	return nil
}

// openContext opens the context menu of n or what holds it: at the
// pointer, or (from the keyboard) below it. It reports whether there was
// one.
func (w *Window) openContext(n *node, pointer bool) bool {
	path := w.hoverPath // under the pointer: n and what holds it
	if !pointer || !slices.Contains(path, n) {
		path = pathTo(w.tree, n)
	}
	h := contextHolder(path)
	if h == nil {
		return false
	}
	w.showMenu(h, pointer, !pointer)
	return true
}

// showMenu opens h's menu: at the pointer, or below h; focus puts the
// keyboard in it.
func (w *Window) showMenu(h *node, atPointer, focus bool) {
	sc := w.scale
	h.ctxOpen, h.ctxFocus, h.ctxNew = true, focus, true
	h.ctxX, h.ctxY = 0, h.abs.H/sc
	if atPointer {
		h.ctxX, h.ctxY = (w.ptrX*sc-h.abs.X)/sc, (w.ptrY*sc-h.abs.Y)/sc
	}
	w.treeDirty, w.dirty = true, true
	if !h.el.ctxOnClick {
		w.emit(ContextMenuOpened{ID: h.el.id})
	}
}

// closeContextFor closes the context menu n was chosen from, if it was
// in one, giving the keyboard back to what had it.
func (w *Window) closeContextFor(n *node) {
	o := w.overlayContaining(n)
	for o != nil && o.anchor != nil && o.anchor.el.role == roleSubmenu { // and the submenus it's in
		w.setSubOpen(o.anchor, false, false)
		o = w.overlayContaining(o.anchor)
	}
	if o == nil || o.anchor == nil || o.anchor.el.ctxMenu == nil || !o.anchor.ctxOpen {
		return
	}
	a := o.anchor
	a.ctxOpen, a.ctxClosed = false, time.Now()
	w.treeDirty, w.dirty = true, true
	if w.focus != nil && contains(a.pop, w.focus) && a.el.focusable {
		w.setFocus(a)
	}
}

// focusContext gives the keyboard to the first item of a context menu
// opened from the keyboard, once it's shown.
func (w *Window) focusContext(n *node) {
	if !n.ctxFocus || n.pop == nil {
		return
	}
	n.ctxFocus = false
	if fs := w.focusables(n.pop); len(fs) > 0 {
		w.setFocus(fs[0])
	}
}
