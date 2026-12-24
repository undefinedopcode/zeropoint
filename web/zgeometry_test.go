package web

import "testing"

// What's in an inline box between blocks, or split by them, is where
// Chrome has it, and a fieldset is a block of its own whatever it says.
func TestInlineBesideBlocks(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div><p style="margin:0;height:20px"></p><span><b id=b style="position:absolute;width:50px;height:10px"></b></span><p style="margin:0;height:20px"></p><i><u id=u style="float:left;width:9px;height:9px"></u></i></div>
<span id=c style="position:relative"><div style="height:40px"></div><b id=t style="position:absolute;left:0;top:0;width:10px;height:10px"></b></span>
<fieldset id=f style="display:inline;border:0;margin:0;padding:0;width:70px;height:30px"></fieldset>
<script>const R = i => { const r = document.getElementById(i).getBoundingClientRect(); return [r.x, r.y, r.width, r.height].join() }</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`R("b")`, "0,20,50,10"},
		{`R("u")`, "0,40,9,9"},
		{`String(R("t").split(",")[1] === R("c").split(",")[1])`, "true"},
		{`R("f").split(",").slice(2).join()`, "70,30"},
		{`getComputedStyle(c).width + " " + getComputedStyle(f).width`, "auto 70px"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
