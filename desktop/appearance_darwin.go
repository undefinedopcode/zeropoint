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
	return a, true, nil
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
			key := func(a Appearance) [4]any { return [4]any{a.Scheme, a.Accent, a.HighContrast, a.ReducedMotion} }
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
