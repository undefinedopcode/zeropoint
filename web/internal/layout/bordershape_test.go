package layout

import "testing"

func TestBorderShapes(t *testing.T) {
	p, doc := lay(t, `<!doctype html><style>body{margin:0}div{width:80px;height:80px;border:10px solid}</style>
<div id=a style="border-shape:circle()"></div>
<div id=b style="border-shape:polygon(0 0,100% 0,0 100%) circle(20px)"></div>
<div id=c style="border-shape:none"></div>`, 400)
	shape := func(id string) *ring {
		b := boxOf(t, p, doc, id)
		return ringOf(b, b.W, b.H)
	}
	a, b := shape("a"), shape("b")
	if shape("c") != nil {
		t.Error("none is a shape")
	}
	if !a.one || a.line.w != 10 || a.out() != 5 || b.one || b.out() != 0 {
		t.Fatalf("a is %+v, b %+v", a, b)
	}
	// (a's circle is 45 round the middle, and its line's 10 thick)
	for _, c := range []struct {
		r    *ring
		x, y float32
		in   bool
	}{{a, 50, 1, true}, {a, 10, 10, false}, {a, 50, 50, true}, {b, 2, 2, true}, {b, 90, 90, false}} {
		if got := c.r.outer.has(c.x, c.y, c.r.out()); got != c.in {
			t.Errorf("%v,%v is in: %v", c.x, c.y, got)
		}
	}
	// A circle grows by its radius; a sharp corner goes as far as it goes.
	if g, by := a.outer.grow(20); by != 0 || abs(g.ell[2]-65) > 0.01 {
		t.Errorf("grown to %v and %v", g.ell, by)
	}
	if g, _ := a.outer.grow(-50); len(g.segs) != 0 {
		t.Error("something's left of a circle shrunk to nothing")
	}
	if x, _, w, _ := b.outer.bounds(10); x > -10 || x+w < 124 { // (100 + 10 + 10√2)
		t.Errorf("bounds go from %v for %v", x, w)
	}
}
