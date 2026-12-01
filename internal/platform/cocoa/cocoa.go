//go:build darwin

// Package cocoa is zeropoint's macOS backend: AppKit windows with an
// OpenGL 4.1 core context (NSOpenGLContext), drawn on Retina screens at
// their backing scale, with the system's title bar and border (zeropoint
// draws no frame of its own here yet).
//
// Not yet: popups (menus and popovers stay inside the window), the input
// method (keys type their characters; no dead keys or composition),
// drag and drop, a global menu, and drawing during a live resize.
//
// AppKit must be driven from the main thread: zeropoint locks its main
// goroutine to it.
package cocoa

/*
#cgo CFLAGS: -DGL_SILENCE_DEPRECATION -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework OpenGL
#include <stdlib.h>
#include "cp.h"
*/
import "C"

import (
	"errors"
	"sync"
	"time"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

var (
	_ platform.Window  = (*Window)(nil)
	_ platform.Display = (*Display)(nil)
)

// Display is the app's connection to AppKit. There's one per process.
type Display struct {
	windows map[uintptr]*Window
	nextID  uintptr
	pending []platform.Delivery
	primary string // the primary selection: macOS has none, so it's ours

	wakeMu sync.RWMutex
	open   bool
}

func errBuf() (*C.char, C.int) {
	const n = 256
	return (*C.char)(C.calloc(n, 1)), n
}

// Open starts AppKit. Call it on the main thread.
func Open() (*Display, error) {
	buf, n := errBuf()
	defer C.free(unsafe.Pointer(buf))
	if C.cp_open(buf, n) == 0 {
		return nil, errors.New("cocoa: " + C.GoString(buf))
	}
	return &Display{windows: map[uintptr]*Window{}, open: true}, nil
}

// Close closes the windows still open.
func (d *Display) Close() {
	d.wakeMu.Lock()
	d.open = false
	d.wakeMu.Unlock()
	for _, w := range d.windows {
		w.Destroy()
	}
}

// Wake makes Wait return early; safe from any goroutine.
func (d *Display) Wake() {
	d.wakeMu.RLock()
	defer d.wakeMu.RUnlock()
	if d.open {
		C.cp_wake()
	}
}

// Wait runs AppKit's event loop for up to timeout (forever if negative),
// returning once there are events.
func (d *Display) Wait(timeout time.Duration) ([]platform.Delivery, error) {
	d.pending = d.pending[:0]
	secs := -1.0
	if timeout >= 0 {
		secs = timeout.Seconds()
	}
	C.cp_wait(C.double(secs))
	var ev C.cp_event
	for C.cp_next_event(&ev) != 0 {
		d.translate(&ev)
	}
	return d.pending, nil
}

func (d *Display) deliver(id uintptr, e platform.Event) {
	if w := d.windows[id]; w != nil {
		d.pending = append(d.pending, platform.Delivery{Window: w, Event: e})
	}
}

func (d *Display) translate(ev *C.cp_event) {
	id := uintptr(ev.window)
	pos := func() (float32, float32) { return float32(ev.d0), float32(ev.d1) }
	switch ev._type {
	case C.CP_EV_CONFIGURE:
		d.deliver(id, platform.ConfigureEvent{
			W: int(ev.i0), H: int(ev.i1), Serial: uint32(ev.u0),
			State: uint32(ev.u1), Decoration: platform.DecorationServer,
		})
	case C.CP_EV_CLOSE:
		d.deliver(id, platform.CloseEvent{})
	case C.CP_EV_FRAME:
		d.deliver(id, platform.FrameEvent{})
	case C.CP_EV_SCALE:
		d.deliver(id, platform.ScaleEvent{Scale: float32(ev.d0)})
	case C.CP_EV_POINTER_ENTER:
		x, y := pos()
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerEnter, X: x, Y: y})
	case C.CP_EV_POINTER_LEAVE:
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerLeave})
	case C.CP_EV_POINTER_MOTION:
		x, y := pos()
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerMove, X: x, Y: y})
	case C.CP_EV_POINTER_BUTTON:
		k := platform.PointerRelease
		if ev.i0 != 0 {
			k = platform.PointerPress
		}
		d.deliver(id, platform.PointerEvent{Kind: k, Button: uint32(ev.u0)})
	case C.CP_EV_POINTER_AXIS:
		d.deliver(id, platform.PointerEvent{
			Kind:    platform.PointerScroll,
			ScrollX: float32(ev.d0), ScrollY: float32(ev.d1),
			Source:     platform.ScrollSource(ev.u0),
			ScrollStop: ev.i0 != 0,
			Time:       uint32(ev.u1),
		})
	case C.CP_EV_KEY:
		d.deliver(id, platform.KeyEvent{
			Keysym:    uint32(ev.u0),
			Unshifted: uint32(ev.u2),
			Code:      uint32(ev.u1),
			Text:      C.GoString(&ev.text[0]),
			Pressed:   ev.i0 != 0,
			Repeat:    ev.i1 != 0,
			Mods:      d.Mods(),
		})
	case C.CP_EV_FOCUS:
		d.deliver(id, platform.FocusEvent{Focused: ev.i0 != 0})
	}
}

