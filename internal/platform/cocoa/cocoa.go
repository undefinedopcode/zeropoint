//go:build darwin

// Package cocoa is zeropoint's macOS backend: AppKit windows with an
// OpenGL 4.1 core context (NSOpenGLContext), drawn on Retina screens at
// their backing scale. The system draws the window's border, shadow and
// rounded corners; the title bar is zeropoint's (its content under a
// hidden one) or, with server decorations, the system's.
//
// Popups (menus, popovers) are borderless see-through windows over their
// parent, placed by platform.PlacePopup; a press in the window under
// them, or another app coming forward, dismisses them.
//
// Keys go through the input method: in text fields its compositions
// arrive as IMEEvents; elsewhere (the terminal) what it composes, a dead
// key's accent and the next key, is that key's text.
//
// The app's menus show in the menu bar (platform.MenuBar). While a
// window is resized, AppKit keeps the event loop in its own: the app
// draws from within it (platform.LiveDisplay), so the window follows the
// pointer.
//
// Files and text dragged in from other apps drop on the window
// (platform.DropEvent); dragging out isn't done yet, on any platform.
//
// AppKit must be driven from the main thread: zeropoint locks its main
// goroutine to it.
package cocoa

/*
#cgo CFLAGS: -DGL_SILENCE_DEPRECATION -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework Carbon -framework OpenGL -framework Metal -framework QuartzCore
#include <stdlib.h>
#include "cp.h"
*/
import "C"

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

var (
	_ platform.LiveDisplay = (*Display)(nil)
	_ platform.Window      = (*Window)(nil)
	_ platform.Popup       = (*Window)(nil)
	_ platform.Display     = (*Display)(nil)

	_ platform.AccessibleWindow = (*Window)(nil)
)

// A11yWanted reports whether an accessibility client (VoiceOver) has
// asked about the window's elements.
func (w *Window) A11yWanted() bool { return C.cp_window_ax_wanted(w.w) != 0 }

// SetA11y describes the window's elements to accessibility clients.
func (w *Window) SetA11y(nodes []platform.A11yNode, focus uint32) {
	n := len(nodes)
	buf := C.calloc(C.size_t(max(n, 1)), C.size_t(unsafe.Sizeof(C.cp_ax_node{})))
	defer C.free(buf)
	cs := unsafe.Slice((*C.cp_ax_node)(buf), n)
	var strs []*C.char
	cstr := func(s string) *C.char {
		if s == "" {
			return nil
		}
		p := C.CString(s)
		strs = append(strs, p)
		return p
	}
	for i, a := range nodes {
		cs[i] = C.cp_ax_node{
			id: C.uint32_t(a.ID), parent: C.int32_t(a.Parent), role: C.int32_t(a.Role),
			state: C.uint32_t(a.State), actions: C.uint32_t(a.Actions),
			x: C.float(a.X), y: C.float(a.Y), w: C.float(a.W), h: C.float(a.H),
			label: cstr(a.Label), desc: cstr(a.Desc), value: cstr(a.Value), kind: cstr(a.Kind),
			num: C.double(a.Num), min: C.double(a.Min), max: C.double(a.Max),
			has_num: C.int32_t(cbool(a.HasNum)), sel_start: C.int32_t(a.SelStart), sel_len: C.int32_t(a.SelLen),
			level: C.int32_t(a.Level),
		}
	}
	C.cp_window_set_ax(w.w, (*C.cp_ax_node)(buf), C.int(n), C.uint32_t(focus))
	for _, s := range strs {
		C.free(unsafe.Pointer(s))
	}
}

// Display is the app's connection to AppKit. There's one per process.
type Display struct {
	windows map[uintptr]*Window
	nextID  uintptr
	pending []platform.Delivery
	queued  []platform.Delivery // made outside Wait (popups' placing): the next Wait's
	live    func([]platform.Delivery)
	inLive  bool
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
	d.pending = append(d.pending[:0], d.queued...)
	d.queued = d.queued[:0]
	secs := -1.0
	if len(d.pending) > 0 {
		secs = 0
	} else if timeout >= 0 {
		secs = timeout.Seconds()
	}
	C.cp_wait(C.double(secs))
	var ev C.cp_event
	for C.cp_next_event(&ev) != 0 {
		d.translate(&ev)
	}
	return d.pending, nil
}

