package web

import (
	"strings"
	"testing"
)

// Boxes in flex containers, where Chrome 159 puts them: each case's
// elements of class t, as left, top, width and height.
func TestFlexBoxes(t *testing.T) {
	const items = `<div class=t style="width:20px;height:10px"></div><div class=t style="width:30px;height:10px"></div>`
	const logo = `<canvas width=10 height=20 style="height:100%;display:block"></canvas>`
	const table = `<div style="display:table;`
	cases := []struct{ html, want string }{
		// start and end don't turn round with the axis; flex-start does.
		{`<div style="display:flex;width:100px;flex-direction:row-reverse;justify-content:start">` + items + `</div>`, "30,0,20,10 0,0,30,10"},
		{`<div style="display:flex;width:100px;flex-direction:row-reverse;justify-content:end">` + items + `</div>`, "80,0,20,10 50,0,30,10"},
		{`<div style="display:flex;width:100px;flex-direction:row-reverse;justify-content:right">` + items + `</div>`, "80,0,20,10 50,0,30,10"},
		{`<div style="display:flex;width:100px;flex-direction:row-reverse;justify-content:flex-start">` + items + `</div>`, "80,0,20,10 50,0,30,10"},
		{`<div style="display:flex;width:100px;justify-content:right">` + items + `</div>`, "50,0,20,10 70,0,30,10"},
		// Safe: at the start where there's no room.
		{`<div style="display:flex;width:10px;justify-content:safe center"><div class=t style="flex:none;width:30px;height:10px"></div></div>`, "0,0,30,10"},
		{`<div style="display:flex;width:10px;justify-content:center"><div class=t style="flex:none;width:30px;height:10px"></div></div>`, "-10,0,30,10"},
		{`<div style="display:flex;height:10px;align-items:safe end"><div class=t style="width:30px;height:30px"></div></div>`, "0,0,30,30"},
		// An item that can't flex is as tall as its basis, for percentages.
		{`<div style="display:flex;flex-direction:column;width:50px"><div style="flex:0 0 40px"><div class=t style="height:100%"></div></div></div>`, "0,0,50,40"},
		// A percentage basis of what isn't known is the content's size.
		{`<div style="display:flex;flex-direction:column;width:50px"><div class=t style="flex:0 0 0%;height:500px"><div style="height:30px"></div></div></div>`, "0,0,50,30"},
		// What can't shrink counts whole in the container's width.
		{`<div style="width:0"><div class=t style="display:flex;float:left;height:10px"><div style="flex:1 0 100px"></div></div></div>`, "0,0,100,10"},
		{`<div class=t style="display:flex;flex-flow:column wrap;width:max-content;height:100px">` +
			strings.Repeat(`<div style="min-height:0;width:50px;flex:0 0 100px"></div>`, 2) + `</div>`, "0,0,100,100"},
		// Definite by its basis, though it grows; not by its height if it
		// goes by what's in it.
		{`<div style="display:flex;flex-direction:column;width:50px"><div style="flex:1 1 40px"><div class=t style="height:100%"></div></div></div>`, "0,0,50,40"},
		{`<div style="display:flex;flex-direction:column;width:50px"><div class=t style="flex:1 1 content;height:90px;min-height:0">` +
			`<div style="height:20px"></div><div class=t style="height:100%"></div></div></div>`, "0,0,50,20 0,20,50,0"},
		// As wide as an image in it that's as tall as it is.
		{`<div class=t style="float:left;height:100px">` + logo + `</div>`, "0,0,50,100"},
		{`<div class=t style="display:inline-block;height:100px"><div style="height:50%">` + logo + `</div></div>`, "0,0,25,100"},
		{`<div style="height:100px"><div class=t style="width:max-content;height:100%">` + logo + `</div></div>`, "0,0,50,100"},
		{`<div style="display:flex;height:100px"><div class=t>` + logo + `</div></div>`, "0,0,50,100"},
		{`<div style="display:flex;height:100px;align-items:start"><div class=t>` + logo + `</div></div>`, "0,0,10,20"},
		{`<div class=t style="float:left;height:100px"><div style="height:100%;aspect-ratio:1/2"></div></div>`, "0,0,50,100"},
		// Tables: with no rows, and with captions.
		{table + `height:100px" class=t></div>`, "0,0,0,100"},
		{`<div style="display:flex">` + table + `width:500px;height:100px;flex:0 0 100px" class=t></div></div>`, "0,0,100,100"},
		{`<div style="display:flex;flex-direction:column;width:100px">` + table + `width:100px;height:500px;flex:0 0 100px" class=t></div></div>`, "0,0,100,100"},
		{`<div style="display:flex;width:100px;height:100px"><table style="flex-grow:1" class=t><caption style="height:10px"></caption>` +
			`<caption style="height:20px;caption-side:bottom"></caption><td class=t></td></table></div>`, "0,0,100,100 0,10,100,70"},
	}
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}table{border-spacing:0}td{padding:0}</style><div id=x></div>`), "https://e.com/")
	for _, c := range cases {
		got := eval(t, z, `(x.innerHTML = `+"`"+c.html+"`"+`, [...x.querySelectorAll('.t')].map(e => {
			const r = e.getBoundingClientRect(); return [r.left, r.top, r.width, r.height].map(Math.round).join() }).join(' '))`)
		if got != c.want {
			t.Errorf("%s\n got %v\nwant %s", c.html, got, c.want)
		}
	}
}

// flex-wrap: balance, as Chrome 159 divides the items among lines: how many
// are on each, and the container's width.
func TestFlexBalance(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}</style><div id=x></div><script>
		function lines(css, sizes) {
			x.innerHTML = '<div style="display:flex;' + css + '">' + sizes.map(s => '<div style="flex:none;height:10px;width:' + s + 'px"></div>').join('') + '</div>';
			const f = x.firstChild, n = {}; for (const e of f.children) n[e.offsetTop] = (n[e.offsetTop] || 0) + 1;
			return Object.values(n).join() + ' ' + f.offsetWidth;
		}</script>`), "https://e.com/")
	for _, c := range []struct{ js, want string }{
		{`lines('width:120px;flex-wrap:wrap', [25,25,25,25,25])`, "4,1 120"},
		{`lines('width:120px;flex-wrap:balance', [25,25,25,25,25])`, "3,2 120"},
		{`lines('width:120px;flex-wrap:balance', [51,51,25,39,0,0,25,39,0,49])`, "2,5,3 120"},
		{`lines('width:120px;flex-wrap:balance;flex-line-count:3', [0,49])`, "1,1 120"},
		{`lines('width:120px;flex-wrap:balance;flex-line-count:5', [31,47,19,11,0,15,0,17,35,41])`, "1,1,5,2,1 120"},
		{`lines('width:max-content;flex-wrap:balance;flex-line-count:2', [40,40,40])`, "2,1 80"},
		{`lines('width:max-content;flex-wrap:wrap;flex-line-count:2', [40,40,40])`, "3 120"},
		{`lines('width:min-content;flex-wrap:balance', [40,40,40])`, "1,1,1 40"},
		{`(x.style.flexFlow = 'balance wrap row', x.style.flexFlow + ' ' + x.style.flexWrap)`, "balance balance"},
		{`(x.style.flexFlow = 'row balance column', x.style.flexFlow)`, "balance"},
		{`(x.style.flexWrap = 'balance wrap-reverse', getComputedStyle(x).flexWrap)`, "wrap-reverse balance"},
		{`(x.style.flexLineCount = '0', x.style.flexLineCount = 'round(up, calc(7/2))', getComputedStyle(x).flexLineCount)`, "4"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, got, c.want)
		}
	}
}

