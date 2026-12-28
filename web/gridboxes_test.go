package web

import "testing"

// Grids and tables, where Chrome 159 has them: each .t's left, top, width
// and height. (Tracks collapsed by auto-fit, baselines, percentages of an
// item's area, aspect ratios, rows made taller.)
func TestGridBoxes(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.g{display:grid}i{font-style:normal;display:block}.B{font-size:40px;line-height:50px}canvas{display:block}table{border-spacing:0}td{padding:0}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class=g style="width:300px;column-gap:10px;grid-template-columns:repeat(auto-fit,50px)"><i class=t></i><i class=t style="grid-column:4"></i></div>`,
			"0,0,50,0 60,0,50,0"},
		{`<div class=g style="width:300px;column-gap:10px;grid-template-columns:repeat(auto-fit,minmax(60px,1fr))"><i class=t style="grid-column:2"></i><i class=t style="grid-column:4"></i></div>`,
			"0,0,145,0 155,0,145,0"},
		{`<div class="g t" style="float:left;min-width:220px;column-gap:10px;grid-template-columns:repeat(auto-fit,50px)"><i class=t style="grid-column:2/span 3"></i></div>`,
			"0,0,220,0 0,0,220,0"},
		{`<div class=g style="align-items:baseline;grid-template-columns:80px 90px"><i class=t>one</i><i class="t B">X</i><i class=t style="padding:7px">p</i><i class=t>a<br>b</i></div>`,
			"0,24,80,20 80,0,90,50 0,50,80,34 80,57,90,40"},
		{`<div class=g style="align-items:last baseline;grid-template-columns:80px 90px"><i class=t>a<br>b</i><i class="t B">X</i></div>`,
			"0,4,80,40 80,0,90,50"},
		{`<div style="display:flex;align-items:baseline"><i class="t B">X</i><div class="g t"><i>a</i><i>b</i></div></div>`,
			"0,0,27,50 27,24,9,40"},
		{`<div class=g style="width:300px;grid-template-columns:100px 1fr;grid-template-rows:80px"><i class=t style="height:50%"></i><i class=t style="padding:10%"></i></div>`,
			"0,0,100,40 100,0,200,80"},
		{`<div class=g style="width:300px;grid-template-columns:100px 1fr;grid-template-rows:80px"><i class=t style="margin:10%"></i><canvas class=t width=40 height=20 style="height:100%"></canvas></div>`,
			"10,10,80,60 100,0,160,80"},
		{`<div class=g style="width:300px;grid-template-columns:100px 1fr"><i class=t style="aspect-ratio:2"></i><i class=t style="aspect-ratio:1;justify-self:start;height:30px"></i></div>`,
			"0,0,100,50 100,0,30,30"},
		{`<div class="g t" style="float:left;height:100px;grid-template-rows:50px"><i class=t style="height:100%"><canvas width=20 height=10 style="height:100%"></canvas></i></div>`,
			"0,0,100,100 0,0,100,50"},
		{`<div class="g t" style="width:100px;grid-template-rows:repeat(2,minmax(0,.4fr))"><i class=t style="grid-row:2;height:100px"></i></div>`,
			"0,0,100,80 0,32,100,100"},
		{`<div class="g t" style="width:100px;row-gap:10%"><i class=t style="height:45px"></i><i class=t style="height:45px"></i></div>`,
			"0,0,100,90 0,0,100,45 0,54,100,45"},
		{`<table style="height:200px"><tr class=t><td>a<tr class=t><td style="height:30px">b<tr class=t style="height:25%"><td>c</table>`,
			"0,0,9,120 0,120,9,30 0,150,9,50"},
		{`<table style="height:200px"><thead class=t><tr><td>a<tbody class=t style="height:60px"><tr><td>b<tbody class=t><tr><td>c</table>`,
			"0,0,9,20 0,20,9,60 0,80,9,120"},
	} {
		if got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
