// Package platform defines what zeropoint needs from a windowing system. Backends
// (internal/platform/wayland and cocoa today; X11 and Win32 later) deliver
// these events and implement Window.
//
// Positions and sizes are logical pixels relative to the window's surface
// (which, with zeropoint-drawn borders, includes the shadow margin). Scale gives
// the ratio of buffer (physical) pixels to logical ones.
package platform

import (
	"time"
	"unsafe"
)

// Event is one of the *Event types below.
type Event interface{ isEvent() }

// State flags in ConfigureEvent.
const (
	StateMaximized uint32 = 1 << iota
	StateFullscreen
	StateResizing
	StateActivated
	StateTiledLeft
	StateTiledRight
	StateTiledTop
	StateTiledBottom
	StateSuspended
)

// StateTiled is any tiled edge.
const StateTiled = StateTiledLeft | StateTiledRight | StateTiledTop | StateTiledBottom

// Decoration modes.
const (
	DecorationClient = 1 // the toolkit draws the borders
	DecorationServer = 2 // the compositor draws them
	// DecorationTitlebar: the toolkit draws the title bar, the system the
	// border, shadow and rounded corners round it (macOS's windows with
	// their content under a hidden title bar). Asked for as
	// DecorationClient.
	DecorationTitlebar = 3
	// DecorationControls: the toolkit's title bar, as with
	// DecorationTitlebar, with the system's window controls (macOS's
	// traffic lights) in it, where the toolkit leaves room for them
	// (NativeControls). Asked for, a platform without them gives
	// DecorationClient.
	DecorationControls = 4
)

// ConfigureEvent asks the window to take a size and state. W or H of 0
// means the window chooses. Serial must be passed to the next Present.
type ConfigureEvent struct {
	W, H       int
	State      uint32
	Decoration int
	Serial     uint32
}

type CloseEvent struct{ Quitting bool } // Quitting: the app's quit, not the window's close

// FrameEvent says the compositor is ready for a new frame.
type FrameEvent struct{}

type ScaleEvent struct{ Scale float32 }

type PointerKind uint8

const (
	PointerEnter PointerKind = iota
	PointerLeave
	PointerMove
	PointerPress
	PointerRelease
	PointerScroll
	PointerRelative // it moved while locked (PointerLocker): DX, DY
	PointerUnlocked // the system ended the lock
)

// Buttons, as Linux input codes.
const (
	ButtonLeft   = 0x110
	ButtonRight  = 0x111
	ButtonMiddle = 0x112
	ButtonSide   = 0x113 // Back, on most mice
	ButtonExtra  = 0x114 // and Forward
	ButtonFwd    = 0x115
	ButtonBack   = 0x116
)

type PointerEvent struct {
	Kind   PointerKind
	X, Y   float32
	Button uint32
	// ScrollX and ScrollY are scroll distances in logical pixels.
	ScrollX, ScrollY float32
	// Source is the device behind a scroll; ScrollStop marks the end of a
	// touchpad gesture (fingers lifted), which may start kinetic
	// scrolling. Time is the event's timestamp in milliseconds.
	Source     ScrollSource
	ScrollStop bool
	Time       uint32
	// DX and DY are how far a locked pointer moved, in logical pixels;
	// RawDX and RawDY that before the system's acceleration.
	DX, DY, RawDX, RawDY float32
}

// ScrollSource is what produced a scroll.
type ScrollSource uint8

const (
	SourceUnknown    ScrollSource = iota
	SourceWheel                   // discrete wheel steps
	SourceFinger                  // a touchpad: continuous, with a stop at the end
	SourceContinuous              // e.g. a trackpoint: continuous, no stop
)

// Modifier flags.
const (
	ModShift uint32 = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
)

// What's locked, or held besides the modifiers (KeyEvent.Locks).
const (
	LockCaps uint32 = 1 << iota
	LockNum
	LockAltGr
)

type KeyEvent struct {
	Keysym    uint32 // an XKB keysym
	Unshifted uint32 // the keysym with no modifiers
	Code      uint32 // the evdev scancode: the physical key
	Char      rune   // the character Keysym is, if any, where the system says
	Text      string // the text the key types, if any
	Pressed   bool
	Repeat    bool // a synthesized auto-repeat
	Mods      uint32
	Locks     uint32 // LockCaps…
}

type FocusEvent struct{ Focused bool }

