//go:build darwin

package cocoa

/*
#cgo LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>
static double cp_idle_seconds(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType);
}
*/
import "C"

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

var _ platform.IdleWatcher = (*Display)(nil)

// idlePoll is how often the HID idle time is read.
const idlePoll = 2 * time.Second

// WatchIdle polls the system's time since the last input
// (platform.IdleWatcher): idle once it's after, back when it's less
// than a poll.
func (d *Display) WatchIdle(after time.Duration, f func(idle bool)) (stop func(), ok bool) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(idlePoll)
		defer t.Stop()
		idle := false
		for {
			select {
			case <-done:
				return
			case <-t.C:
			}
			since := time.Duration(float64(C.cp_idle_seconds()) * float64(time.Second))
			switch {
			case !idle && since >= after:
				idle = true
				f(true)
			case idle && since < idlePoll:
				idle = false
				f(false)
			}
		}
	}()
	return func() {
		select {
		case <-done:
		default:
			close(done)
		}
	}, true
}
