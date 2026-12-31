package web

import "testing"

const svgHitPage = `<body style="margin:0"><svg id=s width=300 height=200 viewBox="0 0 150 100">
<clipPath id=k><rect x=110 y=0 width=10 height=40 /></clipPath>
<g transform="translate(10,10)"><rect id=r width=40 height=40 /><circle id=c cx=80 cy=20 r=20 fill=none stroke=red stroke-width=4 /></g>
<a id=a href="#there"><text id=t x=10 y=80>Hello</text></a>
<path d="M100 60h40v30z" pointer-events=none /><use id=u href="#r" x=100 y=50 />
<rect id=v x=60 y=60 width=20 height=20 visibility=hidden /><rect id=w x=85 y=60 width=10 height=20 fill=none pointer-events=all />
<rect id=q x=110 y=0 width=40 height=40 clip-path="url(#k)" /></svg>`

// What's at a point of an <svg> is the shape there, as it's drawn:
// transformed, clipped, a <use>'s its own, and by its pointer-events.
func TestSVGHit(t *testing.T) {
	z := scripted(t, onePage(svgHitPage), "https://e.com/")
	if got, want := eval(t, z, `[[40,40],[180,60],[180,24],[40,155],[270,140],[290,190],[5,5],[140,140],[180,140],[230,10],[270,10]].map(p => {
		var e = document.elementFromPoint(p[0], p[1]); return e.id }).join(" ")`), "r s c t u s s s w q s"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := eval(t, z, `document.elementsFromPoint(40, 40).map(e => e.id || e.tagName).join(" ")`); got != "r g s BODY HTML" {
		t.Error("all:", got)
	}
	// A click on the link's text goes where it leads.
	if got := eval(t, z, `document.elementFromPoint(40, 155).dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true})); location.hash`); got != "#there" {
		t.Error("the link wasn't followed:", got)
	}
}

// SVG's <script>s run, its links are links, and its presentation
// attributes are its style's.
func TestSVGScripts(t *testing.T) {
	z := scripted(t, onePage(`<body><svg id=s opacity=".5"><script>window.a = document.currentScript.namespaceURI</script>
<script xlink:href="data:text/javascript,b=1" />
<a id=l xlink:href="#x"><rect id=r cursor=help visibility=hidden letter-spacing=2 /></a><a id=n /></svg><svg id=d display=none></svg>`), "https://e.com/")
	if got, want := eval(t, z, `var y = e => getComputedStyle(e);
		[a, b, y(s).opacity, y(r).cursor, y(r).visibility, y(r).letterSpacing, y(d).display, l.matches(":link"), n.matches(":any-link"), document.scripts.length].join(" ")`),
		"http://www.w3.org/2000/svg 1 0.5 help hidden 2px none true false 0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
