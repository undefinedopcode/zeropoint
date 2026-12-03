//go:build cef

package cef

/*
#cgo CFLAGS: -DCEF_API_VERSION=15000
#cgo LDFLAGS: -lcef
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// Subprocess runs CEF's subprocesses (renderer, GPU, utility), which are
// this program run again: call it first thing in main. In a subprocess it
// doesn't return.
func Subprocess() {
	for _, a := range os.Args[1:] {
		if strings.HasPrefix(a, "--type=") {
			argc, argv := cArgs(os.Args)
			os.Exit(int(C.zcef_execute(argc, argv)))
		}
	}
}

func cArgs(args []string) (C.int, **C.char) {
	argv := C.malloc(C.size_t(len(args)+1) * C.size_t(unsafe.Sizeof(uintptr(0))))
	a := unsafe.Slice((**C.char)(argv), len(args)+1)
	for i, s := range args {
		a[i] = C.CString(s)
	}
	a[len(args)] = nil
	return C.int(len(args)), (**C.char)(argv)
}

// Options configure CEF, once per process.
type Options struct {
	// Dir is where CEF's files are: libcef.so, its .pak and .dat files and
	// locales, side by side ("": the executable's folder, where CEF
	// expects them).
	Dir string
	// Cache is CEF's root cache folder (profiles, cookies), the app's own.
	Cache string
	// Flags are extra Chromium switches ("--ozone-platform=headless").
	Flags []string
	// SharedTexture asks for frames as GPU buffers (dmabufs) instead of
	// pixels in memory.
	SharedTexture bool
	// FrameRate is the most frames a second a page paints (0: 60).
	FrameRate int
	// Post, if set, runs a function on the UI thread soon (zp.App.Post):
	// CEF's work is then done when CEF asks, not only when the view next
	// draws, which is up to a frame later.
	Post func(func())
}

var (
	opts     Options
	started  bool
	startErr error

	mu       sync.Mutex
	browsers = map[uintptr]*Browser{}
	nextID   uintptr

	pumpAt atomic.Int64 // unix nanos CEF asked to be pumped by

	// pumpEvery is how often CEF's work is done at least.
	pumpEvery = 33 * time.Millisecond
)

// start initializes CEF on the UI thread, the first time a browser needs
// it.
func start() error {
	if started {
		return startErr
	}
	started = true
	exe, err := os.Executable()
	if err != nil {
		startErr = err
		return err
	}
	os.MkdirAll(opts.Cache, 0o700)
	dir := opts.Dir
	if dir == "" {
		dir = filepath.Dir(exe)
	}
	// No zygote: Chromium's zygote forks without exec, and a forked Go
	// process (its runtime's threads gone) dies. Without the zygote there's
	// no sandbox on Linux either (the spike runs without one anyway).
	flags := append([]string{"--no-sandbox", "--no-zygote"}, opts.Flags...)
	// Not the program's own arguments: Chromium reads them as its switches
	// (-h runs man).
	argc, argv := cArgs(os.Args[:1])
	cs := func(s string) *C.char { return C.CString(s) }
	ok := C.zcef_init(argc, argv, cs(opts.Cache), cs(exe),
		cs(dir), cs(filepath.Join(dir, "locales")),
		cs(strings.Join(flags, " ")))
	if ok != 1 {
		startErr = fmt.Errorf("cef_initialize failed")
	}
	if startErr == nil && opts.Post != nil {
		// As cefclient's external pump: CEF's work at least 30 times a
		// second, besides when it asks (it doesn't always).
		go func() {
			for range time.Tick(pumpEvery) {
				opts.Post(pump)
			}
		}()
	}
	return startErr
}

// Configure sets CEF's options; call it before the first browser.
func Configure(o Options) {
	opts = o
	if opts.FrameRate == 0 {
		opts.FrameRate = 60
	}
	if d, err := time.ParseDuration(os.Getenv("ZP_CEF_PUMP")); err == nil {
		pumpEvery = d // for measuring
	}
}

// pump runs CEF's work, if it's due (or always, when force).
func pump() {
	if started && startErr == nil {
		C.zcef_do_work()
	}
}

// Shutdown shuts CEF down (after closing the browsers).
func Shutdown() {
	if started && startErr == nil {
		for range 20 {
			C.zcef_do_work()
			time.Sleep(5 * time.Millisecond)
		}
		C.zcef_shutdown()
	}
}

// Browser is a page in a real browser engine (Chromium, through CEF),
// as a web.Engine.
type Browser struct {
	id  uintptr
	ctx *C.zcef_ctx

	mu      sync.Mutex
	wake    func()
	url     string
	title   string
	loading bool
	back    bool
	fwd     bool
	cursor  zp.Cursor
	effects []zp.WebEffect
	pending string // a Load before the browser was made

	// UI thread.
	w, h, scale float32
	img         *zp.ImageData
	pix         []byte // RGBA, physical size
	pw, ph      int
	dirty       []image.Rectangle
	frames      atomic.Int64 // paints received, for measuring
	painted     int64        // frames drawn
	accel       accelFrame
}

var _ web.Engine = (*Browser)(nil)

// New is a browser showing nothing yet.
func New() *Browser {
	mu.Lock()
	nextID++
	b := &Browser{id: nextID, img: &zp.ImageData{}, scale: 1}
	b.accel.fd = -1
	browsers[b.id] = b
	mu.Unlock()
	return b
}

func lookup(id C.uintptr_t) *Browser {
	mu.Lock()
	defer mu.Unlock()
	return browsers[uintptr(id)]
}

// Frames is how many frames the page has painted.
func (b *Browser) Frames() int64 { return b.frames.Load() }

// Painted is how many times the view has drawn the page (UI thread).
func (b *Browser) Painted() int64 { return b.painted }

// ensure makes the CEF browser once the view has a size.
func (b *Browser) ensure() {
	if b.ctx != nil || b.w <= 0 {
		return
	}
	if err := start(); err != nil {
		b.mu.Lock()
		b.effects = append(b.effects, zp.WebLoaded{Err: err.Error()})
		b.mu.Unlock()
		return
	}
	b.mu.Lock()
	u := b.pending
	b.mu.Unlock()
	if u == "" {
		u = "about:blank"
	}
	cu := C.CString(u)
	defer C.free(unsafe.Pointer(cu))
	st := C.int(0)
	if opts.SharedTexture {
		st = 1
	}
	b.ctx = C.zcef_create(C.uintptr_t(b.id), cu, st, C.int(opts.FrameRate))
}

func (b *Browser) Load(loc string) {
	u, err := web.ParseLocation(loc)
	if err != nil {
		return
	}
	if b.ctx == nil {
		b.mu.Lock()
		b.pending = u.String()
		b.mu.Unlock()
		b.notify()
		return
	}
	cu := C.CString(u.String())
	defer C.free(unsafe.Pointer(cu))
	C.zcef_load(b.ctx, cu)
}

func (b *Browser) LoadHTML(src, base string) {
	b.Load("data:text/html;charset=utf-8," + strings.ReplaceAll(src, "#", "%23"))
}

func (b *Browser) Back()    { C.zcef_back(b.ctx) }
func (b *Browser) Forward() { C.zcef_forward(b.ctx) }
func (b *Browser) Reload()  { C.zcef_reload(b.ctx) }
func (b *Browser) Stop()    { C.zcef_stop(b.ctx) }

func (b *Browser) Close() {
	if b.ctx != nil {
		C.zcef_close(b.ctx)
	}
	mu.Lock()
	delete(browsers, b.id)
	mu.Unlock()
}

func (b *Browser) notify() {
	b.mu.Lock()
	w := b.wake
	b.mu.Unlock()
	if w != nil {
		w()
	}
}

// ------------------------------------------------------ zp.WebContent --

func (b *Browser) Notify(wake func()) {
	b.mu.Lock()
	b.wake = wake
	b.mu.Unlock()
}

func (b *Browser) Update(s *zp.WebState) {
	b.ensure()
	if b.ctx != nil {
		pump()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s.URL, s.Title, s.Loading = b.url, b.title, b.loading
	s.CanBack, s.CanForward, s.Cursor = b.back, b.fwd, b.cursor
	s.Progress = 1
	if b.loading {
		s.Progress = 0.5
	}
	s.Effects = append(s.Effects, b.effects...)
	b.effects = b.effects[:0]
	if opts.Post != nil {
		return // CEF's work is posted when it asks
	}
	// Pump again when CEF asked, and at least now and then.
	now := time.Now()
	next := now.Add(33 * time.Millisecond)
	if t := time.Unix(0, pumpAt.Load()); t.After(now) && t.Before(next) {
		next = t
	}
	s.Wake = next
}

func (b *Browser) Resize(w, h, scale float32) {
	changed := w != b.w || h != b.h || scale != b.scale
	b.w, b.h, b.scale = w, h, scale
	if changed && b.ctx != nil {
		C.zcef_resized(b.ctx)
	}
}

func (b *Browser) Paint(p *zp.Painter) {
	b.painted++
	w, h := p.Size()
	if b.accel.paint(p, w, h) {
		return
	}
	if len(b.dirty) > 0 {
		b.img.UpdateRGBA(b.pw, b.ph, b.pix, b.dirty)
		b.dirty = nil
	}
	if b.pw == 0 {
		p.Rect(0, 0, w, h, zp.RGB(255, 255, 255))
		return
	}
	p.Image(b.img, 0, 0, float32(b.pw)/b.scale, float32(b.ph)/b.scale)
}

func mods(m zp.Mods, held zp.MouseButton, isHeld bool) C.uint32_t {
	var f C.uint32_t
	if m&zp.ModShift != 0 {
		f |= 1 << 1
	}
	if m&zp.ModCtrl != 0 {
		f |= 1 << 2
	}
	if m&zp.ModAlt != 0 {
		f |= 1 << 3
	}
	if isHeld {
		switch held {
		case zp.ButtonLeft:
			f |= 1 << 4
		case zp.ButtonMiddle:
			f |= 1 << 5
		case zp.ButtonRight:
			f |= 1 << 6
		}
	}
	return f
}

func cefButton(b zp.MouseButton) C.int {
	switch b {
	case zp.ButtonMiddle:
		return 1
	case zp.ButtonRight:
		return 2
	}
	return 0
}

func (b *Browser) Pointer(e zp.WebPointer) {
	if b.ctx == nil {
		return
	}
	x, y := C.int(e.X), C.int(e.Y)
	lastPtr.x, lastPtr.y = x, y
	switch e.Action {
	case zp.WebMove:
		C.zcef_mouse_move(b.ctx, x, y, mods(e.Mods, e.Button, e.Held), 0)
	case zp.WebLeave:
		C.zcef_mouse_move(b.ctx, x, y, 0, 1)
	case zp.WebPress:
		C.zcef_mouse_click(b.ctx, x, y, mods(e.Mods, e.Button, true), cefButton(e.Button), 0, 1)
	case zp.WebRelease:
		C.zcef_mouse_click(b.ctx, x, y, mods(e.Mods, e.Button, false), cefButton(e.Button), 1, 1)
	}
}

var lastPtr struct{ x, y C.int }

func (b *Browser) Wheel(dx, dy float32, m zp.Mods) bool {
	if b.ctx == nil {
		return false
	}
	// CEF's deltas are the other way round, in pixels.
	C.zcef_wheel(b.ctx, lastPtr.x, lastPtr.y, mods(m, 0, false), C.int(-dx), C.int(-dy))
	return true
}

// vk is a key's Windows virtual key code, which CEF expects.
func vk(k zp.Key) int {
	switch k {
	case zp.KeyBackspace:
		return 0x08
	case zp.KeyTab:
		return 0x09
	case zp.KeyEnter:
		return 0x0d
	case zp.KeyEscape:
		return 0x1b
	case zp.Key(' '):
		return 0x20
	case zp.KeyPageUp:
		return 0x21
	case zp.KeyPageDown:
		return 0x22
	case zp.KeyEnd:
		return 0x23
	case zp.KeyHome:
		return 0x24
	case zp.KeyLeft:
		return 0x25
	case zp.KeyUp:
		return 0x26
	case zp.KeyRight:
		return 0x27
	case zp.KeyDown:
		return 0x28
	case zp.KeyDelete:
		return 0x2e
	}
	switch {
	case k >= 'a' && k <= 'z':
		return int(k - 'a' + 'A')
	case k >= 'A' && k <= 'Z', k >= '0' && k <= '9':
		return int(k)
	}
	return 0
}

func (b *Browser) Key(e zp.WebKey) bool {
	if b.ctx == nil {
		return false
	}
	m := mods(e.Mods, 0, false)
	code := vk(e.Key)
	if !e.Pressed {
		C.zcef_key(b.ctx, 2, m, C.int(code), 0, 0)
		return true
	}
	C.zcef_key(b.ctx, 0, m, C.int(code), 0, 0)
	var ch rune
	switch {
	case e.Text != "" && e.Mods&(zp.ModCtrl|zp.ModAlt) == 0:
		ch = []rune(e.Text)[0]
	case e.Key == zp.KeyEnter:
		ch = '\r'
	case e.Key == zp.KeyTab:
		ch = '\t'
	}
	if ch != 0 && ch < 0x10000 {
		C.zcef_key(b.ctx, 3, m, C.int(ch), 0, C.uint16_t(ch))
	}
	return true
}

func (b *Browser) Focus(focused bool) {
	if b.ctx == nil {
		return
	}
	f := C.int(0)
	if focused {
		f = 1
	}
	C.zcef_focus(b.ctx, f)
}

// ------------------------------------------------------- callbacks ----

//export zcefSchedule
func zcefSchedule(delayMS C.int64_t) {
	at := time.Now().Add(time.Duration(delayMS) * time.Millisecond)
	pumpAt.Store(at.UnixNano())
	time.AfterFunc(time.Duration(delayMS)*time.Millisecond, func() {
		if opts.Post != nil {
			opts.Post(pump)
			return
		}
		mu.Lock()
		bs := make([]*Browser, 0, len(browsers))
		for _, b := range browsers {
			bs = append(bs, b)
		}
		mu.Unlock()
		for _, b := range bs {
			b.notify()
		}
	})
}

//export zcefViewRect
func zcefViewRect(id C.uintptr_t, w, h *C.int) {
	if b := lookup(id); b != nil {
		*w, *h = C.int(b.w), C.int(b.h)
	}
}

//export zcefScale
func zcefScale(id C.uintptr_t) C.float {
	if b := lookup(id); b != nil {
		return C.float(b.scale)
	}
	return 1
}

//export zcefPaint
func zcefPaint(id C.uintptr_t, n C.int, rects *C.cef_rect_t, buf unsafe.Pointer, w, h C.int) {
	b := lookup(id)
	if b == nil {
		return
	}
	if b.frames.Add(1) == 1 && os.Getenv("ZP_CEF_DEBUG") != "" {
		log.Printf("cef: first frame %dx%d in memory", int(w), int(h))
	}
	W, H := int(w), int(h)
	src := unsafe.Slice((*byte)(buf), W*H*4)
	full := W != b.pw || H != b.ph
	if full {
		b.pix = make([]byte, W*H*4)
		b.pw, b.ph = W, H
	}
	rs := unsafe.Slice(rects, int(n))
	var dirty []image.Rectangle
	if full {
		dirty = []image.Rectangle{image.Rect(0, 0, W, H)}
	} else {
		for _, r := range rs {
			dirty = append(dirty, image.Rect(int(r.x), int(r.y), int(r.x+r.width), int(r.y+r.height)).Intersect(image.Rect(0, 0, W, H)))
		}
	}
	for _, r := range dirty { // BGRA to RGBA
		for y := r.Min.Y; y < r.Max.Y; y++ {
			o := (y*W + r.Min.X) * 4
			s, d := src[o:o+r.Dx()*4], b.pix[o:o+r.Dx()*4]
			for i := 0; i < len(s); i += 4 {
				d[i], d[i+1], d[i+2], d[i+3] = s[i+2], s[i+1], s[i], s[i+3]
			}
		}
	}
	if full {
		b.dirty = nil
		b.img.UpdateRGBA(W, H, b.pix, nil)
	} else {
		b.dirty = append(b.dirty, dirty...)
	}
	b.notify()
}

//export zcefTitle
func zcefTitle(id C.uintptr_t, s *C.char) {
	if b := lookup(id); b != nil {
		t := C.GoString(s)
		b.mu.Lock()
		b.title = t
		b.effects = append(b.effects, zp.WebTitleChanged{Title: t})
		b.mu.Unlock()
	}
}

//export zcefAddress
func zcefAddress(id C.uintptr_t, s *C.char) {
	if b := lookup(id); b != nil {
		u := C.GoString(s)
		b.mu.Lock()
		b.url = u
		b.effects = append(b.effects, zp.WebNavigated{URL: u})
		b.mu.Unlock()
	}
}

//export zcefCursor
func zcefCursor(id C.uintptr_t, t C.int) {
	if b := lookup(id); b != nil {
		c := zp.CursorDefault
		switch t {
		case 2:
			c = zp.CursorPointer
		case 3:
			c = zp.CursorText
		}
		b.mu.Lock()
		b.cursor = c
		b.mu.Unlock()
	}
}

//export zcefLoading
func zcefLoading(id C.uintptr_t, loading, back, fwd C.int) {
	if b := lookup(id); b != nil {
		b.mu.Lock()
		was := b.loading
		b.loading, b.back, b.fwd = loading != 0, back != 0, fwd != 0
		if was && !b.loading {
			b.effects = append(b.effects, zp.WebLoaded{URL: b.url})
		}
		b.mu.Unlock()
		b.notify()
	}
}

//export zcefLoadError
func zcefLoadError(id C.uintptr_t, text, url *C.char) {
	if b := lookup(id); b != nil {
		b.mu.Lock()
		b.effects = append(b.effects, zp.WebLoaded{URL: C.GoString(url), Err: C.GoString(text)})
		b.mu.Unlock()
	}
}

//export zcefPopup
func zcefPopup(id C.uintptr_t, url *C.char) {
	if b := lookup(id); b != nil {
		b.mu.Lock()
		b.effects = append(b.effects, zp.WebOpenRequested{URL: C.GoString(url), NewWindow: true})
		b.mu.Unlock()
	}
}
