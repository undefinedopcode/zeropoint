//go:build linux

// Package wayland is zeropoint's Wayland backend: xdg-shell toplevels with an
// OpenGL ES 3 context through EGL, fractional scaling (fractional-scale-v1
// with viewporter, falling back to integer buffer scales), xdg-decoration,
// cursor-shape-v1 cursors and xkbcommon keyboards.
//
// Everything here must be used from one OS thread: the one that called
// Open (see runtime.LockOSThread). Only Display.Wake may be called from
// other goroutines.
package wayland

/*
#cgo pkg-config: wayland-client wayland-egl egl glesv2 xkbcommon
#include <stdlib.h>
#include "gp.h"
#include "proto_cursor-shape-v1.h"
#include "proto_xdg-activation-v1.h"
*/
import "C"

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/platform/atspi"
)

// Display is a connection to the compositor.
type Display struct {
	d *C.gp_display
	// Held by Wake (any goroutine) and Close, so a wake can't reach a
	// display closed under it: a terminal's reader may wake the app as
	// its window closes.
	wakeMu sync.RWMutex

	windows map[uintptr]*Window
	nextID  uintptr
	mods    uint32
	locks   uint32 // platform.LockCaps…

	idle     map[uint32]func(bool) // idle watches, by id
	idleNext uint32

	// Accessibility (AT-SPI): the bridge, made with the first window, and
	// clients' requests, from its goroutines, for the next Wait.
	a11y      *atspi.Bridge
	a11yMu    sync.Mutex
	a11yQueue []Delivery
	a11yWins  []*Window // the windows with frames (under a11yMu)

	// Key repeat, synthesized here since Wayland leaves it to clients.
	repeatRate, repeatDelay int // keys/s, ms
	repeatKey               platform.KeyEvent
	repeatCode              uint32
	repeatWin               uintptr
	repeatAt                time.Time
	repeating               bool

	pending []Delivery

	fromFrame, fromFrameKnown bool // glassFromFrame
}

// Delivery is an event for one window.
type Delivery = platform.Delivery

func errBuf() (*C.char, C.int) {
	const n = 256
	return (*C.char)(C.calloc(n, 1)), n
}

// Open connects to $WAYLAND_DISPLAY and sets up EGL.
func Open() (*Display, error) {
	buf, n := errBuf()
	defer C.free(unsafe.Pointer(buf))
	d := C.gp_open(buf, n)
	if d == nil {
		return nil, errors.New("wayland: " + C.GoString(buf))
	}
	return &Display{d: d, windows: map[uintptr]*Window{}, repeatRate: 25, repeatDelay: 600}, nil
}

// Close destroys every window and disconnects.
func (d *Display) Close() {
	d.wakeMu.Lock()
	defer d.wakeMu.Unlock()
	if d.d != nil {
		C.gp_close(d.d)
		d.d = nil
	}
	if d.a11y != nil {
		d.a11y.Close()
	}
}

// SetClipboard puts text on the clipboard, or with primary on the primary
// selection (what middle-click pastes).
func (d *Display) SetClipboard(text string, primary bool) {
	cs := C.CString(text)
	C.gp_set_clipboard(d.d, cbool(primary), cs, C.int(len(text)))
	C.free(unsafe.Pointer(cs))
}

// SetClipboardData puts what's in items, one thing in several types, on
// the clipboard.
func (d *Display) SetClipboardData(items []platform.ClipData) {
	C.gp_clipboard_begin(d.d)
	for _, it := range items {
		cm := C.CString(it.MIME)
		var p *C.char
		if len(it.Data) > 0 {
			p = (*C.char)(C.CBytes(it.Data))
		}
		C.gp_clipboard_add(d.d, cm, p, C.int(len(it.Data)))
		C.free(unsafe.Pointer(p))
		C.free(unsafe.Pointer(cm))
	}
	C.gp_clipboard_commit(d.d)
}

// ClipboardTypes are the clipboard's MIME types.
func (d *Display) ClipboardTypes() []string {
	p := C.gp_clipboard_types(d.d)
	if p == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(p))
	return strings.Split(strings.TrimSpace(C.GoString(p)), "\n")
}

