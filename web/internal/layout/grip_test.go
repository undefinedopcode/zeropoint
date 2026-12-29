package layout

import "testing"

// A box's scrollbar and grip are over what's in it, layers too, and
// under what's over the box.
func TestBarsOverLayers(t *testing.T) {
	for _, c := range []struct {
		in, after string
		bar       bool
	}{
		{"", "", true},
		{"position:relative", "", true},
		{"position:relative;z-index:3", "", true},
		{"position:relative", "position:absolute;left:0;top:0;width:100px;height:100px", false},
		{"position:relative;z-index:3", "position:absolute;left:0;top:0;width:100px;height:100px;z-index:4", false},
	} {
		p, doc := lay(t, page+`<div id=s style="width:100px;height:100px;overflow:auto;resize:both"><div style="height:300px;`+c.in+`"></div></div><div style="`+c.after+`"></div>`, 400)
		_, _, bar := p.At(97, 20, 0)
		if (bar != nil) != c.bar || bar != nil && (bar.Node != doc.ByID("s") || bar.Grip) {
			t.Errorf("%q, %q: bar %+v", c.in, c.after, bar)
		}
		if _, _, g := p.At(95, 95, 0); (g != nil && g.Grip) != c.bar {
			t.Errorf("%q, %q: grip %+v", c.in, c.after, g)
		}
	}
}

// What's scrolled in a perspective is seen from where the view is, not
// from where it was (CSS parallax).
func TestScrolledPerspective(t *testing.T) {
	p, doc := lay(t, page+`<div id=s style="width:100px;height:100px;overflow:auto;perspective:100px;perspective-origin:0 0"><div style="height:500px"></div><div id=far style="position:absolute;top:0;width:100px;height:100px;transform:translateZ(-100px)"></div></div>`, 400)
	far := doc.ByID("far")
	mx, my := p.ScrollRange(p.BoxOf(doc.ByID("s")))
	if r, _ := p.RectOf(far); r[1] != 0 || r[3] != 50 {
		t.Errorf("at first: %v", r)
	}
	p.ScrollPut(doc.ByID("s"), [2]float32{0, 60}, true)
	if r, _ := p.RectOf(far); !near(r[1], 30) { // (on the page: half as far off, it goes half as fast)
		t.Errorf("scrolled: %v", r)
	}
	if x, y := p.ScrollRange(p.BoxOf(doc.ByID("s"))); x != mx || y != my {
		t.Errorf("scrolled, its range is %v, %v; it was %v, %v", x, y, mx, my)
	}
}
