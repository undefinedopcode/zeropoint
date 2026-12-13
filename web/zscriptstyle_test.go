//go:build !sobek

package web

import "testing"

// Setting a style property converts the value as Web IDL does: a symbol,
// or an object that won't convert, throws a TypeError the page can
// catch; undefined is "undefined"; null is "". A value the property
// doesn't take is ignored. A rule's style takes setProperty too.
func TestScriptStyleSetValues(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>.d { background-color: red }</style><div id=d class=d></div>`), "https://e.com/")
	got := eval(t, z, `(function () {
var s = document.getElementById("d").style, r = [];
try { s.opacity = Symbol("1"); r.push("no throw") } catch (e) { r.push(e.name) }
try { s.opacity = { toString: () => [0] }; r.push("no throw") } catch (e) { r.push(e.name) }
s.backgroundColor = "green"; s.backgroundColor = undefined; r.push(s.backgroundColor);
s.setProperty("background-color", "nonsense"); r.push(s.backgroundColor);
s.backgroundColor = null; r.push("[" + s.backgroundColor + "]");
s.setProperty("--custom", undefined); r.push(s.getPropertyValue("--custom"));
s.opacity = BigInt(1); r.push(s.opacity);
var rs = document.styleSheets[0].cssRules[0].style;
rs.setProperty("background-color", "blue"); r.push(rs.getPropertyValue("background-color"));
return r.join();
})()`)
	if want := "TypeError,TypeError,green,green,[],undefined,1,blue"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A Web IDL sequence is read from any iterable, its @@iterator got once:
// setLineDash takes a generator, URLSearchParams an object whose
// @@iterator is a getter.
func TestScriptSequenceFromIterable(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><canvas id=c></canvas>`), "https://e.com/")
	got := eval(t, z, `(function () {
var ctx = document.getElementById("c").getContext("2d");
ctx.setLineDash((function* () { yield 4; yield 5 })());
var n = 0, o = {};
Object.defineProperty(o, Symbol.iterator, { get() { n++; return function* () { yield ["a", "b"] } } });
var p = new URLSearchParams(o);
return ctx.getLineDash().join() + ";" + p.get("a") + ";" + n;
})()`)
	if want := "4,5;b;1"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