// ClipboardData is the clipboard's data of type mime. It may block
// briefly while another application sends it.
func (d *Display) ClipboardData(mime string) ([]byte, bool) {
	cm := C.CString(mime)
	defer C.free(unsafe.Pointer(cm))
	var n C.int
	p := C.gp_clipboard_get(d.d, cm, &n)
	if p == nil {
		return nil, false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoBytes(unsafe.Pointer(p), n), true
}

// Clipboard is the clipboard's (or primary selection's) text, if any. It
// may block briefly while another application sends it.
func (d *Display) Clipboard(primary bool) (string, bool) {
	var n C.int
	p := C.gp_get_clipboard(d.d, cbool(primary), &n)
	if p == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoStringN(p, n), true
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Mods are the keyboard modifiers currently held.
func (d *Display) Mods() uint32 { return d.mods }

var _ platform.IdleWatcher = (*Display)(nil)

// WatchIdle says when the user's been idle for after, and when they're
// back (platform.IdleWatcher).
func (d *Display) WatchIdle(after time.Duration, f func(idle bool)) (stop func(), ok bool) {
	d.idleNext++
	id := d.idleNext
	if C.gp_idle_watch(d.d, C.uint32_t(id), C.uint32_t(after.Milliseconds())) == 0 {
		return func() {}, false
	}
	if d.idle == nil {
		d.idle = map[uint32]func(bool){}
	}
	d.idle[id] = f
	return func() {
		if d.idle[id] != nil {
			delete(d.idle, id)
			C.gp_idle_unwatch(d.d, C.uint32_t(id))
		}
	}, true
}

// FractionalScaling reports whether the compositor supports fractional
// scales (otherwise scales are whole numbers).
func (d *Display) FractionalScaling() bool { return C.gp_has_fractional_scale(d.d) != 0 }

// Wake interrupts a Wait; it may be called from any goroutine, even
// during or after Close (when it does nothing).
func (d *Display) Wake() {
	d.wakeMu.RLock()
	defer d.wakeMu.RUnlock()
	if d.d != nil {
		C.gp_wake(d.d)
	}
}

// Wait blocks for up to timeout (forever if negative) until there are
// events, then collects them; it returns early when woken.
func (d *Display) Wait(timeout time.Duration) ([]Delivery, error) {
	d.pending = d.pending[:0]
	if d.repeating {
		until := time.Until(d.repeatAt)
		if until < 0 {
			until = 0
		}
		if timeout < 0 || until < timeout {
			timeout = until
		}
	}
	ms := -1
	if timeout >= 0 {
		ms = int((timeout + time.Millisecond - 1) / time.Millisecond)
	}
	if C.gp_wait(d.d, C.int(ms)) < 0 {
		return nil, errors.New("wayland: connection lost")
	}
	var ev C.gp_event
	for C.gp_next_event(d.d, &ev) != 0 {
		d.translate(&ev)
	}
	d.repeatTick()
	d.a11yMu.Lock()
	d.pending = append(d.pending, d.a11yQueue...)
	d.a11yQueue = d.a11yQueue[:0]
	d.a11yMu.Unlock()
	return d.pending, nil
}

// a11yAct queues an accessibility client's request (on a bus goroutine).
func (d *Display) a11yAct(aw *atspi.Win, e platform.A11yActionEvent) {
	d.a11yMu.Lock()
	for _, w := range d.a11yWins {
		if w.a11y == aw {
			d.a11yQueue = append(d.a11yQueue, Delivery{Window: w, Event: e})
		}
	}
	d.a11yMu.Unlock()
	d.Wake()
}

func (d *Display) deliver(id uintptr, e platform.Event) {
	w := d.windows[id]
	switch {
	case w == nil:
	case w.owner != nil:
		d.pending = append(d.pending, Delivery{Window: w.owner, Event: platform.PopupEvent{Popup: w, Event: e}})
	default:
		d.pending = append(d.pending, Delivery{Window: w, Event: e})
	}
}

func (d *Display) translate(ev *C.gp_event) {
	id := uintptr(ev.window)
	pos := func() (float32, float32) { return float32(ev.d0), float32(ev.d1) }
	switch ev._type {
	case C.GP_EV_IDLE:
		if f := d.idle[uint32(ev.u0)]; f != nil {
			f(ev.i0 != 0)
		}
	case C.GP_EV_CONFIGURE:
		if w := d.windows[id]; w != nil && w.a11y != nil {
			w.a11y.SetActive(uint32(ev.u1)&platform.StateActivated != 0)
		}
		d.deliver(id, platform.ConfigureEvent{
			W: int(ev.i0), H: int(ev.i1), Serial: uint32(ev.u0),
			State: uint32(ev.u1), Decoration: int(ev.u2),
		})
	case C.GP_EV_CLOSE:
		d.deliver(id, platform.CloseEvent{})
	case C.GP_EV_FRAME:
		d.deliver(id, platform.FrameEvent{})
	case C.GP_EV_SCALE:
		d.deliver(id, platform.ScaleEvent{Scale: float32(ev.d0)})
	case C.GP_EV_POINTER_ENTER:
		x, y := pos()
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerEnter, X: x, Y: y})
	case C.GP_EV_POINTER_LEAVE:
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerLeave})
	case C.GP_EV_POINTER_MOTION:
		x, y := pos()
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerMove, X: x, Y: y})
	case C.GP_EV_POINTER_RELATIVE:
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerRelative, DX: float32(ev.d0), DY: float32(ev.d1),
			RawDX: float32(ev.d2), RawDY: float32(ev.d3)})
	case C.GP_EV_POINTER_UNLOCKED:
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerUnlocked})
	case C.GP_EV_POINTER_BUTTON:
		k := platform.PointerRelease
		if ev.i0 != 0 {
			k = platform.PointerPress
		}
		d.deliver(id, platform.PointerEvent{Kind: k, Button: uint32(ev.u0)})
	case C.GP_EV_POINTER_AXIS:
		d.deliver(id, platform.PointerEvent{
			Kind:    platform.PointerScroll,
			ScrollX: float32(ev.d0), ScrollY: float32(ev.d1),
			Source:     platform.ScrollSource(ev.u0),
			ScrollStop: ev.i0 != 0,
			Time:       uint32(ev.u1),
		})
	case C.GP_EV_POPUP_CONFIGURE:
		d.deliver(id, platform.PopupConfigureEvent{
			X: int(ev.i0), Y: int(ev.i1), W: int(ev.d0), H: int(ev.d1), Serial: uint32(ev.u0),
		})
	case C.GP_EV_POPUP_DONE:
		d.deliver(id, platform.PopupDoneEvent{})
	case C.GP_EV_TEXT_INPUT_ENTER, C.GP_EV_TEXT_INPUT_LEAVE:
		d.deliver(id, platform.TextInputFocusEvent{In: ev._type == C.GP_EV_TEXT_INPUT_ENTER})
	case C.GP_EV_DND:
		x, y := pos()
		e := platform.DropEvent{Phase: platform.DropPhase(ev.u0), Kind: platform.DropKind(ev.i0), X: x, Y: y}
		if ev.s0 != nil {
			e.Data = C.GoString(ev.s0)
			C.free(unsafe.Pointer(ev.s0))
		}
		d.deliver(id, e)
	case C.GP_EV_DRAGOUT:
		d.deliver(id, platform.DragOutEvent{Done: ev.i0 != 0})
	case C.GP_EV_IME:
		e := platform.IMEEvent{
			DeleteBefore: int(ev.u0), DeleteAfter: int(ev.u1),
			PreeditCursor: int(ev.i0),
		}
		if ev.s0 != nil {
			e.Preedit = C.GoString(ev.s0)
			C.free(unsafe.Pointer(ev.s0))
		}
		if ev.s1 != nil {
			e.Commit = C.GoString(ev.s1)
			C.free(unsafe.Pointer(ev.s1))
		}
		if e.Preedit == "" {
			e.PreeditCursor = -1
		}
		d.deliver(id, e)
	case C.GP_EV_KEY:
		k := platform.KeyEvent{
			Keysym:    uint32(ev.u0),
			Unshifted: uint32(ev.u2),
			Code:      uint32(ev.u1) - 8,
			Char:      rune(ev.i2),
			Text:      C.GoString(&ev.text[0]),
			Pressed:   ev.i0 != 0,
			Mods:      d.mods,
			Locks:     d.locks,
		}
		code := uint32(ev.u1)
		if k.Pressed && ev.i1 != 0 && d.repeatRate > 0 {
			d.repeating, d.repeatKey, d.repeatCode, d.repeatWin = true, k, code, id
			d.repeatKey.Repeat = true
			d.repeatAt = time.Now().Add(time.Duration(d.repeatDelay) * time.Millisecond)
		} else if !k.Pressed && code == d.repeatCode {
			d.repeating = false
		}
		d.deliver(id, k)
	case C.GP_EV_KEYBOARD_ENTER:
		d.deliver(id, platform.FocusEvent{Focused: true})
	case C.GP_EV_KEYBOARD_LEAVE:
		d.repeating = false
		d.deliver(id, platform.FocusEvent{Focused: false})
	case C.GP_EV_MODIFIERS:
		d.mods, d.locks = uint32(ev.u0), uint32(ev.u1)
		d.repeatKey.Mods, d.repeatKey.Locks = d.mods, d.locks
	case C.GP_EV_REPEAT_INFO:
		d.repeatRate, d.repeatDelay = int(ev.i0), int(ev.i1)
		if d.repeatRate <= 0 {
			d.repeating = false
		}
	}
}

