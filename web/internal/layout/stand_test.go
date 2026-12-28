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

// Horizontal boxes in vertical text have their own flow, their lines
// across: where they are and how big, as in Chrome.
func TestHorizontalInVertical(t *testing.T) {
	const css = `<style>.b{width:200px;height:120px;position:relative;line-height:0} i{display:inline-block;width:40px;height:20px;vertical-align:top}
.h{writing-mode:horizontal-tb;padding:2px 4px 6px 8px;border:solid;border-width:1px 2px 3px 4px}</style>`
	for _, c := range []struct {
		mode string
		want [4]float32
	}{{"vertical-lr", [4]float32{20, 0, 200, 52}}, {"vertical-rl", [4]float32{-20, 0, 200, 52}}, {"sideways-lr", [4]float32{20, 68, 200, 52}}} {
		p, doc := lay(t, page+css+`<div id=b class=b style="writing-mode:`+c.mode+`"><p style="margin:0"><i style="width:20px"></i></p><div id=a class=h><i id=x></i><i id=y></i><i></i><i></i><i id=z></i><i></i></div></div>`, 600)
		b, _ := p.RectOf(doc.ByID("b"))
		a, _ := p.RectOf(doc.ByID("a"))
		if !near(a[0]-b[0], c.want[0]) || !near(a[1]-b[1], c.want[1]) || !near(a[2], c.want[2]) || !near(a[3], c.want[3]) {
			t.Errorf("%s: at %v in %v, want %v", c.mode, a, b, c.want)
		}
		x, _ := p.RectOf(doc.ByID("x"))
		y, _ := p.RectOf(doc.ByID("y"))
		z, _ := p.RectOf(doc.ByID("z"))
		if !near(x[0]-a[0], 12) || !near(x[1]-a[1], 3) || !near(y[0]-x[0], 40) || !near(y[1], x[1]) || !near(z[0], x[0]) || !near(z[1]-x[1], 20) {
			t.Errorf("%s: its lines: %v %v %v", c.mode, x, y, z)
		}
	}
}

// What's scrolled goes the way it's seen to, whatever way the lines of
// it, or of what it's in, run (Chrome's ranges).
func TestScrollRangeTurned(t *testing.T) {
	for _, c := range []struct {
		dir, out, in string
		x, y         float32
	}{
		{"ltr", "horizontal-tb", "vertical-lr", 200, 110}, {"ltr", "horizontal-tb", "vertical-rl", -200, 110},
		{"ltr", "horizontal-tb", "sideways-lr", 200, -110}, {"rtl", "horizontal-tb", "vertical-rl", -200, -110},
		{"rtl", "horizontal-tb", "sideways-lr", 200, 110}, {"ltr", "vertical-lr", "horizontal-tb", 200, 110},
		{"ltr", "vertical-rl", "horizontal-tb", 200, 110}, {"rtl", "sideways-lr", "horizontal-tb", -200, 110},
		{"ltr", "vertical-lr", "vertical-lr", 200, 110}, {"ltr", "vertical-rl", "vertical-rl", -200, 110},
		{"rtl", "vertical-lr", "vertical-lr", 200, -110}, {"ltr", "sideways-lr", "sideways-lr", 200, -110},
	} {
		p, doc := lay(t, page+`<div style="width:200px;height:120px;direction:`+c.dir+`;writing-mode:`+c.out+`"><div id=a style="width:100px;height:60px;overflow:auto;writing-mode:`+c.in+`"><p id=in style="margin:0;width:300px;height:170px"></p></div></div>`, 600)
		n := doc.ByID("a")
		b := p.BoxOf(n)
		if x, y := p.ScrollRange(b); !near(x, c.x) || !near(y, c.y) {
			t.Errorf("%v: scrolls %v, %v", c, x, y)
		}
		if w, h := Extent(b); !near(w, 300) || !near(h, 170) {
			t.Errorf("%v: %v by %v in it", c, w, h)
		}
		was, _ := p.View(p, 0, 0, 400).Rect(doc.ByID("in"))
		p.ScrollPut(n, [2]float32{c.x / 10, c.y / 10}, true)
		if is, _ := p.View(p, 0, 0, 400).Rect(doc.ByID("in")); !near(was[0]-is[0], c.x/10) || !near(was[1]-is[1], c.y/10) {
			t.Errorf("%v: scrolled from %v to %v", c, was, is)
		}
	}
}

// A box sticks in its scroller's view whatever way the lines of either
// run.
func TestStickyTurned(t *testing.T) {
	for _, out := range []string{"horizontal-tb", "vertical-lr", "vertical-rl", "sideways-lr"} {
		for _, in := range []string{"horizontal-tb", "vertical-lr", "vertical-rl", "sideways-lr"} {
			if turn(out) != 0 && turn(in) != 0 && in != out {
				continue // (not a flow of its own yet)
			}
			p, doc := lay(t, page+`<div style="width:200px;height:120px;writing-mode:`+out+`"><div id=s style="width:100px;height:60px;overflow:auto;writing-mode:`+in+`">
<div id=k style="position:sticky;top:5px;bottom:5px;left:7px;right:7px;height:20px;width:40px"></div><p id=in style="margin:0;width:200px;height:170px"></p></div></div>`, 600)
			n := doc.ByID("s")
			x, y := p.ScrollRange(p.BoxOf(n))
			p.ScrollPut(n, [2]float32{x / 2, y / 2}, true)
			v := p.View(p, 0, 0, 400)
			s, _ := v.Rect(n)
			k, _ := v.Rect(doc.ByID("k"))
			if l, u := k[0]-s[0], k[1]-s[1]; l < 6.9 || l > 53.1 || u < 4.9 || u > 35.1 {
				t.Errorf("%s in %s: it's at %v, %v", in, out, l, u)
			}
		}
	}
}

