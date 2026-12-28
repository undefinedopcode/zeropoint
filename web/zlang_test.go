package web

import "testing"

// Text whose capitals go by the language it's in is laid out again when a
// script changes that.
func TestLangChanged(t *testing.T) {
	h := scripted(t, onePage(`<!doctype html><html lang=en><div id=a style="display:inline-block;font:20px monospace;text-transform:uppercase">stra&#xdf;e i</div>`), "https://e.com/")
	if got := eval(t, h, `a.innerText`); got != "STRASSE I" {
		t.Errorf("%q", got)
	}
	if got := eval(t, h, `document.documentElement.lang = "tr"; a.innerText`); got != "STRASSE İ" {
		t.Errorf("in Turkish: %q", got)
	}
	if got := eval(t, h, `document.documentElement.setAttributeNS("http://www.w3.org/XML/1998/namespace", "xml:lang", "el"); a.textContent = "άα"; a.innerText`); got != "ΑΑ" {
		t.Errorf("in Greek: %q", got)
	}
}
