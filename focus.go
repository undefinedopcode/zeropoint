package zeropoint

// FocusMoved reports that keyboard focus moved to another element in the
// window: ID is the element's ("" if it has none, or nothing has focus).
// An app with several terminals uses it to know which one the user
// clicked into.
type FocusMoved struct{ ID string }

func (FocusMoved) isEvent() {}

// Focus gives keyboard focus to the element with this ID, once the
// content last given to Show is in place (so call it after Show): a
// terminal when its tab is shown again, or the pane a shortcut moved to.
// It does nothing if there is no such focusable element, or it's hidden.
// Safe from any goroutine.
func (w *Window) Focus(id string) {
	w.mu.Lock()
	w.focusWant, w.focusWanted = id, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// applyFocus carries out the last Focus call, after a reconcile.
func (w *Window) applyFocus() {
	if !w.focusPending {
		return
	}
	w.focusPending = false
	for _, n := range w.focusables(w.focusScope()) {
		if n.el.id == w.focusTo {
			w.setFocus(n)
			return
		}
	}
}
