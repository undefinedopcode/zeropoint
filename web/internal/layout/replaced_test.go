package layout

import "testing"

// How big pictures come out by their ratio, their limits and the heights
// round them (as Chrome has them).
func TestPictureSizes(t *testing.T) {
	for _, c := range []struct {
		src  string // #a's checked
		w, h float32
	}{
		{`<canvas id=a width=10 height=10 style="width:100px;height:1000px;max-height:min-content"></canvas>`, 100, 100},
		{`<canvas id=a width=10 height=10 style="width:10px;height:100px;min-width:min-content"></canvas>`, 100, 100},
		{`<canvas id=a width=20 height=10 style="max-width:100px;min-height:100px"></canvas>`, 100, 100},
		{`<div style="position:relative;height:100px"><div id=a style="position:absolute;top:0;bottom:0"><canvas width=10 height=10 style="height:100%;display:block"></canvas></div></div>`, 100, 100},
		{`<div style="width:200px;aspect-ratio:2/1"><div id=a style="width:max-content;height:100%"><canvas width=10 height=10 style="height:100%;display:block"></canvas></div></div>`, 100, 100},
		{`<div id=a style="width:min-content;height:10px"><div style="margin-left:calc(10% + 100px)"></div></div>`, 100, 10},
		{`<div id=a style="width:100px;height:min-content"><div style="height:100px;margin-bottom:50px"></div></div>`, 100, 100},
		{`<div id=a style="float:left"><div style="width:600px;max-width:100px;height:9px"></div></div>`, 100, 9},
		{`<div id=a style="float:left"><div style="width:10px;min-width:100px;height:9px"></div></div>`, 100, 9},
		{`<div id=a style="float:left;height:9px"><div style="width:600px;max-width:min-content"><p style="display:inline-block;width:100px"></p></div></div>`, 100, 9},
		{`<div id=a style="float:left;height:100px"><div style="height:100%"><div style="min-width:min-content;width:0px;height:100%"><canvas width=1 height=1 style="height:100%"></canvas></div></div></div>`, 100, 100},
	} {
		p, doc := lay(t, page+c.src, 600)
		if r := rect(t, p, doc, "a"); !near(r[2], c.w) || !near(r[3], c.h) {
			t.Errorf("%s: %vx%v, want %vx%v", c.src, r[2], r[3], c.w, c.h)
		}
	}
	// (in quirks mode a height is passed on by boxes as tall as what's in them)
	p, doc := lay(t, `<style>*{margin:0}</style><div id=a style="float:left;height:100px"><div><canvas width=10 height=10 style="height:100%"></canvas></div></div>`, 600)
	if r := rect(t, p, doc, "a"); !near(r[2], 100) {
		t.Errorf("in quirks mode: %v wide, want 100", r[2])
	}
}
