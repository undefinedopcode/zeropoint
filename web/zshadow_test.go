package web

import (
	zp "github.com/undefinedopcode/zeropoint"

	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// deepID is the element with an id, in shadow trees too.
func deepID(z *Zero, id string) *dom.Node {
	var found *dom.Node
	z.cur.dom.Root.WalkShadow(func(x *dom.Node) bool {
		if found == nil && x.Type == dom.ElementNode && x.ID() == id {
			found = x
		}
		return found == nil
	})
	return found
}

// cssOf is a property's computed value on the element with an id.
func cssOf(t *testing.T, z *Zero, id, prop string) string {
	t.Helper()
	n := deepID(z, id)
	if n == nil {
		t.Fatalf("no #%s", id)
	}
	c := style.Of(n)
	if c == nil {
		return "(unstyled)"
	}
	v, _ := style.Value(c.Style, prop)
	return v
}

// boxOf is the element's border box, and whether it has one.
func boxOf(z *Zero, id string) ([4]float32, bool) {
	n := deepID(z, id)
	if n == nil || z.page == nil {
		return [4]float32{}, false
	}
	r, ok := z.page.Rects()[n]
	return r, ok
}

const shadowPage = `<!doctype html>
<style>
p { color: rgb(255, 0, 0) }
span { color: rgb(1, 1, 1) }
x-card::part(title) { color: rgb(0, 0, 200) }
x-card::part(sub) { text-decoration: underline }
x-outer::part(deep) { color: rgb(9, 9, 9) }
x-card { margin-top: 3px }
.dark { color-scheme: dark }
</style>
<div class=dark>
<x-card id=h class=big><template shadowrootmode=open>
<style>
:host { display: block; border: 1px solid black; margin-top: 7px }
:host(.big) { padding-left: 11px }
:host(.small) { padding-left: 99px }
:host-context(.dark) { padding-right: 13px }
p { color: rgb(0, 0, 255); margin: 0 }
::slotted(span) { color: rgb(0, 128, 0); font-style: italic }
slot[name=x]::slotted(*) { font-weight: 700 }
h2 { color: rgb(5, 5, 5) }
</style>
<h2 id=title part="title sub">Title</h2>
<p id=in>inside</p><slot id=defslot></slot><slot name=x></slot><slot name=empty><em id=fallback>fallback</em></slot>
</template><span id=a>light</span><b slot=x id=b>bee</b><i slot=none id=c>hidden</i></x-card>
</div>
<x-outer id=o><template shadowrootmode=open><x-mid exportparts="inner: deep"><template shadowrootmode=open>
<i id=deep part=inner>deep</i></template></x-mid></template></x-outer>
<p id=out>outside</p>
<template id=plain><p>template</p></template>`

// Declarative shadow trees render, scoped: their styles stay in, the
// document's stay out, slots show what's assigned, and :host, ::slotted
// and ::part reach across as they should.
func TestShadowRendering(t *testing.T) {
	z := laidOut(t, shadowPage)
	for _, c := range []struct{ id, prop, want string }{
		{"in", "color", "rgb(0, 0, 255)"},    // the shadow tree's rule, not the document's p
		{"out", "color", "rgb(255, 0, 0)"},   // and the other way
		{"a", "color", "rgb(1, 1, 1)"},       // the document's rule beats ::slotted (outer context)
		{"a", "font-style", "italic"},        // ::slotted, where nothing outer says
		{"b", "font-weight", "700"},          // slot[name=x]::slotted(*)
		{"h", "border-top-width", "1px"},     // :host
		{"h", "margin-top", "3px"},           // the document's rule beats :host
		{"h", "padding-left", "11px"},        // :host(.big), not :host(.small)
		{"h", "padding-right", "13px"},       // :host-context(.dark)
		{"title", "color", "rgb(0, 0, 200)"}, // ::part beats the shadow tree's own rule
		{"title", "text-decoration-line", "underline"},
		{"deep", "color", "rgb(9, 9, 9)"}, // exported through x-mid
	} {
		if got := cssOf(t, z, c.id, c.prop); got != c.want {
			t.Errorf("#%s %s = %q, want %q", c.id, c.prop, got, c.want)
		}
	}
	// What's shown, in flat-tree order: title, inside, the default slot's
	// span, slot x's b, the fallback; not the unassigned i.
	var ys []float32
	for _, id := range []string{"title", "in", "a", "b", "fallback"} {
		r, ok := boxOf(z, id)
		if !ok {
			t.Fatalf("#%s has no box", id)
		}
		ys = append(ys, r[1])
	}
	for i := 1; i < len(ys); i++ {
		if ys[i] < ys[i-1] {
			t.Errorf("out of order: %v", ys)
		}
	}
	if _, ok := boxOf(z, "c"); ok {
		t.Errorf("an unassigned child is shown")
	}
	// The template went into the shadow root; a plain template stays.
	if h := deepID(z, "h"); h.Shadow() == nil || h.FirstElement().ID() != "a" {
		t.Errorf("declarative shadow root not attached")
	}
	if z.cur.dom.ByID("plain") == nil {
		t.Errorf("plain template lost")
	}
	// Ids in shadow trees aren't the document's.
	if z.cur.dom.ByID("in") != nil {
		t.Errorf("getElementById reached into a shadow tree")
	}
	// Text in the shadow tree is in the page's text (find, selection).
	if txt := pageText(z); !strings.Contains(txt, "inside") || strings.Contains(txt, "hidden") {
		t.Errorf("page text: %q", txt)
	}
}

// pageText is the text of the page's boxes, in order.
func pageText(z *Zero) string {
	return z.page.Text(z.page.All())
}

// Shadow trees built by scripts: shown and restyled as they change;
// adoptedStyleSheets apply; slots report what's in them; events are
// retargeted and composed.
func TestShadowScripted(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<div id=h><span id=light>light</span><b id=named slot=n>named</b></div>
<script>
var got = [];
var h = document.getElementById("h");
var r = h.attachShadow({mode: "open"});
r.innerHTML = '<p id=in>inside <button id=btn>go</button></p><slot id=s1></slot><slot id=s2 name=n></slot>';
var sheet = new CSSStyleSheet();
sheet.replaceSync("p { color: rgb(0, 0, 255) } :host { display: block; padding-top: 5px }");
r.adoptedStyleSheets = [sheet];
var docSheet = new CSSStyleSheet();
docSheet.replaceSync("#light { font-weight: 700 }");
document.adoptedStyleSheets = [...document.adoptedStyleSheets, docSheet];
var s1 = r.getElementById("s1"), s2 = r.getElementById("s2");
s1.addEventListener("slotchange", () => got.push("slotchange s1 " + s1.assignedNodes().length));
document.addEventListener("click", ev => got.push("doc sees " + ev.target.id + " path " + ev.composedPath().length));
r.addEventListener("click", ev => got.push("root sees " + ev.target.id));
document.addEventListener("custom", ev => got.push("custom leaked"));
r.getElementById("btn").dispatchEvent(new Event("custom", {bubbles: true}));
r.getElementById("btn").dispatchEvent(new Event("custom2", {bubbles: true, composed: true}));
document.addEventListener("custom2", ev => got.push("never"));
</script>`), "https://e.com/")
	z.layoutIn(testText, 800, 600)
	for _, c := range []struct{ expr, want string }{
		{`s1.assignedNodes().map(n => n.id || "#text").join() + "|" + s2.assignedElements().map(n => n.id).join()`, "light|named"},
		{`document.getElementById("light").assignedSlot === s1`, "true"},
		{`r.getElementById("btn").getRootNode() === r && r.getElementById("btn").getRootNode({composed: true}) === document`, "true"},
		{`r.host === h && r.mode === "open" && h.shadowRoot === r`, "true"},
		{`document.getElementById("in") === null && document.querySelector("p") === null`, "true"},
		{`getComputedStyle(r.getElementById("in")).color`, "rgb(0, 0, 255)"},
		{`getComputedStyle(h).paddingTop`, "5px"},
		{`getComputedStyle(document.getElementById("light")).fontWeight`, "700"},
		{`(() => { try { document.createElement("a").attachShadow({mode: "open"}); return "no" } catch (e) { return e.name } })()`, "NotSupportedError"},
		{`(() => { try { h.attachShadow({mode: "open"}); return "no" } catch (e) { return e.name } })()`, "NotSupportedError"},
		{`got.splice(0).join(";")`, "slotchange s1 1"}, // (listened for just after it was slotted)
	} {
		if got := eval(t, z, c.expr); got != c.want {
			t.Errorf("%s = %q, want %q (console %q)", c.expr, got, c.want, z.Console())
		}
	}
	// A click on the button inside: the document sees the host.
	eval(t, z, `r.getElementById("btn").click()`)
	if got := eval(t, z, `got.join(";")`); got != "root sees btn;doc sees h path 8" {
		t.Errorf("click: %s", got)
	}
	// Changing what's slotted fires slotchange and re-renders.
	eval(t, z, `got = []; var x = document.createElement("i"); x.id = "added"; x.textContent = "added"; h.appendChild(x)`)
	z.js.pump(true)
	if got := eval(t, z, `got.join(";")`); got != "slotchange s1 2" {
		t.Errorf("slotchange: %q", got)
	}
	z.layoutIn(testText, 800, 600)
	if _, ok := boxOf(z, "added"); !ok {
		x := deepID(z, "added")
		t.Errorf("a newly slotted element isn't shown (styled %v)", style.Of(x) != nil)
	}
	// Sheets changed later restyle.
	eval(t, z, `sheet.replaceSync("p { color: rgb(0, 99, 0) }")`)
	if got := eval(t, z, `getComputedStyle(r.getElementById("in")).color`); got != "rgb(0, 99, 0)" {
		t.Errorf("after replaceSync: %s", got)
	}
	if got := eval(t, z, `getComputedStyle(h).paddingTop`); got != "0px" {
		t.Errorf(":host after replaceSync: %s", got)
	}
}

// A field in a shadow tree is a field: the page can type in it, and its
// events reach the document, retargeted to the host.
func TestShadowField(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><x-field id=h></x-field><script>
var got = [];
var r = document.getElementById("h").attachShadow({mode: "open"});
r.innerHTML = '<label>Name <input id=name></label>';
document.addEventListener("input", ev => got.push(ev.target.id + ":" + ev.composed + ":" + ev.composedPath()[0].id));
</script>`), "https://e.com/")
	z.layoutIn(testText, 800, 600)
	n := deepID(z, "name")
	f := z.form.byNode[n]
	if f == nil {
		t.Fatal("the shadow tree's input isn't a field")
	}
	z.ControlEvent(zp.TextChanged{ID: f.id, Text: "Ada"})
	if got := eval(t, z, `r.getElementById("name").value + "|" + got.join()`); got != "Ada|h:true:name" {
		t.Errorf("got %s", got)
	}
}

