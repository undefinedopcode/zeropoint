package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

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

// coveredControls is a page that draws a bar over the top half of its
// field, and cuts off its box's right.
type coveredControls struct{ stuckControls }

func (f *coveredControls) Paint(p *Painter) {
	f.stuckControls.Paint(p)
	at := func(x, y, w, h float32) render.Rect {
		return render.Rect{X: p.ox + x*p.sc, Y: p.oy + y*p.sc, W: w * p.sc, H: h * p.sc}
	}
	p.l.AddSlot("q", at(10, 5, 120, 24))
	p.l.PushClip(render.Clip{Rect: at(0, 0, 20, 300)})
	p.l.AddSlot("c", at(10, 100, 20, 20))
	p.l.PopClip()
	p.Rect(0, 0, 400, 17, RGB(200, 220, 240))
}
func (f *coveredControls) Controls(t *Theme) ([]WebControl, uint64) {
	cs, gen := f.stuckControls.Controls(t)
	cs[1].Y = 100
	return cs, gen
}
func (f *coveredControls) ControlPlaces() []WebControlPlace { return nil }

// A control's drawn where the page's picture has it: what the page draws
// over it covers it, and has the pointer there, as where it's cut off.
func TestWebControlsCovered(t *testing.T) {
	th := LightTheme
	f := &coveredControls{}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	web := h.node("web")
	// The bar is drawn after the field's text box.
	bar, field := -1, -1
	i := 0
	for _, b := range h.w.list.Batches {
		if b.Kind != render.KindQuad {
			continue
		}
		for _, q := range h.w.list.Quads[b.Start:b.End] {
			switch i++; {
			case q.Rect.W == 400*h.w.scale && q.Rect.H == 17*h.w.scale:
				bar = i
			case q.Rect.W == 120*h.w.scale && field < 0:
				field = i
			}
		}
	}
	if field < 0 || bar < field {
		t.Errorf("the field is drawn %d., the bar %d.", field, bar)
	}
	over := func(x, y float32) string {
		h.at(web.abs.X/h.w.scale+x, web.abs.Y/h.w.scale+y)
		if n := h.w.target(); n != nil {
			return n.el.id
		}
		return ""
	}
	for _, c := range []struct {
		x, y float32
		want string
	}{{50, 10, "web"}, {50, 24, "\x00f\x00q"}, {15, 110, "\x00f\x00c"}, {25, 110, "web"}} {
		if got := over(c.x, c.y); got != c.want {
			t.Errorf("at %v,%v: %q, not %q", c.x, c.y, got, c.want)
		}
	}
}
