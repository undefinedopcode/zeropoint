package web

import "testing"

// Animating what makes a stacking context raises a box over its
// neighbours, whatever it's at; and a shorthand's second fill or direction
// is the animation's name.
func TestRaised(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>@keyframes o{from,to{opacity:1}} @keyframes c{from,to{color:red}} @keyframes s{from{scale:.1}to{scale:.9}}
.w{position:relative;width:40px;height:40px}.b{position:absolute;inset:0}.t{width:40px;height:20px}</style>
<div class=w><div class=b></div><div class=t style="animation:o 100s 100s"></div></div>
<div class=w><div class=b></div><div class=t style="animation:o .001s forwards"></div></div>
<div class=w><div class=b></div><div class=t style="animation:c 100s"></div></div>
<div id=n style="animation:none 100s -50s linear forwards;animation-name:s"></div>`), "https://e.com/")
	waitEval(t, z, `[...document.querySelectorAll(".t")].map(t => { const r = t.getBoundingClientRect(); return document.elementFromPoint(r.x + 5, r.y + 5).className }).join("") == "ttb"`)
	if got := eval(t, z, `getComputedStyle(n).scale.slice(0, 3) + getComputedStyle(n).animationFillMode`); got != "0.5none" {
		t.Errorf("animation: none … forwards; animation-name: s: %v", got)
	}
}
