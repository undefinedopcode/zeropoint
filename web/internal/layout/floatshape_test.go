package layout

import (
	"fmt"
	"math"
	"testing"
)

// shapeLines are how far in what's on each line beside a 100×100 float
// (10px padding, 5px border and 10px margin round it) starts, its style as
// given: lines 20px high.
func shapeLines(t *testing.T, float string, n int) []float32 {
	t.Helper()
	lines := ""
	for i := range n {
		lines += fmt.Sprintf("<i id=i%d></i><br>", i)
	}
	p, doc := lay(t, `<style>body{margin:0}.c{width:300px;font:10px/20px sans-serif}.f{width:100px;height:100px;padding:10px;border:5px solid;margin:10px;float:left}
i{display:inline-block;width:8px;height:20px;vertical-align:top}</style><div class=c><div class=f style="`+float+`"></div>`+lines+`</div>`, 400)
	var out []float32
	for i := range n {
		out = append(out, boxOf(t, p, doc, fmt.Sprintf("i%d", i)).X)
	}
	return out
}

func TestShapeOutside(t *testing.T) {
	// As Chrome 159 has them.
	for _, c := range []struct {
		float string
		want  []float32
	}{
		{"shape-outside: margin-box", []float32{150, 150, 150, 150, 150, 150, 150, 150}},
		{"shape-outside: content-box", []float32{0, 125, 125, 125, 125, 125, 125, 0}},
		{"border-radius: 50%; shape-outside: border-box", []float32{109.6, 129.8, 138.2, 140, 139.8, 135, 121.9, 0}},
		{"border-radius: 40px; shape-outside: content-box", []float32{0, 116.2, 124.7, 125, 125, 122.1, 104.4, 0}},
		{"border-radius: 40px; shape-outside: margin-box", []float32{144.6, 150, 150, 150, 150, 150, 148.7, 136.5}},
		{"shape-outside: circle(40px); shape-margin: 12px", []float32{0, 113.5, 124.8, 127, 126.8, 120.6, 101, 0}},
		{"shape-outside: path('M0 0L100 0L100 45L0 45Z')", []float32{100, 100, 100, 0, 0, 0, 0, 0}},
	} {
		got := shapeLines(t, c.float, len(c.want))
		if len(got) != len(c.want) {
			t.Errorf("%s: %d lines", c.float, len(got))
			continue
		}
		for i, x := range got {
			if math.Abs(float64(x-c.want[i])) > 0.15 {
				t.Errorf("%s: line %d at %g, want %g (%v)", c.float, i, x, c.want[i], got)
				break
			}
		}
	}
	// What only meets a line isn't beside it.
	got := shapeLines(t, "shape-outside: polygon(0 20px, 90px 20px, 90px 40px, 60px 40px, 60px 60px, 0 60px)", 4)
	if len(got) != 4 || got[0] != 0 || abs32(got[1]-90) > .01 || abs32(got[2]-60) > .01 || got[3] != 0 {
		t.Errorf("beside a polygon: %v", got)
	}
	// A gradient's by its opacity.
	got = shapeLines(t, "shape-outside: linear-gradient(to right, black 30px, transparent 30px)", 3)
	if len(got) != 3 || abs32(got[1]-55) > .01 {
		t.Errorf("beside a gradient: %v", got)
	}
}

func TestShapedLineShrinks(t *testing.T) {
	// The tall box doesn't fit beside the first once the line's as high as
	// it: the line's as high as the first then.
	p, doc := lay(t, `<style>body{margin:0}main{width:200px;line-height:0}div{float:left;shape-outside:circle();width:120px;height:120px}i{display:inline-block;width:60px;height:12px}#b{height:60px}</style><main><div></div><i id=a></i><i id=b></i></main>`, 400)
	a := boxOf(t, p, doc, "a")
	if abs32(a.X-96) > .1 {
		t.Errorf("the first box is at %g, want 96", a.X)
	}
}

func TestShapesInVerticalText(t *testing.T) {
	for _, c := range []struct {
		mode string
		x, y float32 // the circle's middle in b, from its top left, as it's in its flow
	}{{"vertical-rl", 40, 80}, {"vertical-lr", 40, 80}, {"sideways-lr", 60, 20}} {
		p, doc := lay(t, `<main style="writing-mode:`+c.mode+`"><div id=b style="width:100px;height:100px;clip-path:circle(10px at 20px 40px)">x</div></main>`, 400)
		segs, _ := clipOutline(boxOf(t, p, doc, "b"))
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, e := range straight(segs) {
			x0, y0, x1, y1 = min(x0, e[0].X), min(y0, e[0].Y), max(x1, e[0].X), max(y1, e[0].Y)
		}
		if math.Abs((x0+x1)/2-float64(c.x)) > .1 || math.Abs((y0+y1)/2-float64(c.y)) > .1 {
			t.Errorf("%s: a circle's round %g, %g, want %g, %g", c.mode, (x0+x1)/2, (y0+y1)/2, c.x, c.y)
		}
	}
}
