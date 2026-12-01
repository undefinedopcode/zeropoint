package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/platform"

// KeyPressed is a key pressed in a terminal that captures its keys
// (El.CaptureKeys): neither the window's shortcuts nor the terminal have
// seen it. The app runs what it's bound to, or passes it on with
// Window.TerminalKey. A modifier on its own isn't captured.
type KeyPressed struct {
	ID        string
	Key       Key // the keysym (a letter as typed: 'A' with Shift)
	Unshifted Key // the keysym with no modifiers
	Code      uint32
	Text      string // what it types, if anything
	Mods      Mods
	Repeat    bool
}

func (KeyPressed) isEvent() {}

// CaptureKeys sends the keys pressed in a focused terminal to the app as
// KeyPressed, before the window's shortcuts and the terminal see them: for
// an app with its own keymap (sequences, modes). Typing, the terminal's
// own keys (Ctrl+Shift+C) and its key releases follow only for the keys
// the app passes on.
func (e *El) CaptureKeys(on bool) *El {
	e.captureKeys = on
	return e
}

// TerminalKey passes a captured key on to the terminal with this ID, as if
// typed there. Safe from any goroutine; keys arrive in the order passed.
func (w *Window) TerminalKey(id string, k KeyPressed) {
	w.queueTermOp(termOp{id: id, key: &k})
}

// isModifier: Shift, Control, Caps Lock ... Hyper, and AltGr.
func isModifier(k Key) bool {
	return (k >= 0xffe1 && k <= 0xffee) || k == 0xfe03 || k == 0xff7e || k == 0xff7f
}

// captureKey sends a key in a capturing terminal to the app; it reports
// whether it took the event. A release goes to the terminal only after its
// press did.
func (w *Window) captureKey(e platform.KeyEvent) bool {
	f := w.focus
	if f == nil || f.el.role != roleTerminal || !f.el.captureKeys || f.el.id == "" || isModifier(Key(e.Keysym)) {
		return false
	}
	if !e.Pressed {
		st, ok := w.captured[e.Code]
		if !ok {
			return false // pressed before capturing began
		}
		switch st {
		case keyForwarded:
			delete(w.captured, e.Code)
			w.termKey(f, Key(e.Keysym), Key(e.Unshifted), e.Code, e.Text, Mods(e.Mods), false, false)
		case keyWaiting:
			w.captured[e.Code] = keyReleased // follows the press, if that's passed on
		}
		return true
	}
	if w.captured == nil {
		w.captured = map[uint32]keyState{}
	}
	w.captured[e.Code] = keyWaiting
	w.emit(KeyPressed{ID: f.el.id, Key: Key(e.Keysym), Unshifted: Key(e.Unshifted), Code: e.Code,
		Text: e.Text, Mods: Mods(e.Mods), Repeat: e.Repeat})
	return true
}

// keyState is where a captured key is: with the app, passed on, or
// released while with the app.
type keyState uint8

const (
	keyWaiting keyState = iota
	keyForwarded
	keyReleased
)

// forwardKey types a captured key in terminal n.
func (w *Window) forwardKey(n *node, k KeyPressed) {
	st, ok := w.captured[k.Code]
	if ok && k.Code != 0 {
		w.captured[k.Code] = keyForwarded // its release follows it
	}
	if !w.termKey(n, k.Key, k.Unshifted, k.Code, k.Text, k.Mods, true, k.Repeat) && n == w.focus {
		w.key(k.Key, k.Text, k.Mods, k.Repeat)
	}
	if ok && st == keyReleased {
		delete(w.captured, k.Code)
		w.termKey(n, k.Key, k.Unshifted, k.Code, k.Text, k.Mods, false, false)
	}
	w.dirty = true
}
