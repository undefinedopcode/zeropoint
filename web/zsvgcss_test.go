package web

import "testing"

// SVG's geometry and paint as CSS has them: what style sheets say over
// attributes, computed values, refused ones, and shapes drawn and
// measured by them (as Chrome 159).
func TestSVGCSS(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><style>
.w{x:5px;width:50%;fill:RED} #p2{d:path("m 0 0 h 7")} #g{cx:3px} #in{cx:inherit}</style>
<svg id=s width=200 height=100><rect id=r x=1 y="2em" width=10 height=20 rx=-3></rect><rect id=w class=w x=1 width=1 height=4></rect>
<circle id=c cx=9 r=4 fill="url(#a) currentColor"></circle><path id=p d="M1 1l2 2 z"></path><path id=p2></path>
<g id=g><circle id=in></circle></g><stop id=st stop-color=lime stop-opacity=50% /><g id=t transform="translate(3 4)"></g></svg>`), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	eval(t, z, `var C = (e, p) => getComputedStyle(e)[p]; 0`)
	for _, c := range [][2]string{
		{`[C(r, "x"), C(r, "y"), C(r, "width"), C(r, "rx"), C(r, "d")].join()`, "1px,32px,10px,-3px,none"},
		{`[C(w, "x"), C(w, "width"), C(w, "fill"), w.getBBox().x, w.getBBox().width, w.x.baseVal.value].join()`, "5px,100px,rgb(255, 0, 0),5,100,1"},
		{`[C(c, "cx"), C(c, "r"), C(c, "cy"), C(c, "fill")].join()`, `9px,4px,0px,url("#a") rgb(0, 0, 0)`},
		{`[C(p, "d"), C(p2, "d"), p2.getTotalLength()].join("|")`, `path("M 1 1 L 3 3 Z")|path("M 0 0 H 7")|7`},
		{`[C(document.getElementById("in"), "cx"), C(st, "stopColor"), C(st, "stopOpacity"), C(document.getElementById("t"), "transform")].join()`, "3px,rgb(0, 255, 0),0.5,matrix(1, 0, 0, 1, 3, 4)"},
		{`["fill:auto", "stroke-width:-1px", "r:5", "rx:-5", "marker-end:auto", "stroke-linecap:auto", "stroke-width:5", "d:path('M 1')"].map(x => +CSS.supports(x)).join("")`, "00100010"},
		{`r.style.marker = "url(#m)"; [r.style.markerMid, C(r, "marker")].join()`, `url("#m"),url("#m")`},
		{`var a = c.animate({r: ["10px", "20px"]}, {duration: 1000, fill: "both"}); a.pause(); a.currentTime = 500; [C(c, "r"), c.getBBox().width].join()`, "15px,30"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}
