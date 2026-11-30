// Package platform defines what gopu needs from a windowing system. Backends
// (internal/platform/wayland today; X11, Win32 and Cocoa later) deliver
// these events and implement Window.
//
// Positions and sizes are logical pixels relative to the window's surface
// (which, with gopu-drawn borders, includes the shadow margin). Scale gives
// the ratio of buffer (physical) pixels to logical ones.
package platform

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
)

// ConfigureEvent asks the window to take a size and state. W or H of 0
// means the window chooses. Serial must be passed to the next Present.
type ConfigureEvent struct {
	W, H       int
	State      uint32
	Decoration int
	Serial     uint32
}

type CloseEvent struct{}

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
)

// Buttons, as Linux input codes.
const (
	ButtonLeft   = 0x110
	ButtonRight  = 0x111
	ButtonMiddle = 0x112
)

type PointerEvent struct {
	Kind   PointerKind
	X, Y   float32
	Button uint32
	// ScrollX and ScrollY are scroll distances in logical pixels.
	ScrollX, ScrollY float32
}

// Modifier flags.
const (
	ModShift uint32 = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
)

type KeyEvent struct {
	Keysym  uint32 // an XKB keysym
	Text    string // the text the key types, if any
	Pressed bool
	Repeat  bool // a synthesized auto-repeat
	Mods    uint32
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
	SetCursor(Cursor)
	// Prepare makes the window's GL context current and readies the
	// buffer for a frame described by f; Present shows what was drawn.
	Prepare(f Frame) error
	Present() error
	Destroy()
}
