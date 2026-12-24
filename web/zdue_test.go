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

// Whatever a page needs, due says so, the next layout does it, and then
// nothing's due.
func TestDueAll(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p { width: 100px } .on { color: red }</style><p id=p>x</p><script></script>`), "https://e.com/")
	z.relayout()
	d := z.cur
	v := func() laidFor {
		v := z.viewed
		v.img = z.imgGen
		return v
	}
	if n := z.due(d, v()); n != 0 {
		t.Fatalf("laid out, and still due: %b", n)
	}
	for _, c := range []struct {
		name string
		do   func()
		want due
	}{
		{"a class", func() { d.dom.ByID("p").SetAttr("class", "on") }, dueStyle},
		{"the tree", func() { eval(t, z, `p.append(document.createElement("b")); ""`) }, dueTree},
		{"a sheet", func() {
			eval(t, z, `document.head.append(Object.assign(document.createElement("style"), {textContent: "b{}"})); ""`)
		}, dueSheets},
		{"a sheet that came late", func() { d.needs.add(dueLate) }, dueLate},
		{"a font", func() { d.needs.add(dueFonts) }, dueFonts},
		{"the theme", func() { z.need(dueLayout) }, dueLayout},
		{"an image", func() { z.imgGen++ }, dueImages},
		{"an animation", func() { eval(t, z, `p.animate([{opacity: 0}, {opacity: 1}], 1e6).pause(); ""`) }, dueMotion},
	} {
		c.do()
		if n := z.due(d, v()); n&c.want == 0 {
			t.Errorf("%s: due %b, without %b", c.name, n, c.want)
		}
		z.relayout()
		if n := z.due(d, v()); n != 0 {
			t.Errorf("%s: still due once laid out: %b", c.name, n)
		}
	}
	other := v()
	other.w -= 10
	if n := z.due(d, other); n != dueSize {
		t.Errorf("another width: due %b", n)
	}
	if n := z.due(&zeroDoc{dom: d.dom}, v()); n&dueDoc == 0 {
		t.Errorf("another document: due %b", n)
	}
}
