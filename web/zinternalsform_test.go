package web

import "testing"

// A custom control's form is found as any control's: by its form attribute
// in the tree it's in, which may be a shadow tree, else around it.
func TestInternalsForm(t *testing.T) {
	z := scripted(t, onePage(`<body><form id=m></form><div id=h></div>`), "https://e.com/")
	eval(t, z, `customElements.define("f-c", class extends HTMLElement { static formAssociated = true });
		globalThis.r = h.attachShadow({mode: "open"}); r.innerHTML = '<span id=x></span><form id=x></form><f-c form=x></f-c><f-c form=m></f-c><form id=y><f-c></f-c></form>';
		globalThis.I = [...r.querySelectorAll("f-c")].map(c => c.attachInternals()); globalThis.ids = () => I.map(i => i.form ? i.form.id : "-").join(); 1`)
	for _, c := range [][2]string{
		{`ids()`, "-,-,y"}, // (the first x is no form)
		{`r.moveBefore(r.firstChild, null); ids()`, "x,-,y"},
		{`document.body.moveBefore(r.querySelectorAll("f-c")[1], null); ids()`, "x,m,y"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %v, not %s", c[0], got, c[1])
		}
	}
}
