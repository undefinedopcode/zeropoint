package zeropoint

import "unicode"

// Shortcut is a key chord the window takes before the focused element
// (even a terminal, which otherwise gets every key), sent as
// ShortcutPressed: an app's own commands, like a new tab.
type Shortcut struct {
	ID   string
	Key  Key // a letter matches either case, and KeyTab Shift+Tab's ISO_Left_Tab
	Mods Mods
	// PageFirst lets a web page with the focus have the chord first, and
	// keep it (its keydown's preventDefault), as browsers do for all but
	// the likes of closing a tab: an editor's own Ctrl+S. A page that's
	// busy doesn't hold it up for long.
	PageFirst bool
}

// WebShortcuts is a WebContent that can be asked about the window's
// shortcuts first, and that says (with a SideButton effect) that it left a
// mouse's Back or Forward button to the app.
type WebShortcuts interface {
	// ShortcutKey is a PageFirst shortcut being pressed, with the page's
	// control with ID id ("" none) having the focus. The page, unless it
	// keeps it, answers with a WebShortcutUnused effect. False: the page
	// has no use for it.
	ShortcutKey(id string, k WebKey) bool
}

// WebShortcutUnused is a page's not keeping a shortcut it was asked about:
// the window does it. (The app hears only the ShortcutPressed.)
type WebShortcutUnused struct {
	ID   string
	Key  Key
	Mods Mods
}

func (WebShortcutUnused) isEvent()                    {}
func (e WebShortcutUnused) withWebID(id string) Event { e.ID = id; return e }

// askPage has the page with the focus have shortcut k first; false if
// there's none to ask.
func (w *Window) askPage(k WebKey) bool {
	f := w.focus
	if f == nil {
		return false
	}
	n, id := f, ""
	if f.el.web == nil {
		if id = w.webCtlID(f); id == "" || w.webCtls[id] == nil {
			return false
		}
		n = w.webCtls[id]
	}
	c, ok := n.el.web.(WebShortcuts)
	if !ok || !c.ShortcutKey(id, k) {
		return false
	}
	w.dirty = true
	return true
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

// shortcut sends the shortcut k and mods make, if there is one. The page,
// if there's one that may have it first, is asked with ask.
func (w *Window) shortcut(k Key, mods Mods, ask func() bool) bool {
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
			if !s.PageFirst || ask == nil || !ask() {
				w.emit(ShortcutPressed{ID: s.ID})
			}
			return true
		}
	}
	return false
}
