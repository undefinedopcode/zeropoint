package web

import "testing"

// TestParseCycle has a script, run as its page is parsed, put what an
// element's to be moved into in that element: the parser drops it rather
// than make a tree that never ends (which overflowed the stack, and ended
// the program).
func TestParseCycle(t *testing.T) {
	const get = `window.fb = document.getElementById("fb"); window.ca = document.getElementById("ca");`
	for _, src := range []string{
		`<div id=ca><b><p id=fb><script>` + get + `document.body.appendChild(fb); fb.appendChild(ca)</script></b></div>`,
		`<div id=ca><b><i><p id=fb><script>` + get + `document.body.appendChild(fb); fb.appendChild(ca)</script></b></div>`,
		`<div id=ca><b><p id=fb><script>` + get + `var host = document.createElement("span"), root = host.attachShadow({mode: "open"});
			document.body.appendChild(fb); fb.appendChild(host); root.appendChild(ca)</script></b></div>`,
	} {
		z := scripted(t, onePage("<!doctype html><body>"+src), "https://e.com/")
		if got := eval(t, z, `[document.body.childNodes.length, fb.isConnected, ca.isConnected].join()`); got != "0,false,false" {
			t.Errorf("%s: %s", src, got)
		}
	}
}
