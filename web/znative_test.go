//go:build !sobek

package web

import "testing"

// The builtin scripts' APIs look as natives do to a page: their methods
// and accessors have no prototype and aren't constructors, a web API's
// members are enumerable (the language's aren't), a getter on its
// prototype is an illegal invocation, and an error's stack has none of
// their frames. (Fingerprinting pages test for each, telling a patched
// API from a real one.)
func TestNativeLooks(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><svg><text id=t x=10 y=20>hello</text></svg>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`var g = Object.getOwnPropertyDescriptor(AudioBuffer.prototype, "length").get, m = AudioBuffer.prototype.getChannelData;
[ "prototype" in g, "prototype" in m, Object.getOwnPropertyNames(m).sort().join()].join()`, "false,false,length,name"},
		{`var o = []; try { new AudioBuffer.prototype.getChannelData() } catch (e) { o.push(e.name) }
try { class X extends AudioBuffer.prototype.getChannelData {} } catch (e) { o.push(e.name) } o.join()`, "TypeError,TypeError"},
		{`Object.keys(DOMRect.prototype).join()`, "x,y,width,height"},
		{`Object.keys(Intl.DateTimeFormat.prototype).length + "," + Object.keys(Array.prototype).length`, "0,0"},
		{`var o = []; ["referrer"].forEach(function (k) { try { Document.prototype[k]; o.push("no") } catch (e) { o.push(e.name) } });
try { HTMLIFrameElement.prototype.contentWindow; o.push("no") } catch (e) { o.push(e.name) }
try { Intl.DateTimeFormat.prototype.format; o.push("no") } catch (e) { o.push(e.name) } o.join()`, "TypeError,TypeError,TypeError"},
		{`var f = new Intl.DateTimeFormat("en"); (f.format === f.format) + "," + ("prototype" in f.format)`, "true,false"},
		{`var s; try { new AudioBuffer({}) } catch (e) { s = e.stack } s.split("\n").length`, "2"},
		{`matchMedia("(device-width: " + screen.width + "px) and (device-height: " + screen.height + "px)").matches`, "true"},
		{`var m = document.createElement("canvas").getContext("2d").measureText("");
[m.fontBoundingBoxAscent % 1, m.fontBoundingBoxDescent % 1, m.actualBoundingBoxAscent].join()`, "0,0,0"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// An iframe put in has its window at once: window.length and window[i]
// see it as the insertion returns (through a fragment too), and a frame
// in its about:blank is of the page's origin, as it is.
func TestFrameAtOnce(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	if got := eval(t, z, `var n = self.length, frag = new DocumentFragment(), div = document.createElement("div");
frag.appendChild(div);
div.innerHTML = "<div><iframe></iframe></div>";
document.body.appendChild(frag);
var w = self[n], d2 = w.document.createElement("div");
d2.innerHTML = "<div><iframe></iframe></div>";
w.document.body.appendChild(d2);
var inner = d2.querySelector("iframe").contentWindow;
[n, self.length, typeof w.document, typeof inner.document, inner.origin].join()`); got != "0,1,object,object,https://e.com" {
		t.Errorf("got %s", got)
	}
}

// SVG text is measured as it's shaped: its characters' advances, a
// UTF-16 unit each.
func TestSVGTextMetrics(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><svg><text id=t x=10 y=20 style="font-size:20px">hi 😀</text></svg>`), "https://e.com/")
	if got := eval(t, z, `var t = document.getElementById("t"), n = t.getNumberOfChars(), w = t.getComputedTextLength();
var sub = t.getSubStringLength(0, 2) + t.getSubStringLength(2, n - 2), e = t.getExtentOfChar(1), s = t.getStartPositionOfChar(1), o = [];
try { t.getSubStringLength(n, 1) } catch (x) { o.push(x.name) }
[n, w > 0, Math.abs(sub - w) < 1e-9, e.x === s.x, e.width > 0, s.y, t.getCharNumAtPosition(new DOMPoint(s.x + 0.1, 15)), o].join()`); got != "5,true,true,true,true,20,1,IndexSizeError" {
		t.Errorf("got %s", got)
	}
}
