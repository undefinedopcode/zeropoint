package web

import "testing"

// A point beside the text on a block's line finds the block, over the
// blocks in it, under floats and what comes after; elementsFromPoint lists
// elements for their boxes, not for text sticking out of them. Chrome's.
func TestLineHits(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:16px/20px monospace} #b{width:200px;height:80px;margin-bottom:-80px} #f{float:right;width:60px;height:15px}</style><div id=q></div>`), "https://e.com/")
	eval(t, z, `var n = e => e.id || e.localName; window.at = (h, x, y) => { q.innerHTML = h; return n(document.elementFromPoint(x, y)) + " " + document.elementsFromPoint(x, y).map(n) }`)
	for _, c := range [][2]string{
		{`at("<div id=a><div id=b></div>Hello</div>", 3, 3)`, "a b,a,q,body,html"},
		{`at("<div id=a><div id=b></div>Hello</div>", 150, 3)`, "a b,a,q,body,html"},
		{`at("<div id=a><div id=b></div>Hello</div>", 150, 30)`, "b b,html"},
		{`at("<div id=a style='width:180px'><div id=b></div>Hello</div>", 190, 3)`, "b b,q,body,html"},
		{`at("<div id=a style='width:180px'><div id=b></div><u id=f></u>Hello</div>", 150, 3)`, "f f,b,a,q,body,html"},
		{`at("<div id=a>Hello</div><p id=p style='margin:-20px 0 0;height:20px'></p>", 150, 3)`, "p p,a,q,body,html"},
		{`at("<div id=a style='width:10px;height:5px'>longtext</div>", 50, 10)`, "a html"},
		{`at("<div id=a><div id=b></div><i id=s style='display:contents'>Hello</i></div>", 3, 3)`, "s b,a,q,body,html"},
		{`at("<div id=a style='position:relative;z-index:1'>x <u id=u style='display:inline-block;position:relative;z-index:-1;width:50px;height:10px'></u></div>", 30, 12)`, "u u,a,q,body,html"},
		{`at("<div id=a style='position:relative;z-index:1'><p id=p style='margin:0'>x <u id=u style='display:inline-block;position:relative;z-index:-1;width:50px;height:10px'></u></p></div>", 30, 12)`, "p p,u,a,q,body,html"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s; want %s", c[0], got, c[1])
		}
	}
}

// What a table's sizes are to scripts, frames that were never shown, and
// ranges over elements with no box.
func TestSmallSizes(t *testing.T) {
	s := onePage(`<!doctype html><style>body{margin:0} table{border-spacing:0} td{padding:0;width:50px;height:10px}</style>
<table id=t style="border:8px solid"><tr><td></table><table id=c style="border:8px solid;border-collapse:collapse"><tr><td id=d></table>
<iframe id=h src=f.html style="display:none"></iframe><iframe id=g src=f.html></iframe>
<div id=w><p id=p1 style="margin:0;height:5px"></p><div style="display:contents"><p style="margin:0;height:30px"></p><div style="display:contents"><p style="margin:0;height:20px"></p></div></div><p id=p2></p></div>`)
	s.pages["https://e.com/f.html"] = "x"
	z := scripted(t, s, "https://e.com/")
	for _, c := range [][2]string{
		{`[t.clientWidth, t.offsetWidth, t.clientHeight, t.offsetHeight, t.clientLeft].join()`, "66,66,26,26,8"},
		{`[c.clientWidth, c.offsetWidth, d.offsetLeft, d.offsetTop].join()`, "66,66,0,0"},
		{`var w = h.contentWindow; [w.innerWidth, w.innerHeight, w.matchMedia("(min-width: 1px)").matches, w.matchMedia("(orientation: portrait)").matches].join()`, "0,0,false,true"},
		{`g.offsetWidth; var v = g.contentWindow, was = v.innerWidth; g.style.display = "none"; g.offsetWidth; was + " " + v.innerWidth`, "300 300"},
		{`g.remove(); [v.screen.width, v.screen.availHeight, v.screen.colorDepth].join()`, "0,0,24"},
		{`var r = document.createRange(); r.setStartAfter(p1); r.setEndBefore(p2); String(r.getBoundingClientRect().height)`, "50"},
		{`var x = document.implementation.createDocument(null, ""); x.append(x.createElementNS("n", "html")); x.documentElement.append(x.createElementNS("http://www.w3.org/1999/xhtml", "body")); String(x.body)`, "null"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s; want %s", c[0], got, c[1])
		}
	}
}