// Mods is the keyboard's modifiers now: Command is Super, Option Alt.
func (d *Display) Mods() uint32 { return uint32(C.cp_mods()) }

// FractionalScaling: macOS's scales are whole (1 or 2).
func (d *Display) FractionalScaling() bool { return false }

func (d *Display) SetClipboard(text string, primary bool) {
	if primary {
		d.primary = text
		return
	}
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	C.cp_set_clipboard(cs)
}

// pasteboardTypes are the pasteboard's names for the MIME types
// SetClipboardData takes.
var pasteboardTypes = map[string]string{
	"image/png":  "public.png",
	"image/tiff": "public.tiff",
	"text/html":  "public.html",
	"text/plain": "public.utf8-plain-text",
}

func (d *Display) SetClipboardData(mime string, data []byte) {
	t, ok := pasteboardTypes[mime]
	if !ok || len(data) == 0 {
		return
	}
	ct := C.CString(t)
	defer C.free(unsafe.Pointer(ct))
	C.cp_set_clipboard_data(ct, unsafe.Pointer(&data[0]), C.int(len(data)))
}

func (d *Display) Clipboard(primary bool) (string, bool) {
	if primary {
		return d.primary, d.primary != ""
	}
	cs := C.cp_clipboard()
	if cs == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(cs))
	return C.GoString(cs), true
}

// NewWindow makes a window of w x h logical pixels; it appears with its
// first frame.
func (d *Display) NewWindow(w, h int, appID string) (platform.Window, error) {
	d.nextID++
	buf, n := errBuf()
	defer C.free(unsafe.Pointer(buf))
	cw := C.cp_window_create(C.uintptr_t(d.nextID), C.int(w), C.int(h), buf, n)
	if cw == nil {
		return nil, errors.New("cocoa: " + C.GoString(buf))
	}
	win := &Window{d: d, w: cw, id: d.nextID}
	d.windows[win.id] = win
	return win, nil
}

// Window is an NSWindow with an OpenGL context.
type Window struct {
	d  *Display
	w  *C.cp_window
	id uintptr
}

func (w *Window) SetTitle(title string) {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	C.cp_window_set_title(w.w, cs)
}

func (w *Window) SetMinSize(width, height int) {
	C.cp_window_set_min_size(w.w, C.int(width), C.int(height))
}

// StartMove drags the window with the pointer, from the last press.
func (w *Window) StartMove() { C.cp_window_start_move(w.w) }

// StartResize: the system's border resizes the window.
func (w *Window) StartResize(edges int) {}

func (w *Window) SetMaximized(on bool) { C.cp_window_set_maximized(w.w, cbool(on)) }
func (w *Window) Minimize()            { C.cp_window_minimize(w.w) }

// ShowWindowMenu: macOS has no window menu.
func (w *Window) ShowWindowMenu(x, y int) {}

func (w *Window) RequestAttention() { C.cp_window_request_attention(w.w) }

// ActivateToken: launchers on macOS activate the app themselves.
func (w *Window) ActivateToken(token string) {}

// RequestDecorations: the system's frame, always, for now; the window's
// ConfigureEvents say so.
func (w *Window) RequestDecorations(mode int) {}

// SetAppMenu: no DBus menus on macOS.
func (w *Window) SetAppMenu(service, path string) bool { return false }

func (w *Window) SetCursor(c platform.Cursor) { C.cp_window_set_cursor(w.w, C.int(c)) }

// SetTextInput: no input method yet.
func (w *Window) SetTextInput(platform.TextInputState) {}

// NewPopup: none yet; zeropoint draws its popovers inside the window.
func (w *Window) NewPopup(platform.PopupPlacement) (platform.Popup, error) {
	return nil, errors.New("cocoa: no popups yet")
}

// Prepare makes the window's context current for a frame of f's buffer
// size (the view's size at the window's backing scale).
func (w *Window) Prepare(f platform.Frame) error {
	if C.cp_window_prepare(w.w, C.int(f.BufferW), C.int(f.BufferH)) == 0 {
		return errors.New("cocoa: no drawable")
	}
	return nil
}

// Present shows the frame; a FrameEvent follows, as the swap (with
// vsync) paces it.
func (w *Window) Present() error {
	C.cp_window_present(w.w)
	return nil
}

func (w *Window) Destroy() {
	if w.w == nil {
		return
	}
	delete(w.d.windows, w.id)
	C.cp_window_destroy(w.w)
	w.w = nil
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}