// SetLive sets what runs inside AppKit's own loops: a live resize.
func (d *Display) SetLive(live func([]platform.Delivery)) {
	d.live = live
	if live != nil {
		liveDisplay = d
	} else if liveDisplay == d {
		liveDisplay = nil
	}
}

// liveDisplay is the display whose live func cpLive runs (there's one
// AppKit app, so one display).
var liveDisplay *Display

// cpLive is called by the shim from inside AppKit's loop during a live
// resize, the window just resized: it hands the app what's come so far
// (and what Wait began with), for it to handle them and draw.
//
//export cpLive
func cpLive() {
	d := liveDisplay
	if d == nil || d.live == nil || d.inLive {
		return
	}
	d.inLive = true
	defer func() { d.inLive = false }()
	d.pending = append(d.pending, d.queued...)
	d.queued = d.queued[:0]
	var ev C.cp_event
	for C.cp_next_event(&ev) != 0 {
		d.translate(&ev)
	}
	ds := d.pending
	d.pending = nil
	d.live(ds)
}

func (d *Display) deliver(id uintptr, e platform.Event) {
	if w := d.windows[id]; w != nil {
		d.pending = append(d.pending, w.delivery(e))
	}
}

// delivery is e for w: a popup's go to its window, as PopupEvents.
func (w *Window) delivery(e platform.Event) platform.Delivery {
	if w.owner != nil {
		return platform.Delivery{Window: w.owner, Event: platform.PopupEvent{Popup: w, Event: e}}
	}
	return platform.Delivery{Window: w, Event: e}
}

func (d *Display) translate(ev *C.cp_event) {
	id := uintptr(ev.window)
	pos := func() (float32, float32) { return float32(ev.d0), float32(ev.d1) }
	switch ev._type {
	case C.CP_EV_CONFIGURE:
		d.deliver(id, platform.ConfigureEvent{
			W: int(ev.i0), H: int(ev.i1), Serial: uint32(ev.u0),
			State: uint32(ev.u1), Decoration: decoration(int(ev.u2)),
		})
	case C.CP_EV_CLOSE:
		d.deliver(id, platform.CloseEvent{Quitting: ev.i0 != 0})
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
	case C.CP_EV_POINTER_RELATIVE:
		dx, dy := pos()
		d.deliver(id, platform.PointerEvent{Kind: platform.PointerRelative, DX: dx, DY: dy, RawDX: dx, RawDY: dy})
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
			Mods:      uint32(ev.mods) &^ C.CP_CAPS,
			Locks:     map[bool]uint32{true: platform.LockCaps}[ev.mods&C.CP_CAPS != 0],
		})
	case C.CP_EV_FOCUS:
		d.deliver(id, platform.FocusEvent{Focused: ev.i0 != 0})
	case C.CP_EV_POPUP_DONE:
		d.deliver(id, platform.PopupDoneEvent{})
	case C.CP_EV_DROP:
		e := platform.DropEvent{
			Phase: platform.DropPhase(ev.u0), Kind: platform.DropKind(ev.i0),
			X: float32(ev.d0), Y: float32(ev.d1),
		}
		if ev.s0 != nil {
			e.Data = C.GoString(ev.s0)
			C.free(unsafe.Pointer(ev.s0))
		}
		d.deliver(id, e)
	case C.CP_EV_A11Y:
		d.deliver(id, platform.A11yActionEvent{ID: uint32(ev.u0), Action: platform.A11yAction(ev.i0),
			Num: float64(ev.d0), Value: C.GoString(ev.s0)})
		C.free(unsafe.Pointer(ev.s0))
	case C.CP_EV_DRAGOUT:
		d.deliver(id, platform.DragOutEvent{Done: ev.i0 != 0})
	case C.CP_EV_POPMENU:
		if w := d.windows[id]; w != nil {
			chosen := ""
			if k := int(ev.i0); k >= 0 && k < len(w.popupIDs) {
				chosen = w.popupIDs[k]
			}
			w.popupIDs = nil
			d.deliver(id, platform.PopupMenuEvent{ID: chosen})
		}
	case C.CP_EV_MENU:
		if w := d.windows[id]; w != nil && int(ev.u0) < len(w.menuIDs) {
			d.deliver(id, platform.MenuEvent{ID: w.menuIDs[ev.u0]})
		}
	case C.CP_EV_TEXT_INPUT:
		d.deliver(id, platform.TextInputFocusEvent{In: ev.i0 != 0})
	case C.CP_EV_IME:
		d.deliver(id, platform.IMEEvent{
			DeleteBefore: int(ev.u0), DeleteAfter: int(ev.u1),
			Commit: C.GoString(ev.s1), Preedit: C.GoString(ev.s0), PreeditCursor: int(ev.i0),
		})
		C.free(unsafe.Pointer(ev.s0))
		C.free(unsafe.Pointer(ev.s1))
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

