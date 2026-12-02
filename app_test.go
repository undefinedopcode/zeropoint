package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// destroyCount is a native window that counts its Destroys.
type destroyCount struct {
	*fakeNative
	destroyed int
}

func (d *destroyCount) Destroy() { d.destroyed++ }

// Inside the platform's own loop (a live resize) the app handles the
// events so far, but leaves closing a window to Run.
func TestLive(t *testing.T) {
	h := newHarness(t, Col())
	nat := &destroyCount{fakeNative: h.native}
	h.w.native = nat
	a := h.w.app
	a.windows = []*Window{h.w}
	h.w.mu.Lock()
	h.w.closing = true
	h.w.mu.Unlock()
	a.live([]platform.Delivery{{Window: nat, Event: platform.ConfigureEvent{
		W: 640, H: 480, State: platform.StateActivated | platform.StateResizing,
		Decoration: platform.DecorationClient, Serial: 2,
	}}})
	if nat.destroyed != 0 || h.w.closed {
		t.Fatal("closed inside the platform's loop")
	}
	var resized bool
	for _, e := range h.events() {
		if r, ok := e.(Resize); ok && r.W > 0 && r.W <= 640 {
			resized = true
		}
	}
	if !resized {
		t.Fatal("the configure wasn't handled")
	}
}