func (ConfigureEvent) isEvent() {}
func (CloseEvent) isEvent()     {}
func (FrameEvent) isEvent()     {}
func (ScaleEvent) isEvent()     {}
func (PointerEvent) isEvent()   {}
func (KeyEvent) isEvent()       {}
func (FocusEvent) isEvent()     {}

// Resize edges for Window.StartResize.
const (
	EdgeTop         = 1
	EdgeBottom      = 2
	EdgeLeft        = 4
	EdgeTopLeft     = 5
	EdgeBottomLeft  = 6
	EdgeRight       = 8
	EdgeTopRight    = 9
	EdgeBottomRight = 10
)

// Cursor shapes.
type Cursor uint8

const (
	CursorDefault Cursor = iota
	CursorPointer
	CursorText
	CursorMove
	CursorResizeN
	CursorResizeS
	CursorResizeE
	CursorResizeW
	CursorResizeNE
	CursorResizeNW
	CursorResizeSE
	CursorResizeSW
	CursorResizeCol
	CursorResizeRow
	CursorContextMenu
	CursorHelp
	CursorProgress
	CursorWait
	CursorCell
	CursorCrosshair
	CursorVerticalText
	CursorAlias
	CursorCopy
	CursorNoDrop
	CursorNotAllowed
	CursorGrab
	CursorGrabbing
	CursorAllScroll
	CursorZoomIn
	CursorZoomOut
	CursorResizeEW
	CursorResizeNS
	CursorResizeNWSE
	CursorResizeNESW
	CursorNone // not to be seen
)

// Frame is what Present needs to show a frame.
type Frame struct {
	// Serial acknowledges a ConfigureEvent (0 if none is pending).
	Serial uint32
	// SurfaceW and SurfaceH are the surface size in logical pixels;
	// BufferW and BufferH the size of the rendered buffer.
	SurfaceW, SurfaceH int
	BufferW, BufferH   int
	// IntScale is the buffer scale to use when the compositor has no
	// fractional scaling.
	IntScale int
	// Geometry is the visible window within the surface (excluding
	// shadows); Input the part of the surface that takes pointer input.
	Geometry, Input [4]int
	// Glass is where the windowing system should blur what's behind the
	// window (where the toolkit left it transparent), in logical surface
	// coordinates; a GlassWindow applies it with the frame.
	Glass []GlassRegion
}

// GlassRegion is a rounded rectangle of glass, and its material
// (zeropoint.Material: 1 sidebar, 2 window, 3 title bar, 4 header,
// 5 menu, 6 popover, 7 HUD).
type GlassRegion struct {
	X, Y, W, H float32
	Radii      [4]float32 // top left, top right, bottom right, bottom left
	Material   int
}

// GlassWindow is a window whose windowing system can blur what's behind
// it (Frame.Glass): GlassSupported reports whether it does now.
type GlassWindow interface {
	GlassSupported() bool
}

// ClipData is what's on the clipboard, in one of its types.
type ClipData struct {
	MIME string
	Data []byte
}

// Display is a connection to the windowing system: it makes windows,
// waits for their events, and holds what's shared between them (the
// clipboard, the keyboard's modifiers). It's driven from one OS thread.
type Display interface {
	// NewWindow makes a toplevel window of w x h logical pixels; appID
	// names the app's desktop file, for the compositor.
	NewWindow(w, h int, appID string) (Window, error)
	// Wait returns the events that have arrived, waiting up to timeout
	// for one (negative: until one comes, or Wake).
	Wait(timeout time.Duration) ([]Delivery, error)
	// Wake makes a Wait return early; it's safe from any goroutine.
	Wake()
	// Mods is the keyboard's modifiers now (zeropoint's Mod flags).
	Mods() uint32
	SetClipboard(text string, primary bool)
	// SetClipboardData puts one thing on the clipboard, in each of the
	// types given.
	SetClipboardData(items []ClipData)
	// ClipboardTypes are the MIME types of what's on the clipboard, and
	// ClipboardData what it is in one of them.
	ClipboardTypes() []string
	ClipboardData(mime string) ([]byte, bool)
	// Clipboard is the clipboard's (or primary selection's) text.
	Clipboard(primary bool) (string, bool)
	// FractionalScaling reports whether windows may have non-integer
	// scales (else Frame.IntScale is used).
	FractionalScaling() bool
	Close()
}

