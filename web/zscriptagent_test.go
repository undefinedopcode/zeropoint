//go:build !sobek

package web

import (
	"testing"
	"time"
)

// A page's same-origin windows are realms of one engine (an about:blank
// frame's too, its origin its parent's); a cross-origin or sandboxed
// frame has an engine of its own.
func TestAgents(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var f = document.createElement("iframe"); f.id = "made"; document.body.appendChild(f);
</script><iframe id=same src="/inner"></iframe><iframe id=other src="https://b.com/"></iframe><iframe id=box sandbox="allow-scripts" srcdoc="<p>boxed"></iframe>`,
		"https://a.com/inner": `<!doctype html><p>inner`,
		"https://b.com/":      `<!doctype html><p>b`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	frame := func(id string) *scriptEnv {
		for n, f := range z.frames {
			if n.Attr("id") == id && f.child != nil {
				return f.child.liveScripts()
			}
		}
		t.Fatalf("no frame %s", id)
		return nil
	}
	top := z.liveScripts()
	for id, shared := range map[string]bool{"made": true, "same": true, "other": false, "box": false} {
		x := frame(id)
		if x == nil {
			t.Errorf("%s: no scripting", id)
			continue
		}
		if got := x.vm.SameEngine(top.vm) && x.agent == top.agent; got != shared {
			t.Errorf("%s: shares the page's engine: %v, want %v", id, got, shared)
		}
		if shared && x.vm.Realm() == top.vm.Realm() {
			t.Errorf("%s: the page's realm", id)
		}
	}
	if len(top.agent.envs) != 3 {
		t.Errorf("the page's agent has %d windows, want 3", len(top.agent.envs))
	}
}

// A same-origin frame's nodes are its realm's objects, whichever window
// reaches them; its methods throw its exceptions and make its events;
// a node keeps its object (and prototype) when it moves.
func TestRealmObjects(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":      `<!doctype html><body><iframe id=f src="/inner"></iframe>`,
		"https://a.com/inner": `<!doctype html><body><p id=x>x</p>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	got := eval(t, z, `(function () {
var f = document.getElementById("f"), w = f.contentWindow, d = f.contentDocument, r = [];
r.push(w === d.defaultView, w.parent === window, d === w.document);
r.push(Object.getPrototypeOf(d.body) === w.HTMLBodyElement.prototype, d.body instanceof HTMLElement, d.body instanceof w.HTMLElement);
try { d.querySelector("") } catch (e) { r.push(e.constructor === w.DOMException, e instanceof DOMException, e.name) }
var x = d.getElementById("x"), heard = "";
x.addEventListener("click", function (e) { heard = (e instanceof w.Event) + ":" + (e.target === x) + ":" + (this === x) });
x.click(); r.push(heard);
var p = document.createElement("p");
d.body.appendChild(p);
r.push(Object.getPrototypeOf(p) === HTMLParagraphElement.prototype, p.ownerDocument === d, d.body.lastChild === p);
r.push(d.createElement("b") instanceof w.HTMLElement, w.eval("document.getElementById('x')") === x);
return r.join(" ");
})()`)
	want := "true true true true false true true false SyntaxError true:true:true true true true true true"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// window.location = url navigates (location.href's setter); a URL that
// doesn't parse is the window's own SyntaxError, whoever sets it.
func TestLocationSetters(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":      `<!doctype html><body><iframe id=f src="/inner"></iframe>`,
		"https://a.com/inner": `<!doctype html><body>inner`,
		"https://a.com/next":  `<!doctype html><body>next`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	got := eval(t, z, `(function () {
var w = document.getElementById("f").contentWindow, r = [];
try { w.location = "https://a b/"; r.push("no throw") } catch (e) { r.push(e.name, e.constructor === w.DOMException) }
try { w.location.href = "https://a b/"; r.push("no throw") } catch (e) { r.push(e.name) }
try { location.assign("http://[x/"); r.push("no throw") } catch (e) { r.push(e.name, e.constructor === DOMException) }
w.location = "/next";
return r.join(" ");
})()`)
	if want := "SyntaxError true SyntaxError SyntaxError true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `document.getElementById("f").contentDocument.body.textContent`); got != "next" {
		t.Errorf("the frame shows %q, want next", got)
	}
}

// Realms of what no window shows, and of nodes that move: a DOMParser's
// document is the parser's window's (its URL too), whichever window's
// method parses; a node is its first document's realm's, if nothing had
// its object before it was adopted; importNode's copy is the target's.
func TestRealmOfMadeAndAdopted(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":      `<!doctype html><body><iframe id=f src="/inner"></iframe>`,
		"https://a.com/inner": `<!doctype html><body><div id=x><p id=y>y</p></div>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	got := eval(t, z, `(function () {
var w = document.getElementById("f").contentWindow, r = [];
var doc = w.DOMParser.prototype.parseFromString.call(new DOMParser(), "<p>", "text/html");
r.push(doc instanceof Document, doc.URL === document.URL, doc.body instanceof HTMLElement);
doc = DOMParser.prototype.parseFromString.call(new w.DOMParser(), "<p>", "text/html");
r.push(doc instanceof w.Document, doc.URL === w.document.URL);
var x = w.document.getElementById("x");
document.body.appendChild(x);
var y = document.getElementById("y");
r.push(x instanceof w.HTMLElement, y instanceof w.HTMLElement, y.ownerDocument === document);
var c = w.Document.prototype.importNode.call(document, w.document.body, true);
r.push(c instanceof HTMLElement, c.ownerDocument === document);
return r.join();
})()`)
	if got != "true,true,true,true,true,true,true,true,true,true" {
		t.Errorf("got %s", got)
	}
}
