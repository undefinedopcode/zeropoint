package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// Boxes are resized by the corner, as their resize says, never smaller
// than the grip.
func TestResizeGrip(t *testing.T) {
	src := `<!doctype html><style>body{margin:0}.a{position:absolute;top:10px;width:100px;height:60px;overflow:auto;border:1px solid;padding:4px}</style>
<div id=both class=a style="left:0;resize:both"></div><div id=wide class=a style="left:200px;resize:horizontal;box-sizing:border-box"></div>
<div id=none class=a style="left:400px"></div><textarea id=area class=a style="left:0;top:200px"></textarea>
<div id=rtl dir=rtl class=a style="left:200px;top:200px;resize:both"></div><div id=seen class=a style="left:400px;top:200px;resize:both;overflow:visible"></div>
<script>var downs = 0; onmousedown = () => downs++</script>`
	for _, c := range []struct {
		id           string
		left         bool
		dx, dy       float32
		want, cursor any
	}{
		{"both", false, 30, 20, "130,80", zp.CursorResizeNWSE},
		{"both", false, -300, -300, "5,5", zp.CursorResizeNWSE},
		{"wide", false, 30, 20, "130,60", zp.CursorResizeCol},
		{"none", false, 30, 20, "100,60", zp.CursorDefault},
		{"area", false, 30, 20, "130,80", zp.CursorResizeNWSE},
		{"rtl", true, -30, 20, "130,80", zp.CursorResizeNESW},
		{"seen", false, 30, 20, "100,60", zp.CursorDefault},
	} {
		z := scripted(t, onePage(src), "https://e.com/")
		n := z.cur.dom.ByID(c.id)
		r := z.page.BoxOf(n)
		x, y := r.X+r.W-6, r.Y+r.H-6
		if c.left {
			x = r.X + 6
		}
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
		if z.cursor != c.cursor {
			t.Errorf("%s: cursor %v; want %v", c.id, z.cursor, c.cursor)
		}
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebMove, Button: zp.ButtonLeft, Held: true, X: x + c.dx/2, Y: y + c.dy/2})
		z.Pointer(zp.WebPointer{Action: zp.WebMove, Button: zp.ButtonLeft, Held: true, X: x + c.dx, Y: y + c.dy})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x + c.dx, Y: y + c.dy})
		if got := eval(t, z, `var s = getComputedStyle(`+c.id+`); parseFloat(s.width) + "," + parseFloat(s.height)`); got != c.want {
			t.Errorf("%s: %s; want %s", c.id, got, c.want)
		}
		if z.bar != nil {
			t.Errorf("%s: still held", c.id)
		}
	}
}
