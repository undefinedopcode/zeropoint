package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A page zoomed (SetZoom) is laid out in a narrower viewport and drawn
// larger: innerWidth and devicePixelRatio say so, the page's controls
// sit where its boxes are drawn, and clicks land on what's under them.
func TestPageZoom(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><style>body{margin:0}#b{position:absolute;left:100px;top:50px;width:40px;height:20px}
	input{position:absolute;left:20px;top:100px;width:80px;height:20px;border:0;padding:0}</style>
	<div id=b onclick="document.title='hit '+innerWidth+' '+devicePixelRatio"></div><input>
	<script>onresize=()=>{document.title='w '+innerWidth+' '+devicePixelRatio}; document.title='w '+innerWidth+' '+devicePixelRatio</script>`)
	w.until(t, 5*time.Second, "at 400px", func() bool { return w.state.Title == "w 400 1" })
	w.until(t, 5*time.Second, "laid out", func() bool { ctls, _ := w.z.Controls(&zp.LightTheme); return len(ctls) == 1 })
	ctl := func() zp.WebControl {
		ctls, _ := w.z.Controls(&zp.LightTheme)
		if len(ctls) != 1 {
			t.Fatalf("%d controls", len(ctls))
		}
		return ctls[0]
	}
	if c := ctl(); c.X != 20 || c.Y != 100 || c.W != 80 {
		t.Errorf("unzoomed control at %v,%v %vw", c.X, c.Y, c.W)
	}

	w.z.SetZoom(2)
	if w.z.Zoom() != 2 {
		t.Fatalf("zoom %v", w.z.Zoom())
	}
	w.until(t, 5*time.Second, "zoomed: 200px wide, 2 pixels each", func() bool { return w.state.Title == "w 200 2" })
	w.until(t, 2*time.Second, "control placed zoomed", func() bool {
		c := ctl()
		return c.X == 40 && c.Y == 200 && c.W == 160 && c.H == 40
	})

	// #b is drawn at 200,100 to 280,140 in the view
	for _, a := range []zp.WebPointerAction{zp.WebPress, zp.WebRelease} {
		w.z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 240, Y: 120, Time: time.Now()})
	}
	w.until(t, 2*time.Second, "clicked", func() bool { return strings.HasPrefix(w.state.Title, "hit ") })

	w.z.SetZoom(1)
	w.until(t, 5*time.Second, "back to 400px", func() bool { return w.state.Title == "w 400 1" })
}
