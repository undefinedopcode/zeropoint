package web

import "testing"

// innerText is the text as it's rendered: what's hidden left out, line
// breaks where <br>s and blocks make them (two round a <p>), tabs
// between cells, white space collapsed, text-transform applied; an
// element not rendered has its textContent.
func TestInnerText(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><body>
<div id=a>  one   <b>two</b>
  three<br>four<p>para</p><div>block</div><span style="display:none">gone</span><span style="visibility:hidden">hid<i style="visibility:visible">shown</i></span>
<span style="text-transform:uppercase">up</span><pre>  kept
  spaces</pre></div>
<table id=t><tr><td>a<td>b</tr><tr><td>c<td>d</tr></table>
<div style="display:none"><span id=h>  not   rendered </span></div>
<ul id=u><li data-value="en-US" data-708c49e2-dcf0-4d62-b457-88577bfe3081="x" data-foo-bar="y">en</li></ul>`}}
	z := scripted(t, s, "https://i.test/")
	for _, c := range []struct{ src, want string }{
		{`document.getElementById("a").innerText`, "one two three\nfour\n\npara\n\nblock\nshown UP\n  kept\n  spaces"},
		{`document.getElementById("t").innerText`, "a\tb\nc\td"},
		{`document.getElementById("h").innerText`, "  not   rendered "},
		{`JSON.stringify(Object.keys(document.querySelector("li").dataset))`, `["value","708c49e2Dcf0-4d62B457-88577bfe3081","fooBar"]`},
		{`document.querySelector("li").dataset["708c49e2Dcf0-4d62B457-88577bfe3081"]`, "x"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
