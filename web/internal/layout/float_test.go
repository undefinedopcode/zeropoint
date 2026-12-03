package layout

import "testing"

func blockOf(p *Page, id string) *Box {
	var out *Box
	var find func(b *Box)
	find = func(b *Box) {
		if b.Node != nil && b.Node.ID() == id && b.Kind == Block && b.Pseudo == "" {
			out = b
		}
		for _, c := range b.Children {
			find(c)
		}
		for _, ln := range b.Lines {
			for _, f := range ln.Frags {
				if f.Kind == FragAtomic {
					find(f.Box)
				}
			}
		}
	}
	find(p.Root)
	return out
}

func TestFloatsAndText(t *testing.T) {
	p, doc := lay(t, page+`
<div id="l" style="float:left;width:100px;height:50px"></div>
<div id="r" style="float:right;width:80px;height:30px"></div>
<p id="p" style="margin:0">one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty</p>`, 400)
	if l, r := rect(t, p, doc, "l"), rect(t, p, doc, "r"); l != [4]float32{0, 0, 100, 50} || r != [4]float32{320, 0, 80, 30} {
		t.Fatalf("floats at %v and %v", l, r)
	}
	b := blockOf(p, "p")
	if b.Y != 0 || b.W != 400 {
		t.Fatalf("the paragraph is under the floats: %v,%v %v wide", b.X, b.Y, b.W)
	}
	// Lines beside both floats are between them; beside the left one
	// only, from it to the edge; under them, the full width.
	for _, ln := range b.Lines {
		var want0, want1 float32 = 0, 400
		if ln.Y < 50 { // overlapping the float, if only a little
			want0 = 100
		}
		if ln.Y < 30 {
			want1 = 320
		}
		end := ln.X
		for _, f := range ln.Frags {
			end = max(end, f.X+f.W)
		}
		if !near(ln.X, want0) || end > want1+0.5 {
			t.Errorf("line at %v: from %v to %v, want within %v..%v", ln.Y, ln.X, end, want0, want1)
		}
	}
	if b.Lines[len(b.Lines)-1].X != 0 {
		t.Error("the last line isn't back at the left edge")
	}
}

func TestClear(t *testing.T) {
	p, doc := lay(t, page+`
<div style="float:left;width:50px;height:40px"></div>
<div style="float:right;width:50px;height:70px"></div>
<p id="l" style="clear:left;margin:10px 0">left</p>
<p id="r" style="clear:right;margin:0">right</p>
<p id="b" style="clear:both;margin:0">both</p>`, 400)
	if l := rect(t, p, doc, "l"); !near(l[1], 40) {
		t.Errorf("clear: left at %v, want 40 (the margin is the clearance's)", l[1])
	}
	if r := rect(t, p, doc, "r"); !near(r[1], 70) {
		t.Errorf("clear: right at %v, want 70", r[1])
	}
	if b := rect(t, p, doc, "b"); !near(b[1], 90) {
		t.Errorf("clear: both at %v, want 90", b[1])
	}
}

func TestFloatsStackAndWrap(t *testing.T) {
	p, doc := lay(t, page+`<div style="width:250px">
<div id="a" style="float:left;width:100px;height:20px"></div>
<div id="b" style="float:left;width:100px;height:40px"></div>
<div id="c" style="float:left;width:100px;height:20px"></div>
<div id="d" style="float:right;width:60px;height:20px"></div></div>`, 400)
	for _, c := range []struct {
		id   string
		x, y float32
	}{
		{"a", 0, 0}, {"b", 100, 0},
		{"c", 0, 40},   // not under the taller b's right side, and not beside it
		{"d", 190, 40}, // not above an earlier float
	} {
		if r := rect(t, p, doc, c.id); !near(r[0], c.x) || !near(r[1], c.y) {
			t.Errorf("#%s at %v,%v, want %v,%v", c.id, r[0], r[1], c.x, c.y)
		}
	}
}

func TestFormattingContextsBesideFloats(t *testing.T) {
	p, doc := lay(t, page+`
<div style="float:left;width:100px;height:40px"></div>
<div id="bfc" style="overflow:hidden">beside</div>
<div id="wide" style="display:flow-root;width:350px">below</div>
<div id="hold" style="overflow:hidden"><div style="float:left;height:60px;width:10px"></div></div>`, 400)
	if r := rect(t, p, doc, "bfc"); !near(r[0], 100) || !near(r[2], 300) || !near(r[1], 0) {
		t.Errorf("overflow: hidden box at %v, want beside the float, 300 wide", r)
	}
	if r := rect(t, p, doc, "wide"); !near(r[1], 40) || !near(r[0], 0) {
		t.Errorf("a box too wide to fit beside goes below: %v", r)
	}
	if r := rect(t, p, doc, "hold"); !near(r[3], 60) {
		t.Errorf("a formatting context holds its floats: %v tall", r[3])
	}
}

func TestFloatsInLines(t *testing.T) {
	p, doc := lay(t, page+`<p id="p" style="width:300px;margin:0">aa <span id="f" style="float:right;width:50px;height:20px"></span>bb cc dd ee ff gg hh ii jj kk ll mm nn oo pp qq rr ss</p>
<p id="q" style="width:300px;margin:0">aaaaaa bbbbbb cccccc dddddd <span id="w" style="float:left;width:280px;height:10px"></span>tail</p>`, 400)
	if f := rect(t, p, doc, "f"); !near(f[1], 0) || !near(f[0], 250) {
		t.Errorf("a float that fits goes on the line it's met on: %v", f)
	}
	b := blockOf(p, "p")
	if ln := b.Lines[0]; ln.W > 250+0.5 {
		t.Errorf("the first line is %v wide beside the float", ln.W)
	}
	q, w := rect(t, p, doc, "q"), rect(t, p, doc, "w")
	if !(w[1] > q[1]) {
		t.Errorf("a float too wide for what's left of its line goes below it: %v in %v", w, q)
	}
}

func TestFloatsShrinkToFit(t *testing.T) {
	p, doc := lay(t, page+`<div id="f" style="float:left">short</div><div id="g" style="float:left;width:50%">half</div>
<div style="clear:both"></div><div id="row" style="float:left"><div style="float:left;width:40px;height:5px"></div><div style="float:left;width:60px;height:5px"></div></div>`, 400)
	if f := rect(t, p, doc, "f"); f[2] > 60 || f[2] < 20 {
		t.Errorf("a float shrinks to its content: %v wide", f[2])
	}
	if g := rect(t, p, doc, "g"); !near(g[2], 200) {
		t.Errorf("50%% float: %v wide", g[2])
	}
	if r := rect(t, p, doc, "row"); !near(r[2], 100) {
		t.Errorf("floats side by side add up: %v wide", r[2])
	}
}

func TestFloatPushedByEarlierMargins(t *testing.T) {
	// A float after a block sits below that block's margin; one at the
	// very start of a context waits for the first box's margin.
	p, doc := lay(t, page+`<h2 style="margin:0 0 8px">x</h2><div id="f" style="float:left;width:10px;height:10px"></div><p id="p" style="margin:16px 0">y</p>`, 400)
	if f, pp := rect(t, p, doc, "f"), rect(t, p, doc, "p"); !near(f[1], 20+8) || !near(pp[1], 20+16) {
		t.Errorf("float at %v, paragraph at %v; want 28 and 36", f[1], pp[1])
	}
}
