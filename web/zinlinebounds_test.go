package web

import (
	"testing"
	"time"
)

// An inline element with no look of its own is as large as what's in it, and
// offsetLeft and its like are of where things are laid out, whatever
// transforms do: Chrome 159's numbers (things sized by no font).
func TestInlineBoundsAndLaidOffsets(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><style>body{margin:0;font:14px/20px sans-serif}
div{position:relative;height:60px;width:300px}i{display:inline-block;width:20px;height:10px}
.P{padding:6px 9px;border:3px solid}.M{margin:0 9px}.R{position:relative;top:7px;left:-5px}.S{transform:scale(.5)}</style><body>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var at = (h, f) => { document.body.innerHTML = h; return f(document.getElementById("a"), document.getElementById("b")) };
		var box = e => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].map(Math.round).join() };
		var same = (a, b) => box(a) == box(b) && a.offsetTop == b.offsetTop && a.offsetWidth == b.offsetWidth && a.offsetHeight == b.offsetHeight;
		var off = e => [e.offsetLeft, e.offsetTop, e.offsetWidth, e.offsetHeight].join(); 0`)
	for _, c := range [][2]string{
		{`at("<div><span id=a><b id=b class=P><i></i></b></span></div>", same)`, "true"},
		{`at("<div><span id=a><b id=b class=R><i></i></b></span></div>", same)`, "true"},
		{`at("<div><span id=a><span style='display:contents'><b id=b class=P><i></i></b></span></span></div>", same)`, "true"},
		// (it has a box of its own)
		{`at("<div><span id=a style='background:red'><b id=b class=P><i></i></b></span></div>", same)`, "false"},
		{`at("<div><span id=a><b id=b class='P M'><i></i></b></span></div>", a => a.offsetWidth)`, "62"},
		{`at("<div><span id=a><b id=b class='P M'><i></i></b></span></div>", same)`, "false"},
		// Transforms.
		{`at("<div class=S><p id=a style='margin:10px 20px;width:80px'>x</p></div>", off)`, "20,0,80,20"},
		{`at("<div class=S><div style='padding:10px;position:static'><p id=a style='margin:10px 20px;width:80px'>x</p></div></div>", off)`, "30,20,80,20"},
		{`at("<div class=S><i id=a></i></div>", a => [a.offsetLeft, a.offsetWidth, a.offsetHeight].join())`, "0,20,10"},
		{`at("<div class=S><span id=a style='padding:0 5px'><i></i></span></div>", a => [a.offsetLeft, a.offsetWidth].join())`, "0,30"},
		{`at("<p id=a class=S style='margin:14px 0;width:100px'>x</p>", off)`, "0,14,100,20"},
		{`at("<p id=a style='margin:14px 0;width:100px;transform:translate(50px,20px)'>x</p>", off)`, "0,14,100,20"},
		{`at("<div style='transform:rotate(30deg)'><p id=a style='margin:5px;width:90px'>x</p></div>", off)`, "5,0,90,20"},
	} {
		if v := eval(t, z, `String(`+c[0]+`)`); v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
}
