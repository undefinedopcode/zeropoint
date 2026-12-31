package web

import (
	"testing"
	"time"
)

// What relative addresses go by: a blank or srcdoc frame's are its page's
// base as it was when the frame was made; a document with no window has its
// own address, though it's about:blank (recorded from Chrome).
func TestInheritedBases(t *testing.T) {
	const page = `<!doctype html><base href="/sub/"><style>#d { background-image: url(q.png) }</style><div id=d></div>
<iframe id=f0></iframe><iframe id=f1 srcdoc="<base href='deep/'><style>i { background-image: url(a.png) }</style><i id=i></i><a id=a href=k>k</a>"></iframe>
<iframe id=f2 srcdoc="<a id=a href=k>k</a>"></iframe><iframe id=f3 src=inner></iframe><template id=t><a href=q></a></template>`
	s := &site{pages: map[string]string{"https://e.com/": page, "https://e.com/sub/inner": "inner"}}
	z := scripted(t, s, "https://e.com/")
	turnTill(t, z, `!!f1.contentDocument.getElementById("a") && !!f2.contentDocument.getElementById("a") && f3.contentDocument.body.textContent == "inner"`)
	for _, c := range [][2]string{
		{`getComputedStyle(d).backgroundImage`, `url("https://e.com/sub/q.png")`},
		{`f0.contentDocument.baseURI`, "https://e.com/sub/"},
		{`f1.contentDocument.baseURI + " " + f1.contentDocument.getElementById("a").href`, "https://e.com/sub/deep/ https://e.com/sub/deep/k"},
		{`f1.contentWindow.getComputedStyle(f1.contentDocument.getElementById("i")).backgroundImage`, `url("https://e.com/sub/deep/a.png")`},
		{`f2.contentDocument.getElementById("a").href`, "https://e.com/sub/k"},
		{`t.content.baseURI + " " + t.content.firstChild.getAttribute("href") + " " + t.content.firstChild.href`, "about:blank q q"},
		{`const D = document.implementation.createHTMLDocument(""), a = D.createElement("a"); a.href = "z"; [D.baseURI, a.href, a.protocol].join()`, "about:blank,z,:"},
		{`new Document().URL + " " + new DOMParser().parseFromString("x", "text/html").baseURI`, "about:blank https://e.com/"},
		{`f3.contentWindow.mark = 1; document.querySelector("base").href = "/other/"; [document.baseURI, f0.contentDocument.baseURI, f2.contentDocument.baseURI].join()`, "https://e.com/other/,https://e.com/sub/,https://e.com/sub/"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %v, not %s", c[0], got, c[1])
		}
	}
	// (nor is a frame there loaded again)
	z.Settle(testText, 600, 400, 200*time.Millisecond)
	if got := eval(t, z, `f3.contentWindow.mark`); got != "1" {
		t.Error("the frame was loaded again as its page's base changed")
	}
}

// Small things of the DOM as Chrome has them.
func TestDOMOddities(t *testing.T) {
	z := scripted(t, onePage(`<html class="a A"><body class="a a"><script id=s></script><div id=h></div>`), "https://e.com/")
	eval(t, z, `globalThis.err = f => { try { f(); return "none" } catch (e) { return e.name + ": " + e.message } }; globalThis.log = []; 1`)
	for _, c := range [][2]string{
		{`document.getElementsByClassName("A a").length`, "2"}, // (quirks mode)
		{`err(() => document.body.contains(9))`, "TypeError: Failed to execute 'contains' on 'Node': parameter 1 is not of type 'Node'."},
		{`err(() => document.body.insertBefore(new Text("x"), {}))`, "TypeError: Failed to execute 'insertBefore' on 'Node': parameter 2 is not of type 'Node'."},
		{`err(() => document.adoptNode(h.attachShadow({mode: "open"})))`, "HierarchyRequestError: Failed to execute 'adoptNode' on 'Document': The node provided is a shadow root, which may not be adopted."},
		{`const f = document.createDocumentFragment(); f.append("log.push('t1');", "log.push('t2')"); s.append(f); s.append("log.push('t3')"); log.join()`, "t1,t2"},
		{`log = []; const o = document.createElement("script"), i = document.createElement("script"); document.body.append(o); i.textContent = "log.push('inner')";
			const g = document.createDocumentFragment(); g.append("log.push('outer')", i); o.append(g); log.join()`, "outer,inner"},
		{`const p = document.createElement("div"), c = p.appendChild(document.createElement("p")), q = c.appendChild(document.createElement("i"));
			const m = new MutationObserver(() => {}); m.observe(p, {childList: true, subtree: true}); c.remove(); q.remove();
			m.observe(p, {childList: true, subtree: true}); q.append("x"); m.takeRecords().length`, "2"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %v, not %s", c[0], got, c[1])
		}
	}
}
