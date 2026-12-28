package web

import "testing"

// TestScrollingElement has only the element that scrolls the page (<html>,
// or in quirks mode <body>) tell of the view and move it, as in Chrome.
func TestScrollingElement(t *testing.T) {
	const page = `<body style="margin:0"><div style="height:3000px"></div>`
	const src = `(() => { const h = document.documentElement, b = document.body;
		h.scrollTop = 0; b.scrollTop = 0; b.scrollTop = 100; const viaBody = scrollY;
		window.scrollTo(0, 0); h.scrollTop = 200; const viaRoot = scrollY;
		window.scrollTo(0, 300); b.scrollBy(0, 10); const by = scrollY;
		window.scrollTo(0, 50);
		return [viaBody, viaRoot, by, h.scrollTop, b.scrollTop, h.clientHeight, b.clientHeight, h.scrollHeight, b.scrollHeight, innerHeight].join(); })()`
	for _, c := range []struct{ doctype, want string }{
		{"<!doctype html>", "0,200,300,50,0,600,3000,3000,3000,600"},
		{"", "100,0,310,0,50,3000,600,3000,3000,600"},
	} {
		z := scripted(t, onePage(c.doctype+page), "https://e.com/")
		if got := eval(t, z, src); got != c.want {
			t.Errorf("%q: got %s, want %s", c.doctype, got, c.want)
		}
	}
}

// TestNoScrollingElement has none in quirks mode with no <body>, or with
// one that scrolls by itself.
func TestNoScrollingElement(t *testing.T) {
	z := scripted(t, onePage(`<body style="overflow:auto">x`), "https://e.com/")
	if got := eval(t, z, `(() => { const a = document.scrollingElement === document.body;
		document.documentElement.style.overflow = "hidden"; const b = document.scrollingElement;
		document.body.remove(); return [a, b, document.scrollingElement].join("|"); })()`); got != "true||" {
		t.Errorf("got %s", got)
	}
}
