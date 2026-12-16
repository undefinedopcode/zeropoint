package layout

import (
	"testing"
)

// DOM offsets map to where the text is laid out, white space collapsed
// or not, and back.
func TestCaretMapping(t *testing.T) {
	pg, d := lay(t, `<p id=p style="font: 20px monospace; margin: 0">  ab   c</p>`, 400)
	txt := d.ByID("p").FirstChild
	xs := map[int]float32{}
	for _, off := range []int{0, 2, 3, 4, 5, 7, 8} {
		x, _, h, ok := pg.CaretRect(txt, off)
		if !ok || h <= 0 {
			t.Fatalf("offset %d: no caret", off)
		}
		xs[off] = x
	}
	// "  ab   c" shows "ab c": offsets 0..2 before a, 4 before the space,
	// 5 (in the collapsed spaces) and 7 before c.
	if xs[0] != xs[2] || !(xs[3] > xs[2]) || !(xs[4] > xs[3]) || xs[5] <= xs[4] || xs[7] != xs[5] || !(xs[8] > xs[7]) {
		t.Errorf("caret xs %v", xs)
	}
	for _, off := range []int{2, 3, 4, 7, 8} {
		n, o, ok := pg.PointAt(xs[off]+1, 5, nil)
		if !ok || n != txt || o != off {
			t.Errorf("point at offset %d's x: %v %d", off, n != nil, o)
		}
	}
}