func (d *Display) repeatTick() {
	if !d.repeating {
		return
	}
	now := time.Now()
	interval := time.Second / time.Duration(d.repeatRate)
	for !d.repeatAt.After(now) {
		d.deliver(d.repeatWin, d.repeatKey)
		d.repeatAt = d.repeatAt.Add(interval)
	}
}

// Window is an xdg-shell toplevel, or a popup (with an owner).
type Window struct {
	d     *Display
	w     *C.gp_window
	id    uintptr
	a11y  *atspi.Win // its frame, for accessibility clients (not a popup's)
	owner *Window    // for popups: the toplevel whose events carry ours
	glass []int32    // the blur region set last (platform.GlassRects)
	gbuf  []int32
}

// GlassSupported reports whether the compositor blurs behind windows now.
// Screen is the monitor the window's on (platform.ScreenWindow).
func (w *Window) Screen() (platform.ScreenInfo, bool) {
	var sw, sh, n C.int
	if C.gp_window_screen(w.w, &sw, &sh, &n) == 0 {
		return platform.ScreenInfo{}, false
	}
	return platform.ScreenInfo{W: int(sw), H: int(sh), AvailW: int(sw), AvailH: int(sh), Count: int(n)}, true
}

func (w *Window) GlassSupported() bool { return C.gp_glass_supported(w.w) != 0 }

