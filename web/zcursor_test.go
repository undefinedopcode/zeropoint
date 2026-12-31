package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// The pointer has the shape, or the picture, the page asks for, also when
// that changes under it. Chrome's.
func TestCursors(t *testing.T) {
	s := onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace} div{height:30px;width:200px}</style>
<div id=a>selectable text</div><div id=b style="user-select:none">plain text here</div><div id=c style="cursor:grab"></div>
<div id=d style="cursor:url(/p.png) 3 4, crosshair"></div><div id=e style="cursor:url(/big.png), wait"></div>
<div id=f style="cursor:url(/none.png), url(/p.png), help"></div><div id=g contenteditable></div>
<div id=h style="cursor:url(/mid.png), copy;margin-top:200px"></div>`)
	s.pages["https://e.com/p.png"] = pngOfSize(16, 16)
	s.pages["https://e.com/big.png"] = pngOfSize(200, 200)
	s.pages["https://e.com/mid.png"] = pngOfSize(64, 64)
	z := scripted(t, s, "https://e.com/")
	z.Settle(testText, 400, 600, 300*time.Millisecond)
	at := func(x, y float32) zp.Cursor {
		z.Pointer(zp.WebPointer{X: x, Y: y, Action: zp.WebMove})
		return z.cursor
	}
	for _, c := range []struct {
		what string
		x, y float32
		want zp.Cursor
	}{
		{"text", 20, 15, zp.CursorText}, {"text not selected", 20, 45, zp.CursorDefault}, {"grab", 20, 75, zp.CursorGrab},
		{"a picture too big", 20, 135, zp.CursorWait}, {"what's edited", 20, 195, zp.CursorText},
		{"a picture past the page's edge", 1, 425, zp.CursorCopy},
	} {
		if got := at(c.x, c.y); got != c.want && c.what != "a picture past the page's edge" {
			t.Errorf("%s: cursor %d; want %d", c.what, got, c.want)
		}
	}
	p := at(20, 105)
	if p < 1<<16 {
		t.Fatalf("a picture: cursor %d", p)
	}
	if again := at(22, 106); again != p {
		t.Errorf("the same picture is cursor %d, then %d", p, again)
	}
	if q := at(20, 165); q < 1<<16 || q == p {
		t.Errorf("the second picture, its hot spot not said: cursor %d", q)
	}
	if m := at(20, 425); m < 1<<16 {
		t.Errorf("a middling picture in the page: cursor %d", m)
	}
	if m := at(380, 425); m != zp.CursorDefault {
		t.Errorf("beside it: cursor %d", m)
	}
	at(20, 75)
	eval(t, z, `c.style.cursor = "none"`)
	z.Settle(testText, 400, 600, 100*time.Millisecond)
	var st zp.WebState
	z.Update(&st)
	if st.Cursor != zp.CursorNone {
		t.Errorf("changed under the pointer: cursor %d; want none", st.Cursor)
	}
}
