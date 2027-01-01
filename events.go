package zeropoint

// Event is something that happened in a window: one of Click, KeyPress,
// Drag, TextChanged, Submit, SplitChanged, Resize, Focus or CloseRequest.
// Events arrive on Window.Events.
type Event interface{ isEvent() }

// MouseButton is a pointer button.
type MouseButton uint8

const (
	ButtonLeft MouseButton = iota
	ButtonRight
	ButtonMiddle
	// The buttons at a mouse's side. Nothing is pressed with them: they're
	// told of by SideButton (and a WebView's page hears them first).
	ButtonBack
	ButtonForward
)

// SideButton is a mouse's Back or Forward button let go, for an app that
// has somewhere to go. Over a WebView, its page has had it and left it: ID
// is the view's, "" elsewhere.
type SideButton struct {
	ID      string
	Forward bool
}

func (SideButton) isEvent()                    {}
func (e SideButton) withWebID(id string) Event { e.ID = id; return e }

// Click is a press and release on an element with an ID.
type Click struct {
	ID     string
	Button MouseButton
	Count  int // 2 for a double click, and so on
	// X, Y is where, in logical pixels from the element's top left (its
	// centre for a click from the keyboard).
	X, Y float32
	// Mods are the modifiers held (Shift-click to solo, Ctrl-click to add
	// to a choice).
	Mods Mods
}

// Mods are keyboard modifiers.
type Mods uint32

const (
	ModShift Mods = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
)

// Locks are what's locked on the keyboard, or held besides the modifiers.
type Locks uint32

const (
	LockCaps Locks = 1 << iota
	LockNum
	LockAltGr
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
	KeyInsert    Key = 0xff63
	KeyMenu      Key = 0xff67 // the context-menu key
	KeyF3        Key = 0xffc0
	KeyF5        Key = 0xffc2
	KeyF10       Key = 0xffc7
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

// Sized reports an element set to ReportSize being laid out at a new
// size, in logical pixels.
type Sized struct {
	ID   string
	W, H float32
}

func (Sized) isEvent() {}

// WindowState reports the window's state when it changes, for an app to
// save and open the window the same way next time (WindowOptions Width,
// Height and Maximized).
type WindowState struct {
	Maximized, Fullscreen bool
	// W, H is the content size the window has when it's neither
	// maximized, fullscreen nor tiled: the size to restore, logical px.
	W, H float32
}

// Focus reports the window gaining or losing keyboard focus.
type Focus struct{ Focused bool }

// CloseRequest asks the app to close the window (its close button, or
// the compositor). The window stays open until Window.Close. Quitting:
// the user quit the app (macOS's Quit), rather than closing the window,
// for an app that otherwise keeps running in a status item.
type CloseRequest struct{ Quitting bool }

// DragPhase is where a Drag is in its gesture.
type DragPhase uint8

const (
	DragStart DragPhase = iota
	DragMove
	DragEnd
)

// Drag reports a pointer drag that started on a Draggable element (or a
// DragItem). X, Y is the pointer, in logical pixels from the element's
// top left.
//
// DX and DY are how far it has gone over the content: the pointer's
// movement plus whatever the element's Scroll has scrolled since (a
// drag near a Scroll's edge scrolls it), in DragStep's steps if it has
// them. Escape cancels a drag: DragEnd with Cancelled, to put it back.
type Drag struct {
	ID     string
	Phase  DragPhase
	X, Y   float32
	DX, DY float32
	Mods   Mods // held now (a change mid-drag sends a DragMove)
	// DragEnd only: Cancelled (Escape); for a DragItem, the DropTarget it
	// was dropped on ("" none).
	Cancelled bool
	Target    string
}

// TextChanged reports a TextInput's new text after an edit.
type TextChanged struct {
	ID   string
	Text string
	// Edit is what it was before: for a web page's controls only
	// (WebControls), whose pages may yet refuse the edit.
	Edit *TextEdit
}

// TextEdit is a text control as it was before an edit: its text, and its
// selection (in runes).
type TextEdit struct {
	Was           string
	Anchor, Caret int
	// Compose is what an input method did, if it was one: Commit put in
	// place of what it was composing, or Preedit (which isn't in the
	// control's text) shown as what it is ("": nothing any more).
	Compose *WebComposition
}

// Submit reports Enter in a TextInput.
type Submit struct {
	ID   string
	Text string
}

// SplitChanged reports a Split's new ratio after its divider is dragged.
type SplitChanged struct {
	ID    string
	Ratio float32
}

func (Click) isEvent()        {}
func (Drag) isEvent()         {}
func (TextChanged) isEvent()  {}
func (Submit) isEvent()       {}
func (SplitChanged) isEvent() {}
func (KeyPress) isEvent()     {}
func (Resize) isEvent()       {}
func (Focus) isEvent()        {}
func (CloseRequest) isEvent() {}

// Dismiss asks the app to close the popover attached to the element ID:
// the user pressed outside it or pressed Escape.
type Dismiss struct{ ID string }

func (Dismiss) isEvent() {}

// ContextMenuOpened tells the app that the toolkit opened the context menu
// of the element ID (El.ContextMenu): a right click on it, or Shift+F10 or
// the Menu key while it (or something in it) had the keyboard. The app
// may select what was clicked, say; the menu's items send Clicks.
type ContextMenuOpened struct{ ID string }

func (ContextMenuOpened) isEvent() {}

func (WindowState) isEvent() {}
