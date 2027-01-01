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
	"bytes"
	"log"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// The windowing system and GL must be driven from one OS thread; keep the
// main goroutine on the main thread so NewApp and Run can use it.
func init() { runtime.LockOSThread() }

// App is a connection to the windowing system and its event loop.
type App struct {
	disp     platform.Display
	sys      system // disp, or a fake in tests
	text     *text.System
	renderer gpuRenderer

	mu        sync.Mutex
	posted    []func()
	injected  []injectedEvent // (Window.InjectScroll)
	newWins   []*Window
	quit      bool
	places    *windowPlaces // RememberWindows (the event loop's)
	windows   []*Window
	hadWindow bool
	// keepRunning: Run carries on with no windows (SetKeepRunning).
	keepRunning atomic.Bool
	reopen      func() // OnReopen's (under mu)

	// A WebWorker's yield: in one, what's held for after it, and whether
	// it scrolled anything.
	yielding bool
	held     []platform.Delivery
	scrolled bool
}

// system is what windows need from the display connection.
type system interface {
	Wake()
	Mods() uint32
	SetClipboard(text string, primary bool)
	SetClipboardData(items []platform.ClipData)
	ClipboardTypes() []string
	ClipboardData(mime string) ([]byte, bool)
	Clipboard(primary bool) (string, bool)
}

// SetClipboard puts text on the clipboard (safe from any goroutine).
func (a *App) SetClipboard(text string) {
	a.Post(func() { a.sys.SetClipboard(text, false) })
}

// SetClipboardData puts data of a MIME type on the clipboard: an image as
// "image/png", say (safe from any goroutine).
func (a *App) SetClipboardData(mime string, data []byte) {
	a.SetClipboardItems(ClipData{MIME: mime, Data: data})
}

// ClipData is something on the clipboard, in one of its MIME types.
type ClipData = platform.ClipData

