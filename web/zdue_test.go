package web

import "testing"

// What a document needs is done once, by the next layout, and a layout
// a script asks for does it too.
func TestDue(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p { width: 100px }</style><p id=p>x</p><script></script>`), "https://e.com/")
	z.relayout()
	page := z.page
	z.relayout()
	if z.page != page {
		t.Error("laid out again for nothing")
	}
	z.need(dueLayout)
	z.relayout()
	if z.page == page || z.cur.needs.has(dueLayout) {
		t.Error("not laid out when it was due, or still due")
	}
	if got := eval(t, z, `var s = document.createElement("style"); s.textContent = "p { width: 50px }"; document.head.append(s);
document.styleSheets[1].cssRules.length + " " + p.offsetWidth`); got != "1 50" {
		t.Errorf("a new sheet: %s", got)
	}
	if z.cur.needs.has(dueTree | dueSheets | dueLayout) {
		t.Error("still due after a script's layout")
	}
	if got := eval(t, z, `s.disabled = true; p.offsetWidth + ""`); got != "100" {
		t.Errorf("the sheet off: %s", got)
	}
}
