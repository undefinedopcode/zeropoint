package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

const barPageSrc = `<!doctype html><style>body { margin: 0 } #s { height: 200px; width: 300px; overflow: auto } #s div { height: 1000px }</style>
<div id=s><div>in</div></div><div style="height: 3000px">long</div>
<script>var downs = 0; document.addEventListener("mousedown", function () { downs++; });</script>`

func within1(a, b float32) bool { return a-b < 1 && b-a < 1 }

// The page's scrollbar: its thumb drags the page, a press on its track
// pages, and the page sees no mousedown for either.
func TestPageScrollbar(t *testing.T) {
	z := scripted(t, onePage(barPageSrc), "https://e.com/")
	b, ok := z.pageBar()
	if !ok {
		t.Fatal("no scrollbar on a long page")
	}
	x := z.laid.w - 3
	y := b.ThumbY + b.ThumbH/2
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	if !z.barHot.on || z.barHot.node != nil {
		t.Error("the bar the pointer's on isn't hot")
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Button: zp.ButtonLeft, Held: true, X: 300, Y: y + 50})
	want := 50 / (b.H - b.ThumbH) * b.Range
	if !within1(z.scrollY, want) {
		t.Errorf("dragged 50px (off the bar): scrolled to %v, want %v", z.scrollY, want)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Button: zp.ButtonLeft, Held: true, X: x, Y: 5000})
	if z.scrollY != b.Range {
		t.Errorf("dragged past the end: %v, want %v", z.scrollY, b.Range)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: 5000})
	if z.bar != nil {
		t.Error("still held after release")
	}
	z.scrollTo(0)
	b, _ = z.pageBar()
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: b.H - 5})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: b.H - 5})
	if !within1(z.scrollY, b.H*barPage) {
		t.Errorf("a press on the track: scrolled to %v, want %v", z.scrollY, b.H*barPage)
	}
	if d := eval(t, z, "downs"); d != "0" {
		t.Errorf("the page saw %s mousedowns", d)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 300, Y: 300})
	if z.barHot.on {
		t.Error("still hot off the bar")
	}
}

// A scrolled box's scrollbar likewise.
func TestBoxScrollbar(t *testing.T) {
	z := scripted(t, onePage(barPageSrc), "https://e.com/")
	s := z.cur.dom.ByID("s")
	x := float32(300 - 3)
	b, ok := z.page.BarAt(x, 20, z.scrollY)
	if !ok || b.Node != s {
		t.Fatalf("no scrollbar at the box's edge: %+v", b)
	}
	if _, ok := z.page.BarAt(150, 20, z.scrollY); ok {
		t.Error("a scrollbar in the middle of the box")
	}
	y := b.ThumbY + b.ThumbH/2
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	if z.page.HotBar != s {
		t.Error("the box's bar isn't hot")
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Button: zp.ButtonLeft, Held: true, X: x, Y: y + 30})
	want := 30 / (b.H - b.ThumbH) * b.Range
	if got := z.scrolls[s][1]; !within1(got, want) {
		t.Errorf("dragged 30px: box scrolled to %v, want %v", got, want)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y + 30})
	if z.scrollY != 0 {
		t.Errorf("the page scrolled too: %v", z.scrollY)
	}
	if v := eval(t, z, `document.getElementById("s").scrollTop`); v == "0" {
		t.Error("the page doesn't see the box scrolled")
	}
	before := z.scrolls[s][1]
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: b.Y + b.H - 3})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: b.Y + b.H - 3})
	if got := z.scrolls[s][1]; !within1(got, before+b.H*barPage) {
		t.Errorf("a press on the track: %v, want %v", got, before+b.H*barPage)
	}
	if d := eval(t, z, "downs"); d != "0" {
		t.Errorf("the page saw %s mousedowns", d)
	}
}
