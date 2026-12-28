package layout

import "testing"

// TestShapeFillsRoom: an iframe or video with a shape and no size is as
// wide as there's room for, and of itself takes none; a sound player
// keeps its own height.
func TestShapeFillsRoom(t *testing.T) {
	for _, c := range []struct {
		src  string
		w, h float32
	}{
		{`<iframe id=a style="border:0;aspect-ratio:2/1"></iframe>`, 400, 200},
		{`<video id=a style="aspect-ratio:2/1"></video>`, 400, 200},
		{`<iframe id=a style="border:0;aspect-ratio:2/1;max-height:50px"></iframe>`, 100, 50},
		{`<iframe id=a style="border:0;aspect-ratio:2/1;min-height:250px"></iframe>`, 500, 250},
		{`<div style="display:flex"><iframe id=a style="border:0;aspect-ratio:2/1"></iframe></div>`, 400, 200},
		{`<div style="display:inline-block"><iframe id=a style="border:0;aspect-ratio:2/1"></iframe></div>`, 0, 0},
		{`<svg id=a viewBox="0 0 2 1"></svg>`, 400, 200},
		{`<div style="float:left"><svg id=a viewBox="0 0 2 1"></svg></div>`, 0, 0},
		{`<div style="float:left"><svg id=a viewBox="0 0 2 1" width="100%"></svg></div>`, 300, 150},
		{`<audio id=a controls style="aspect-ratio:4/1"></audio>`, 300, 54},
	} {
		p, doc := lay(t, page+`<div style="width:400px">`+c.src+`</div>`, 600)
		b := p.BoxOf(doc.ByID("a"))
		if b == nil {
			t.Errorf("%s: no box", c.src)
			continue
		}
		if w, h := b.W, b.H; !near(w, c.w) || !near(h, c.h) {
			t.Errorf("%s: %gx%g, want %gx%g", c.src, w, h, c.w, c.h)
		}
	}
}