// setGlass sets the blur region to the frame's glass, if it changed.
func (w *Window) setGlass(f platform.Frame) {
	gs := f.Glass
	if len(gs) > 0 && w.d.glassFromFrame() { // (kwin.go)
		gs = slices.Clone(gs)
		for i := range gs {
			gs[i].X -= float32(f.Geometry[0])
			gs[i].Y -= float32(f.Geometry[1])
		}
	}
	w.gbuf = platform.GlassRects(gs, 2, w.gbuf)
	if slices.Equal(w.gbuf, w.glass) {
		return
	}
	w.glass = append(w.glass[:0], w.gbuf...)
	var p *C.int
	if len(w.glass) > 0 {
		p = (*C.int)(unsafe.Pointer(&w.glass[0]))
	}
	C.gp_window_set_glass(w.w, p, C.int(len(w.glass)/4))
}

var (
	_ platform.Window  = (*Window)(nil)
	_ platform.Display = (*Display)(nil)
)

// NewWindow creates a toplevel of about w x h logical pixels; it is shown
// on the first Present after its first ConfigureEvent.
func (d *Display) NewWindow(w, h int, appID string) (platform.Window, error) {
	return d.NewWindowAt(w, h, appID, platform.Spot{})
}

var _ platform.PlaceKeeper = (*Display)(nil)

// OpenSession has the compositor keep the windows' places
// (platform.PlaceKeeper).
func (d *Display) OpenSession(id string) {
	cs := C.CString(id)
	defer C.free(unsafe.Pointer(cs))
	C.gp_session_open(d.d, cs)
}

// SessionID is the session's, to go on with next time.
func (d *Display) SessionID() string {
	if p := C.gp_session_id(d.d); p != nil {
		return C.GoString(p)
	}
	return ""
}

