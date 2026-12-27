package web

import "testing"

// What Chrome 159 gives for each of these.

func TestSVGValues(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0">
<svg id=s width=150 height=60 style="zoom:2"><rect id=r x=5 y=10 width=60 height=8 transform="translate(1 2)"></rect>
<text id=t x=10 y=30 textLength=100 style="font:16px monospace">abcd</text>
<path id=p d="M0 0H10" stroke-dasharray=5 stroke-dashoffset=5 stroke-width=4 stroke=red></path>
<rect id=no systemLanguage=x-none width=5 height=5></rect>
<foreignObject><svg id=in></svg></foreignObject></svg>`), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	for _, c := range [][2]string{
		{`var m = r.transform.baseVal[0].matrix; m.e = 7; [m === r.transform.baseVal[0].matrix, r.getAttribute("transform")].join()`, "false,matrix(1 0 0 1 7 2)"},
		{`r.setAttribute("transform", "translate(1 2)"); [m.e, r.transform.baseVal.numberOfItems].join()`, "7,1"},
		{`var b = r.getBoundingClientRect(), k = r.getScreenCTM(); [b.x, b.y, b.width, k.a, k.e].join()`, "12,24,120,2,2"},
		{`[t.getNumberOfChars(), t.getStartPositionOfChar(0).x, t.getEndPositionOfChar(3).x, t.getComputedTextLength() < 60].join()`, "4,10,110,true"},
		{`[t.getCharNumAtPosition({x: 12, y: 28}), t.getCharNumAtPosition(new DOMPoint)].join()`, "0,-1"},
		{`var q = s.createSVGPoint(); q.x = 2; var a = p.isPointInStroke(q); q.x = 7; [a, p.isPointInStroke(q)].join()`, "false,true"},
		{`[no.getBoundingClientRect().width, document.getElementById("in").ownerSVGElement].join()`, "0,"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestLateScripts(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script id=a type=x>window.A = 1</script><svg id=s></svg>`), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	for _, c := range [][2]string{
		{`a.type = ""; var o = [typeof A]; a.append(" "); o.push(typeof A); o.join()`, "undefined,number"},
		{`var e = document.createElement("script"); document.body.append(e); e.textContent = "window.B = (window.B || 0) + 1"; e.append(";B++"); String(B)`, "1"},
		{`var g = document.createElementNS("http://www.w3.org/2000/svg", "script"); s.append(g); g.innerHTML = "window.C = 1"; [g.textContent, window.C].join()`, "window.C = 1,1"},
		{`window.length = "x"; [length, Object.getOwnPropertyDescriptor(window, "length").writable].join()`, "x,true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}
