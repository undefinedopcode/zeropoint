package web

import "testing"

// A box out of the flow is measured by itself when only it's changed: in
// blocks that moved at the last layout, and haven't been asked about since.
func TestMeasuredWhereMoved(t *testing.T) {
	const html = `<style>body{margin:0}.r{position:relative;margin-left:7px}.p{position:absolute;width:30px;height:30px}</style>
<div id=up style="height:10px"></div><div id=first style="height:20px">x</div>
<div><div><div class=r style="height:50px"><div style="height:6px"></div><div id=was class=p></div></div>
<div class=r id=into style="height:40px"></div></div></div>`
	const script = `(() => {
  const L = [];
  const move = h => { up.style.height = h + "px"; first.getBoundingClientRect() };
  const say = (what, e) => { const w = e.offsetWidth, r = e.getClientRects()[0]; L.push(what + " " + [e.offsetLeft, e.offsetTop, w, r.x, r.y - parseFloat(up.style.height)].join()) };
  move(110); was.style.width = "60px"; say("changed", was);
  move(210); const n = document.createElement("div"); n.className = "p"; n.style.top = "4px"; n.style.left = "3px";
  into.append(n); say("new", n);
  return L.join("; ") })()`
	z := scripted(t, onePage(html), "https://e.com/")
	if got, want := eval(t, z, script), "changed 0,6,60,7,26; new 3,4,30,10,74"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