// Monitors are the monitors there are.
func (d *Display) Monitors() []platform.Monitor {
	var l []platform.Monitor
	for i := 0; ; i++ {
		var x, y, w, h C.int
		var name *C.char
		if C.gp_output_at(d.d, C.int(i), &x, &y, &w, &h, &name) == 0 {
			return l
		}
		l = append(l, platform.Monitor{Name: C.GoString(name), X: int(x), Y: int(y), W: int(w), H: int(h)})
	}
}

// Leave has the compositor keep where w is as name's; only it knows where
// that is.
func (w *Window) Leave(name string) (platform.Spot, bool) {
	if w.w != nil {
		cs := C.CString(name)
		defer C.free(unsafe.Pointer(cs))
		C.gp_window_leave(w.w, cs)
	}
	return platform.Spot{}, false
}

// NewWindowAt is NewWindow, where the window called at.Name was left.
func (d *Display) NewWindowAt(w, h int, appID string, at platform.Spot) (platform.Window, error) {
	d.nextID++
	buf, n := errBuf()
	defer C.free(unsafe.Pointer(buf))
	place := C.CString(at.Name)
	defer C.free(unsafe.Pointer(place))
	cw := C.gp_window_create(d.d, C.uintptr_t(d.nextID), C.int(w), C.int(h), place, buf, n)
	if cw == nil {
		return nil, errors.New("wayland: " + C.GoString(buf))
	}
	win := &Window{d: d, w: cw, id: d.nextID}
	d.windows[win.id] = win
	if os.Getenv("NO_AT_BRIDGE") != "1" { // as GTK's
		if d.a11y == nil {
			name := appID
			if name == "" {
				name = filepath.Base(os.Args[0])
			}
			d.a11y = atspi.Open(name, d.a11yAct)
		}
		win.a11y = d.a11y.NewWindow(appID) // till it has a title
		d.a11yMu.Lock()
		d.a11yWins = append(d.a11yWins, win)
		d.a11yMu.Unlock()
	}
	if appID != "" {
		cs := C.CString(appID)
		C.gp_window_set_app_id(cw, cs)
		C.free(unsafe.Pointer(cs))
	}
	return win, nil
}

// NewPopup makes an xdg_popup beside w (a toplevel, or a popup: a
// submenu's beside its menu).
func (w *Window) NewPopup(p platform.PopupPlacement) (platform.Popup, error) {
	d := w.d
	d.nextID++
	buf, n := errBuf()
	defer C.free(unsafe.Pointer(buf))
	a := p.Anchor
	cw := C.gp_popup_create(w.w, C.uintptr_t(d.nextID), C.int(a[0]), C.int(a[1]), C.int(a[2]), C.int(a[3]),
		C.int(p.W), C.int(p.H), C.int(p.Side), C.int(p.Gap), cbool(p.Grab), buf, n)
	if cw == nil {
		return nil, errors.New("wayland: " + C.GoString(buf))
	}
	top := w // a popup's events go with its toplevel's, a submenu's too
	if w.owner != nil {
		top = w.owner
	}
	pw := &Window{d: d, w: cw, id: d.nextID, owner: top}
	d.windows[pw.id] = pw
	return pw, nil
}

// Reposition moves or resizes a popup.
func (w *Window) Reposition(p platform.PopupPlacement) bool {
	if w.owner == nil || w.w == nil {
		return false
	}
	a := p.Anchor
	return C.gp_popup_reposition(w.w, C.int(a[0]), C.int(a[1]), C.int(a[2]), C.int(a[3]),
		C.int(p.W), C.int(p.H), C.int(p.Side), C.int(p.Gap)) != 0
}

// RequestDecorations asks the compositor to draw borders (server) or
// leave them to the toolkit (client). The answer comes in a
// ConfigureEvent; compositors without xdg-decoration always say client.
func (w *Window) RequestDecorations(mode int) { C.gp_window_request_decoration(w.w, C.int(mode)) }

func (w *Window) SetTitle(title string) {
	if w.a11y != nil {
		w.a11y.SetTitle(title)
	}
	cs := C.CString(title)
	C.gp_window_set_title(w.w, cs)
	C.free(unsafe.Pointer(cs))
}

