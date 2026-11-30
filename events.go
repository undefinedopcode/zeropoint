package gopu

// Event is something that happened in a window: one of Click, KeyPress,
// Resize, Focus or CloseRequest. Events arrive on Window.Events.
type Event interface{ isEvent() }

// MouseButton is a pointer button.
type MouseButton uint8

const (
	ButtonLeft MouseButton = iota
	ButtonRight
	ButtonMiddle
)

// Click is a press and release on an element with an ID.
type Click struct {
	ID     string
	Button MouseButton
	Count  int // 2 for a double click, and so on
}

// Mods are keyboard modifiers.
type Mods uint32

const (
	ModShift Mods = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
)

// Key is an XKB keysym; constants cover the common non-text keys.
type Key uint32

const (
	KeyBackspace Key = 0xff08
	KeyTab       Key = 0xff09
	KeyEnter     Key = 0xff0d
	KeyEscape    Key = 0xff1b
	KeyHome      Key = 0xff50
	KeyLeft      Key = 0xff51
	KeyUp        Key = 0xff52
	KeyRight     Key = 0xff53
	KeyDown      Key = 0xff54
	KeyPageUp    Key = 0xff55
	KeyPageDown  Key = 0xff56
	KeyEnd       Key = 0xff57
	KeyDelete    Key = 0xffff
)

// KeyPress is a key going down (or auto-repeating).
type KeyPress struct {
	Key    Key
	Text   string // what the key types, if anything
	Mods   Mods
	Repeat bool
}

// Resize reports the window's new content size in logical pixels.
type Resize struct{ W, H float32 }

// Focus reports the window gaining or losing keyboard focus.
type Focus struct{ Focused bool }

// CloseRequest asks the app to close the window (its close button, or
// the compositor). The window stays open until Window.Close.
type CloseRequest struct{}

func (Click) isEvent()        {}
func (KeyPress) isEvent()     {}
func (Resize) isEvent()       {}
func (Focus) isEvent()        {}
func (CloseRequest) isEvent() {}
