package zeropoint

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// IdleWatch watches for the user leaving the keyboard and pointer alone
// (Wayland's ext-idle-notify; macOS's input idle time).
type IdleWatch struct {
	app    *App
	events chan bool
	stop   func()
	done   chan struct{}
}

// WatchIdle calls f with true once the user's been idle for after, and
// with false when they're back, on a goroutine of its own (in order).
// Where the platform can't tell (a compositor without the protocol), it
// never calls f. Safe from any goroutine.
func (a *App) WatchIdle(after time.Duration, f func(idle bool)) *IdleWatch {
	w := &IdleWatch{app: a, events: make(chan bool, 16), done: make(chan struct{})}
	go func() {
		for {
			select {
			case idle := <-w.events:
				f(idle)
			case <-w.done:
				return
			}
		}
	}()
	a.Post(func() {
		iw, ok := a.sys.(platform.IdleWatcher)
		if !ok {
			return
		}
		select {
		case <-w.done:
			return
		default:
		}
		if stop, ok := iw.WatchIdle(after, func(idle bool) {
			select {
			case w.events <- idle:
			case <-w.done:
			}
		}); ok {
			w.stop = stop
		}
	})
	return w
}

// Stop ends the watch.
func (w *IdleWatch) Stop() {
	select {
	case <-w.done:
		return
	default:
	}
	close(w.done)
	w.app.Post(func() {
		if w.stop != nil {
			w.stop()
			w.stop = nil
		}
	})
}
