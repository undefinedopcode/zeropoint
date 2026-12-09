package desktop

// #cgo CFLAGS: -x objective-c
// #cgo LDFLAGS: -framework AppKit -framework CoreFoundation
// #include "appearance_darwin.h"
import "C"

import (
	"sync"

	zp "github.com/undefinedopcode/zeropoint"
)

// macAccents are the system's accent colours, by AppleAccentColor
// (graphite -1, then red 0 to pink 6); with none chosen ("multicolour"),
// blue.
var macAccents = map[int]zp.Color{
	-1: zp.Hex("#8C8C8C"), 0: zp.Hex("#E0383E"), 1: zp.Hex("#F7821B"), 2: zp.Hex("#FFC600"),
	3: zp.Hex("#62BA46"), 4: zp.Hex("#007AFF"), 5: zp.Hex("#953D96"), 6: zp.Hex("#F74F9E"),
}

// nativeAppearance is the Mac's appearance: there's no settings portal.
func nativeAppearance() (Appearance, bool, error) {
	a := Appearance{Scheme: Light, Desktop: "macOS"}
	if C.zp_mac_dark() != 0 {
		a.Scheme = Dark
	}
	acc, ok := macAccents[int(C.zp_mac_accent())]
	if !ok {
		acc = macAccents[4]
	}
	a.Accent = acc
	a.HighContrast = C.zp_mac_contrast() != 0
	a.ReducedMotion = C.zp_mac_reduce_motion() != 0
	a.mac = macSystemColors(a.Scheme == Dark)
	if a.mac.accent.A > 0 {
		a.Accent = a.mac.accent
	}
	return a, true, nil
}

// macSystemColors are the system's colors in the light or dark
// appearance, each over the window (some are see-through: labels,
// separators).
func macSystemColors(dark bool) macColors {
	var v [C.ZP_MAC_COLORS * 4]C.double
	C.zp_mac_colors(cbool(dark), &v[0])
	at := func(i int) zp.Color {
		return zp.Color{R: float32(v[4*i]), G: float32(v[4*i+1]), B: float32(v[4*i+2]), A: float32(v[4*i+3])}
	}
	win := at(0)
	if win.A == 0 {
		return macColors{}
	}
	win.A = 1
	over := func(i int) zp.Color {
		c := at(i)
		if c.A == 0 {
			return c
		}
		return win.Mix(zp.Color{R: c.R, G: c.G, B: c.B, A: 1}, c.A)
	}
	return macColors{window: win, label: over(1), secondary: over(2), separator: over(3),
		accent: over(4), red: over(5), selection: over(6)}
}

var (
	macWatch    sync.Once
	macMu       sync.Mutex
	macWatchers = map[int]func(Appearance){}
	macNext     int
	macChanged  = make(chan struct{}, 1)
)

//export zpMacAppearanceChanged
func zpMacAppearanceChanged() {
	select { // (from the system's thread: never wait)
	case macChanged <- struct{}{}:
	default:
	}
}

// watchNative calls f as the Mac's appearance changes. The system says
// so through the main thread's run loop: in an app that's running (App.Run).
func watchNative(f func(Appearance)) (func(), bool, error) {
	macWatch.Do(func() {
		C.zp_mac_watch()
		go func() {
			// (the fields the Mac's says)
			key := func(a Appearance) [5]any { return [5]any{a.Scheme, a.Accent, a.HighContrast, a.ReducedMotion, a.mac} }
			last, _, _ := nativeAppearance()
			for range macChanged {
				a, _, _ := nativeAppearance()
				if key(a) == key(last) {
					continue
				}
				last = a
				macMu.Lock()
				fs := make([]func(Appearance), 0, len(macWatchers))
				for _, f := range macWatchers {
					fs = append(fs, f)
				}
				macMu.Unlock()
				for _, f := range fs {
					f(a)
				}
			}
		}()
	})
	macMu.Lock()
	id := macNext
	macNext++
	macWatchers[id] = f
	macMu.Unlock()
	return func() {
		macMu.Lock()
		delete(macWatchers, id)
		macMu.Unlock()
	}, true, nil
}
