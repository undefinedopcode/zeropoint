package platform

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MenuBar is a window that shows the app's menu bar itself (macOS's, at
// the top of the screen), rather than export it to the desktop. Choosing
// an item sends a MenuEvent for the window.
type MenuBar interface {
	SetMenuBar(menus []MenuItem)
}

// MenuItem is a menu bar's menu, or an item in one (zeropoint's
// MenuBarItem).
type MenuItem struct {
	ID        string
	Label     string // "&File": & marks the mnemonic
	Shortcut  string // "Ctrl+Shift+T"
	Disabled  bool
	Radio     bool // a radio item rather than a checkbox (with Checkable)
	Checkable bool
	Checked   bool
	Separator bool
	Items     []MenuItem
	Role      int // MenuRole*: macOS shows it in the app menu
	// For pop-up menus: Detail is shown dimmed after the label; Icon is
	// an alpha mask IconSize pixels square (2x for 16 points), tinted
	// as the menu's text, or IconColor (if its alpha's nonzero). A
	// Header is a section's title.
	Detail    string
	Icon      []byte
	IconSize  int
	IconColor [4]float32
	Header    bool
}

// Menu item roles (MenuItem.Role).
const (
	MenuRoleNone = iota
	MenuRoleAbout
	MenuRoleSettings
)

// MenuEvent reports a menu bar item being chosen.
type MenuEvent struct{ ID string }

func (MenuEvent) isEvent() {}

// PopupMenuer is a window that shows pop-up menus itself (macOS's
// NSMenu), rather than have the toolkit draw them. The menu opens once
// the call has returned; its end is a PopupMenuEvent.
type PopupMenuer interface {
	PopupMenu(m PopupMenu)
}

// PopupMenu is a pop-up menu to show: its items, and where, in logical
// window coordinates: at the point (X, Y), below the rectangle X, Y, W,
// H (Below), or over it with the item Selected level with it (a Select's
// menu, as NSPopUpButton shows one), at least W wide.
type PopupMenu struct {
	Items      []MenuItem
	X, Y, W, H float32
	Below      bool
	Selected   string // an item's ID: the menu's placed with it over the rectangle
}

// PopupMenuEvent is a pop-up menu's end: the item chosen (its ID), or ""
// if it was closed without one.
type PopupMenuEvent struct{ ID string }

func (PopupMenuEvent) isEvent() {}

// PlainLabel is a menu label without its mnemonic marks: "&File" is
// "File", "Save && Quit" "Save & Quit".
func PlainLabel(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '&' {
			if i+1 < len(s) && s[i+1] == '&' {
				b.WriteByte('&')
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Mac function key characters (NSF1FunctionKey and the like), as menu key
// equivalents name them.
const (
	macUp     = 0xF700
	macDown   = 0xF701
	macLeft   = 0xF702
	macRight  = 0xF703
	macF1     = 0xF704
	macDelete = 0xF728
	macHome   = 0xF729
	macEnd    = 0xF72B
	macPgUp   = 0xF72C
	macPgDn   = 0xF72D
)

// KeyEquivalent is a shortcut ("Ctrl+Shift+T", "Ctrl++", "F5") as a Mac
// menu's key equivalent: the key's character and the modifiers (Mod
// flags, zeropoint's: Ctrl is the Mac's Command). The key is "" for a
// shortcut it can't show.
func KeyEquivalent(chord string) (key string, mods uint32) {
	if chord == "" {
		return "", 0
	}
	parts := strings.Split(chord, "+")
	name := ""
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" && i+1 < len(parts) { // "Ctrl++": the plus key
			name = "+"
			i++
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control", "cmd", "command":
			mods |= ModCtrl
		case "shift":
			mods |= ModShift
		case "alt", "option":
			mods |= ModAlt
		case "super", "meta":
			mods |= ModSuper
		default:
			name = p
		}
	}
	r := rune(0)
	switch strings.ToLower(name) {
	case "backspace":
		r = 0x08
	case "tab":
		r = '\t'
	case "enter", "return":
		r = '\r'
	case "esc", "escape":
		r = 0x1b
	case "space":
		r = ' '
	case "del", "delete":
		r = macDelete
	case "home":
		r = macHome
	case "end":
		r = macEnd
	case "pgup", "pageup":
		r = macPgUp
	case "pgdn", "pagedown":
		r = macPgDn
	case "←", "left":
		r = macLeft
	case "→", "right":
		r = macRight
	case "↑", "up":
		r = macUp
	case "↓", "down":
		r = macDown
	case "plus":
		r = '+'
	case "minus":
		r = '-'
	}
	if r == 0 && len(name) > 1 && (name[0] == 'F' || name[0] == 'f') {
		if n, err := strconv.Atoi(name[1:]); err == nil && n >= 1 && n <= 35 {
			r = rune(macF1 + n - 1)
		}
	}
	if r == 0 && utf8.RuneCountInString(name) == 1 {
		r, _ = utf8.DecodeRuneInString(name)
		r = unicode.ToLower(r)
	}
	if r == 0 {
		return "", 0
	}
	return string(r), mods
}

// StatusItems is a display that shows apps' status items itself (macOS's
// menu bar), rather than have them exported to the desktop's tray.
// Its calls come from the event loop's goroutine; Chosen and Activated
// are called on goroutines of their own.
type StatusItems interface {
	SetStatusItem(id int, s StatusItem)
	RemoveStatusItem(id int)
}

// StatusItem is a status item as a display shows it: Text beside an
// icon (an alpha mask IconSize pixels square, for 18 points, drawn as
// the menu bar's text is), its tooltip, and its menu. A click opens the
// menu, or (with none) calls Activated.
type StatusItem struct {
	Text, Tooltip string
	Icon          []byte
	IconSize      int
	Menu          []MenuItem
	Chosen        func(id string)
	Activated     func()
}

// HotKeys is a display that binds global shortcuts itself (macOS's hot
// keys), rather than through the desktop's portal. Its calls come from
// the event loop's goroutine; pressed is called on a goroutine of its
// own.
type HotKeys interface {
	// RegisterHotKey binds keys ("Ctrl+Alt+Space": Ctrl is Command) as
	// hot key id; it reports whether it could (the keys are known, and
	// not another app's).
	RegisterHotKey(id int, keys string, pressed func()) bool
	UnregisterHotKey(id int)
}

// IdleWatcher is a display that says when the user's left the keyboard
// and pointer alone (Wayland's ext-idle-notify, macOS's HID idle time).
// WatchIdle calls f (on any goroutine, in order) with true once they've
// been idle for after, and false when they're back; ok is false where
// it can't tell. Its calls (and stop's) come from the event loop's
// goroutine.
type IdleWatcher interface {
	WatchIdle(after time.Duration, f func(idle bool)) (stop func(), ok bool)
}

// AppHooks is a display with app-wide requests (macOS's): reopen when
// the Dock icon's clicked with no window showing, and quitWindowless
// when the user quits an app with no windows. Either may be called on
// the event loop's goroutine, from within Wait: they mustn't block.
type AppHooks interface {
	SetAppHooks(reopen, quitWindowless func())
}
