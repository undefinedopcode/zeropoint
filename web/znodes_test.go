package web

import "testing"

// Attributes are nodes as Chrome has them, and the small things of nodes:
// recorded from Chrome 159.
func TestAttrNodes(t *testing.T) {
	z := scripted(t, onePage(`<base href="https://b.example/x/"><div id=d foo=1 bar=2></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var a = d.getAttributeNode("foo"), b = d.getAttributeNode("bar"); [a.nodeType, a.nodeName, a.nodeValue, a.parentNode, a.childNodes.length, a.isConnected, a.ownerDocument === document, a.baseURI].join()`,
			"2,foo,1,,0,false,true,https://b.example/x/"},
		{`var c = a.cloneNode(); [c.value, c.ownerElement, c.isEqualNode(a), c.isEqualNode(b), c === a, a.getRootNode() === a, a.contains(a), d.contains(a)].join()`,
			"1,,true,false,false,true,true,false"},
		{`[d.compareDocumentPosition(a), a.compareDocumentPosition(d), a.compareDocumentPosition(b), b.compareDocumentPosition(a), c.compareDocumentPosition(a) & 1].join()`,
			"20,10,36,34,1"},
		{`try { d.appendChild(c) } catch (e) { e.name + ": " + e.message }`,
			"HierarchyRequestError: Failed to execute 'appendChild' on 'Node': Nodes of type 'foo' may not be inserted inside nodes of type 'DIV'."},
		{`try { a.removeChild(c) } catch (e) { e.name + ": " + e.message }`,
			"NotFoundError: Failed to execute 'removeChild' on 'Node': This node type does not support this method."},
		{`c.nodeValue = null; c.value + "|" + (c.value = null, c.value)`, "|null"},
		{`var x = new Document(); x.adoptNode(a); [a.ownerDocument === x, d.hasAttribute("foo"), a.value, a.ownerElement].join()`, "true,false,1,"},
		{`var i = x.importNode(b); [i.ownerDocument === x, i.value, i.ownerElement, d.getAttribute("bar")].join()`, "true,2,,2"},
		{`[new Text().data, new Comment(undefined).data, new Text(null).data, document.doctype === null].join()`, ",,null,true"},
		{`var t = new Text("q"); t.data = null; var u = new Text("q"); u.nodeValue = undefined; t.data + "|" + u.data`, "|"},
		{`["a", "\u00d7a", "a?", ":a", "a\u0300", "\u2070"].map(function (q) { try { return document.createProcessingInstruction(q, "x").target.length } catch (e) { return e.message.slice(63) } }).join()`,
			"1,The target provided ('\u00d7a') is not a valid name.,The target provided ('a?') is not a valid name.,2,2,The target provided ('\u2070') is not a valid name."},
		{`document.implementation.createHTMLDocument("a\r\rb").title + "|" + document.implementation.createHTMLDocument("").querySelector("title").childNodes.length`, "a b|1"},
		{`var e = document.createEvent("devicemotionevent"); [e.constructor.name, e.type, e.interval, e.acceleration].join()`, "DeviceMotionEvent,,0,"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

// normalize's changes are records of their own, one for each.
func TestNormalizeRecords(t *testing.T) {
	z := scripted(t, onePage(`<div id=d></div>`), "https://e.com/")
	if got := eval(t, z, `d.append("a", "b", "", "c"); var m = new MutationObserver(function () {});
		m.observe(d, {childList: true, characterData: true, characterDataOldValue: true, subtree: true}); d.normalize();
		m.takeRecords().map(function (r) { return r.type + ":" + (r.oldValue || r.removedNodes[0].data) }).join()`); got != "characterData:a,childList:b,childList:,characterData:ab,childList:c" {
		t.Error(got)
	}
}

// A script put in with an iframe after it runs before that has its window;
// what's in a removed iframe's document hears nothing.
func TestInsertedInTurn(t *testing.T) {
	z := scripted(t, onePage(`<iframe id=f></iframe>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var fr = document.createElement("iframe"), s = document.createElement("script"), w; s.textContent = "w = String(!!fr.contentWindow)"; document.body.append(s, fr); w + !!fr.contentWindow`, "falsetrue"},
		{`var n = 0, el = document.createElement("b"); f.contentDocument.body.append(el); el.onclick = function () { n++ }; el.click(); f.remove(); el.click(); n`, "1"},
		{`var box = document.createElement("input"), seen = []; box.type = "checkbox"; box.innerHTML = "<button type=button></button><i></i>"; document.body.append(box);
			box.onclick = function () { seen.push(box.checked) }; box.firstChild.click(); box.lastChild.click(); seen + "," + box.checked`, "false,true,true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

// A shadow tree made before its host is put in brings its sheets with it.
func TestShadowSheetsComeAlong(t *testing.T) {
	z := scripted(t, onePage(`<p>x`), "https://e.com/")
	eval(t, z, `getComputedStyle(document.body).color`)
	if got := eval(t, z, `var c = document.createElement("div"); c.innerHTML = "<div></div><b class=c>x</b>";
		var r = c.firstChild.attachShadow({mode: "open"}); r.innerHTML = "<style>.c { color: rgb(0, 128, 0) }</style>";
		document.body.append(c); r.append(c.lastChild); getComputedStyle(r.lastChild).color`); got != "rgb(0, 128, 0)" {
		t.Error(got)
	}
}
