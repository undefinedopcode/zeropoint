package web

import "testing"

// The links of an element with scroll-target-group: auto are
// :target-current by what of theirs shows, as Chrome has it (measured).
func TestScrollTargetGroup(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body { margin: 0 } nav { scroll-target-group: auto } a:target-current { color: rgb(0, 128, 0) }
.s { overflow: auto; width: 200px; height: 200px; position: relative } p { margin: 0; height: 150px }</style>
<nav><a href="#a">a</a><a href="#b">b</a><a href="#zz">z</a><a href="#c">c</a><a href="#d">d</a></nav>
<div class=s id=q><p id=a></p><div class=s id=q2 style="height: 150px"><p id=b></p><p id=c></p></div><p id=d></p><p id=n style="display: none"></p></div>
<script>function cur() { return [...document.querySelectorAll("nav a")].map(a => a.matches(":target-current") ? "C" : a.matches(":target-before") ? "b" : a.matches(":target-after") ? "a" : "-").join("") }</script>`), "https://e.com/")
	waitJS(t, z, `cur() == "Ca-aa"`)
	for _, c := range [][2]string{
		{`q.scrollTop = 70`, "Ca-aa"},
		{`q.scrollTop = 80`, "bC-aa"},
		{`q2.scrollTop = 100`, "bb-Ca"}, // (the one shown in what's shown)
		{`q.scrollTop = 240`, "bb-bC"},
		{`q.scrollTop = 0`, "Ca-aa"},
		{`document.links[1].href = "#n"`, "Ca-aa"}, // (one that isn't shown is before or after, never it)
		{`q.scrollTop = 80`, "bb-Ca"},
		{`document.querySelector("nav").style.scrollTargetGroup = "none"`, "-----"},
	} {
		eval(t, z, c[0]+"; 1")
		waitJS(t, z, `cur() == "`+c[1]+`"`)
		if got := eval(t, z, `cur()`); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
	if got := eval(t, z, `document.querySelector("nav").style.scrollTargetGroup = ""; document.links[1].href = "#b"; CSS.supports("scroll-target-group", "auto") + getComputedStyle(q).scrollTargetGroup`); got != "truenone" {
		t.Error(got)
	}
	waitJS(t, z, `getComputedStyle(document.links[3]).color == "rgb(0, 128, 0)"`)
}
