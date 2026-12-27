package web

import (
	"testing"
	"time"
)

// SVG's animation elements: values at times seeked to, in the DOM, styles
// and geometry, and the events told (as Chrome 159).
func TestSMIL(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><svg id=s width=400 height=200>
<rect id=r width=10 height=20 fill=red><animate id=a attributeName=width from=10 to=110 begin=1s dur=4s fill=freeze /><animate attributeName=fill values="red;lime;blue" dur=4s begin=0s />
<set id=b attributeName=height to=50 begin="a.begin+1s" dur=1s /></rect>
<g id=g transform="translate(5 5)"><animateTransform attributeName=transform type=rotate from=0 to=90 dur=2s begin=0s additive=sum /><rect width=10 height=10 /></g>
<rect id=m width=4 height=4><animateMotion path="M0 0H100V100" dur=2s begin=0s rotate=auto /></rect>
<circle id=c r=5><animate id=k attributeName=r to=25 dur=2s begin="indefinite" /></circle></svg>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	eval(t, z, `var $ = i => document.getElementById(i), L = []; s.pauseAnimations(); s.setCurrentTime(0);
var at = (t, f) => { s.setCurrentTime(t); return f(); }, M = e => { var m = e.getCTM(); return [m.a, m.b, m.e, m.f].map(x => Math.round(x * 100) / 100).join(); }; 0`)
	for _, c := range [][2]string{
		{`at(2, () => [r.width.animVal.value, r.width.baseVal.value, r.getAttribute("width"), r.getBBox().width, r.getBBox().height].join())`, "35,10,10,35,50"},
		{`at(1, () => getComputedStyle(r).fill)`, "rgb(128, 128, 0)"},
		{`at(3.5, () => [r.width.animVal.value, r.height.animVal.value].join())`, "72.5,20"},
		{`at(9, () => [r.width.animVal.value, getComputedStyle(r).fill].join())`, "110,rgb(255, 0, 0)"},
		{`at(1, () => M($("g")))`, "0.71,0.71,5,5"},
		{`at(.5, () => M($("m")))`, "1,0,50,0"},
		{`at(1.5, () => M($("m")))`, "0,1,100,50"},
		{`at(2, () => M($("m")))`, "1,0,0,0"},
		{`at(1, () => { k.beginElement(); return k.getStartTime(); })`, "1"},
		{`[a.getSimpleDuration(), a.targetElement.id, s.animationsPaused(), s.getCurrentTime(), a instanceof SVGAnimationElement, String(b)].join()`, "4,r,true,1,true,[object SVGSetElement]"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
	eval(t, z, `s.setCurrentTime(0); setTimeout(() => L.push("drained"), 50); 0`)
	waitJS(t, z, `L.includes("drained")`)
	eval(t, z, `L = []; a.onbegin = e => L.push("on" + e.type); for (const x of [a, b]) for (const y of ["beginEvent", "endEvent", "repeatEvent"]) x.addEventListener(y, e => L.push(x.id + e.type)); s.setCurrentTime(2.5); setTimeout(() => { s.setCurrentTime(8); setTimeout(() => L.push("done"), 20); }, 20); 0`)
	waitJS(t, z, `L.includes("done")`)
	if got, want := eval(t, z, `L.join()`), "onbeginEvent,abeginEvent,bbeginEvent,aendEvent,bendEvent,done"; got != want {
		t.Errorf("events: %q, want %q", got, want)
	}
}