func (w *Window) SetMinSize(width, height int) {
	C.gp_window_set_min_size(w.w, C.int(width), C.int(height))
}
func (w *Window) StartMove()              { C.gp_window_move(w.w) }
func (w *Window) StartResize(edges int)   { C.gp_window_resize(w.w, C.int(edges)) }
func (w *Window) Minimize()               { C.gp_window_set_minimized(w.w) }
func (w *Window) ShowWindowMenu(x, y int) { C.gp_window_show_menu(w.w, C.int(x), C.int(y)) }
func (w *Window) RequestAttention()       { C.gp_window_request_attention(w.w) }

// StartDragOut drags files (as a URI list, and their paths as text) or
// text out of the window, from the press held now.
func (w *Window) StartDragOut(o platform.DragOut) bool {
	uris, text := fileURIs(o.Files), o.Text
	if len(o.Files) > 0 {
		text = strings.Join(o.Files, "\n")
	}
	var cu, ct *C.char
	if uris != "" {
		cu = C.CString(uris)
		defer C.free(unsafe.Pointer(cu))
	}
	ct = C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	return C.gp_start_drag(w.w, cu, C.int(len(uris)), ct, C.int(len(text))) != 0
}

// SetDragImage shows the drag's picture (platform.DragImager).
func (w *Window) SetDragImage(pix []byte, width, height, hx, hy int, scale float32) {
	if len(pix) < width*height*4 {
		return
	}
	C.gp_set_drag_icon(w.d.d, (*C.uchar)(unsafe.Pointer(&pix[0])), C.int(width), C.int(height), C.int(hx), C.int(hy), C.double(scale))
}

var _ platform.DragImager = (*Window)(nil)

// fileURIs is paths as a text/uri-list: file URIs, CRLF after each.
func fileURIs(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		u := url.URL{Scheme: "file", Path: p}
		b.WriteString(u.String())
		b.WriteString("\r\n")
	}
	return b.String()
}

func (w *Window) ActivateToken(token string) {
	ct := C.CString(token)
	defer C.free(unsafe.Pointer(ct))
	C.gp_window_activate_token(w.w, ct)
}

func (w *Window) SetAppMenu(service, path string) bool {
	cs, cp := C.CString(service), C.CString(path)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(cp))
	return C.gp_window_set_appmenu(w.w, cs, cp) != 0
}

func (w *Window) SetMaximized(on bool) {
	v := 0
	if on {
		v = 1
	}
	C.gp_window_set_maximized(w.w, C.int(v))
}

func (w *Window) SetFullscreen(on bool) {
	v := 0
	if on {
		v = 1
	}
	C.gp_window_set_fullscreen(w.w, C.int(v))
}

// AnswerDrop says whether what's dragged over the window would be taken
// where it is (platform.DropAnswerer).
func (w *Window) AnswerDrop(ok bool) {
	v := C.int(0)
	if ok {
		v = 1
	}
	C.gp_answer_drop(w.d.d, v)
}

// LockPointer keeps the pointer where it is (platform.PointerLocker).
func (w *Window) LockPointer(on bool) (ok, raw bool) {
	v := C.int(0)
	if on {
		v = 1
	}
	ok = C.gp_window_lock_pointer(w.w, v) != 0
	return ok, ok
}

// KeepAwake keeps the screen on (platform.KeepAwaker).
func (w *Window) KeepAwake(on bool) bool {
	v := C.int(0)
	if on {
		v = 1
	}
	return C.gp_window_inhibit_idle(w.w, v) != 0
}

