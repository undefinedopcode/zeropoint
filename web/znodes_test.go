package web

import (
	"strconv"
	"testing"
)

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

// Event constructors take members as WebIDL does, and as Chrome's do.
func TestEventMembers(t *testing.T) {
	z := scripted(t, onePage(`<p id=p>x`), "https://e.com/")
	for _, c := range [][2]string{
		{`try { new UIEvent("x", {view: 7}) } catch (e) { e.message }`, "Failed to construct 'UIEvent': Failed to read the 'view' property from 'UIEventInit': Failed to convert value to 'Window'."},
		{`try { new DragEvent("x", {relatedTarget: {}}) } catch (e) { e.message }`, "Failed to construct 'DragEvent': Failed to read the 'relatedTarget' property from 'MouseEventInit': Failed to convert value to 'EventTarget'."},
		{`try { new SubmitEvent("x", {submitter: document}) } catch (e) { e.message }`, "Failed to construct 'SubmitEvent': Failed to read the 'submitter' property from 'SubmitEventInit': Failed to convert value to 'HTMLElement'."},
		{`var e = new MouseEvent("x", {view: window, relatedTarget: p, clientX: -1.7, button: -1, detail: NaN, movementX: 2.5}); [e.view === window, e.relatedTarget === p, e.clientX, e.button, e.detail, e.movementX].join()`, "true,true,-2,0,0,2"},
		{`e = new PointerEvent("x", {clientX: -1.5, button: -1, relatedTarget: new EventTarget}); [e.clientX, e.button].join()`, "-1.5,-1"},
		{`new CustomEvent("x", {detail: "a"}).detail`, "a"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

// What moveBefore moves stays as it is: popovers and dialogs open, and a
// radio button in another tree is in another group.
func TestMovedAsItIs(t *testing.T) {
	z := scripted(t, onePage(`<div id=q popover>q</div><dialog id=g>g</dialog><section id=s></section><div id=h></div><input type=radio name=r id=a checked><input type=radio name=r id=b>`), "https://e.com/")
	if got := eval(t, z, `g.showModal(); q.showPopover(); s.moveBefore(q, null); s.moveBefore(g, null); var A = a; h.attachShadow({mode: "open"}).moveBefore(A, null); b.checked = true;
		[q.matches(":popover-open"), g.matches(":modal"), A.checked, b.checked].join()`); got != "true,true,true,true" {
		t.Error(got)
	}
	if got := eval(t, z, `h.append(q); q.matches(":popover-open")`); got != "false" {
		t.Error("put in anew: still open")
	}
}

// dir=auto goes by the first letter of all the text, its first line empty
// or not, and a slot in it by its host.
func TestDirAutoLines(t *testing.T) {
	z := scripted(t, onePage("<p id=p dir=auto>\n  \u05d0</p><p id=q dir=auto>\n 1\n a \u05d0</p><textarea id=ta dir=auto>\n\n\u05d0</textarea><p id=i dir=auto><input value=\u05d0>a</p><div id=h dir=auto>\u05d0</div>"), "https://e.com/")
	if got := eval(t, z, `h.attachShadow({mode: "open"}).innerHTML = "<div dir=auto><slot></slot></div>"; [p, q, ta, i, h.shadowRoot.firstChild].map(e => getComputedStyle(e).direction).join()`); got != "rtl,ltr,rtl,ltr,rtl" {
		t.Error(got)
	}
}

// innerText's white space beside boxes in lines, options, tables and
// floats; outerText's text joins what's beside it. (Chrome's answers.)
func TestInnerTextBoxes(t *testing.T) {
	z := scripted(t, onePage(`<div id=w>`), "https://e.com/")
	for _, c := range [][2]string{
		{"a <img> b", "a  b"}, {"<img> <img> x", "  x"}, {"a <img style='display:block'> b", "a\nb"},
		{"a <b style='display:inline-block'><div> b </div></b> c", "a \nb\n c"},
		{"a <select><option>q<option>r</select> b", "a \nq\nr\n b"},
		{"a <span style='float:left'>f</span> b", "a \nf\nb"},
		{"<table>\n<tr>\n<td> 1 </td>\n<td>2</td>\n</tr>\n<tr>\n<td>3</td>\n</tr>\n</table>\nz", "1\t2\n3\nz"},
		{"<table><tbody><tr><td>b<tfoot><tr><td>f</table>", "b\nf"},
		{"a <object>q</object> b", "a q b"}, {"a<object><div>q</div></object>b", "a\nq\nb"}, {"a <object data='data:text/html,hi'>q</object> b", "a  b"}, {"<textarea>q</textarea>", ""},
	} {
		z.EvalScript(`w.innerHTML = "<div>" + ` + strconv.Quote(c[0]) + ` + "</div>"`)
		if got := eval(t, z, `w.innerText`); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
	if got := eval(t, z, `w.innerHTML = "a<b>x</b>c"; w.children[0].outerText = "b"; w.childNodes.length + w.textContent`); got != "1abc" {
		t.Error(got)
	}
}

// Small things of documents, as Chrome 159 has them.
func TestDocumentOddments(t *testing.T) {
	z := scripted(t, onePage(`<img id=i1 name=n1><img id=s1 name=a><img id=s2 name=a><div id=c><input id=in aria-describedby="p1 p2"><p id=p1><p id=p2></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`Object.getOwnPropertyNames(document).filter(k => /1$|^a$/.test(k)).join()`, "i1,n1,s1,a"},
		{`var a = document.a; [a.length, a === document.a, (s2.name = "b", a === document.a), document.a === s1, (s2.name = "a", document.a === a), a[1] === s2].join()`, "2,true,false,true,true,true"},
		{`var cc = c; cc.remove(); var el = cc.querySelector("input"); el.ariaDescribedByElements.map(x => x.id).join()`, "p1,p2"},
		{`Object.isFrozen(new MessageEvent("x").ports)`, "true"},
		{`try { new External } catch (e) { e.message }`, "Failed to construct 'External': Illegal constructor"},
		{`var v = document.createElement("video"); v.crossOrigin = undefined; v.hasAttribute("crossorigin")`, "false"},
		{`var cv = document.createElement("canvas"); cv.setAttribute("width", "-0"); cv.width`, "0"},
		{`var x = document.implementation.createDocument(null, "foo", null); x.documentElement.append(document.createElementNS("http://www.w3.org/1999/xhtml", "html:title")); x.title = "no"; x.title`, ""},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