// TreeWalker and NodeIterator, as Lit's templates use them; templates'
// content is one fragment that keeps what scripts do to it.
func TestTreeWalker(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=root><p id=a>x<!--c1--><b id=b>y</b></p><!--c2--><i id=c></i></div><script>
var root = document.getElementById("root"), out = [];
var w = document.createTreeWalker(root, 129);
while (w.nextNode()) out.push(w.currentNode.nodeType == 8 ? "#" + w.currentNode.data : w.currentNode.id);
var back = []; while (w.previousNode()) back.push(w.currentNode.nodeType == 8 ? "#" + w.currentNode.data : w.currentNode.id);
var w2 = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT, n => n.id == "a" ? NodeFilter.FILTER_SKIP : NodeFilter.FILTER_ACCEPT);
var kids = []; for (var k = w2.firstChild(); k; k = w2.nextSibling()) kids.push(k.id);
var it = document.createNodeIterator(root, NodeFilter.SHOW_TEXT), texts = [], tn;
while ((tn = it.nextNode())) texts.push(tn.data);
var tpl = document.createElement("template");
tpl.innerHTML = "<p>one</p><!--m--><span>two</span>";
tpl.content.firstChild.setAttribute("data-x", "1");
var copy = document.importNode(tpl.content, true);
</script>`), "https://e.com/")
	for _, c := range []struct{ expr, want string }{
		{`out.join()`, "a,#c1,b,#c2,c"},
		{`back.join()`, "#c2,b,#c1,a,root"},
		{`kids.join()`, "b,c"},
		{`texts.join()`, "x,y"},
		{`tpl.content === tpl.content && tpl.childNodes.length`, "0"},
		{`copy.firstChild.getAttribute("data-x") + copy.childNodes.length + tpl.innerHTML`, `13<p data-x="1">one</p><!--m--><span>two</span>`},
	} {
		if got := eval(t, z, c.expr); got != c.want {
			t.Errorf("%s = %q, want %q (console %q)", c.expr, got, c.want, z.Console())
		}
	}
}

// What component libraries (Shoelace's icons, animations) lean on:
// DOMParser, adoptNode, part and relList, element.animate.
func TestComponentAPIs(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><head><link id=l rel="preload stylesheet"></head><body><script>
var got = [];
var doc = new DOMParser().parseFromString('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M0 0h16"/></svg>', "text/html");
var svg = doc.body.querySelector("svg");
svg.part.add("svg");
var mine = document.adoptNode(svg);
document.body.appendChild(mine);
got.push(document.querySelector("svg").getAttribute("part"), doc.body === document.body, doc.title === "");
var x = new DOMParser().parseFromString('<svg xmlns="http://www.w3.org/2000/svg"><g id="g"/></svg>', "image/svg+xml");
got.push(x.documentElement.tagName.toLowerCase(), !!x.getElementById("g"));
var h = document.implementation.createHTMLDocument("t");
got.push(h.title, h.body.childNodes.length);
var l = document.getElementById("l");
got.push(l.relList.contains("stylesheet"), l.relList.length, typeof HTMLSlotElement, typeof HTMLHRElement);
var el = document.createElement("div"); document.body.appendChild(el);
var a = el.animate([{opacity: 0}, {opacity: 0.5}], {duration: 200, fill: "forwards"});
a.finished.then(() => got.push("finished " + a.playState + " " + el.style.opacity + getComputedStyle(el).opacity));
var b = el.animate({opacity: [1, 0]}, 100), bf = b.finished; b.cancel();
bf.catch(e => got.push("cancelled " + e.name));
</script>`), "https://e.com/")
	waitFor(t, z, `got.length == 13`)
	want := "svg,false,true,svg,true,t,0,true,2,function,function,cancelled AbortError,finished finished 0.5"
	if got := eval(t, z, `got.join()`); got != want {
		t.Errorf("got  %s\nwant %s\nconsole %q", got, want, z.Console())
	}
}

