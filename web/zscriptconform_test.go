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
  inFrame(d.querySelectorAll("x")),
  inFrame(Document.prototype.createRange.call(d)),
  Document.prototype.createRange.call(d).startContainer === d,
  inFrame(Range.prototype.cloneRange.call(d.createRange())),
  inFrame(Document.prototype.createTreeWalker.call(d, d.body)),
  inFrame(Document.prototype.createNodeIterator.call(d, d.body)),
  inFrame(Document.prototype.createAttributeNS.call(d, null, "x")),
  d.getElementsByTagNameNS("http://www.w3.org/1999/xhtml", "body").length,
  NamedNodeMap.prototype.item.call(d.body.attributes, 0) === d.body.attributes.item(0),
  inFrame(CanvasRenderingContext2D.prototype.createImageData.call(d.createElement("canvas").getContext("2d"), 1, 1))].join();
})()`)
	if want := "true,true,true,true,true,true,true,true,true,true,1,true,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Collections are live and kept: childNodes, children, getElementsBy*,
// document.forms and form.elements follow the tree, and are one object
// each; an HTMLCollection's ids and names are its named properties.
func TestScriptLiveCollections(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p class=a id=p1>x</p>
<script>window.early = document.getElementsByTagName("p");</script>
<p class=a>y</p><form id=f><input name=q><input name=r></form>`), "https://e.com/")
	got := eval(t, z, `(function () {
var b = document.body, out = [];
out.push(early.length);
var cn = b.childNodes, ch = b.children, ps = document.getElementsByTagName("p"), cs = document.getElementsByClassName("a");
out.push(cn === b.childNodes, ch === b.children, ps === document.getElementsByTagName("p"), cs === document.getElementsByClassName("a"));
var n = cn.length, k = ch.length;
b.append(document.createElement("p"));
out.push(cn.length - n, ch.length - k, ps.length, cs.length);
ps[2].className = "a";
out.push(cs.length);
var i = 0;
while (cs.length && i++ < 10) cs[0].remove();
out.push(i, ps.length);
var f = document.forms.f;
out.push(document.forms === document.forms, f === document.forms[0], f.elements.q.name);
f.append(Object.assign(document.createElement("input"), {name: "s"}));
out.push(f.elements.length, f.elements.s.name, "s" in f.elements, Object.getOwnPropertyNames(f.elements).join(" "));
out.push(f.elements.length === f.elements.length, typeof f.elements.item, document.getElementsByName("q").length);
var at = f.attributes;
f.setAttribute("data-x", "1");
out.push(at === f.attributes, at.length, at["data-x"].value, at[1].name, Object.getOwnPropertyNames(at).join(" "));
return out.join();
})()`)
	want := "2,true,true,true,true,1,1,3,2,3,3,0,true,true,q,3,s,true,0 1 2 q r s,true,function,1,true,2,1,data-x,0 1 id data-x"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A parser-blocking script sees the document as parsed so far: it's the
// last script, nothing after it is there (document.body is null in the
// head), and what it appends goes before what the parser makes next.
func TestScriptSeesDocumentSoFar(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><head><script>
window.log = [document.body === null, document.getElementsByTagName("script").length];
</script></head><body><p id=a>a</p><script>
var s = document.getElementsByTagName("script");
log.push(s[s.length - 1] === document.currentScript, !!document.getElementById("a"), document.getElementById("b") === null,
  document.body.lastChild === document.currentScript);
document.body.appendChild(document.createElement("hr"));
document.write("<i>w</i>"); document.write("<u>v</u>");
</script><p id=b>b</p><script>log.push(document.querySelectorAll("p").length)</script><p>c</p>`), "https://e.com/")
	got := eval(t, z, `log.join() + ";" + Array.from(document.body.children, function (x) { return x.localName }).join(" ")`)
	if want := "true,1,true,true,true,true,2;p script hr i u p script p"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A select's options: added and taken away through the collection, which
// follows them.
func TestScriptSelectOptions(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><select id=s><option>a<option>b</select>`), "https://e.com/")
	got := eval(t, z, `(function () {
var s = document.getElementById("s"), o = s.options, out = [];
o.add(new Option("c", "c"));
s.add(new Option("z", "z"), 0);
out.push(o.length, o[0].value, o[3].value);
o.remove(0);
s.remove(0);
out.push(o.length, Array.from(o, function (x) { return x.value }).join(""));
o.length = 1;
out.push(o.length, s.length, o === s.options);
o.length = 0;
out.push(s.options.length, document.getElementById("s") === s);
return out.join();
})()`)
	if want := "4,z,c,2,bc,1,1,true,0,true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Elements and attributes keep their namespaces, prefixes and the case