// Baselines, where Chrome 159 has them: the tops of the elements of class t.
func TestBaselines(t *testing.T) {
	const items = `<div class=t>one</div><div class=t style="font-size:30px;line-height:40px">two<br>lines</div><div class=t style="height:15px;width:10px"></div>`
	const big = `<div class=t style="font-size:50px;line-height:60px">x</div>`
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px Arial}.f{display:flex;align-items:baseline}.l{align-items:last baseline}.i{display:inline-block}</style><div id=x></div>`), "https://e.com/")
	for _, c := range []struct{ html, want string }{
		{`<div class=f>` + items + `</div>`, "15,0,15"},
		{`<div class="f l" style="height:150px">` + items + `</div>`, "125,70,125"},
		{`<div class=f style="flex-wrap:wrap-reverse;height:150px">` + items + `</div>`, "85,70,85"},
		{`<div class=f>` + big + `<div class=t><div>a</div><div>b</div></div></div>`, "0,32"},
		{`<div class="f l">` + big + `<div class=t><div>a</div><div>b</div></div></div>`, "0,12"},
		{`<div class=f>` + big + `<div class=t style="contain:layout">a<br>b</div></div>`, "0,7"},
		{`<div class=f>` + big + `<div class=t><input style="display:block"></div></div>`, "0,32"},
		{`<div class=f>` + big + `<div class=t><details><summary>a</summary>b</details></div></div>`, "0,32"},
		{`<span class=t>z</span><div class=i><div>a</div><div>b</div></div>`, "21"},
		{`<span class=t>z</span><div class=i><div class=f>a<br>b</div></div>`, "1"},
		{`<span class=t>z</span><div class=i><div style="overflow:hidden;height:80px">a</div></div>`, "66"},
		{`<table cellspacing=0 cellpadding=0><tr style="vertical-align:baseline"><td style="font-size:50px;line-height:60px">x<td><div class=t><div>a</div></div></table>`, "32"},
	} {
		if got := eval(t, z, `(x.innerHTML = `+"`"+c.html+"`"+`, [...x.querySelectorAll('.t')].map(e => Math.round(e.getBoundingClientRect().top)).join())`); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.html, got, c.want)
		}
	}
	// Columns, as wide as they're filled with.
	for _, c := range [][2]string{{"column-count:2", "136"}, {"column-width:100px;column-count:2", "216"}, {"column-width:100px", "100"}} {
		if got := eval(t, z, `(x.innerHTML = '<div id=c style="float:left;`+c[0]+`"><div style="width:60px;height:10px"></div><div style="width:30px;height:10px"></div></div>', c.offsetWidth)`); got != c[1] {
			t.Errorf("%s: %s wide, want %s", c[0], got, c[1])
		}
	}
}

// The width a box takes from a known height follows that when it changes.
func TestKnownHeightChanges(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}</style><div id=o style="height:100px"><div style="height:100%"><div id=x style="float:left;height:100%">`+
		`<canvas width=10 height=20 style="height:100%"></canvas></div></div></div><div id=f style="display:flex;height:100px"><div id=y>`+
		`<canvas width=10 height=20 style="height:100%"></canvas></div></div>`), "https://e.com/")
	if got := eval(t, z, `const r = [x.offsetWidth, y.offsetWidth]; o.style.height = f.style.height = "40px"; r.push(x.offsetWidth, y.offsetWidth); r.join()`); got != "50,50,20,20" {
		t.Errorf("got %s, want 50,50,20,20", got)
	}
}

// A drop cap takes in accents on its punctuation.
func TestFirstLetterAccents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px monospace}p{float:left;margin:0}
		.b::first-letter{font-size:60px}</style><p id=a class=b>(&#x301;ab</p><p id=b class=b>(ab</p>`), "https://e.com/")
	if got := eval(t, z, `Math.abs(a.offsetWidth - b.offsetWidth) < 2`); got != "true" {
		t.Errorf("accented punctuation isn't in the first letter: %v", eval(t, z, `a.offsetWidth + " " + b.offsetWidth`))
	}
}