// SetClipboardItems puts one thing on the clipboard, in each of the types
// given, from which whoever pastes it takes what it can use: formatted
// text as "text/html" and "text/plain", say (safe from any goroutine).
func (a *App) SetClipboardItems(items ...ClipData) {
	items = slices.Clone(items)
	for i := range items {
		items[i].Data = bytes.Clone(items[i].Data)
	}
	a.Post(func() { a.sys.SetClipboardData(items) })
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

// ClipboardTypes are the MIME types of what's on the clipboard. (As
// Clipboard, it's for the app's own goroutines.)
func (a *App) ClipboardTypes() []string {
	ch := make(chan []string, 1)
	a.Post(func() { ch <- a.sys.ClipboardTypes() })
	return <-ch
}

// ClipboardData is what's on the clipboard, in one of its types. (As
// Clipboard, it's for the app's own goroutines.)
func (a *App) ClipboardData(mime string) ([]byte, bool) {
	type res struct {
		b  []byte
		ok bool
	}
	ch := make(chan res, 1)
	a.Post(func() {
		b, ok := a.sys.ClipboardData(mime)
		ch <- res{b, ok}
	})
	r := <-ch
	return r.b, r.ok
}

// NewApp connects to the windowing system. Call it, and Run, from the
// main goroutine.
func NewApp() (*App, error) {
	disp, err := openDisplay()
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

// Post runs f on the event loop's goroutine. It may be called from any
// goroutine.
func (a *App) Post(f func()) {
	a.mu.Lock()
	a.posted = append(a.posted, f)
	a.mu.Unlock()
	a.sys.Wake()
}

// SetKeepRunning has Run carry on when the last window closes (on), for
// an app that lives on in a status item and opens a window again from
// it; Quit ends it. Off (the default), closing the last window ends Run.
func (a *App) SetKeepRunning(on bool) {
	a.keepRunning.Store(on)
	a.hooks()
	a.sys.Wake()
}

// OnReopen sets what clicking the app's Dock icon does while it has no
// window showing (macOS): open one, say. f is called on a goroutine of
// its own. Elsewhere it's never called.
func (a *App) OnReopen(f func()) {
	a.mu.Lock()
	a.reopen = f
	a.mu.Unlock()
	a.hooks()
}

// hooks tells the display what its app-wide requests do: quitting with
// no windows ends Run.
func (a *App) hooks() {
	h, ok := a.sys.(platform.AppHooks)
	if !ok {
		return
	}
	h.SetAppHooks(func() {
		a.mu.Lock()
		f := a.reopen
		a.mu.Unlock()
		if f != nil {
			go f()
		}
	}, a.Quit)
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
	defer func() {
		for _, w := range a.windows {
			w.leave()
		}
	}()
	if ld, ok := a.disp.(platform.LiveDisplay); ok {
		ld.SetLive(a.live)
		defer ld.SetLive(nil)
	}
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
		if a.hadWindow && len(a.windows) == 0 && !a.keepRunning.Load() {
			return nil
		}

		for _, w := range a.windows {
			if w.wantsFrame() {
				w.work()
				if err := w.render(); err != nil {
					return err
				}
			}
		}

		timeout := time.Duration(-1)
		a.mu.Lock()
		injected := len(a.injected) > 0
		a.mu.Unlock()
		if len(a.held) > 0 || injected {
			timeout = 0 // what came during a yield, now
		}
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
		ds, err := a.waitEvents(timeout)
		if err != nil {
			return err
		}
		if len(a.held) > 0 {
			ds = append(a.held, ds...)
			a.held = nil
		}
		now := time.Now()
		for _, w := range a.windows {
			if !w.wakeAt.IsZero() && !now.Before(w.wakeAt) {
				w.wakeAt, w.dirty = time.Time{}, true
			}
		}
		a.deliver(ds)
	}
}

// deliver hands each window its events.
func (a *App) deliver(ds []platform.Delivery) {
	for _, d := range ds {
		for _, w := range a.windows {
			if w.native == d.Window {
				w.handle(d.Event)
			}
		}
	}
	for _, w := range a.windows {
		w.flushFocus()
	}
}

// yield is a WebWorker's: a turn of the loop in the middle of its Work.
// The wheel scrolls, and windows it scrolled are drawn; the other events
// are held for the loop after Work (in order: those that came before and
// after them), and posted functions and new trees wait.
func (a *App) yield() {
	if a.yielding || a.disp == nil {
		return
	}
	a.yielding = true
	defer func() { a.yielding = false }()
	ds, err := a.waitEvents(0)
	if err != nil {
		return // (the loop's next Wait has it)
	}
	for _, d := range ds {
		if !yieldEvent(d.Event) {
			a.held = append(a.held, d)
			continue
		}
		if isScroll(d.Event) {
			a.scrolled = true
		}
		a.deliver([]platform.Delivery{d})
	}
	if !a.scrolled {
		return
	}
	drawn := false
	for _, w := range a.windows {
		if !w.closed && w.wantsFrame() {
			if err := w.render(); err != nil {
				log.Printf("zeropoint: %v", err)
			}
			drawn = true
		}
	}
	if drawn {
		a.scrolled = false
	}
}

// waitEvents is the display's Wait, with the events injected meanwhile
// after its own.
func (a *App) waitEvents(timeout time.Duration) ([]platform.Delivery, error) {
	ds, err := a.disp.Wait(timeout)
	a.mu.Lock()
	in := a.injected
	a.injected = nil
	a.mu.Unlock()
	for _, e := range in {
		if e.w.native != nil {
			ds = append(ds, platform.Delivery{Window: e.w.native, Event: e.e})
		}
	}
	return ds, err
}

type injectedEvent struct {
	w *Window
	e platform.Event
}

// inject queues e for w as if it came from the display.
func (a *App) inject(w *Window, es ...platform.Event) {
	a.mu.Lock()
	for _, e := range es {
		a.injected = append(a.injected, injectedEvent{w, e})
	}
	a.mu.Unlock()
	a.sys.Wake()
}

// InjectPointer moves the pointer to (x, y), logical pixels in the
// window, as the mouse would: for automating the app (a benchmark, a
// demo). Safe from any goroutine; it's ignored till the window's open.
func (w *Window) InjectPointer(x, y float32) {
	w.app.inject(w, platform.PointerEvent{Kind: platform.PointerEnter, X: x, Y: y},
		platform.PointerEvent{Kind: platform.PointerMove, X: x, Y: y})
}

// InjectScroll turns the wheel, by dx and dy logical pixels, where the
// pointer is (InjectPointer), as the mouse would. Safe from any
// goroutine.
func (w *Window) InjectScroll(dx, dy float32) {
	w.app.inject(w, platform.PointerEvent{Kind: platform.PointerScroll, ScrollX: dx, ScrollY: dy, Source: platform.SourceWheel})
}

// yieldEvent says whether a yield passes e on: a scroll, or a frame
// callback (to draw the next).
func yieldEvent(e platform.Event) bool {
	_, frame := e.(platform.FrameEvent)
	return frame || isScroll(e)
}

func isScroll(e platform.Event) bool {
	p, ok := e.(platform.PointerEvent)
	return ok && p.Kind == platform.PointerScroll
}

// live runs inside the platform's own modal loop (macOS's live resize):
// it handles the events so far and draws the windows that want a frame,
// at their new size. The tree is laid out afresh for it, and the app's
// answer to the Resize (a new Show) comes into a later one.
func (a *App) live(ds []platform.Delivery) {
	a.deliver(ds)
	for _, w := range a.windows {
		w.mu.Lock()
		closing := w.closing
		w.mu.Unlock()
		if closing || w.closed {
			continue // Run closes it, outside the platform's loop
		}
		if w.sync() && w.wantsFrame() {
			if err := w.render(); err != nil {
				log.Printf("zeropoint: %v", err)
			}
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