// A pointer on slotted text is in the shadow tree: the event's path goes
// through the slot and the shadow tree's button (whose listeners see it)
// to the host, and :hover is on all of them.
func TestShadowPointer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>x-btn:hover { color: rgb(0, 128, 0) }</style><body>
<x-btn id=host><template shadowrootmode=open><style>button { font-size: 40px; padding: 20px } button:hover { background: rgb(1, 2, 3) }</style><button id=inner part=base><slot></slot></button></template>Press</x-btn>
<script>
var got = [], host = document.getElementById("host");
host.shadowRoot.getElementById("inner").addEventListener("click", e => got.push("inner " + e.target.nodeName + " " + e.composedPath().length));
host.addEventListener("click", e => got.push("host " + e.target.id + " " + e.composedPath()[0].nodeName));
</script>`), "https://e.com/")
	r, ok := boxOf(z, "inner")
	if !ok {
		t.Fatal("the shadow button isn't laid out")
	}
	x, y := r[0]+r[2]/2, r[1]+r[3]/2-z.scrollY
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	if deepID(z, "host").State&dom.Hover == 0 || deepID(z, "inner").State&dom.Hover == 0 {
		t.Errorf("hover chain: hovering %v", z.hoverEl)
	}
	z.relayout()
	if got := cssOf(t, z, "host", "color") + " " + cssOf(t, z, "inner", "background-color"); got != "rgb(0, 128, 0) rgb(1, 2, 3)" {
		t.Errorf(":hover: %s", got)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	if got := eval(t, z, `got.join()`); got != "inner SLOT 8,host host SLOT" {
		t.Errorf("got %s; console %q", got, z.Console())
	}
}
