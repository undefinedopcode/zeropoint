package web

import (
	"strconv"
	"strings"
	"testing"
)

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

// Lines and subgrids, where Chrome 159 has them: lines by numbers and names
// the grid hasn't got, and subgrids' own names, gaps, edges and baselines.
func TestSubgrids(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.g{display:grid}i{font-style:normal;display:block}.B{font-size:40px;line-height:50px}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class="g t" style="float:left;grid-template:20px 30px/40px 50px 60px;grid-auto-columns:33px;grid-auto-rows:13px"><i class=t style="grid-column:-6"></i></div>`,
			"0,0,216,50 0,0,33,20"},
		{`<div class="g t" style="float:left;grid-template:20px 30px/40px 50px 60px;grid-auto-columns:33px;grid-auto-rows:13px"><i class=t style="grid-column:q"></i></div>`,
			"0,0,216,50 183,0,33,20"},
		{`<div class="g t" style="float:left;grid-template:20px 30px/40px 50px 60px;grid-auto-columns:33px;grid-auto-rows:13px"><i class=t style="grid-column:1/span q"></i></div>`,
			"0,0,183,50 0,0,183,20"},
		{`<div class="g t" style="float:left;grid-template:20px 30px/40px 50px 60px;grid-auto-columns:33px;grid-auto-rows:13px"><i class=t style="grid-column:-2 q/2"></i></div>`,
			"0,0,216,50 0,0,106,20"},
		{`<div class="g t" style="float:left;grid-template:20px 30px/40px 50px 60px;grid-auto-columns:33px;grid-auto-rows:13px"><i class=t style="grid-row:-5/-1"></i></div>`,
			"0,0,150,76 0,0,40,76"},
		{`<div class="g t" style="float:left;grid-template-columns:[a] 20px [b] 30px [a] 40px [b]"><i class=t style="grid-column:a 2/span b"></i><i class=t style="grid-column:span a/-1"></i><i class=t style="grid-column:b -1"></i></div>`,
			"0,0,90,0 50,0,40,0 50,0,40,0 90,0,0,0"},
		{`<div class="g t" style="grid-template-rows:auto;grid-auto-rows:8px"><i class=t>a</i><i class=t>b</i></div>`,
			"0,0,800,28 0,0,800,20 0,20,800,8"},
		{`<div class="g t" style="grid-template-columns:max-content"><i class=t>abc</i></div>`,
			"0,0,800,20 0,0,26,20"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid"><i class=t>one</i><i class=t>two words</i><i class=t>3</i></div><i class=t>x<br>y</i></div>`,
			"0,0,163,70 0,0,26,20 36,0,128,20 36,0,27,20 72,0,72,20 155,0,9,20 0,30,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid;column-gap:0"><i class=t>one</i><i class=t>two words</i><i class=t>3</i></div><i class=t>x<br>y</i></div>`,
			"0,0,143,70 0,0,26,20 36,0,108,20 36,0,27,20 62,0,72,20 135,0,9,20 0,30,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid;column-gap:30px;padding:0 9px"><i class=t>one</i><i class=t>two words</i><i class=t>3</i></div><i class=t>x<br>y</i></div>`,
			"0,0,221,70 0,0,26,20 36,0,186,20 45,0,27,20 101,0,72,20 204,0,9,20 0,30,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid;padding:4px 9px"></div><i class=t>x<br>y</i></div>`,
			"0,0,74,70 0,0,26,20 36,0,38,20 0,30,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid [a] [b] [a]"><i class=t style="grid-column:a 2">n</i><i class=t style="grid-column:b/-1">m</i><i class=t style="grid-column:9">past</i></div><i class=t>x<br>y</i></div>`,
			"0,0,86,110 0,0,26,60 36,0,50,60 56,0,30,20 46,20,40,20 56,40,30,20 0,70,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-template-columns:subgrid [z] repeat(auto-fill,[y])"><i class=t style="grid-column:y 2">n</i><i class=t style="grid-column:z">m</i></div><i class=t>x<br>y</i></div>`,
			"0,0,78,90 0,0,26,40 36,0,42,40 69,0,9,20 36,20,13,20 0,50,26,40"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 3;grid-row:span 2;grid-template:subgrid/subgrid;gap:20px;padding:5px"><div class="g t" style="grid-column:2/-1;grid-template-columns:subgrid"><i class=t>in</i><i class=t>side</i></div><i class=t>one</i><i class=t>two words</i><i class=t>3</i></div><i class=t>x<br>y</i></div>`,
			"0,0,214,80 0,0,26,30 36,0,178,80 87,5,121,20 87,5,72,20 180,5,29,20 41,45,27,30 87,45,72,30 180,45,29,30 0,40,26,40"},
		{`<div class="g t" style="grid-template:30px 70px/50px 60px"><div class="g t" style="grid-area:1/1/3/3;grid-template:subgrid/subgrid;contain:layout"><i class=t></i><i class=t></i></div></div>`,
			"0,0,800,100 0,0,110,100 0,0,110,50 0,50,110,50"},
		{`<div class="g t" style="float:left;grid-template-columns:repeat(4,auto);gap:10px"><i class=t>first</i><div class="g t" style="grid-column:span 2;grid-template-columns:subgrid;width:20px;justify-self:end"><i class=t>one</i><i class=t>two words</i><i class=t>3</i></div><i class=t>x<br>y</i></div>`,
			"0,0,163,40 0,0,26,40 36,0,109,40 36,0,27,20 72,0,72,20 36,20,27,20 155,0,8,40"},
		{`<div class="g t" style="float:left;grid-template-columns:auto auto;align-items:baseline"><i class="t B">B</i><div class="g t" style="grid-template-rows:subgrid;grid-row:span 2;align-items:baseline;align-self:stretch"><i class=t>a<br>b</i><i class=t>c</i></div><i class=t>g</i></div>`,
			"0,0,36,84 0,0,27,50 27,0,9,84 27,24,9,40 27,64,9,20 0,64,27,20"},
		{`<div class=g style="grid-template-columns:repeat(4,30px);grid-template-areas:'a a b b'"><div class="g t" style="grid-column:2/4;grid-template-columns:subgrid"><i class=t style="grid-column:a"></i><i class=t style="grid-column:b"></i></div></div>`,
			"30,0,60,0 30,0,30,0 60,0,30,0"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// boxesNear says whether got's numbers are want's, or one more or less
// (text's widths add up a little differently).
func boxesNear(got, want string) bool {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
	}
	g, w := split(got), split(want)
	if len(g) != len(w) {
		return false
	}
	for i := range g {
		a, err1 := strconv.Atoi(g[i])
		b, err2 := strconv.Atoi(w[i])
		if err1 != nil || err2 != nil || a-b > 1 || b-a > 1 {
			return false
		}
	}
	return true
}

