package web

import (
	"testing"
	"time"
)

const recordsFmt = `const nm = n => n ? n.id ? "#" + n.id : n.nodeType == 3 ? JSON.stringify(n.data) : n.nodeName : "-";
	const fmt = l => l.map(m => m.type == "childList" ? nm(m.target) + " +" + [...m.addedNodes].map(nm) + (m.removedNodes.length ? " -" + [...m.removedNodes].map(nm) : "") : "data " + JSON.stringify(m.oldValue)).join("; ");`

// What document.write puts in is told of an element at a time, to the
// observers of its own window and of another's (recorded from Chrome).
func TestWrittenRecords(t *testing.T) {
	z := scripted(t, onePage(`<body>`), "https://e.com/")
	eval(t, z, recordsFmt+`
	globalThis.go = (own, open, ...writes) => {
		const f = document.createElement("iframe"); document.body.append(f);
		const d = f.contentDocument, W = own ? f.contentWindow : window;
		d.open(); d.write("<!DOCTYPE html>" + open);
		const o = new W.MutationObserver(() => {});
		o.observe(d, {childList: true, characterData: true, characterDataOldValue: true, subtree: true});
		const out = writes.map(x => (d.write(x), fmt(o.takeRecords())));
		d.close(); f.remove();
		return out.join(" | ");
	}; 1`)
	for _, c := range [][2]string{
		{`"<div id=t>", "one", "two"`, `#t +"one" | data "one"`},
		{`"<div id=t>", "a<!--c-->b</div>"`, `#t +"a"; #t +#comment; #t +"b"`},
		{`"<div id=t>", "<p id=a>x<p id=b><i id=i>y</i></p>"`, `#t +#a; #a +"x"; #t +#b; #b +#i; #i +"y"`},
		{`"<div id=t></div>", "<table id=tb>one<tr id=row>two<td id=c></table>"`, `BODY +#tb; BODY +"onetwo"; #tb +TBODY; TBODY +#row; data "one"; #row +#c`},
		{`"<div id=t>", "<textarea id=a>x", "y</textarea>"`, `#t +#a; #a +"x" | data "x"`},
	} {
		for _, own := range []string{"false", "true"} {
			if got := eval(t, z, `go(`+own+`, `+c[0]+`)`); got != c[1] {
				t.Errorf("%s (own window's observer: %s):\n%v, not\n%s", c[0], own, got, c[1])
			}
		}
	}
}

// An observer hears of a frame's document, and no more once its own window
// has gone, nor do others' stop.
func TestObserverAcrossWindows(t *testing.T) {
	z := scripted(t, onePage(`<body><iframe id=f></iframe><iframe id=g></iframe>`), "https://e.com/")
	eval(t, z, `globalThis.log = []; const F = f.contentWindow, G = g.contentWindow;
		F.eval("new MutationObserver(l => top.log.push('frame ' + l.length + (this === window))).observe(top.document.body, {childList: true})");
		new MutationObserver(l => log.push("top " + l.length)).observe(G.document.body, {childList: true, subtree: true});
		G.document.body.append("a", G.document.createElement("p")); document.body.append("b"); 1`)
	turnTill(t, z, `log.length == 2`)
	if got := eval(t, z, `log.sort().join()`); got != "frame 1true,top 1" {
		t.Error(got)
	}
	eval(t, z, `log = []; document.body.append("c"); f.remove(); g.contentDocument.body.append("d"); 1`)
	turnTill(t, z, `log.length > 0`)
	if got := eval(t, z, `log.join()`); got != "top 1" {
		t.Error("after the frame went:", got)
	}
	// (one that takes its own frame out again as it's told it's going)
	if got := eval(t, z, `var n = 0; g.contentWindow.onpagehide = () => { n++; g.remove() };
		try { g.remove() } catch (e) { log.push(e.name) } log.join() + " " + n`); got != "top 1,NotFoundError 1" {
		t.Error("a frame that takes itself out:", got)
	}
}

// Scripts that take the document apart while it's being parsed.
func TestParserSurvivesScripts(t *testing.T) {
	for name, page := range map[string]string{
		"body gone, a table in its place": `<table><tr><script>var t=document.querySelector('table');document.documentElement.remove();document.appendChild(t)</script><b>`,
		"a block put round what it's in": `<div id=ca><b><p id=fb><iframe id=trap></iframe><script>
			const c = document.getElementById("ca"), b = document.getElementById("fb");
			document.getElementById("trap").contentWindow.onpagehide = () => { b.remove(); b.appendChild(c) };
			</script></b></div>`,
	} {
		z := scripted(t, onePage(page), "https://e.com/")
		if got := eval(t, z, `let n = document, k = 0; for (const w = document.createTreeWalker(document); n && k < 1000; k++) n = w.nextNode(); k < 1000`); got != "true" {
			t.Errorf("%s: the tree goes round", name)
		}
	}
}

// Many small writes take time by their number, not its square.
func TestManyWrites(t *testing.T) {
	z := scripted(t, onePage(`<body><script>for (let i = 0; i < 6000; i++) document.write("<p>line " + i + "</p>")</script>`), "https://e.com/")
	start := time.Now()
	if got := eval(t, z, `document.querySelectorAll("p").length`); got != "6000" {
		t.Error(got)
	}
	eval(t, z, `const d = document.implementation.createHTMLDocument(""), f = document.createElement("iframe"); document.body.append(f);
		f.contentDocument.open(); for (let i = 0; i < 6000; i++) f.contentDocument.write("<p>line " + i + "</p>"); 1`)
	if d := time.Since(start); d > 5*time.Second { // (0.3 s; it was 25)
		t.Error("6,000 writes took", d)
	}
}

// A text area goes by its text in the document until it's typed in or
// given a value; that goes with its clones and in and out of the document
// (recorded from Chrome).
func TestTextAreaValues(t *testing.T) {
	z := scripted(t, onePage("<body><form id=F><textarea id=A name=n>\n\nx</textarea></form>"), "https://e.com/")
	eval(t, z, `globalThis.st = t => JSON.stringify([t.value, t.defaultValue]); globalThis.T = document.createElement("textarea"); 1`)
	for _, c := range [][2]string{
		{`st(A)`, `["\nx","\nx"]`},
		{`A.append(document.createElement("b")); A.lastChild.textContent = "in"; A.append("z"); st(A)`, `["\nxz","\nxz"]`},
		{`A.firstChild.data = "q"; st(A)`, `["qz","qz"]`},
		{`A.value = "qz"; A.textContent = "new"; st(A)`, `["qz","new"]`},
		{`F.reset(); st(A)`, `["new","new"]`},
		{`T.value = "set"; st(T)`, `["set",""]`},
		{`T.textContent = "c"; F.append(T); st(T)`, `["set","c"]`},
		{`st(T.cloneNode(true))`, `["set","c"]`},
		{`st(T.cloneNode())`, `["set",""]`},
		{`T.remove(); st(T)`, `["set","c"]`},
		{`const f = document.createElement("form"); f.append(T); f.reset(); st(T)`, `["c","c"]`},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %v, not %s", c[0], got, c[1])
		}
	}
}
