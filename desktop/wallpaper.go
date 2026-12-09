package desktop

import (
	"errors"
	"image"
	"os"
	"sync"
	"time"
)

// WallpaperSize is the most pixels a side Wallpaper's image has: enough
// for its colors.
const WallpaperSize = 64

// ErrNoWallpaper: the wallpaper can't be found (or, off a Mac, isn't
// read).
var ErrNoWallpaper = errors.New("desktop: no wallpaper to read")

// Wallpaper is the desktop's wallpaper as it is now, small
// (WallpaperSize), for its colors (schemes.WallpaperTint): on macOS the
// screen with the key window's, an aerial's still. Elsewhere, for now,
// ErrNoWallpaper. Decoding takes a moment: call it off the event loop.
func Wallpaper() (*image.RGBA, error) {
	p := wallpaperPath()
	if p == "" {
		return nil, ErrNoWallpaper
	}
	return decodeWallpaper(p, WallpaperSize)
}

// WallpaperPoll is how often WatchWallpaper looks: there's no notice of
// a new wallpaper, so the file it is and its time are compared.
var WallpaperPoll = 5 * time.Second

// WatchWallpaper calls f (on its own goroutine) with the wallpaper
// (Wallpaper's) at first and each time it changes: another file, or the
// same one rewritten. Switching spaces, screens changing and light or
// dark changing have it look at once (on macOS, in an app that's
// running: App.Run). Off a Mac, ErrNoWallpaper.
func WatchWallpaper(f func(*image.RGBA)) (stop func(), err error) {
	if wallpaperPath() == "" {
		return nil, ErrNoWallpaper
	}
	wallpaperWatch.Do(watchWallpaperNative)
	done := make(chan struct{})
	pokes := make(chan struct{}, 1)
	pokesMu.Lock()
	pokers[pokes] = true
	pokesMu.Unlock()
	go func() {
		last := ""
		tick := time.NewTicker(WallpaperPoll)
		defer tick.Stop()
		for {
			p := wallpaperPath()
			key := p
			if wallpaperDark() { // a dynamic wallpaper's dark image
				key += "\x00dark"
			}
			if st, err := os.Stat(p); err == nil {
				key += "\x00" + st.ModTime().String()
			}
			if p != "" && key != last {
				if img, err := decodeWallpaper(p, WallpaperSize); err == nil {
					last = key
					f(img)
				}
			}
			select {
			case <-done:
				return
			case <-tick.C:
			case <-pokes:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			pokesMu.Lock()
			delete(pokers, pokes)
			pokesMu.Unlock()
			close(done)
		})
	}, nil
}

var (
	wallpaperWatch sync.Once
	pokesMu        sync.Mutex
	pokers         = map[chan struct{}]bool{} // the watchers' (pokeWallpaper)
)

// pokeWallpaper has the watchers look now (never waiting: it's called
// from the system's thread).
func pokeWallpaper() {
	pokesMu.Lock()
	defer pokesMu.Unlock()
	for c := range pokers {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}
