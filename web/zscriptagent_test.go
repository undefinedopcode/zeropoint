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
var f = document.createElement("iframe"); f.id = "made"; document.body.appendChild(f); f.contentWindow.x = 1;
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

// A blank frame has no scripting till a script reaches into it; then
// it's there at once, and what's put on it stays.
func TestBlankFrameWaits(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":      `<!doctype html><body><iframe id=f></iframe><iframe id=g></iframe><iframe id=h src="/inner"></iframe>`,
		"https://a.com/inner": `<!doctype html><p>inner`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	begun := func() (n int) {
		for _, f := range z.frames {
			if f.child.liveScripts() != nil {
				n++
			}
		}
		return n
	}
	if n := begun(); n != 1 {
		t.Errorf("%d frames have scripting, want 1", n)
	}
	if got := eval(t, z, `[length, document.readyState, frames[0] === f.contentWindow].join()`); got != "3,complete,true" {
		t.Errorf("the page has %s", got)
	}
	if got := eval(t, z, `f.contentWindow.x = 5; var e = g.contentDocument.createElement("p"); g.contentDocument.body.append(e);
[f.contentWindow.x, f.contentDocument.URL, f.contentDocument.readyState, f.contentWindow.parent === window, e.ownerDocument.defaultView === g.contentWindow, g.contentDocument.body.innerHTML].join()`); got != "5,about:blank,complete,true,true,<p></p>" {
		t.Errorf("reached: %s", got)
	}
	if n := begun(); n != 3 {
		t.Errorf("%d frames have scripting once reached, want 3", n)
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

// Where a script sends a frame that's loading goes instead of what was,
// and takes the first blank's place in the history; a frame's name
// doesn't hide what windows have.
func TestFrameSentElsewhere(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":    `<!doctype html><body><iframe name=constructor src="/b" hidden></iframe><script>frames[0].location.assign("/c?1")</script>`,
		"https://a.com/b":   `<!doctype html><p>b`,
		"https://a.com/c?1": `<!doctype html><p>c`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `[frames[0].location.pathname, history.length, window.constructor === Window].join()`); got != "/c,1,true" {
		t.Errorf("got %s", got)
	}
}

// A form sent as a link is clicked gives way to the link.
func TestLinkOverSubmit(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><iframe name=test></iframe><form target=test action="/click"><input name=q></form>
<a target=test onclick="document.forms[0].submit()" href="/href">x</a><script>document.links[0].click()</script>`,
		"https://a.com/click?q=": `<!doctype html><p>c`,
		"https://a.com/href":     `<!doctype html><p>h`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `frames[0].location.pathname`); got != "/href" {
		t.Errorf("the frame's at %s", got)
	}
}

// A form in a frame just made is sent, laid out or not.
func TestSubmitInNewFrame(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var i = document.createElement("iframe"); document.body.append(i);
var f = i.contentDocument.createElement("form"); f.action = "/c"; f.innerHTML = "<input name=q value=1>";
i.contentDocument.body.append(f); f.submit();</script>`,
		"https://a.com/c?q=1": `<!doctype html><p>c`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `i.contentWindow.location.href`); got != "https://a.com/c?q=1" {
		t.Errorf("the frame's at %s", got)
	}
}
