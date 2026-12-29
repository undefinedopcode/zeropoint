package web

import (
	"strings"
	"testing"
)

// TestBrokenImageText: an image that can't be loaded is laid out as its alt
// text, again when that changes, and as a picture once it has one.
func TestBrokenImageText(t *testing.T) {
	const dot = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"
	z := scripted(t, onePage(`<!doctype html><body style="margin:0;font:16px/20px monospace"><div style="width:200px">
<img id=i src="data:image/png,no" width=100 alt="Some text"></div>
<select id=l size=3><option>a<option hidden>a very long label that would make it wide<option>b</select>
<select id=m size=3><option>a<option>b</select>`), "https://e.com/")
	waitJS(t, z, `document.getElementById("i").complete`)
	for _, c := range []struct{ js, want string }{
		{`var i = document.getElementById("i"), w = i.offsetWidth; [w > 80, w < 200, w != 100, i.offsetHeight, i.width == w, getComputedStyle(i).display].join()`, "true,true,true,20,true,inline"},
		{`i.alt = "Some longer text that wraps in its block"; [i.offsetWidth, i.offsetHeight].join()`, "200,60"},
		{`i.alt = ""; i.offsetWidth`, "0"},
		{`i.removeAttribute("alt"); [i.offsetWidth, i.offsetHeight].join()`, "16,16"},
		{`i.height = 30; [i.offsetWidth, i.offsetHeight].join()`, "100,30"},
		// A list box is no wider for the options it doesn't show.
		{`document.getElementById("l").offsetWidth == document.getElementById("m").offsetWidth`, "true"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, got, c.want)
		}
	}
	eval(t, z, strings.ReplaceAll(`i.removeAttribute("height"); i.src = "DOT"`, "DOT", dot))
	waitJS(t, z, `i.complete && i.offsetWidth == 100 && i.offsetHeight == 100`)
}