// NativeControls is a window whose system window controls sit in the
// toolkit's title bar (DecorationControls): the toolkit leaves room of
// ControlsSize and says where it is, in logical surface coordinates
// (show false: nowhere, they're hidden).
type NativeControls interface {
	ControlsSize() (w, h int)
	PlaceControls(x, y int, show bool)
}

// ToolbarWindow is a window whose frame is drawn differently with a
// toolbar (macOS 26 rounds its corners more): the toolkit says whether
// its own title bar is a toolbar.
type ToolbarWindow interface {
	SetToolbar(on bool)
}

// LiveDisplay is a display whose windowing system can hold the event
// loop in a modal loop of its own, as macOS's does while a window is
// resized: from within Wait it calls live with the events so far, for
// the app to handle them and draw (the window following the pointer
// rather than freezing until the button is let go).
type LiveDisplay interface {
	SetLive(live func([]Delivery))
}

// Delivery is an event for one window.
type Delivery struct {
	Window Window
	Event  Event
}

// ScreenInfo is the monitor a window is on, in logical pixels, and the
// part of it windows may use (all of it where the system doesn't say:
// Wayland's clients aren't told about panels); Count is how many
// monitors there are.
type ScreenInfo struct {
	W, H                           int
	AvailX, AvailY, AvailW, AvailH int
	Count                          int
}

// ScreenWindow is a Window that knows its monitor (false: not yet).
type ScreenWindow interface {
	Screen() (ScreenInfo, bool)
}

// Fullscreener is a Window that can fill the screen.
type Fullscreener interface {
	SetFullscreen(on bool)
}

// PointerLocker is a Window that can lock the pointer: hidden, and kept
// where it is, its moves coming as PointerRelative, till it's let go (on
// false), or the system lets it go (PointerUnlocked: the window lost the
// focus, say). ok: it can; raw: it tells moves without acceleration.
type PointerLocker interface {
	LockPointer(on bool) (ok, raw bool)
}

// KeepAwaker is a Window that can keep the screen from dimming, sleeping
// or locking while it's shown: KeepAwake reports whether it can.
type KeepAwaker interface {
	KeepAwake(on bool) bool
}

// Window is a native toplevel window with a GL context.
type Window interface {
	SetTitle(string)
	SetMinSize(w, h int)
	StartMove()
	StartResize(edges int)
	SetMaximized(bool)
	Minimize()
	ShowWindowMenu(x, y int)
	// RequestAttention marks the window as wanting attention (where the
	// compositor supports it); ActivateToken focuses it with a token a
	// launcher gave.
	RequestAttention()
	ActivateToken(token string)
	// RequestDecorations asks for the compositor's frame
	// (DecorationServer) or none (DecorationClient); the next
	// ConfigureEvent says which it's drawing.
	RequestDecorations(mode int)
	// SetAppMenu tells the desktop where the window's menu bar is
	// exported on DBus (com.canonical.dbusmenu; an empty service: none),
	// for a global menu. It reports whether the desktop has a use for it.
	SetAppMenu(service, path string) bool
	SetCursor(Cursor)
	// SetTextInput describes the focused text field to the input method
	// (or, with Enabled false, says there is none).
	SetTextInput(TextInputState)
	// NewPopup makes a surface the compositor places beside the window
	// (xdg_popup), which may extend past it. Its events arrive as
	// PopupEvents for this window. It fails where popups aren't supported.
	NewPopup(PopupPlacement) (Popup, error)
	// Prepare makes the window's GL context current and readies the
	// buffer for a frame described by f; Present shows what was drawn.
	Prepare(f Frame) error
	Present() error
	Destroy()
}

// TextInputState describes a focused text field to the input method.
type TextInputState struct {
	Enabled bool
	// Text around the caret (UTF-8, at most 4000 bytes); Cursor and Anchor
	// are byte offsets into it (equal without a selection).
	Text           string
	Cursor, Anchor int
	FromIME        bool // the last change came from the input method
	Multiline      bool
	Caret          [4]int // the caret's rectangle, in logical surface coordinates
}

// TextInputFocusEvent reports that the input method can (In) or can no
// longer serve the window; the window should describe its focused field
// again after it gets In.
type TextInputFocusEvent struct{ In bool }

// IMEEvent is one update from the input method, applied in this order:
// delete DeleteBefore and DeleteAfter bytes around the caret, insert
// Commit, then show Preedit (the composition in progress) at the caret,
// with the caret PreeditCursor bytes into it (-1 to hide the caret).
type IMEEvent struct {
	DeleteBefore, DeleteAfter int
	Commit                    string
	Preedit                   string
	PreeditCursor             int
}

