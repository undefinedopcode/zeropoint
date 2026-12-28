package web

import "testing"

// Selecting a field's text focuses it, as in Chrome (not a disabled
// one's), but setting its selection doesn't.
func TestSelectFocuses(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><input id=t value=abc><textarea id=u>abc</textarea><input id=v value=abc><input id=d value=abc disabled><script>L=[];
for (const x of [t,u,v,d]) x.onfocus = () => L.push('focus ' + x.id); const a = () => L.push(document.activeElement.id || document.activeElement.tagName);
t.select(); a(); u.select(); a(); v.setSelectionRange(0, 2); a(); v.selectionStart = 1; a(); d.select(); a();</script>`), "https://e.com/")
	if got := eval(t, z, "L.join()"); got != "focus t,t,focus u,u,u,u,u" {
		t.Error(got)
	}
}

// A highlight has all its ranges,
// and can be registered in another window.
func TestHighlightLayers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p id=p>some text here</p><iframe srcdoc="<p id=q>inner</p>"></iframe><script>
const R = (n, a, b) => { const r = new Range; r.setStart(n, a); r.setEnd(n, b); return r };
CSS.highlights.set('a', new Highlight(R(p.firstChild, 1, 6), R(p.firstChild, 4, 9)));
onload = () => { const w = frames[0], h = new Highlight; h.add(R(w.document.getElementById('q').firstChild, 0, 3)); w.CSS.highlights.set('b', h); h.priority = 2; ok = 1 }</script>`), "https://e.com/")
	if got := waitEval(t, z, "window.ok"); got != "1" {
		t.Fatal("not loaded: ", got)
	}
	z.relayout()
	z.customHighlights()
	if hs := z.page.Highlighted; len(hs) == 0 || hs[0].Name != "a" || len(hs[0].Ranges) != 2 {
		t.Errorf("the page's: %+v", hs)
	}
	var f *Zero
	for _, x := range z.frames {
		f = x.child
	}
	if l := f.js.hl.list; len(l) != 1 || l[0].name != "b" || l[0].priority != 2 || len(l[0].ranges) != 1 {
		t.Errorf("the frame's: %+v", l)
	}
}
