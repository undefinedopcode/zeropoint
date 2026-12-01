// Package zeropoint is a GPU-rendered, declarative widget toolkit.
//
// An App owns the connection to the windowing system and runs the event
// loop on the main thread. Windows show trees of elements (see El) and
// report what users do as Events on a channel, so app logic can live in an
// ordinary goroutine that owns its state:
//
//	func main() {
//		app, err := zeropoint.NewApp()
//		if err != nil {
//			log.Fatal(err)
//		}
//		win := app.NewWindow(zeropoint.WindowOptions{Title: "Counter"})
//		go func() {
//			n := 0
//			for {
//				win.Show(view(n))
//				switch ev := (<-win.Events()).(type) {
//				case zeropoint.Click:
//					n++
//				case zeropoint.CloseRequest:
//					win.Close()
//					return
//				}
//			}
//		}()
//		if err := app.Run(); err != nil {
//			log.Fatal(err)
//		}
//	}
//
// Hover and press feedback, transitions and window chrome are handled by
// the toolkit without a round trip through app code.
package zeropoint

import (
	"log"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/gpu/gles"
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/platform/wayland"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/internal/text/freetype"
)

// The windowing system and GL must be driven from one OS thread; keep the
// main goroutine on the main thread so NewApp and Run can use it.
func init() { runtime.LockOSThread() }

// App is a connection to the windowing system and its event loop.
type App struct {
	disp     *wayland.Display
	sys      system // disp, or a fake in tests
	text     *text.System
	renderer *gles.Renderer

	mu        sync.Mutex
	posted    []func()
	newWins   []*Window
	quit      bool
	windows   []*Window
	hadWindow bool
}

// system is what windows need from the display connection.
type system interface {
	Wake()
	Mods() uint32
	SetClipboard(text string, primary bool)
	SetClipboardData(mime string, data []byte)
	Clipboard(primary bool) (string, bool)
}

// SetClipboard puts text on the clipboard (safe from any goroutine).
func (a *App) SetClipboard(text string) {
	a.Post(func() { a.sys.SetClipboard(text, false) })
}

// SetClipboardData puts data of a MIME type on the clipboard: an image as
// "image/png", say (safe from any goroutine).
func (a *App) SetClipboardData(mime string, data []byte) {
	data = append([]byte(nil), data...)
	a.Post(func() { a.sys.SetClipboardData(mime, data) })
}

// Clipboard is the clipboard's text, if it has any. It waits for the event
// loop (and briefly for another app sending it), so call it from the
// app's own goroutines, never from a function given to Post.
func (a *App) Clipboard() (string, bool) {
	type res struct {
		s  string
		ok bool
	}
	ch := make(chan res, 1)
	a.Post(func() {
		s, ok := a.sys.Clipboard(false)
		ch <- res{s, ok}
	})
	r := <-ch
	return r.s, r.ok
}

// NewApp connects to the windowing system. Call it, and Run, from the
// main goroutine.
func NewApp() (*App, error) {
	disp, err := wayland.Open()
	if err != nil {
		return nil, err
	}
	ts := text.New(2048, newRasterizer())
	// The first run scans the system's fonts; later runs use a cache.
	if err := ts.Warm("sans-serif", "monospace"); err != nil {
		disp.Close()
		return nil, err
	}
	return &App{disp: disp, sys: disp, text: ts}, nil
}

// newRasterizer picks how glyphs are drawn: FreeType configured like the
// rest of the desktop (fontconfig's antialiasing, hinting and subpixel
// order), unless $ZEROPOINT_TEXT asks for "gray" or "lcd" FreeType rendering,
// or "vector" for the built-in pure-Go rasterizer.
func newRasterizer() text.Rasterizer {
	mode := freetype.ModeSystem
	switch os.Getenv("ZEROPOINT_TEXT") {
	case "vector":
		return nil
	case "gray":
		mode = freetype.ModeGray
	case "lcd":
		mode = freetype.ModeLCD
	}
	r, err := freetype.New(freetype.SystemSettings(), mode)
	if err != nil {
		log.Printf("zeropoint: %v; using the built-in rasterizer", err)
		return nil
	}
	return r
}

// Post runs f on the event loop's goroutine. It may be called from any
// goroutine.
func (a *App) Post(f func()) {
	a.mu.Lock()
	a.posted = append(a.posted, f)
	a.mu.Unlock()
	a.sys.Wake()
}

// Quit makes Run return after the current iteration.
func (a *App) Quit() {
	a.mu.Lock()
	a.quit = true
	a.mu.Unlock()
	a.sys.Wake()
}

// Run processes events until Quit is called or the last window closes.
func (a *App) Run() error {
	defer a.disp.Close()
	for {
		a.mu.Lock()
		posted, newWins, quit := a.posted, a.newWins, a.quit
		a.posted, a.newWins = nil, nil
		a.mu.Unlock()
		if quit {
			return nil
		}
		for _, f := range posted {
			f()
		}
		for _, w := range newWins {
			if err := w.open(); err != nil {
				return err
			}
			a.windows = append(a.windows, w)
			a.hadWindow = true
		}

		live := a.windows[:0]
		for _, w := range a.windows {
			if w.sync() {
				live = append(live, w)
			}
		}
		clear(a.windows[len(live):])
		a.windows = live
		if a.hadWindow && len(a.windows) == 0 {
			return nil
		}

		for _, w := range a.windows {
			if w.wantsFrame() {
				if err := w.render(); err != nil {
					return err
				}
			}
		}

		timeout := time.Duration(-1)
		for _, w := range a.windows {
			for _, at := range []time.Time{w.wakeAt, w.frameDeadline()} {
				if at.IsZero() {
					continue
				}
				if d := time.Until(at); timeout < 0 || d < timeout {
					timeout = max(d, 0)
				}
			}
		}
		ds, err := a.disp.Wait(timeout)
		if err != nil {
			return err
		}
		now := time.Now()
		for _, w := range a.windows {
			if !w.wakeAt.IsZero() && !now.Before(w.wakeAt) {
				w.wakeAt, w.dirty = time.Time{}, true
			}
		}
		for _, d := range ds {
			for _, w := range a.windows {
				if w.native == platform.Window(d.Window) {
					w.handle(d.Event)
				}
			}
		}
		for _, w := range a.windows {
			w.flushFocus()
		}
	}
}

// NewWindow creates a window; it may be called from any goroutine. It
// appears once the event loop runs and the window has something to show.
// $ZEROPOINT_POPUPS=off keeps its popovers (menus, tooltips) inside it
// rather than in popup surfaces of their own, as on a platform without
// them: for Window.Capture to include them, say.
func (a *App) NewWindow(opts WindowOptions) *Window {
	if opts.Width <= 0 {
		opts.Width = 960
	}
	if opts.Height <= 0 {
		opts.Height = 640
	}
	if opts.Theme == nil {
		opts.Theme = &DarkTheme
	}
	w := &Window{
		app:      a,
		opts:     opts,
		theme:    opts.Theme,
		look:     opts.Theme.Look,
		events:   make(chan Event, 256),
		title:    opts.Title,
		scale:    1,
		noPopups: os.Getenv("ZEROPOINT_POPUPS") == "off",
	}
	a.mu.Lock()
	a.newWins = append(a.newWins, w)
	a.mu.Unlock()
	a.sys.Wake()
	return w
}
