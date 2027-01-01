package web

import "testing"

// Recorded from Chrome 159: interactivity: inert makes what's in an element
// inert, whatever's said of it further in; a modal dialog isn't.
func TestStyledInert(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>.i{interactivity:inert}.a{interactivity:auto}button{width:60px;height:20px}</style>
<div class=i><button id=b1>1</button><div class=a><button id=b2>2</button></div><p id=p>inert text</p><dialog id=d><button id=b5>5</button></dialog></div>
<div inert><button id=b3 class=a>3</button><span id=s class=a>x</span></div><button id=b4>4</button><script>
function has(e) { document.activeElement.blur(); e.focus(); var b = e.getBoundingClientRect(), h = document.elementFromPoint(b.x + 4, b.y + 4); return (document.activeElement == e) + " " + (h == e) + " " + getComputedStyle(e).interactivity }</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`has(b1)`, "false false inert"},
		{`has(b2)`, "false false auto"},
		{`has(b3)`, "false false auto"},
		{`b1.parentNode.className = ""; b1.focus(); var r = document.activeElement == b1; b1.parentNode.className = "i"; String(r)`, "true"},
		{`has(b4)`, "true true auto"},
		{`getComputedStyle(s).interactivity`, "auto"},
		{`getSelection().selectAllChildren(p); getSelection().toString()`, ""},
		{`d.showModal(); var r = has(b5); d.close(); r`, "true true auto"},
		{`var w = document.createElement("div"); w.className = "i"; w.innerHTML = "<button id=q>q</button>"; document.body.append(w); String(has(q).split(" ")[0])`, "false"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
