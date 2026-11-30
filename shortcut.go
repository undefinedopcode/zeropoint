package zeropoint

import "unicode"

// Shortcut is a key chord the window takes before the focused element
// (even a terminal, which otherwise gets every key), sent as
// ShortcutPressed: an app's own commands, like a new tab.
type Shortcut struct {
	ID   string
	Key  Key // a letter matches either case, and KeyTab Shift+Tab's ISO_Left_Tab
	Mods Mods
}

// ShortcutPressed reports a Shortcut's chord (auto-repeat included).
type ShortcutPressed struct{ ID string }

func (ShortcutPressed) isEvent() {}

// SetShortcuts replaces the window's shortcuts. Safe from any goroutine.
func (w *Window) SetShortcuts(s []Shortcut) {
	s = append([]Shortcut(nil), s...)
	w.mu.Lock()
	w.shortcuts = s
	w.mu.Unlock()
}

// shortcut sends the shortcut k and mods make, if there is one.
func (w *Window) shortcut(k Key, mods Mods) bool {
	w.mu.Lock()
	list := w.shortcuts
	w.mu.Unlock()
	fold := func(k Key) Key {
		if k == keyLeftTab {
			return KeyTab
		}
		if k < 0x80 {
			return Key(unicode.ToLower(rune(k)))
		}
		return k
	}
	for _, s := range list {
		if s.Mods == mods && fold(s.Key) == fold(k) {
			w.emit(ShortcutPressed{ID: s.ID})
			return true
		}
	}
	return false
}