// Absolutely positioned items of grids and flex containers, where Chrome
// 159 has them; and controls, whatever overflow they're given.
func TestStaticPlaces(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.g{display:grid}i{font-style:normal;display:block}.p{position:relative;width:100px;height:80px;padding:1px 2px 3px 4px;border:1px solid}.a{position:absolute;margin:1px 2px 3px 4px;width:20px;height:12px}</style><div id=x></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;"><i class="t a" style="grid-area:2/2/3/3;align-self:last baseline;justify-self:end"></i></div>`,
			"58,47,20,12"},
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;direction:rtl"><i class="t a" style="grid-area:2/2/3/3;justify-self:left"></i></div>`,
			"34,23,20,12"},
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;"><i class="t a" style="grid-area:2/2/3/3;direction:rtl;justify-self:self-start"></i></div>`,
			"58,23,20,12"},
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;writing-mode:vertical-rl"><i class="t a" style="grid-area:2/2/3/3;align-self:last baseline;justify-self:right"></i></div>`,
			"49,62,20,12"},
		{`<div class="p" style="display:grid;grid:0 2px 0/3px 2px 3px;width:4px;height:2px"><i class="t a" style="grid-area:2/2/3/3;align-self:safe center;justify-self:safe end"></i></div>`,
			"12,3,20,12"},
		{`<div class="p" style="display:grid;grid:0 2px 0/3px 2px 3px;width:4px;height:2px"><i class="t a" style="grid-area:2/2/3/3;align-self:center;justify-self:end"></i></div>`,
			"-12,-4,20,12"},
		{`<div class="p" style="display:flex;flex-direction:column;justify-content:right;align-items:last baseline"><i class="t a" style=""></i></div>`,
			"83,3,20,12"},
		{`<div class="p" style="display:flex;flex-direction:row-reverse;justify-content:space-between"><i class="t a" style=""></i></div>`,
			"83,3,20,12"},
		{`<div class="p" style="display:flex;justify-content:safe center;width:10px;align-items:self-end"><i class="t a" style="width:30px"></i></div>`,
			"-4,67,30,12"},
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;"><div style="padding:5px"><i class="t a" style="grid-area:2/2/3/3;inset:0;width:auto;height:auto"></i></div></div>`,
			"24,23,54,36"},
		{`<div class="p" style="display:grid;grid:20px 40px 10px/15px 60px 10px;"><div style="grid-area:2/2"><i class="t a" style="grid-area:2/2/3/3;left:3px;bottom:2px"></i></div></div>`,
			"27,45,20,12"},
		{`<div style="display:flex;width:60px"><input class=t style="appearance:none;overflow:hidden;width:100px;min-width:auto;height:20px"></div>`,
			"0,0,108,26"},
		{`<div style="display:flex;width:60px"><textarea class=t style="height:30px;margin:0"></textarea></div>`,
			"0,0,60,36"},
	} {
		got := eval(t, z, `(x.innerHTML = `+"`"+c[0]+"`"+`, [...x.querySelectorAll('.t')].map(e=>{const r=e.getBoundingClientRect();return [r.left,r.top,r.width,r.height].map(Math.round).join()}).join(' '))`)
		if !boxesNear(got, c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}
