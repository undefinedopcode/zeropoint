package web

import (
	"testing"
	"time"
)

// Bare text in a vertical flex box, grid or table is turned as an element's
// would be; what's vertical is as tall as what it's in when that's said; rows
// have no writing mode of their own. As Chrome 159 has them.
func TestVerticalItems(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><style>body{margin:0;font:14px/20px sans-serif}
i{display:inline-block;width:20px;height:30px}.v{writing-mode:vertical-rl}p{margin:0}</style><body>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var at = h => { document.body.innerHTML = h; const a = document.getElementById("a"); return a.offsetWidth + "x" + a.offsetHeight };
		var tall = h => { document.body.innerHTML = h; const a = document.getElementById("a"); return a.offsetHeight > 2 * a.offsetWidth }; 0`)
	for _, c := range [][2]string{
		{`tall("<div id=a class=v style='display:flex;width:fit-content'>some text here</div>")`, "true"},
		{`tall("<div id=a class=v style='display:inline-grid'>some text here</div>")`, "true"},
		{`tall("<div id=a class=v style='display:table'>some text here</div>")`, "true"},
		{`tall("<table><tr><th id=a class=v>Some header</th><td>x</td></tr></table>")`, "true"},
		{`tall("<table id=a><tr class=v><td>some text</td><td>more text</td></tr></table>")`, "false"},
		// (two to a line, 60px down)
		{`at("<div style='display:flex;height:60px'><p id=a class=v style='line-height:0'><i></i><i></i><i></i><i></i></p></div>")`, "40x60"},
		{`at("<div style='height:60px'><p id=a class=v style='float:left;line-height:0'><i></i><i></i><i></i><i></i></p></div>")`, "40x60"},
		{`at("<div style='max-height:60px'><p id=a class=v style='float:left;line-height:0'><i></i><i></i><i></i><i></i></p></div>")`, "40x60"},
		{`at("<div><p id=a class=v style='float:left;line-height:0'><i></i><i></i><i></i><i></i></p></div>")`, "20x120"},
		{`(at("<button id=a class=v>x</button>"), getComputedStyle(a).padding)`, "6px 1px"},
	} {
		if v := eval(t, z, `String(`+c[0]+`)`); v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
}
