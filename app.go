// Package gopu is a GPU-rendered, declarative widget toolkit.
//
// An App owns the connection to the windowing system and runs the event
// loop on the main thread. Windows show trees of elements (see El) and
// report what users do as Events on a channel, so app logic can live in an
// ordinary goroutine that owns its state:
//
//	func main() {
//		app, err := gopu.NewApp()
//		if err != nil {
//			log.Fatal(err)
//		}
//		win := app.NewWindow(gopu.WindowOptions{Title: "Counter"})
//		go func() {
//			n := 0
//			for {
//				win.Show(view(n))
//				switch ev := (<-win.Events()).(type) {
//				case gopu.Click:
//					n++
//				case gopu.CloseRequest:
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
package gopu

import (
	"runtime"
	"sync"
	"time"

	"github.com/undefinedopcode/gopu/internal/gpu/gles"
	"github.com/undefinedopcode/gopu/internal/platform"
	"github.com/undefinedopcode/gopu/internal/platform/wayland"
	"github.com/undefinedopcode/gopu/internal/text"
)

// The windowing system and GL must be driven from one OS thread; keep the
// main goroutine on the main thread so NewApp and Run can use it.
func init() { runtime.LockOSThread() }

// App is a connection to the windowing system and its event loop.
type App struct {
	disp     *wayland.Display
	text     *text.System
	renderer *gles.Renderer

	mu        sync.Mutex
	posted    []func()
	newWins   []*Window
	quit      bool
	windows   []*Window
	hadWindow bool
}

// NewApp connects to the windowing system. Call it, and Run, from the
// main goroutine.
func NewApp() (*App, error) {
	disp, err := wayland.Open()
	if err != nil {
		return nil, err
	}
	ts := text.New(2048)
	// The first run scans the system's fonts; later runs use a cache.
	if err := ts.Warm("sans-serif", "monospace"); err != nil {
		disp.Close()
		return nil, err
	}
	return &App{disp: disp, text: ts}, nil
}

// Post runs f on the event loop's goroutine. It may be called from any
// goroutine.
func (a *App) Post(f func()) {
	a.mu.Lock()
	a.posted = append(a.posted, f)
	a.mu.Unlock()
	a.disp.Wake()
}

// Quit makes Run return after the current iteration.
func (a *App) Quit() {
	a.mu.Lock()
	a.quit = true
	a.mu.Unlock()
	a.disp.Wake()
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
			if w.wantsFrame() {
				timeout = 0 // e.g. the atlas overflowed: draw again now
			}
		}
		ds, err := a.disp.Wait(timeout)
		if err != nil {
			return err
		}
		for _, d := range ds {
			for _, w := range a.windows {
				if w.native == d.Window {
					w.handle(d.Event)
				}
			}
		}
	}
}

// NewWindow creates a window; it may be called from any goroutine. It
// appears once the event loop runs and the window has something to show.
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
		app:    a,
		opts:   opts,
		theme:  opts.Theme,
		events: make(chan Event, 256),
		title:  opts.Title,
		scale:  1,
	}
	a.mu.Lock()
	a.newWins = append(a.newWins, w)
	a.mu.Unlock()
	a.disp.Wake()
	return w
}

var _ platform.Window = (*wayland.Window)(nil)
