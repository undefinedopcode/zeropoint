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