// Inline boxes stick as others do, with what's in them (Chrome's places).
func TestStickyInline(t *testing.T) {
	const css = `<style>#s{width:200px;height:120px;overflow:auto;line-height:0} p{margin:0} i{display:inline-block;width:40px;height:20px;vertical-align:top} #a{position:sticky}</style>`
	for _, c := range []struct {
		src    string
		x, y   float32 // scrolled to
		ax, ay float32 // where #a shows in #s (ay < 0: its bottom)
	}{
		{`<div id=s><p style="height:300px;width:400px"><i></i><span id=a style="top:10px"><i id=b></i></span></p></div>`, 30, 60, 10, 10},
		{`<div id=s><p style="height:300px;width:400px"><i></i><span id=a style="top:10px;left:20px"><i id=b></i></span></p></div>`, 100, 60, 20, 10},
		{`<div id=s><p style="height:300px"><i style="height:200px"></i><br><span id=a style="bottom:10px"><i id=b></i></span></p></div>`, 0, 20, 0, -110},
		{`<div id=s><div style="height:300px"><p style="height:50px"></p><span id=a style="top:10px"><i id=b></i></span><p>.</p></div></div>`, 0, 150, 0, 10},
		{`<div id=s style="writing-mode:vertical-lr"><p style="height:300px;width:400px"><i></i><span id=a style="top:10px;left:15px"><i id=b></i></span></p></div>`, 100, 100, 15, 10},
	} {
		p, doc := lay(t, page+css+c.src, 600)
		n := doc.ByID("s")
		p.ScrollPut(n, [2]float32{c.x, c.y}, true)
		v := p.View(p, 0, 0, 400)
		s, _ := v.Rect(n)
		a, _ := v.Rect(doc.ByID("a"))
		if c.ay < 0 {
			a[1], c.ay = a[1]+a[3], -c.ay
		}
		if !near(a[0]-s[0], c.ax) || !near(a[1]-s[1], c.ay) {
			t.Errorf("%s: at %v, %v; want %v, %v", c.src, a[0]-s[0], a[1]-s[1], c.ax, c.ay)
		}
		// What's in it moves as it does.
		b, _ := v.Rect(doc.ByID("b"))
		a0, _ := p.RectOf(doc.ByID("a"))
		b0, _ := p.RectOf(doc.ByID("b"))
		a, _ = v.Rect(doc.ByID("a"))
		if !near(b[0]-a[0], b0[0]-a0[0]) || !near(b[1]-a[1], b0[1]-a0[1]) {
			t.Errorf("%s: what's in it is at %v, it's at %v", c.src, b, a)
		}
	}
}

// A box whose lines run another way than what it's in stays beside floats,
// and moves by its insets, as any does (Chrome's places).
func TestOrthogonalPlaces(t *testing.T) {
	const css = `<style>.b{width:200px;height:120px} .f{float:left;width:50px;height:30px} #a{width:60px;height:50px}</style>`
	for _, c := range []struct {
		out, in string
		beside  [2]float32
		moved   [2]float32 // by top: 7px, left: 11px
		back    [2]float32 // by bottom: 10%, right: 10%
	}{
		{"horizontal-tb", "vertical-rl", [2]float32{50, 0}, [2]float32{11, 7}, [2]float32{-20, -12}},
		{"horizontal-tb", "vertical-lr", [2]float32{50, 0}, [2]float32{11, 7}, [2]float32{-20, -12}},
		{"horizontal-tb", "sideways-lr", [2]float32{50, 0}, [2]float32{11, 7}, [2]float32{-20, -12}},
		{"vertical-rl", "horizontal-tb", [2]float32{140, 30}, [2]float32{151, 7}, [2]float32{120, -12}},
		{"vertical-lr", "horizontal-tb", [2]float32{0, 30}, [2]float32{11, 7}, [2]float32{-20, -12}},
	} {
		at := func(before, st string, want [2]float32) {
			t.Helper()
			p, doc := lay(t, page+css+`<div id=b class=b style="writing-mode:`+c.out+`">`+before+`<div id=a style="writing-mode:`+c.in+`;`+st+`"></div></div>`, 600)
			b, _ := p.RectOf(doc.ByID("b"))
			a, _ := p.RectOf(doc.ByID("a"))
			if !near(a[0]-b[0], want[0]) || !near(a[1]-b[1], want[1]) {
				t.Errorf("%s in %s, %s: at %v, %v; want %v", c.in, c.out, st, a[0]-b[0], a[1]-b[1], want)
			}
		}
		at("<div class=f></div>", "", c.beside)
		at("", "position:relative;top:7px;left:11px", c.moved)
		at("", "position:relative;bottom:10%;right:10%", c.back)
	}
}