// of their names; XML documents don't lowercase or uppercase them.
func TestScriptNamespaces(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `(function () {
var out = [], x = document.createElementNS("http://e.com/ns", "p:Foo");
out.push(x.namespaceURI, x.prefix, x.localName, x.tagName, x instanceof HTMLElement);
var d = document.createElementNS("http://www.w3.org/1999/xhtml", "DIV");
out.push(d.tagName, d.localName, d instanceof HTMLUnknownElement);
var n = document.createElementNS(null, "q");
out.push(n.namespaceURI, n.tagName);
try { document.createElementNS(null, "a:b") } catch (e) { out.push(e.name) }
try { document.createElementNS("http://e.com/", "xmlns") } catch (e) { out.push(e.name) }
document.body.append(x, d, n);
out.push(document.getElementsByTagName("DIV").length, document.getElementsByTagName("p:Foo").length,
  document.getElementsByTagNameNS("http://e.com/ns", "Foo").length, document.getElementsByTagNameNS("", "q").length);
x.setAttributeNS("http://e.com/a", "a:Bar", "1");
x.setAttribute("bar", "2");
x.setAttributeNS("http://e.com/a", "b:Bar", "3");
var a = x.getAttributeNodeNS("http://e.com/a", "Bar");
out.push(x.attributes.length, a.name, a.prefix, a.localName, a.value, x.getAttribute("bar"));
x.removeAttributeNS("http://e.com/a", "Bar");
out.push(a.ownerElement, a.value, x.attributes.length);
x.setAttributeNS("http://www.w3.org/2000/xmlns/", "xmlns:t", "http://e.com/t");
out.push(x.lookupNamespaceURI("p"), x.lookupNamespaceURI("t"), x.lookupPrefix("http://e.com/t"), d.isDefaultNamespace("http://www.w3.org/1999/xhtml"));
var xd = document.implementation.createDocument("http://e.com/r", "r:Root", null);
out.push(String(xd), xd.contentType, xd.URL, xd.documentElement.tagName, xd.createElement("Up").namespaceURI, xd.createElement("Up").tagName);
return out.join();
})()`)
	want := "http://e.com/ns,p,Foo,p:Foo,false,DIV,DIV,true,,q,NamespaceError,NamespaceError,0,1,1,1," +
		"2,a:Bar,a,Bar,3,2,,3,1,http://e.com/ns,http://e.com/t,t,true," +
		"[object XMLDocument],application/xml,about:blank,r:Root,,Up"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An observer a script makes early sees the parser insert what follows,
// each node once, as far as each next script.
func TestScriptParserMutationRecords(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var seen = [];
new MutationObserver(function (rs) { rs.forEach(function (r) { r.addedNodes.forEach(function (n) { if (n.nodeType == 1) seen.push(n.localName + (n.id ? "#" + n.id : "")) }) }) })
  .observe(document, {childList: true, subtree: true});
</script><div id=a><p></p></div><script>seen.push("|")</script><span id=b></span><script>seen.push("|")</script>`), "https://e.com/")
	waitFor(t, z, `document.readyState == "complete"`)
	if got, want := eval(t, z, `seen.join()`), "div#a,p,script,|,span#b,script,|"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A document made by createHTMLDocument and written to a chunk at a
// time, its nodes moved into the page after each write (as streaming
// renderers do): each chunk comes once, going on in the elements still
// open where they now are; its scripts don't run.
func TestScriptStreamedWriteIntoPage(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=root></div><script>
var ran = 0;
var d = document.implementation.createHTMLDocument(), root = document.getElementById("root");
["<p class=a><mark>Building a", " browser</mark>", "<span>. While prod", "uction</span></p>",
 "<p class=b>two</p><script>ran++</" + "script><di", "v id=c>three</div>"].forEach(function (chunk) {
  d.write(chunk);
  while (d.body && d.body.firstChild) root.appendChild(d.body.firstChild);
});
</script>`), "https://e.com/")
	got := eval(t, z, `[root.querySelectorAll("p").length, root.querySelector("p.a").textContent, root.querySelector("p.a").firstChild.localName, document.getElementById("c").textContent, ran].join("|")`)
	if want := "2|Building a browser. While production|mark|three|0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
