package zeropoint

import "testing"

// stuckControls is a page with a field in a header that sticks to the
// top as it scrolls, and one that scrolls with the page. Like a page on
// a thread of its own, it moves on whenever it likes: next is where it
// has got to, scrollY and the rest what the window was last shown.
type stuckControls struct {
	fakeControls
	next   float32
	builds int
}

func (f *stuckControls) places() []WebControlPlace {
	return []WebControlPlace{
		{Key: "q", X: 10, Y: f.scrollY + 5},
		{Key: "c", X: 10, Y: 400},
	}
}
func (f *stuckControls) Controls(t *Theme) ([]WebControl, uint64) {
	f.builds++
	return []WebControl{
		{Key: "q", El: TextInput(t, "\x00f\x00q", ""), X: 10, Y: f.scrollY + 5, W: 120, H: 24},
		{Key: "c", El: Checkbox(t, "\x00f\x00c", "", false), X: 10, Y: 400, W: 20, H: 20},
	}, f.gen
}
func (f *stuckControls) TakeFrame()                       { f.scrollY = f.next }
func (f *stuckControls) ControlPlaces() []WebControlPlace { return f.places() }

// A page's controls are drawn where they are in the very picture they're
// drawn over, in the same frame, without being built again.
func TestWebControlsKeepUp(t *testing.T) {
	th := LightTheme
	f := &stuckControls{}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	sc, web := h.w.scale, h.node("web")
	built := f.builds
	for _, y := range []float32{7.25, 40.5, 133.75, 90} {
		f.next = y
		h.w.dirty = true
		h.paint() // one frame, no more
		if q := h.node("\x00f\x00q"); q.abs.Y != web.abs.Y+5*sc {
			t.Errorf("scrolled to %v: the stuck field is at %v, not 5", y, (q.abs.Y-web.abs.Y)/sc)
		}
		if c := h.node("\x00f\x00c"); c.abs.Y != web.abs.Y+(400-y)*sc {
			t.Errorf("scrolled to %v: the box is at %v, not %v", y, (c.abs.Y-web.abs.Y)/sc, 400-y)
		}
	}
	if f.builds != built {
		t.Errorf("scrolling built the controls %d times", f.builds-built)
	}
	// Different controls are in the frame they first show in, too.
	f.gen++
	h.w.dirty = true
	h.paint()
	if f.builds != built+1 || h.w.treeDirty {
		t.Errorf("a new control waited for another frame (%d builds)", f.builds-built)
	}
}
