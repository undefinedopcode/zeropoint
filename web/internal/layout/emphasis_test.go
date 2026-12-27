package layout

import (
	"fmt"
	"testing"
)

// Lines with emphasis marks, as Chrome lays them out: the marks have half
// the text's size over (or under) its em box, and use what leading and
// padding there is.
func TestEmphasisLines(t *testing.T) {
	const three = `<div id=b><span id=1>aa</span><br><span id=2>bb</span><br><span id=3>cc</span></div>`
	for _, c := range []struct{ css, html, want string }{
		{"font:20px/1 Arial;text-emphasis:dot", three, "87: 8 37 66"},
		{"font:20px/1 Arial;text-emphasis:dot;text-emphasis-position:under", three, "91: -1 29 59"},
		{"font:20px/1.5 Arial;text-emphasis:'x'", three, "94: 8 38 68"},
		{"font:20px/2 Arial;text-emphasis:open sesame", three, "120: 9 49 89"},
		{"font:20px/2 Arial;text-emphasis:none red", three, "120: 9 49 89"},
		{"font:20px/1 Arial;text-emphasis:dot", `<div id=b style="padding:4px 0"><span id=1>aa</span></div>`, "33: 8"},
		{"font:20px/1 Arial", `<div id=b><span id=1>aa</span><br><span id=2 style="text-emphasis:dot">bb</span><br><span id=3>cc</span></div>`, "69: -1 28 48"},
		// (the margin above, or the line before's leading, has room)
		{"font:20px/1 Arial", `<p style="margin:0">pp</p><div style="margin:20px 0"><div id=b style="text-emphasis:dot"><span id=1>aa</span></div></div>`, "20: -1"},
		{"font:20px/1 Arial", `<p style="margin:0;line-height:3">pp</p><div id=b style="text-emphasis:dot"><span id=1>aa</span></div>`, "20: -1"},
	} {
		pg, doc := lay(t, `<!doctype html><body style="margin:0"><div style="overflow:hidden;`+c.css+`">`+c.html+`</div>`, 300)
		b := rect(t, pg, doc, "b")
		got := fmt.Sprint(b[3], ":")
		for _, id := range []string{"1", "2", "3"} {
			if n := doc.ByID(id); n != nil {
				got += fmt.Sprint(" ", rect(t, pg, doc, id)[1]-b[1])
			}
		}
		if got != c.want {
			t.Errorf("%s: %s, not %s", c.css, got, c.want)
		}
	}
}