// SetClipboardData puts what's in items, one thing in several types, on
// the clipboard (a type macOS has no name for goes by its MIME type).
func (d *Display) SetClipboardData(items []platform.ClipData) {
	C.cp_clipboard_clear()
	for _, it := range items {
		t, ok := pasteboardTypes[it.MIME]
		if !ok {
			t = it.MIME
		}
		ct := C.CString(t)
		var p unsafe.Pointer
		if len(it.Data) > 0 {
			p = unsafe.Pointer(&it.Data[0])
		}
		C.cp_clipboard_add(ct, p, C.int(len(it.Data)))
		C.free(unsafe.Pointer(ct))
	}
}

// ClipboardTypes are the clipboard's MIME types.
func (d *Display) ClipboardTypes() []string {
	cs := C.cp_clipboard_types()
	if cs == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(cs))
	var out []string
	for _, t := range strings.Split(C.GoString(cs), "\n") {
		for m, name := range pasteboardTypes {
			if t == name {
				t = m
				break
			}
		}
		if strings.Contains(t, "/") && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	// (a picture is given as PNG whichever it is)
	if slices.Contains(out, "image/tiff") && !slices.Contains(out, "image/png") {
		out = append(out, "image/png")
	}
	return out
}

// ClipboardData is the clipboard's data of type mime.
func (d *Display) ClipboardData(mime string) ([]byte, bool) {
	t, ok := pasteboardTypes[mime]
	if !ok {
		t = mime
	}
	ct := C.CString(t)
	defer C.free(unsafe.Pointer(ct))
	var n C.int
	p := C.cp_clipboard_data(ct, &n)
	if p == nil {
		return nil, false
	}
	defer C.free(p)
	return C.GoBytes(p, n), true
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

var _ platform.PlaceKeeper = (*Display)(nil)

// OpenSession does nothing: the app can say where its windows go.
func (d *Display) OpenSession(id string) {}
func (d *Display) SessionID() string     { return "" }

// Monitors are the monitors there are.
func (d *Display) Monitors() []platform.Monitor { return monitors(false) }

func monitors(usable bool) []platform.Monitor {
	var l []platform.Monitor
	var name [128]C.char
	for i := 0; ; i++ {
		var r [4]C.int
		if C.cp_monitor_at(C.int(i), cbool(usable), &r[0], &name[0], C.int(len(name))) == 0 {
			return l
		}
		l = append(l, platform.Monitor{Name: C.GoString(&name[0]), X: int(r[0]), Y: int(r[1]), W: int(r[2]), H: int(r[3])})
	}
}

// NewWindowAt is NewWindow, at a place, or as near it as is on a screen.
func (d *Display) NewWindowAt(w, h int, appID string, at platform.Spot) (platform.Window, error) {
	nw, err := d.NewWindow(w, h, appID)
	if err != nil || !at.Known {
		return nw, err
	}
	win := nw.(*Window)
	var r [4]C.int
	C.cp_window_frame(win.w, &r[0])
	x, y := platform.OntoMonitors(at.X, at.Y, int(r[2]), int(r[3]), monitors(true))
	C.cp_window_put(win.w, C.int(x), C.int(y))
	return win, nil
}

// Leave says where w is.
func (w *Window) Leave(string) (platform.Spot, bool) {
	if w.w == nil {
		return platform.Spot{}, false
	}
	var r [4]C.int
	C.cp_window_frame(w.w, &r[0])
	return platform.Spot{X: int(r[0]), Y: int(r[1]), Known: true}, true
}

// Window is an NSWindow drawn with the display's OpenGL context: a
// toplevel, or a popup (with an owner, the toplevel its events go to,
// and a parent, the window or popup it's placed against).
type Window struct {
	d        *Display
	w        *C.cp_window
	id       uintptr
	owner    *Window
	parent   *Window
	serial   uint32
	menuIDs  []string               // its menu bar's items' IDs, by tag
	popupIDs []string               // its pop-up menu's, by tag
	glass    []platform.GlassRegion // as set last
	gbuf     []float32
}

// GlassSupported reports whether the system blurs behind windows now
// (not with Reduce Transparency on).
func (w *Window) GlassSupported() bool { return C.cp_glass_supported() != 0 }

// setGlass sets the effect views to the frame's glass, if it changed.
func (w *Window) setGlass(gs []platform.GlassRegion) {
	if w.parent != nil || slices.Equal(gs, w.glass) {
		return
	}
	w.glass = append(w.glass[:0], gs...)
	b := w.gbuf[:0]
	for _, g := range gs {
		b = append(b, g.X, g.Y, g.W, g.H, g.Radii[0], g.Radii[1], g.Radii[2], g.Radii[3], float32(g.Material))
	}
	w.gbuf = b
	var p *C.float
	if len(b) > 0 {
		p = (*C.float)(unsafe.Pointer(&b[0]))
	}
	C.cp_window_set_glass(w.w, p, C.int(len(gs)))
}

var _ platform.MenuBar = (*Window)(nil)

// Screen is the screen the window's on (platform.ScreenWindow).
func (w *Window) Screen() (platform.ScreenInfo, bool) {
	var o [7]C.int
	if C.cp_screen_info(w.w, &o[0]) == 0 {
		return platform.ScreenInfo{}, false
	}
	return platform.ScreenInfo{W: int(o[0]), H: int(o[1]), AvailX: int(o[2]), AvailY: int(o[3]), AvailW: int(o[4]), AvailH: int(o[5]), Count: int(o[6])}, true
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

func (w *Window) SetFullscreen(on bool) { C.cp_window_set_fullscreen(w.w, cbool(on)) }

// LockPointer keeps the pointer where it is (platform.PointerLocker);
// its moves are as the system accelerates them.
func (w *Window) LockPointer(on bool) (ok, raw bool) {
	C.cp_window_lock_pointer(w.w, cbool(on))
	return true, false
}

// AnswerDrop says whether what's dragged over the window would be taken
// where it is (platform.DropAnswerer).
func (w *Window) AnswerDrop(ok bool) { C.cp_window_answer_drop(w.w, cbool(ok)) }

// KeepAwake keeps the screen on (platform.KeepAwaker).
func (w *Window) KeepAwake(on bool) bool {
	C.cp_window_keep_awake(w.w, cbool(on))
	return true
}

// ShowWindowMenu: macOS has no window menu.
func (w *Window) ShowWindowMenu(x, y int) {}

func (w *Window) RequestAttention() { C.cp_window_request_attention(w.w) }

// StartDragOut drags files (their icons) or text out of the window, from
// the press held now.
func (w *Window) StartDragOut(o platform.DragOut) bool {
	n := len(o.Files)
	paths := (**C.char)(C.malloc(C.size_t(max(n, 1)) * C.size_t(unsafe.Sizeof(uintptr(0)))))
	defer C.free(unsafe.Pointer(paths))
	ps := unsafe.Slice(paths, max(n, 1))
	for i, f := range o.Files {
		ps[i] = C.CString(f)
		defer C.free(unsafe.Pointer(ps[i]))
	}
	text := C.CString(o.Text)
	defer C.free(unsafe.Pointer(text))
	return C.cp_window_start_drag(w.w, C.int(n), paths, text) != 0
}

// ActivateToken brings the app and the window forward (macOS needs no
// token: its launchers activate the app themselves).
func (w *Window) ActivateToken(token string) { C.cp_window_activate(w.w) }

// RequestDecorations: zeropoint's title bar (DecorationClient), drawn in
// the window under the system's border and shadow, or the system's.
// The window's ConfigureEvents say which it has.
func (w *Window) RequestDecorations(mode int) {
	own := 1
	switch mode {
	case platform.DecorationServer:
		own = 0
	case platform.DecorationControls:
		own = 2
	}
	C.cp_window_set_titlebar(w.w, C.int(own))
}

// decoration is the mode of a CP_EV_CONFIGURE's title bar.
func decoration(own int) int {
	switch own {
	case 1:
		return platform.DecorationTitlebar
	case 2:
		return platform.DecorationControls
	}
	return platform.DecorationServer
}

// ControlsSize is the traffic lights' size (DecorationControls).
func (w *Window) ControlsSize() (width, height int) {
	var cw, ch C.int
	C.cp_window_controls_size(w.w, &cw, &ch)
	return int(cw), int(ch)
}

// PlaceControls puts the traffic lights at x, y in the window.
func (w *Window) PlaceControls(x, y int, show bool) {
	C.cp_window_place_controls(w.w, C.int(x), C.int(y), cbool(show))
}

// SetToolbar gives the window an empty toolbar (on), or none: for its
// corners, which macOS 26 rounds more on a window with a toolbar.
func (w *Window) SetToolbar(on bool) { C.cp_window_set_toolbar(w.w, cbool(on)) }

// SetAppMenu: no DBus menus on macOS (SetMenuBar instead).
func (w *Window) SetAppMenu(service, path string) bool { return false }

// cMenu is menus as the shim takes them (in preorder, each followed by
// its children), the IDs by tag; free frees what it allocated.
func cMenu(menus []platform.MenuItem) (items []C.cp_menu_item, ids []string, free func()) {
	var ptrs []unsafe.Pointer
	cstr := func(s string) *C.char {
		c := C.CString(s)
		ptrs = append(ptrs, unsafe.Pointer(c))
		return c
	}
	var add func(its []platform.MenuItem)
	add = func(its []platform.MenuItem) {
		for _, it := range its {
			key, mods := platform.KeyEquivalent(it.Shortcut)
			var flags C.int
			for _, f := range []struct {
				on   bool
				flag C.int
			}{
				{it.Disabled, C.CP_MENU_DISABLED}, {it.Checkable, C.CP_MENU_CHECKABLE},
				{it.Checked, C.CP_MENU_CHECKED}, {it.Radio, C.CP_MENU_RADIO}, {it.Separator, C.CP_MENU_SEPARATOR},
				{it.Header, C.CP_MENU_HEADER},
			} {
				if f.on {
					flags |= f.flag
				}
			}
			switch it.Role {
			case platform.MenuRoleAbout:
				flags |= C.CP_MENU_ABOUT
			case platform.MenuRoleSettings:
				flags |= C.CP_MENU_SETTINGS
			}
			ci := C.cp_menu_item{
				label: cstr(platform.PlainLabel(it.Label)), key: cstr(key), mods: C.uint32_t(mods),
				tag: C.int(len(ids)), flags: flags, children: C.int(len(it.Items)),
			}
			if it.Detail != "" {
				ci.detail = cstr(it.Detail)
			}
			if n := it.IconSize; n > 0 && len(it.Icon) >= n*n {
				p := C.CBytes(it.Icon[:n*n])
				ptrs = append(ptrs, p)
				ci.icon, ci.icon_size = (*C.uchar)(p), C.int(n)
				for k, v := range it.IconColor {
					ci.icon_rgba[k] = C.float(v)
				}
			}
			items = append(items, ci)
			ids = append(ids, it.ID)
			add(it.Items)
		}
	}
	add(menus)
	return items, ids, func() {
		for _, p := range ptrs {
			C.free(p)
		}
	}
}

// cItems copies items to C memory, for the shim (nil for none).
func cItems(items []C.cp_menu_item) (*C.cp_menu_item, func()) {
	if len(items) == 0 {
		return nil, func() {}
	}
	arr := (*C.cp_menu_item)(C.malloc(C.size_t(len(items)) * C.size_t(unsafe.Sizeof(items[0]))))
	copy(unsafe.Slice(arr, len(items)), items)
	return arr, func() { C.free(unsafe.Pointer(arr)) }
}

// SetMenuBar sets the menus the menu bar shows while w is the key window,
// after the app menu.
func (w *Window) SetMenuBar(menus []platform.MenuItem) {
	items, ids, free := cMenu(menus)
	defer free()
	w.menuIDs = ids
	arr, freeArr := cItems(items)
	defer freeArr()
	if arr == nil {
		C.cp_window_set_menu(w.w, nil, 0)
		return
	}
	C.cp_window_set_menu(w.w, arr, C.int(len(menus)))
}

// PopupMenu shows m as an NSMenu (platform.PopupMenuer); its end is a
// PopupMenuEvent.
func (w *Window) PopupMenu(m platform.PopupMenu) {
	items, ids, free := cMenu(m.Items)
	defer free()
	arr, freeArr := cItems(items)
	defer freeArr()
	if arr == nil {
		w.popupIDs = nil
		w.d.deliver(w.id, platform.PopupMenuEvent{})
		return
	}
	w.popupIDs = ids
	sel := -1
	if m.Selected != "" {
		for i, id := range ids {
			if id == m.Selected {
				sel = i
			}
		}
	}
	below := 0
	if m.Below {
		below = 1
	}
	C.cp_window_popup_menu(w.w, arr, C.int(len(m.Items)), C.double(m.X), C.double(m.Y), C.double(m.W), C.double(m.H),
		C.int(below), C.int(sel))
}

var _ platform.PopupMenuer = (*Window)(nil)

func (w *Window) SetCursor(c platform.Cursor) { C.cp_window_set_cursor(w.w, C.int(c)) }

func (w *Window) SetCursorPicture(p platform.CursorPicture) {
	if len(p.Pix) < p.W*p.H*4 || p.W <= 0 || p.H <= 0 {
		return
	}
	C.cp_window_set_cursor_picture(w.w, C.uint(p.ID), (*C.uchar)(unsafe.Pointer(&p.Pix[0])), C.int(p.W), C.int(p.H),
		C.int(p.ShownW), C.int(p.ShownH), C.int(p.HotX), C.int(p.HotY))
}

var _ platform.CursorPicturer = (*Window)(nil)

// SetTextInput describes the focused text field to the input method.
func (w *Window) SetTextInput(st platform.TextInputState) {
	if !st.Enabled {
		C.cp_window_set_text_input(w.w, 0, nil, 0, 0, 0, 0, 0, 0, 0)
		return
	}
	text := C.CString(st.Text)
	defer C.free(unsafe.Pointer(text))
	c := st.Caret
	C.cp_window_set_text_input(w.w, 1, text, C.int(st.Cursor), C.int(st.Anchor),
		C.int(c[0]), C.int(c[1]), C.int(c[2]), C.int(c[3]), C.int(boolInt(st.FromIME)))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// NewPopup makes a popup beside w (a window, or a popup), placed as p
// says; it appears with its first frame.
func (w *Window) NewPopup(p platform.PopupPlacement) (platform.Popup, error) {
	d := w.d
	d.nextID++
	cw := C.cp_popup_create(w.w, C.uintptr_t(d.nextID))
	owner := w
	if w.owner != nil {
		owner = w.owner
	}
	pw := &Window{d: d, w: cw, id: d.nextID, owner: owner, parent: w}
	d.windows[pw.id] = pw
	pw.place(p)
	return pw, nil
}

// Reposition places the popup again (or at a new size).
func (w *Window) Reposition(p platform.PopupPlacement) bool {
	if w.parent == nil {
		return false
	}
	w.place(p)
	return true
}

// place puts the popup where p says, kept on its screen, and tells its
// window where that is (relative to the parent's geometry).
func (w *Window) place(p platform.PopupPlacement) {
	var px, py, sx, sy, sw, sh C.int
	C.cp_window_geometry(w.parent.w, &px, &py)
	C.cp_window_screen(w.parent.w, &sx, &sy, &sw, &sh)
	screen := [4]int{int(sx - px), int(sy - py), int(sw), int(sh)}
	x, y := platform.PlacePopup(p, screen)
	C.cp_popup_place(w.w, px+C.int(x), py+C.int(y))
	w.serial++
	w.d.queued = append(w.d.queued, w.delivery(platform.PopupConfigureEvent{
		X: x, Y: y, W: p.W, H: p.H, Serial: w.serial,
	}))
}

// Prepare makes the display's context draw into w for a frame of f's
// buffer size (the view's size at the window's backing scale).
func (w *Window) Prepare(f platform.Frame) error {
	w.setGlass(f.Glass) // (first: whether the GL surface is opaque follows it)
	if C.cp_window_prepare(w.w, C.int(f.BufferW), C.int(f.BufferH),
		C.int(f.SurfaceW), C.int(f.SurfaceH), C.int(f.Geometry[0]), C.int(f.Geometry[1])) == 0 {
		return errors.New("cocoa: no drawable")
	}
	return nil
}

// Surface is the window's CAMetalLayer, when it's drawn with Metal
// (platform.GPUSurface).
func (w *Window) Surface() unsafe.Pointer { return C.cp_window_layer(w.w) }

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
	// Its popups first: AppKit's child windows go with their parent.
	for _, c := range w.d.windows {
		if c.parent == w {
			c.Destroy()
		}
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
