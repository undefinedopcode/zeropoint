package web

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// paintZero paints z once, w by h.
func paintZero(z *Zero, w, h float32) {
	l := &render.List{}
	z.Paint(canvasx.NewPainter(l, testText, w, h, 1, time.Now(), false).(*zp.Painter))
}

// inView are where z's controls are in the view, by name.
func inView(z *Zero) map[string][2]float32 {
	ox, oy := z.ControlsOffset()
	out := map[string][2]float32{}
	for _, p := range z.ControlPlaces() {
		out[p.Key] = [2]float32{p.X - ox, p.Y - oy}
	}
	return out
}

const stuckPage = `<!doctype html><style>body{margin:0}input{display:block;box-sizing:border-box;height:20px}</style>
<div style="position:sticky;top:5px;height:30px"><input id=stuck></div>
<div style="height:100px"></div><input id=loose><iframe srcdoc="<body style='margin:0'><input>" style="display:block;border:0;height:60px"></iframe>
<div style="height:3000px"></div>`

// While the page scrolls on its own thread, what the window reads of it
// is all of one frame: a field in a sticky header stays put, one in the
// page goes with it, and none are built again for having moved.
func TestThreadControlsKeepUp(t *testing.T) {
	w := newThreadWindow(t, stuckPage+`<script>
var y = 0; function go() { scrollTo(0, y = (y + 1.5) % 90); requestAnimationFrame(go) }
setTimeout(go, 300)</script>`)
	w.until(t, 5*time.Second, "three controls", func() bool {
		cs, _ := w.z.Controls(&zp.LightTheme)
		return len(cs) == 3
	})
	gen := w.z.ControlsGen()
	seen := map[float32]bool{}
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
		w.z.TakeFrame()
		_, oy := w.z.ControlsOffset()
		w.l.Reset()
		w.z.Update(&w.state)
		time.Sleep(3 * time.Millisecond) // the page moves on meanwhile
		w.z.Paint(canvasx.NewPainter(&w.l, testText, 400, 300, 1, time.Now(), false).(*zp.Painter))
		time.Sleep(3 * time.Millisecond)
		if _, y := w.z.ControlsOffset(); y != oy {
			t.Fatalf("scrolled from %v to %v within a frame", oy, y)
		}
		seen[oy] = true
		var ys []string
		for _, p := range inView(w.z) {
			ys = append(ys, fmt.Sprint(math.Round(float64(p[1])*100)/100))
		}
		has := func(y float32) bool {
			for _, s := range ys {
				if s == fmt.Sprint(math.Round(float64(y)*100)/100) {
					return true
				}
			}
			return false
		}
		if !has(max(5, 0-oy)) && oy >= 5 || !has(130-oy) || !has(150-oy) {
			t.Fatalf("scrolled to %v: controls at %v", oy, ys)
		}
	}
	if len(seen) < 10 {
		t.Errorf("only %d places seen", len(seen))
	}
	if g := w.z.ControlsGen(); g != gen {
		t.Errorf("built %d more times", g-gen)
	}
}

// Off the thread, the places are the last painting's; a control that's
// gone out of the view is let go, and the find bar stays at the top.
func TestControlPlaces(t *testing.T) {
	z := NewZero(ZeroOptions{Scripts: true})
	defer z.Close()
	z.Resize(400, 300, 1)
	z.LoadHTML(stuckPage, "https://e.com/")
	for range 5 {
		paintZero(z, 400, 300)
		time.Sleep(20 * time.Millisecond)
	}
	z.openFind()
	z.Controls(&zp.LightTheme)
	gen := z.ControlsGen()
	z.scrollTo(60)
	paintZero(z, 400, 300)
	if g := z.ControlsGen(); g != gen {
		t.Errorf("scrolling built the controls again (%d)", g-gen)
	}
	v := inView(z)
	if p := v[findBarKey]; p[1] != 8 {
		t.Errorf("the find bar at %v", p)
	}
	cs, _ := z.Controls(&zp.LightTheme)
	for _, c := range cs {
		if p, ok := v[c.Key]; !ok || p != [2]float32{c.X, c.Y - 60} {
			t.Errorf("%q built at %v,%v, placed at %v %v", strings.TrimLeft(c.Key, "\x00"), c.X, c.Y-60, p, ok)
		}
	}
	z.scrollTo(1000)
	paintZero(z, 400, 300)
	if z.ControlsGen() == gen {
		t.Error("controls out of the view weren't let go")
	}
	if cs, _ := z.Controls(&zp.LightTheme); len(cs) > 3 {
		t.Errorf("%d controls a page away", len(cs))
	}
}
