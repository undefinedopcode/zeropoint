//go:build linux

package angle

/*
#include "egl.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"unsafe"
)

// The GL thread: everything ANGLE does happens on it.
var (
	threadOnce sync.Once
	jobs       chan job
	display    C.EGLDisplay
	backend    string
	startErr   error
)

type job struct {
	c    *Context // made current first (nil: none)
	fns  []func()
	done chan struct{} // closed when they've run (nil: don't wait)
}

// start starts the GL thread, loads ANGLE and makes its display: over
// Vulkan, else GLES (ZEROPOINT_ANGLE_BACKEND=gles or vulkan picks one).
func start() error {
	threadOnce.Do(func() {
		jobs = make(chan job, 64)
		ready := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			startErr = open()
			close(ready)
			var cur *Context
			for j := range jobs {
				if j.c != nil && j.c != cur && !j.c.closed {
					if C.zp_make_current(display, j.c.surf, j.c.ctx) == 0 {
						j.c.lost = true
					}
					cur = j.c
				}
				if j.c == nil || !j.c.lost {
					for _, f := range j.fns {
						f()
					}
				}
				if j.c != nil && j.c.closed && cur == j.c {
					cur = nil
				}
				if j.done != nil {
					close(j.done)
				}
			}
		}()
		<-ready
	})
	return startErr
}

func open() error {
	if err := loadLib(); err != nil {
		return err
	}
	want := os.Getenv("ZEROPOINT_ANGLE_BACKEND")
	for _, b := range []string{"vulkan", "gles"} {
		if want != "" && want != b {
			continue
		}
		if d := C.zp_display(boolInt(b == "vulkan")); d != 0 {
			display, backend = d, b
			return nil
		}
	}
	return fmt.Errorf("angle: no display (EGL error 0x%x)", int(C.zp_error()))
}

// Available says whether WebGL can be had, starting ANGLE if it hasn't
// been.
func Available() bool { return start() == nil }

// Backend is what ANGLE draws with: "vulkan" or "gles" ("" without it).
func Backend() string {
	if start() != nil {
		return ""
	}
	return backend
}

func boolInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Options are a context's: WebGL's context attributes, as made.
type Options struct {
	Version   int // 1 or 2
	Alpha     bool
	Depth     bool
	Stencil   bool
	Antialias bool
}

// Context is a WebGL context: an ANGLE context in WebGL compatibility
// mode, whose default framebuffer is a pbuffer the canvas's size.
type Context struct {
	o       Options
	cfg     C.EGLConfig
	ctx     C.EGLContext
	surf    C.EGLSurface
	w, h    int
	pending []func()
	lost    bool // its context couldn't be made current
	closed  bool
	mu      sync.Mutex // pending
}

// New makes a context with a w×h drawing buffer.
func New(o Options, w, h int) (*Context, error) {
	if err := start(); err != nil {
		return nil, err
	}
	c := &Context{o: o, w: max(1, w), h: max(1, h)}
	var err error
	run(nil, func() {
		samples := 0
		if o.Antialias {
			samples = 4
		}
		c.cfg = C.zp_config(display, boolInt(o.Alpha), boolInt(o.Depth), boolInt(o.Stencil), C.int(samples))
		if c.cfg == 0 && samples > 0 { // no multisampled config: without
			c.cfg = C.zp_config(display, boolInt(o.Alpha), boolInt(o.Depth), boolInt(o.Stencil), 0)
		}
		if c.cfg == 0 {
			err = errors.New("angle: no config")
			return
		}
		major := 3
		if o.Version == 1 {
			major = 2
		}
		c.ctx = C.zp_context(display, c.cfg, C.int(major))
		if c.ctx == C.EGLContext(C.EGL_NO_CONTEXT) {
			err = fmt.Errorf("angle: no context (EGL error 0x%x)", int(C.zp_error()))
			return
		}
		c.surf = C.zp_pbuffer(display, c.cfg, C.int(c.w), C.int(c.h))
		if c.surf == C.EGLSurface(C.EGL_NO_SURFACE) {
			C.zp_destroy_context(display, c.ctx)
			err = fmt.Errorf("angle: no %d×%d surface (EGL error 0x%x)", c.w, c.h, int(C.zp_error()))
		}
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// run runs fns on the GL thread, c current, and waits for them.
func run(c *Context, fns ...func()) {
	done := make(chan struct{})
	jobs <- job{c: c, fns: fns, done: done}
	<-done
}

// Do queues f to run on the GL thread with the context current: GL
// calls that answer nothing. What it uses must be copied first.
func (c *Context) Do(f func()) {
	c.mu.Lock()
	c.pending = append(c.pending, f)
	n := len(c.pending)
	c.mu.Unlock()
	if n >= 4096 {
		c.Flush()
	}
}

// Sync runs what's queued and then f, and waits: GL calls that answer.
func (c *Context) Sync(f func()) {
	c.mu.Lock()
	fns := append(c.pending, f)
	c.pending = nil
	c.mu.Unlock()
	run(c, fns...)
}

// Flush sends what's queued to the GL thread without waiting.
func (c *Context) Flush() {
	c.mu.Lock()
	fns := c.pending
	c.pending = nil
	c.mu.Unlock()
	if len(fns) > 0 {
		jobs <- job{c: c, fns: fns}
	}
}

// Size is the drawing buffer's size.
func (c *Context) Size() (w, h int) { return c.w, c.h }

// Lost says whether the context is gone (it couldn't be made current).
func (c *Context) Lost() bool {
	c.Sync(func() {})
	return c.lost
}

// Resize gives the context a new w×h drawing buffer, cleared, as setting
// a canvas's size does.
func (c *Context) Resize(w, h int) {
	w, h = max(1, w), max(1, h)
	if w == c.w && h == c.h {
		return
	}
	c.w, c.h = w, h
	c.Sync(func() {
		s := C.zp_pbuffer(display, c.cfg, C.int(w), C.int(h))
		if s == C.EGLSurface(C.EGL_NO_SURFACE) {
			c.lost = true
			return
		}
		C.zp_make_current(display, s, c.ctx)
		C.zp_destroy_surface(display, c.surf)
		c.surf = s
	})
}

// Frame reads the drawing buffer into dst (w×h×4 bytes, premultiplied
// RGBA, rows top first), as the page shows it. premultiplied says the
// buffer is already (WebGL's premultipliedAlpha); without alpha, the
// result is opaque. The context's GL state is as it was.
func (c *Context) Frame(dst []byte, premultiplied bool) {
	w, h := c.w, c.h
	if len(dst) < 4*w*h {
		return
	}
	c.Sync(func() {
		readDefault(dst[:4*w*h], w, h, c.o.Version != 1)
	})
	c.finishFrame(dst, w, h, premultiplied)
}

// FrameAsync is Frame without waiting: dst is read on the GL thread once
// what's queued has run, and done called there after (not at all if
// the context is lost). dst mustn't be touched until then.
func (c *Context) FrameAsync(dst []byte, premultiplied bool, done func()) bool {
	w, h := c.w, c.h
	if len(dst) < 4*w*h {
		return false
	}
	c.Do(func() {
		readDefault(dst[:4*w*h], w, h, c.o.Version != 1)
		c.finishFrame(dst, w, h, premultiplied)
		done()
	})
	c.Flush()
	return true
}

// finishFrame turns a read drawing buffer the page's way up, and
// premultiplies it (or makes it opaque) as Frame says.
func (c *Context) finishFrame(dst []byte, w, h int, premultiplied bool) {
	// Bottom first → top first.
	row := make([]byte, 4*w)
	for y := range h / 2 {
		a, b := dst[4*w*y:4*w*(y+1)], dst[4*w*(h-1-y):4*w*(h-y)]
		copy(row, a)
		copy(a, b)
		copy(b, row)
	}
	switch {
	case !c.o.Alpha:
		for i := 3; i < 4*w*h; i += 4 {
			dst[i] = 255
		}
	case !premultiplied:
		for i := 0; i < 4*w*h; i += 4 {
			a := uint32(dst[i+3])
			for k := range 3 {
				dst[i+k] = byte((uint32(dst[i+k])*a + 127) / 255)
			}
		}
	}
}

// readDefault reads the default framebuffer, keeping the bindings and
// pack state the page set (without making errors, which the page would
// see).
func readDefault(dst []byte, w, h int, es3 bool) {
	var fb, pbo, align, rowLen, skipRows, skipPx int32
	which := uint32(FRAMEBUFFER)
	if es3 {
		which = READ_FRAMEBUFFER
		GetIntegerv(READ_FRAMEBUFFER_BINDING, unsafe.Pointer(&fb))
		GetIntegerv(PIXEL_PACK_BUFFER_BINDING, unsafe.Pointer(&pbo))
		GetIntegerv(PACK_ROW_LENGTH, unsafe.Pointer(&rowLen))
		GetIntegerv(PACK_SKIP_ROWS, unsafe.Pointer(&skipRows))
		GetIntegerv(PACK_SKIP_PIXELS, unsafe.Pointer(&skipPx))
		BindBuffer(PIXEL_PACK_BUFFER, 0)
		PixelStorei(PACK_ROW_LENGTH, 0)
		PixelStorei(PACK_SKIP_ROWS, 0)
		PixelStorei(PACK_SKIP_PIXELS, 0)
	} else {
		GetIntegerv(FRAMEBUFFER_BINDING, unsafe.Pointer(&fb))
	}
	GetIntegerv(PACK_ALIGNMENT, unsafe.Pointer(&align))
	BindFramebuffer(which, 0)
	PixelStorei(PACK_ALIGNMENT, 4)
	ReadPixels(0, 0, int32(w), int32(h), RGBA, UNSIGNED_BYTE, unsafe.Pointer(&dst[0]))
	BindFramebuffer(which, uint32(fb))
	PixelStorei(PACK_ALIGNMENT, align)
	if es3 {
		BindBuffer(PIXEL_PACK_BUFFER, uint32(pbo))
		PixelStorei(PACK_ROW_LENGTH, rowLen)
		PixelStorei(PACK_SKIP_ROWS, skipRows)
		PixelStorei(PACK_SKIP_PIXELS, skipPx)
	}
}

// Close frees the context.
func (c *Context) Close() {
	if c.closed {
		return
	}
	c.Sync(func() {
		C.zp_make_current(display, C.EGLSurface(C.EGL_NO_SURFACE), C.EGLContext(C.EGL_NO_CONTEXT))
		C.zp_destroy_surface(display, c.surf)
		C.zp_destroy_context(display, c.ctx)
		c.closed = true
	})
}
