package web

import "testing"

// Custom elements hear of what setHTML and the like do once it's all done,
// as of what innerHTML does: as recorded from Chrome.
func TestMarkupReactions(t *testing.T) {
	z := scripted(t, onePage(`<body>`), "https://e.com/")
	eval(t, z, `globalThis.log = []; globalThis.T = null;
	customElements.define("x-r", class extends HTMLElement {
		constructor() { super(); if (T) log.push("new" + T.childNodes.length); }
		connectedCallback() { log.push("in" + T.childNodes.length); }
		disconnectedCallback() { log.push("out" + T.childNodes.length); }
	});
	globalThis.go = f => { const h = document.createElement("div"); document.body.append(h); T = h; h.append(document.createElement("x-r")); log.length = 0; f(h); const s = log.join(); h.remove(); return s; };
	globalThis.M = "<x-r></x-r><x-r></x-r>"; globalThis.A = {sanitizer: {elements: ["x-r"]}}; 1`)
	for _, c := range [][2]string{
		{`t.innerHTML = M`, "new2,in2,new2,in2,out2"},
		{`t.setHTML(M, A)`, "new2,in2,new2,in2,out2"},
		{`t.setHTMLUnsafe(M)`, "new2,in2,new2,in2,out2"},
		{`t.appendHTML(M, A)`, "new3,in3,new3,in3"},
		{`t.firstChild.beforeHTMLUnsafe(M)`, "new3,in3,new3,in3"},
		{`t.firstChild.replaceWithHTML(M, A)`, "new2,in2,new2,in2,out2"},
	} {
		if got := eval(t, z, `go(t => { `+c[0]+` })`); got != c[1] {
			t.Errorf("%s: %v, not %s", c[0], got, c[1])
		}
	}
}