var cursorShapes = [...]C.int{
	platform.CursorDefault:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_DEFAULT,
	platform.CursorPointer:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_POINTER,
	platform.CursorText:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_TEXT,
	platform.CursorMove:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_MOVE,
	platform.CursorResizeN:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_N_RESIZE,
	platform.CursorResizeS:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_S_RESIZE,
	platform.CursorResizeE:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_E_RESIZE,
	platform.CursorResizeW:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_W_RESIZE,
	platform.CursorResizeNE:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NE_RESIZE,
	platform.CursorResizeNW:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NW_RESIZE,
	platform.CursorResizeSE:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_SE_RESIZE,
	platform.CursorResizeSW:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_SW_RESIZE,
	platform.CursorResizeCol:    C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_COL_RESIZE,
	platform.CursorResizeRow:    C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_ROW_RESIZE,
	platform.CursorContextMenu:  C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_CONTEXT_MENU,
	platform.CursorHelp:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_HELP,
	platform.CursorProgress:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_PROGRESS,
	platform.CursorWait:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_WAIT,
	platform.CursorCell:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_CELL,
	platform.CursorCrosshair:    C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_CROSSHAIR,
	platform.CursorVerticalText: C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_VERTICAL_TEXT,
	platform.CursorAlias:        C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_ALIAS,
	platform.CursorCopy:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_COPY,
	platform.CursorNoDrop:       C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NO_DROP,
	platform.CursorNotAllowed:   C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NOT_ALLOWED,
	platform.CursorGrab:         C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_GRAB,
	platform.CursorGrabbing:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_GRABBING,
	platform.CursorAllScroll:    C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_ALL_SCROLL,
	platform.CursorZoomIn:       C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_ZOOM_IN,
	platform.CursorZoomOut:      C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_ZOOM_OUT,
	platform.CursorResizeEW:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_EW_RESIZE,
	platform.CursorResizeNS:     C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NS_RESIZE,
	platform.CursorResizeNWSE:   C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NWSE_RESIZE,
	platform.CursorResizeNESW:   C.WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_NESW_RESIZE,
	platform.CursorNone:         0, // (gp_window_set_cursor's: hidden)
}

func (w *Window) SetTextInput(st platform.TextInputState) {
	hint, purpose := 0, 0
	if st.Multiline {
		hint |= 0x200 // multiline
	}
	text := C.CString(st.Text)
	C.gp_text_input_set(w.w, cbool(st.Enabled), text, C.int(st.Cursor), C.int(st.Anchor), cbool(st.FromIME),
		C.int(hint), C.int(purpose), C.int(st.Caret[0]), C.int(st.Caret[1]), C.int(st.Caret[2]), C.int(st.Caret[3]))
	C.free(unsafe.Pointer(text))
}

func (w *Window) SetCursor(c platform.Cursor) {
	if int(c) < len(cursorShapes) {
		C.gp_window_set_cursor(w.w, cursorShapes[c])
	}
}

func (w *Window) SetCursorPicture(p platform.CursorPicture) {
	if len(p.Pix) < p.W*p.H*4 || p.W <= 0 || p.H <= 0 {
		return
	}
	C.gp_window_set_cursor_picture(w.w, C.uint(p.ID), (*C.uchar)(unsafe.Pointer(&p.Pix[0])), C.int(p.W), C.int(p.H),
		C.int(p.ShownW), C.int(p.ShownH), C.int(p.HotX), C.int(p.HotY))
}

var _ platform.CursorPicturer = (*Window)(nil)

func (w *Window) Prepare(f platform.Frame) error {
	if C.gp_window_make_current(w.w) == 0 {
		return errors.New("wayland: eglMakeCurrent failed")
	}
	g, in := f.Geometry, f.Input
	C.gp_window_prepare(w.w, C.uint32_t(f.Serial),
		C.int(f.SurfaceW), C.int(f.SurfaceH), C.int(f.BufferW), C.int(f.BufferH), C.int(f.IntScale),
		C.int(g[0]), C.int(g[1]), C.int(g[2]), C.int(g[3]),
		C.int(in[0]), C.int(in[1]), C.int(in[2]), C.int(in[3]))
	w.setGlass(f)
	return nil
}

func (w *Window) Present() error {
	if C.gp_window_swap(w.w) == 0 {
		return errors.New("wayland: eglSwapBuffers failed")
	}
	return nil
}

func (w *Window) Destroy() {
	if w.w == nil {
		return
	}
	delete(w.d.windows, w.id)
	C.gp_window_destroy(w.w)
	w.w = nil
	if w.a11y != nil {
		w.a11y.Close()
		d := w.d
		d.a11yMu.Lock()
		d.a11yWins = slices.DeleteFunc(d.a11yWins, func(o *Window) bool { return o == w })
		d.a11yMu.Unlock()
	}
}

// A11yWanted reports whether an accessibility client (Orca) wants the
// window's elements.
func (w *Window) A11yWanted() bool { return w.a11y != nil && w.a11y.Wanted() }

// SetA11y describes the window's elements to accessibility clients.
func (w *Window) SetA11y(nodes []platform.A11yNode, focus uint32) {
	if w.a11y != nil {
		w.a11y.Set(nodes, focus)
	}
}
