package web

import (
	"testing"
	"time"
)

// Where what's placed in an inline element that holds a block goes, by the
// block's margin; offsetTop from such a one; and columns with margins at
// their ends. Chrome 159's numbers.
func TestSplitInlinesAndColumnMargins(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><style>body{margin:0;font:14px/20px sans-serif}p{margin:14px 0}
#h{position:relative;width:320px;height:200px;contain:strict}b{position:relative}s{position:absolute;left:6px;top:0;width:9px;height:9px}</style><body><div id=h></div>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var at = m => { h.innerHTML = m; const a = document.getElementById("a"), r = a.getBoundingClientRect(); return [r.x, r.y, r.width, r.height, a.offsetLeft, a.offsetTop, a.offsetWidth, a.offsetHeight].map(Math.round).join() }; 0`)
	for _, c := range [][2]string{
		{`<div>k</div><b><p>one</p><s id=a></s></b>`, "6,34,9,9,6,0,9,9"},
		{`<b><p>one</p><s id=a></s></b><div>z</div>`, "6,14,9,9,6,0,9,9"},
		{`<div id=a style="columns:2"><div style="height:40px"></div><div style="float:left;width:9px;height:20px;margin-bottom:40px"></div></div>`, "0,0,320,50,0,0,320,50"},
		{`<div style="padding-top:1px"><b><p>one</p><s id=a></s></b></div>`, "6,1,9,9,6,0,9,9"},
		{`<div>k</div><b id=a><p>one</p></b>`, "0,34,320,20,0,34,320,20"},
		{`<div>k</div><b id=a><p></p></b><div>z</div>`, "0,34,0,0,0,34,320,0"},
		{`<div><div id=a style="float:left;width:60px;height:30px"></div><b><p style="overflow:hidden;width:400px">two</p></b><div>a</div></div>`, "0,0,60,30,0,0,60,30"},
		{`<div id=a style="columns:2">a<p>one<br>two</p></div>`, "0,0,320,44,0,0,320,44"},
		{`<div id=a style="columns:2">a<div style="margin-bottom:14px">one<br>two</div></div>`, "0,0,320,40,0,0,320,40"},
		{`<div id=a style="columns:2"><p>one<br>two</p></div>`, "0,0,320,54,0,0,320,54"},
		{`<div id=a style="columns:3"><p style="margin-top:60px">one</p><p>x</p><p>y</p></div>`, "0,0,320,80,0,0,320,80"},
	} {
		if v := eval(t, z, "at(`"+c[0]+"`)"); v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
}
