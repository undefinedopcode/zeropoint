package web

import "testing"

// The DOM's node methods as the standard has them: what classList
// throws and writes, inserting a node before itself (it once hung),
// normalize, before/after/replaceWith among their own arguments, a
// fragment's getElementById, moveBefore, replaceChildren on a document,
// an order for nodes in different trees, queries with pseudo-elements and
// namespaces, CDATA sections and new Document().
func TestDOMConformance(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><div id=p><i id=a></i><b id=b></b></div>`}}
	z := scripted(t, s, "https://i.test/")
	got := eval(t, z, `var out = [];
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
var d = document.createElement("div");
out.push(threw(function () { d.classList.add(""); }), threw(function () { d.classList.add("a b"); }), d.hasAttribute("class"));
d.classList.remove("x"); out.push(d.hasAttribute("class"));
d.className = " x  x y "; d.classList.add("z"); out.push(d.className, d.classList.toggle("x", true), d.classList.replace("y", "x"), d.className);
var p = document.getElementById("p"), a = document.getElementById("a"), b = document.getElementById("b");
p.insertBefore(a, a); out.push(p.firstChild === a);
var n = document.createElement("div"); n.append("a", "", "b"); n.appendChild(document.createTextNode("")); n.normalize();
out.push(n.childNodes.length, n.textContent);
a.before(a, b); out.push(p.firstChild === a, a.nextSibling === b);
b.after(a); out.push(p.lastChild === a);
a.replaceWith(a); out.push(a.parentNode === p);
var f = document.createDocumentFragment(); f.append(document.createElement("q")); f.firstChild.id = "q"; out.push(f.getElementById("q") === f.firstChild, f.getElementById("none"));
p.moveBefore(a, b); out.push(p.firstChild === a, threw(function () { p.moveBefore(document.createElement("s"), null); }));
var x = document.createElement("x"), y = document.createElement("y");
out.push((x.compareDocumentPosition(y) & 6) + (y.compareDocumentPosition(x) & 6));
out.push(document.querySelector("#a::before"), threw(function () { document.querySelector("::example"); }),
  threw(function () { document.querySelector(":not(ns|div)"); }), threw(function () { document.querySelector("div"); }));
out.push(threw(function () { document.createCDATASection("x"); }));
var xd = new Document();
var cd = xd.createCDATASection("c]"); out.push(cd.nodeType, cd.nodeName, cd instanceof CDATASection);
out.push(threw(function () { document.querySelector(); }));
JSON.stringify(out)`)
	want := `["SyntaxError","InvalidCharacterError",false,false,"x y z",true,true,"x z",true,1,"ab",true,true,true,true,true,null,true,"HierarchyRequestError",6,null,"SyntaxError","SyntaxError","none","NotSupportedError",4,"#cdata-section",true,"TypeError"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
