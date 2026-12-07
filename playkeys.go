package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/platform"

// Played keys: an element played like an instrument (a tracker's
// keyboard, a piano) has the keys pressed while it's focused, and their
// releases, before the window's shortcuts: KeyPressed (Repeat when the
// key repeats) and KeyReleased. Keys with Ctrl, Alt or Super, Tab (to move
// on), and modifiers alone aren't its, so shortcuts and focus still work.
// Keys held when it loses the focus (or the window does) are released
// then.

// KeyReleased is a key released that a PlayKeys element had pressed.
type KeyReleased struct {
	ID        string
	Key       Key
	Unshifted Key
	Code      uint32
}

func (KeyReleased) isEvent() {}

// PlayKeys gives e (focusable) the keys pressed while it's focused, and
// their releases, as KeyPressed and KeyReleased: to play it.
func (e *El) PlayKeys(on bool) *El {
	e.playKeys = on
	if on {
		e.focusable = true
	}
	return e
}

// heldKey is a key a PlayKeys element has, pressed: its element's ID and
// what it was.
type heldKey struct {
	id             string
	key, unshifted Key
}

// playKey gives a key to the focused PlayKeys element; it reports
// whether it took the event.
func (w *Window) playKey(e platform.KeyEvent) bool {
	if !e.Pressed {
		h, ok := w.held[e.Code]
		if !ok {
			return false
		}
		delete(w.held, e.Code)
		w.emit(KeyReleased{ID: h.id, Key: h.key, Unshifted: h.unshifted, Code: e.Code})
		return true
	}
	f := w.focus
	k := Key(e.Keysym)
	if f == nil || !f.el.playKeys || f.el.id == "" || isModifier(k) || k == KeyTab || k == keyLeftTab ||
		Mods(e.Mods)&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	if w.held == nil {
		w.held = map[uint32]heldKey{}
	}
	w.held[e.Code] = heldKey{id: f.el.id, key: k, unshifted: Key(e.Unshifted)}
	w.emit(KeyPressed{ID: f.el.id, Key: k, Unshifted: Key(e.Unshifted), Code: e.Code,
		Text: e.Text, Mods: Mods(e.Mods), Repeat: e.Repeat})
	return true
}

// releaseHeld releases the keys PlayKeys elements hold (the focus, or
// the window's, went elsewhere: their releases won't come here).
func (w *Window) releaseHeld() {
	for code, h := range w.held {
		w.emit(KeyReleased{ID: h.id, Key: h.key, Unshifted: h.unshifted, Code: code})
	}
	clear(w.held)
}
