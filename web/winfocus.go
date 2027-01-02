package web

import (
	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Which window has the focus: the page's, or that of a frame in it, and
// neither while the tab's another or the browser's window isn't the one
// in front. As Chrome tells of it: an element loses the focus before its
// window does and has it after, and one that has it keeps it (it's the
// document's activeElement still) while the page is without, though it
// doesn't match :focus.

// SetActive tells the page whether what's typed comes to it: its window's
// in front, with the focus in the page (zp.WebActive). It does till it's
// told otherwise.
func (z *Zero) SetActive(on bool) {
	z.post(func() {
		z.inactive = !on
		z.activeSync()
	})
}

// active says whether the page z's in has the keyboard.
func (z *Zero) active() bool { top := z.top(); return !top.asleep }

// activeSync tells the page if whether it has the keyboard has changed.
func (z *Zero) activeSync() {
	top := z.top()
	asleep := top.inactive || top.unseen
	if asleep == top.asleep {
		return
	}
	in := top.focusedPage()
	if asleep {
		e := in.scriptsOn()
		if e != nil {
			e.endComposing(false)
		}
		top.asleep = true
		top.swFocused()
		if n := in.focusEl; n != nil {
			in.setState(in.focusHolder(), dom.Focus, false)
			in.setState(in.focusHolder(), dom.FocusVisible, false)
			in.restyled()
			if e != nil {
				e.edgeOf(n, nil)
			}
		}
		if e != nil {
			e.endComposing(true)
		}
		if top.asleep {
			top.toldFocus = nil
			in.windowEvent("blur")
		}
		return
	}
	top.asleep = false
	top.toldFocus = in
	top.swFocused()
	in.windowEvent("focus")
	n := in.focusEl
	if top.asleep || top.toldFocus != in || n == nil {
		return
	}
	in.setState(in.focusHolder(), dom.Focus, true)
	in.setState(in.focusHolder(), dom.FocusVisible, in.focusSeen || in.focusHolder().State&dom.FocusVisible != 0)
	in.restyled()
	if e := in.scriptsOn(); e != nil {
		e.edgeOf(nil, n)
	}
	if f := in.fieldAt(n); f != nil && in.focusEl == n && in.page != nil && in.page.Controls[n] != 0 {
		in.form.focusReq, in.form.focusBack = f.id, true
	}
}

// keysHere has the page active, as what's typed or pressed comes to it.
func (z *Zero) keysHere() {
	if top := z.top(); top.inactive {
		top.inactive = false
		top.activeSync()
	}
}

// edgeOf tells of the focus leaving old, or coming to n, with the window's.
func (e *scriptEnv) edgeOf(old, n *dom.Node) {
	if old != nil {
		if e.edited[old] {
			delete(e.edited, old)
			e.uiEvent(old, "Event", "change", true, false, nil)
		}
		e.uiEvent(old, "FocusEvent", "blur", false, false, map[string]any{"relatedTarget": nil})
		e.uiEvent(old, "FocusEvent", "focusout", true, false, map[string]any{"relatedTarget": nil})
	}
	if n != nil {
		e.uiEvent(n, "FocusEvent", "focus", false, false, map[string]any{"relatedTarget": nil})
		e.uiEvent(n, "FocusEvent", "focusin", true, false, map[string]any{"relatedTarget": nil})
	}
}

// windowEvent fires focus or blur at z's window.
func (z *Zero) windowEvent(typ string) {
	if e := z.scriptsOn(); e != nil && !e.closed && e.wants(typ) {
		e.fire(windowKey{}, newEvent(typ, false, false))
	}
	if e := z.scriptsOn(); e != nil && !e.closed && (typ == "focus" || typ == "blur") {
		e.clipFocused(typ == "blur")
	}
}

// focusedPage is the page, z or one in its frames, that has the focus.
func (z *Zero) focusedPage() *Zero {
	for z.frameFocus != nil {
		z = z.frameFocus.child
	}
	return z
}

// setFrameFocus gives frame f of z's the focus, or (nil) takes it from the
// one that has it, for z itself.
func (z *Zero) setFrameFocus(f *zframe) {
	z.frameFocusTo(f)
	z.focusSettle()
}

func (z *Zero) frameFocusTo(f *zframe) {
	old := z.frameFocus
	if old == f {
		return
	}
	if old != nil {
		old.child.focusLeaves()
		if z.frameFocus != old {
			return // (a handler moved it on)
		}
	}
	z.frameFocus = f
}

// focusLeaves takes the focus from what has it in z and its frames.
func (z *Zero) focusLeaves() {
	if f := z.frameFocus; f != nil {
		f.child.focusLeaves()
		if z.frameFocus == f {
			z.frameFocus = nil
		}
	}
	z.setFocus(nil, false)
}

// takeFocus has z's window have the focus: none of its frames, and no page
// it's in.
func (z *Zero) takeFocus() {
	z.frameFocusTo(nil)
	z.framesFocused()
	z.focusSettle()
}

// focusSettle tells the windows if another has the focus now.
func (z *Zero) focusSettle() {
	top := z.top()
	if top.asleep {
		return
	}
	in, old := top.focusedPage(), top.toldFocus
	if old == nil {
		old = top
	}
	if in == old {
		return
	}
	top.toldFocus = in
	top.swFocused()
	old.windowEvent("blur")
	if top.toldFocus == in && !top.asleep {
		in.windowEvent("focus")
	}
}

var _ zp.WebActive = (*Zero)(nil)
