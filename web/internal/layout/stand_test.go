package layout

import "testing"

// A picture in vertical text is as wide and as tall as in any other: it
// stands.
func TestPicturesStand(t *testing.T) {
	for _, c := range []struct {
		mode, css string
		w, h      float32
	}{
		{"horizontal-tb", "", 300, 150}, {"vertical-rl", "", 300, 150}, {"vertical-lr", "", 300, 150}, {"sideways-lr", "", 300, 150},
		{"vertical-rl", "width:100px", 100, 50}, {"vertical-lr", "height:50px", 100, 50}, {"vertical-rl", "display:block;width:40px", 40, 20},
	} {
		p, doc := lay(t, page+`<div style="writing-mode:`+c.mode+`">a<canvas id=c style="`+c.css+`"></canvas></div>`, 600)
		r, ok := p.RectOf(doc.ByID("c"))
		if !ok || !near(r[2], c.w) || !near(r[3], c.h) {
			t.Errorf("%s, %q: %v, want %vx%v", c.mode, c.css, r, c.w, c.h)
		}
	}
}

// Where absolutely positioned boxes of no said place go in vertical text,
// and how big what's in them makes them (Chrome's, of 10px-wide letters).
func TestVerticalStatic(t *testing.T) {
	const css = `<style>.b{width:200px;height:120px;position:relative;padding:4px 8px 12px 16px;border:solid;border-width:1px 3px 5px 7px}
.a{position:absolute;padding:1px 2px 3px 4px;border:solid;border-width:1px 2px 3px 4px} i{display:inline-block;width:20px;height:20px;vertical-align:top}</style>`
	for _, c := range []struct {
		mode string
		x, w float32 // of the block-level one
	}{{"vertical-lr", 43, 72}, {"vertical-rl", 131, 72}, {"sideways-lr", 43, 72}, {"horizontal-tb", 23, 32}} {
		p, doc := lay(t, page+css+`<div id=b class=b style="writing-mode:`+c.mode+`;line-height:0"><p style="margin:0"><i></i></p><div id=a class=a><i></i><br><i></i><div><i id=last></i></div></div></div>`, 600)
		b, _ := p.RectOf(doc.ByID("b"))
		a, _ := p.RectOf(doc.ByID("a"))
		if !near(a[0]-b[0], c.x) || !near(a[2], c.w) {
			t.Errorf("%s: at %v, %v wide, want %v, %v", c.mode, a[0]-b[0], a[2], c.x, c.w)
		}
		// (its last line is at its right but for vertical-rl)
		if last, _ := p.RectOf(doc.ByID("last")); c.mode != "horizontal-tb" && (last[0] > a[0]+a[2]/2) != (c.mode != "vertical-rl") {
			t.Errorf("%s: the last line's at %v in %v", c.mode, last, a)
		}
	}
}
