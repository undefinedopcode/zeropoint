//go:build !sobek

package web

import (
	"testing"
	"time"
)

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

// slotchange: a slot is signalled as its assigned nodes change, so one
// removed after that still gets it, and the events come in the order the
// changes were made, after the mutation observers, in the same microtask.
func TestScriptSlotchange(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `
window.log = [];
var host = document.createElement("div"); document.body.append(host);
var root = host.attachShadow({mode: "open"});
var a = document.createElement("slot"); a.name = "x";
var b = document.createElement("slot"); b.name = "x";
a.addEventListener("slotchange", function (ev) { log.push("a:" + (ev.target === a)) });
b.addEventListener("slotchange", function (ev) { log.push("b:" + (ev.target === b)) });
new MutationObserver(function () { log.push("mo") }).observe(host, {childList: true});
root.append(a);
var s = document.createElement("span"); s.slot = "x"; host.append(s);
a.remove(); root.append(b);
var s2 = document.createElement("span"); s2.slot = "x"; host.append(s2);
b.remove();
Promise.resolve().then(function () { log.push("then") });
log.push("sync");
`)
	z.Settle(testText, 800, 600, time.Second)
	if got, want := eval(t, z, `log.join()`), "sync,mo,a:true,b:true,then"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Following a #fragment link scrolls to where its target is now: a
// script that just added the target lays the page out first.
func TestScriptFragmentAfterInsert(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=c></div><script>
window.r = [];
setTimeout(function () {
  document.getElementById("c").innerHTML = '<div style="height: ' + innerHeight * 2 + 'px"><a href="#f1">go</a></div><div id=f1>hi</div>';
  document.querySelector("a").click();
  r.push(location.hash, pageYOffset > 0);
}, 0);
</script>`), "https://e.com/")
	time.Sleep(100 * time.Millisecond)
	z.Settle(testText, 800, 600, time.Second)
	if got, want := eval(t, z, `r.join()`), "#f1,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Each document has its own implementation: a doctype it makes is that
// document's, and the methods are DOMImplementation.prototype's.
func TestScriptDocumentImplementation(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `(function () {
var d = document.implementation.createHTMLDocument("t");
var dt = d.implementation.createDocumentType("html", "", "");
return [dt.ownerDocument === d, d.implementation !== document.implementation,
  document.implementation === document.implementation,
  document.implementation instanceof DOMImplementation,
  Object.getOwnPropertyNames(document.implementation).length].join();
})()`)
	if want := "true,true,true,true,0"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A document's method called from another window's prototype on this
// document makes what it returns in the document's realm (the relevant
// realm of this): its own method runs. A realm is told through a proxy
// on the prototype chain (a document's named properties).
func TestScriptMethodRealmOfThis(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><iframe src="/f"></iframe>`,
		"https://a.com/f": `<!doctype html><body test>`,
	})
	z.Settle(testText, 800, 600, time.Second)
	got := eval(t, z, `(function () {
var w = frames[0], d = w.document;
function inFrame(o) { return o instanceof w.Object && !(o instanceof Object) }
return [inFrame(Document.prototype.querySelectorAll.call(d, "x")),
  inFrame(Document.prototype.createEvent.call(d, "Event")),
  inFrame(Document.prototype.createAttribute.call(d, "x")),
  inFrame(d.querySelectorAll("x"))].join();
})()`)
	if want := "true,true,true,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