// DropKind is what a drag offers that the window can take.
type DropKind int

const (
	DropNone  DropKind = iota
	DropFiles          // text/uri-list
	DropText
)

// DropPhase is where a drag is.
type DropPhase int

const (
	DropEnter DropPhase = iota + 1
	DropMove
	DropLeave
	DropDone // dropped: Data has what was dropped
)

// DropEvent is a drag from another app over the window, and its drop.
// X, Y are in surface coordinates (Enter and Move). Data is the dropped
// text, or for files their URI list (Done; and for files, if it could be
// had so soon, Enter).
type DropEvent struct {
	Phase DropPhase
	Kind  DropKind
	X, Y  float32
	Data  string
}

func (DropEvent) isEvent() {}

// DropAnswerer is a Window that can say whether what's dragged over it
// would be taken where it is, for the drag to show: until it's told, it
// would be.
type DropAnswerer interface {
	AnswerDrop(ok bool)
}

// GPUSurface is a window or popup drawn by a renderer of its own surface's
// kind (on macOS, Metal's, into a CAMetalLayer), not through a GL context
// the platform makes current: Surface is it (nil: drawn with GL).
type GPUSurface interface {
	Surface() unsafe.Pointer
}

// DragSource is a window that can start a drag to other apps (or
// itself), from the button press held now: StartDragOut reports whether
// it did. Its end comes as a DragOutEvent.
type DragSource interface {
	StartDragOut(d DragOut) bool
}

// DragOut is what a drag out offers: files (local paths; also offered
// as text, a path a line) or text.
type DragOut struct {
	Files []string
	Text  string
}

// DragImager is a window whose drags out can show a picture, given once
// it's drawn: pix is RGBA, premultiplied, top row first, w×h physical
// pixels at scale, the pointer at hx, hy in it.
type DragImager interface {
	SetDragImage(pix []byte, w, h, hx, hy int, scale float32)
}

// DragOutEvent is a drag out's end: Done, it was dropped where it was
// taken.
type DragOutEvent struct{ Done bool }

func (DragOutEvent) isEvent()        {}
func (TextInputFocusEvent) isEvent() {}
func (IMEEvent) isEvent()            {}

// CursorPicture is a picture for the pointer: W×H premultiplied RGBA
// pixels, top row first, shown ShownW×ShownH logical pixels big with the
// pointer's place at (HotX, HotY) of those. ID tells them apart.
type CursorPicture struct {
	ID             uint32
	Pix            []byte
	W, H           int
	ShownW, ShownH int
	HotX, HotY     int
}

// CursorPicturer is a window or popup whose pointer may be a picture, till
// SetCursor's next called.
type CursorPicturer interface {
	SetCursorPicture(CursorPicture)
}

// Popup is a surface placed by the compositor relative to its window: for
// menus and popovers that may extend past the window.
type Popup interface {
	Prepare(f Frame) error
	Present() error
	SetCursor(Cursor)
	// Reposition asks for a new placement (or size); false means the
	// compositor can't, and the caller should make a new popup.
	Reposition(PopupPlacement) bool
	Destroy()
}

// Popup sides.
const (
	SideBelow = iota
	SideAbove
	SideRight
	SideLeft
)

// PopupPlacement says where a popup goes: beside Anchor (x, y, w, h in
// logical pixels relative to the window's geometry), on Side at Gap
// pixels, flipped or slid by the compositor to stay on screen. W and H are
// the popup's geometry size. Grab makes it a menu-style popup with the
// keyboard, dismissed when the user clicks another application.
type PopupPlacement struct {
	Anchor    [4]int
	W, H      int
	Side, Gap int
	Grab      bool
}

// PopupEvent is an event for one of a window's popups. Pointer
// coordinates in it are relative to the popup's surface.
type PopupEvent struct {
	Popup Popup
	Event Event
}

// PopupConfigureEvent places a popup: X, Y are its geometry's position
// relative to the parent window's geometry, W, H its size. Ack it with
// Serial in the next Frame.
type PopupConfigureEvent struct {
	X, Y, W, H int
	Serial     uint32
}

// PopupDoneEvent says the compositor dismissed the popup (the user
// clicked elsewhere); destroy it.
type PopupDoneEvent struct{}

func (PopupEvent) isEvent()          {}
func (PopupConfigureEvent) isEvent() {}
func (PopupDoneEvent) isEvent()      {}
