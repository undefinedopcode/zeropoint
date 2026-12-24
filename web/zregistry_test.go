package web

import "testing"

// checkJS runs each of tests' scripts in one page, and checks what it
// gives.
func checkJS(t *testing.T, page string, tests [][2]string) {
	t.Helper()
	z := scripted(t, onePage(page), "https://e.com/")
	for _, c := range tests {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %v\nwant %v", c[0], got, c[1])
		}
	}
}

// A template's contents are in a fragment of their own, which copies and
// markup have, and which nothing finds in the page.
func TestTemplateContents(t *testing.T) {
	checkJS(t, `<!DOCTYPE html><body><div id=d><template id=t><p class=q>x</p><template><i>y</i></template></template></div>`, [][2]string{
		{`[document.querySelectorAll(".q").length, t.childNodes.length, t.content.childNodes.length].join()`, "0,0,2"},
		{`d.innerHTML`, `<template id="t"><p class="q">x</p><template><i>y</i></template></template>`},
		{`d.getHTML() === d.innerHTML && t.outerHTML === d.innerHTML`, "true"},
		{`t.cloneNode(true).content.lastChild.content.firstChild.outerHTML`, "<i>y</i>"},
		{`t.cloneNode(false).content.childNodes.length`, "0"},
		{`document.importNode(d, true).firstChild.content.childNodes.length`, "2"},
		{`[t.content.ownerDocument === document, t.content.ownerDocument.defaultView, t.content.lastChild.content.ownerDocument === t.content.ownerDocument].join()`, "false,,true"},
		{`document.body.append(t.content.cloneNode(true)); document.body.querySelector(".q").ownerDocument === document`, "true"},
		{`try { t.content.append(t); "no" } catch (e) { e.name }`, "HierarchyRequestError"},
	})
}

// Each registry has its own definitions; shadow trees and elements have
// the one they're made with.
func TestScopedRegistries(t *testing.T) {
	checkJS(t, `<!DOCTYPE html><body><div id=h></div><section id=n customelementregistry><x-a></x-a></section>`, [][2]string{
		{`class G extends HTMLElement {}; class A extends HTMLElement {}; class Z extends HTMLElement {};
			customElements.define("x-a", G); var r = new CustomElementRegistry; r.define("x-a", A);
			[r instanceof CustomElementRegistry, r === customElements, r.get("x-a") === A, customElements.getName(G)].join()`, "true,false,true,x-a"},
		{`var s = h.attachShadow({mode: "open", customElementRegistry: r}); s.innerHTML = "<x-a></x-a><x-z></x-z>";
			[s.firstChild instanceof A, s.customElementRegistry === r, s.lastChild.matches(":defined")].join()`, "true,true,false"},
		{`r.define("x-z", Z); [s.lastChild instanceof Z, customElements.get("x-z")].join()`, "true,"},
		{`document.createElement("x-a", {customElementRegistry: r}) instanceof A && document.createElement("x-a") instanceof G`, "true"},
		{`[n.customElementRegistry, n.firstChild.customElementRegistry, n.firstChild instanceof G].join()`, ",,false"},
		{`r.initialize(n); [n.firstChild.customElementRegistry === r, n.firstChild instanceof A].join()`, "true,true"},
		{`try { r.define("x-q", class extends HTMLDivElement {}, {extends: "div"}); "no" } catch (e) { e.name }`, "NotSupportedError"},
		{`try { customElements.initialize(document); "no" } catch (e) { e.name }`, "NotSupportedError"},
		{`document.implementation.createHTMLDocument().customElementRegistry === null`, "true"},
		{`var i = document.importNode(document.createElement("template"), {selfOnly: true}); i.localName`, "template"},
	})
}

// What an operation does to custom elements is told them when it's done,
// in order, each element's together.
func TestCustomElementReactions(t *testing.T) {
	checkJS(t, `<!DOCTYPE html><body><form id=f></form>`, [][2]string{
		{`var log = []; class R extends HTMLElement {
			static observedAttributes = ["a"]; static formAssociated = true;
			constructor() { super(); log.push("new" + document.querySelectorAll("x-r").length) }
			connectedCallback() { log.push("in") } disconnectedCallback() { log.push("out") }
			attributeChangedCallback(n, o, v) { log.push(n + "=" + v) }
			formAssociatedCallback(o) { log.push("form " + (o && o.id)) } }
			customElements.define("x-r", R); f.innerHTML = "<x-r a=1></x-r><x-r></x-r>"; log.join()`,
			"new2,a=1,in,form f,new2,in,form f"},
		{`log = []; var k = f.firstChild; k.remove(); log.join()`, "out,form null"},
		{`log = []; var e = document.createElement("div"); e.innerHTML = "<x-r></x-r>"; log.join() + e.firstChild.matches(":enabled")`, "new1true"},
		{`log = []; k.setAttribute("a", 2); k.removeAttribute("a"); log.join()`, "a=2,a=null"},
	})
}

// Of elements with the same id, the first in the page is found, whenever
// it was put there.
func TestDuplicateIDs(t *testing.T) {
	checkJS(t, `<!DOCTYPE html><body><b id=x></b><i></i>`, [][2]string{
		{`document.querySelector("i").id = "x"; document.getElementById("x").localName`, "b"},
		{`var u = document.createElement("u"); u.id = "x"; document.body.prepend(u); document.getElementById("x").localName`, "u"},
		{`u.remove(); document.getElementById("x").localName`, "b"},
	})
}

// A frame's functions are of its realm.
func TestFrameFunctionRealm(t *testing.T) {
	checkJS(t, `<!DOCTYPE html><body><iframe id=f></iframe>`, [][2]string{
		{`var w = f.contentWindow; [w.customElements.define instanceof w.Function, w.customElements.define instanceof Function].join()`, "true,false"},
		{`try { w.customElements.define() } catch (e) { "" + (e instanceof w.TypeError) }`, "true"},
	})
}
