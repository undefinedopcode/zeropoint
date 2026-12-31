package web

import (
	"testing"
	"time"
)

// Events as Chrome 159 sends them (recorded): a form's submit and reset stop
// at a form around it; listeners at what's in a gone window's document don't
// hear, those at what came from one do, for good.
func TestEventsAcrossForms(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><form id=f1><div id=mid></div></form><script>
var L = [], f2 = document.createElement("form"); mid.append(f2);
for (const [n, x] of [["win", window], ["f1", f1], ["mid", mid], ["f2", f2]]) for (const t of ["submit", "x"]) for (const c of [true, false])
	x.addEventListener(t, () => L.push(n + (c ? "^" : "")), c);
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`f2.dispatchEvent(new Event("submit", {bubbles: true}))`, "win^ f1^ mid^ f2^ f2 mid"},
		{`f1.dispatchEvent(new Event("submit", {bubbles: true}))`, "win^ f1^ f1 win"},
		{`f2.dispatchEvent(new Event("x", {bubbles: true}))`, "win^ f1^ mid^ f2^ f2 mid f1 win"},
	} {
		if got := eval(t, z, `L = []; `+c[0]+`; L.join(" ")`); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
	if got := eval(t, z, `var i = document.createElement("input"), at; i.type = "checkbox"; document.body.append(i);
		i.onclick = () => at = i.checked; i.appendChild(new Text("x")).dispatchEvent(new MouseEvent("click", {bubbles: true})); at + " " + i.checked`); got != "true true" {
		t.Error("a click on text in a checkbox:", got)
	}
}

func TestListenersOfGoneWindows(t *testing.T) {
	for _, how := range []string{"removed", "navigated"} {
		s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><body><iframe id=f src="/f"></iframe><script>var ready = 0; f.onload = () => ready++</script>`, "https://e.com/f": `<p>f<script>1</script>`, "https://e.com/g": `<p>g<script>1</script>`}}
		z := scripted(t, s, "https://e.com/")
		z.Settle(testText, 400, 300, 100*time.Millisecond)
		turnTill(t, z, `ready == 1`)
		eval(t, z, `var D = f.contentDocument, mine = D.body.appendChild(document.createElement("div")), theirs = document.body.appendChild(D.createElement("div")),
			n = {mine: 0, theirs: 0}, right = true, late = 0;
			for (const [k, x] of [["mine", mine], ["theirs", theirs]]) { x.addEventListener("x", e => { n[k]++; right &&= e.target === x && e === window.event }); x.onclick = () => n[k] += 10 }
			var go = () => { for (const x of [mine, theirs]) { x.dispatchEvent(new Event("x")); x.dispatchEvent(new Event("click")) } return n.mine + " " + n.theirs + " " + right }; 0`)
		if got := eval(t, z, `go()`); got != "11 11 true" {
			t.Errorf("%s, before: %s", how, got)
		}
		if how == "removed" {
			eval(t, z, `f.remove(); setTimeout(() => late = 1, 50); 0`)
		} else {
			eval(t, z, `f.onload = () => setTimeout(() => late = 1, 50); f.src = "/g"; 0`)
		}
		turnTill(t, z, `late == 1`)
		if got := eval(t, z, `go()`); got != "11 22 true" {
			t.Errorf("%s, after: %s", how, got)
		}
		if got := eval(t, z, `theirs.onclick = null; theirs.addEventListener("y", () => n.theirs = 5); theirs.dispatchEvent(new Event("click")); theirs.dispatchEvent(new Event("y")); n.theirs + ""`); got != "5" {
			t.Errorf("%s, listening since: %s", how, got)
		}
	}
}

// What a layout scrolls back, or keeps in place, has scrollend after its
// scroll.
func TestScrollendOfLayouts(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div id=s style="width:100px;height:100px;overflow:auto"><div id=c style="height:300px"></div></div><script>
var L = []; for (const t of ["scroll", "scrollend"]) s.addEventListener(t, () => L.push(t + s.scrollTop))</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, 100*time.Millisecond)
	eval(t, z, `s.scrollTop = 100; 0`)
	turnTill(t, z, `L.length == 2`)
	eval(t, z, `L = []; c.style.height = 0; 0`)
	z.Settle(testText, 400, 300, 200*time.Millisecond)
	if got := eval(t, z, `L.join()`); got != "scroll0,scrollend0" {
		t.Error(got)
	}
}

// A frame in a frame that's gone to another page is as gone, at once.
func TestListenersInLeftFrames(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><body><iframe id=f src="/f"></iframe><script>var n = 0, inner, hit = () => n++, step = "", loads = 0;
		f.onload = () => { if (loads++) { inner.go(); step = "after " + n; return }
			var g = f.contentDocument.createElement("iframe"); g.src = "/g"; g.onload = () => { inner.go(); step = "before " + n }; f.contentDocument.body.append(g) }</script>`,
		"https://e.com/f": `<p>f`, "https://e.com/f2": `<p>f2`,
		"https://e.com/g": `<div id=d></div><script>var t = new EventTarget(); for (const x of [document, d, t]) x.addEventListener("x", top.hit);
			top.inner = {go() { for (const x of [document, d, t]) x.dispatchEvent(new Event("x")) }}</script>`}}
	z := scripted(t, s, "https://e.com/")
	z.Settle(testText, 400, 300, 100*time.Millisecond)
	turnTill(t, z, `step == "before 3"`)
	eval(t, z, `f.src = "/f2"; 0`)
	turnTill(t, z, `String(step).startsWith("after")`)
	if got := eval(t, z, `step`); got != "after 3" {
		t.Error(got)
	}
}
