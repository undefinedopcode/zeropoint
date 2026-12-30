package web

import "testing"

// Bindings are called on what they're for, as Chrome 159 has them.
func TestReceivers(t *testing.T) {
	z := scripted(t, onePage(`<div id=d style="height:50px;overflow:auto"><p style="height:900px">x</div><p style="height:4000px">`), "https://e.com/")
	eval(t, z, `var E = f => { try { return String(f()) } catch (e) { return String(e) } },
		G = (o, k) => Object.getOwnPropertyDescriptor(o, k), out = []; 0`)
	for _, c := range [][2]string{
		// The window's functions and attributes: a window, or nothing.
		{`E(() => setTimeout.call({}, 1))`, "TypeError: Illegal invocation"},
		{`E(() => typeof setTimeout.call(null, () => 0, 1))`, "number"},
		{`E(() => G(window, "innerWidth").get.call({}))`, "TypeError: Illegal invocation"},
		{`E(() => G(window, "innerWidth").get.call(undefined) > 0)`, "true"},
		{`E(() => G(window, "onmouseenter").get.call({}))`, "undefined"},
		{`E(() => addEventListener.call({}, "x", null))`, "TypeError: Illegal invocation"},
		{`E(() => { addEventListener.call(undefined, "x", () => 0); window.addEventListener("x", () => 0) })`, "undefined"},
		// The rest's: an object of the interface's.
		{`E(() => History.prototype.back.call({}))`, "TypeError: Illegal invocation"},
		{`E(() => document.createElement.call(null, "a"))`, "TypeError: Illegal invocation"},
		{`E(() => location.assign())`, "TypeError: Failed to execute 'assign' on 'Location': 1 argument required, but only 0 present."},
		// Prototypes that don't change.
		{`E(() => Object.setPrototypeOf(window, {}))`, "TypeError: Immutable prototype object '#<Window>' cannot have their prototype set"},
		{`E(() => Object.setPrototypeOf(window, Window.prototype) === window)`, "true"},
		{`[Window.prototype, Object.getPrototypeOf(Window.prototype), EventTarget.prototype, location, Object.prototype].map(o => Reflect.setPrototypeOf(o, {})).join()`, "false,false,false,false,false"},
		// Constructors are for new.
		{`E(() => Image())`, "TypeError: Failed to construct 'Image': Please use the 'new' operator, this DOM object constructor cannot be called as a function."},
		{`E(() => DOMRect.call({}))`, "TypeError: Failed to construct 'DOMRect': Please use the 'new' operator, this DOM object constructor cannot be called as a function."},
		{`E(() => Node())`, "TypeError: Illegal constructor"},
		{`E(() => { class A extends EventTarget {} return new A() instanceof EventTarget })`, "true"},
		// Names, and what's enumerable.
		{`Element.prototype.webkitMatchesSelector.name + G(window, "self").set.name + G(window, "top").get.name`, "webkitMatchesSelectorset selfget top"},
		{`[G(Event.prototype, "type").enumerable, G(DOMRectList.prototype, Symbol.iterator).enumerable, G(DOMException, "prototype").writable].join()`, "true,false,false"},
		// Every document's own location.
		{`[document, new Document(), document.implementation.createHTMLDocument("")].map(d => G(d, "location").configurable + ":" + (d.location === location)).join()`, "false:true,false:false,false:false"},
		{`"location" in Document.prototype`, "false"},
		{`["listing", "xmp"].map(n => document.createElement(n)).join()`, "[object HTMLPreElement],[object HTMLPreElement]"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
	eval(t, z, `fetch.call({}, "/").catch(e => out.push("fetch " + e));
		scrollTo(0, 60).then(v => out.push("window " + v.interrupted + scrollY));
		d.scrollTo(0, 70).then(v => out.push("element " + v.interrupted + d.scrollTop));
		document.createElement("p").scrollIntoView().then(v => out.push("detached " + v.interrupted));
		scrollBy({ behavior: "x" }).catch(e => out.push(e.name)); 0`)
	till(t, z, `out.length === 5`)
	if got, want := eval(t, z, `out.sort().join(" | ")`), "TypeError | detached false | element false70 | fetch TypeError: Failed to execute 'fetch' on 'Window': Illegal invocation | window false60"; got != want {
		t.Errorf("promises: %s\nnot %s", got, want)
	}
}
