package web

import "testing"

// Frames have windows and documents, by number and name; a link in one
// opens in another; pages reach the frames of frames.
func TestFramesetWindows(t *testing.T) {
	pages := map[string]string{
		"https://e.com/":          `<html><frameset cols="100,*"><frame name=menu src=menu.html><frame name=main src=one.html></frameset></html>`,
		"https://e.com/menu.html": `<a id=l href=two.html target=main>two</a>`,
		"https://e.com/one.html":  `<p>one`,
		"https://e.com/two.html":  `<p>two`,
	}
	z := scripted(t, &site{pages: pages}, "https://e.com/")
	waitJS(t, z, `!!window.main && main.document.body && main.document.body.textContent==="one" && menu.document.getElementById("l") !== null`)
	if got := eval(t, z, `[length, menu===window[0], main===document.querySelector("frame+frame").contentWindow, document.body.localName, menu.parent===window, document.documentElement.outerHTML.includes("</frame>")].join()`); got != "2,true,true,frameset,true,false" {
		t.Errorf("windows: %s", got)
	}
	eval(t, z, `menu.document.getElementById("l").click()`)
	waitJS(t, z, `main.document.body && main.document.body.textContent==="two"`)
}

// A page of an opaque origin (a file's) reaches the blank frames it makes,
// and theirs.
func TestBlankFramesOfFile(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"file:///tmp/a.html": `<body><script>
var i=document.createElement("iframe"); document.body.append(i); var d=i.contentDocument; var j=d && d.createElement("iframe"); if (d) d.body.append(j);
var s=document.createElement("iframe"); s.sandbox="allow-scripts"; document.body.append(s);
var out=[!!d, !!(j && j.contentWindow), s.contentDocument].join()</script>`}}, "file:///tmp/a.html")
	if got := eval(t, z, `out`); got != "true,true," {
		t.Errorf("reached %s", got)
	}
}
