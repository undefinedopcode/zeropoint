package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

func framed(t *testing.T, pages map[string]string) *Zero {
	t.Helper()
	return scripted(t, &site{pages: pages}, "https://a.com/")
}

func onlyFrame(t *testing.T, z *Zero) *zframe {
	t.Helper()
	if len(z.frames) != 1 {
		t.Fatalf("%d frames", len(z.frames))
	}
	for _, f := range z.frames {
		return f
	}
	return nil
}

// A cross-origin iframe loads its own document, which runs its own
// scripts in its own runtime; the iframe's load event fires in the page.
func TestFrameLoads(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body style="margin:0"><script>var mine = "parent";</script>
<iframe id=f src="https://b.com/f" style="border:0;width:200px;height:100px" onload="window.loaded = (window.loaded || 0) + 1"></iframe>`,
		"https://b.com/f": `<!doctype html><body><p id=p>in the frame</p><script>document.title = location.href + " " + typeof mine;</script>`,
	})
	f := onlyFrame(t, z)
	if f.w != 200 || f.h != 100 {
		t.Errorf("frame size %vx%v", f.w, f.h)
	}
	if got := eval(t, f.child, `document.title`); got != "https://b.com/f undefined" {
		t.Errorf("frame: %q", got)
	}
	if got := eval(t, z, `String(window.loaded)`); got != "1" {
		t.Errorf("load events: %s", got)
	}
}

// srcdoc is the frame's document; src changing navigates the frame;
// the iframe gone closes its frame.
func TestFrameSourcesAndRemoval(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body><iframe id=f srcdoc="<p id=p>from srcdoc</p>"></iframe>`,
		"https://a.com/2": `<!doctype html><title>two</title>`,
	})
	f := onlyFrame(t, z)
	if got := eval(t, f.child, `document.getElementById("p").textContent`); got != "from srcdoc" {
		t.Errorf("srcdoc: %q", got)
	}
	eval(t, z, `var f = document.getElementById("f"); f.removeAttribute("srcdoc"); f.src = "/2"; ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, onlyFrame(t, z).child, `document.title`); got != "two" {
		t.Errorf("after src: %q", got)
	}
	child := onlyFrame(t, z).child
	eval(t, z, `document.getElementById("f").remove(); ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if len(z.frames) != 0 {
		t.Errorf("%d frames after removal", len(z.frames))
	}
	if child.js != nil && !child.js.closed {
		t.Error("the frame's scripts weren't closed")
	}
}

// A frame doesn't load the page it's in (a loop), and sandbox without
// allow-scripts runs no scripts.
func TestFrameLoopAndSandbox(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body><iframe src="https://a.com/#again"></iframe><iframe sandbox src="https://b.com/s"></iframe>`,
		"https://b.com/s": `<!doctype html><body><script>document.title = "ran"</script>`,
	})
	if len(z.frames) != 2 {
		t.Fatalf("%d frames", len(z.frames))
	}
	for _, f := range z.frames {
		switch f.el.Attr("src") {
		case "https://a.com/#again":
			if got := eval(t, f.child, `String(document.getElementsByTagName("iframe").length)`); got != "0" {
				t.Error("the page loaded itself in a frame")
			}
		default:
			// (its window's there, for its parent's scripts, but its own
			// scripts don't run)
			if f.child.js != nil && eval(t, f.child, `document.title`) == "ran" {
				t.Error("a sandboxed frame's script ran")
			}
		}
	}
}

// A frame sandboxed with allow-same-origin and not allow-scripts has its
// window and document there for its parent's scripts (a hidden frame's
// history, say) but runs none of its own: scripts, event handler
// attributes. Sandboxed without allow-same-origin, it's of an opaque
// origin: its parent can't reach in.
func TestSandboxedFrameWindow(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var out = [], ran = [];
function probe(label, setup) {
  var f = document.createElement("iframe");
  setup(f);
  f.style.display = "none";
  document.body.appendChild(f);
  try { var h = f.contentWindow && f.contentWindow.history; out.push(label + ":" + (h ? typeof h.pushState : "none")); }
  catch (e) { out.push(label + ":" + e.name); }
  return f;
}
var same = probe("same-origin", function (f) { f.src = "about:blank"; f.sandbox = "allow-same-origin"; });
probe("opaque", function (f) { f.src = "about:blank"; f.sandbox = ""; });
probe("srcdoc", function (f) { f.sandbox = "allow-same-origin"; f.srcdoc = "<script>parent.ran.push('script')<\/script><img src=x onerror=\"parent.ran.push('onerror')\">"; });
probe("scripts", function (f) { f.sandbox = "allow-same-origin allow-scripts"; f.srcdoc = "<script>parent.ran.push('allowed')<\/script>"; });
same.contentDocument.body.innerHTML = "<b>hi</b>";
out.push(same.contentDocument.body.textContent);
</script>`,
	}}
	z := scripted(t, s, "https://e.com/")
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got := eval(t, z, `out.join(" ") + " | " + ran.join()`); got != "same-origin:function opaque:SecurityError srcdoc:function scripts:function hi | allowed" {
		t.Errorf("got %s", got)
	}
}

// Pointer and keys over a frame go to the frame's document, in its
// coordinates, and not to the page.
func TestFrameInput(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body style="margin:0"><div style="height:50px"></div>
<iframe src="https://b.com/i" style="border:0;margin-left:20px;width:300px;height:200px"></iframe>
<script>var heard = []; document.addEventListener("click", function () { heard.push("click"); }); document.addEventListener("keydown", function () { heard.push("key"); });</script>`,
		"https://b.com/i": `<!doctype html><body style="margin:0"><button id=b style="width:100px;height:40px">b</button><script>
var log = [];
document.addEventListener("click", function (e) { log.push("click " + e.clientX + "," + e.clientY + " " + e.target.id); });
document.addEventListener("keydown", function (e) { log.push("key " + e.key); });
</script>`,
	})
	f := onlyFrame(t, z)
	now := time.Now()
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 30, Y: 60, Time: now})
	}
	z.Key(zp.WebKey{Key: zp.Key('q'), Text: "q", Pressed: true})
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, f.child, `log.join("; ")`); got != "click 10,10 b; key q" {
		t.Errorf("frame heard: %q", got)
	}
	if got := eval(t, z, `heard.join()`); got != "" {
		t.Errorf("page heard: %q", got)
	}
	// A press in the page takes the keyboard back.
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: 5, Y: 5, Time: now})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: 5, Y: 5, Time: now})
	z.Key(zp.WebKey{Key: zp.Key('w'), Text: "w", Pressed: true})
	if got := eval(t, z, `heard.join()`); got != "click,key" {
		t.Errorf("page heard after: %q", got)
	}
}

// Windows message each other across runtimes: the data cloned, origin
// and source set (source === iframe.contentWindow), targetOrigin kept.
func TestFrameMessages(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var log = [];
addEventListener("message", e => {
  var f = document.getElementById("f");
  log.push(e.origin + " " + JSON.stringify(e.data) + " " + (e.source === f.contentWindow) + " " + (e.data.d instanceof Date));
  if (e.data.hello) e.source.postMessage({reply: 1}, e.origin);
});
</script><iframe id=f name=kid src="https://b.com/f"></iframe>`,
		"https://b.com/f": `<!doctype html><body><script>
var got = [];
addEventListener("message", e => got.push(e.origin + " " + JSON.stringify(e.data) + " " + (e.source === parent)));
parent.postMessage({hello: "x", d: new Date(0)}, "https://a.com");
parent.postMessage("lost", "https://c.com");
</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	f := onlyFrame(t, z)
	if got := eval(t, z, `log.join("|")`); got != `https://b.com {"hello":"x","d":"1970-01-01T00:00:00.000Z"} true true` {
		t.Errorf("parent got %q", got)
	}
	if got := eval(t, f.child, `got.join("|")`); got != `https://a.com {"reply":1} true` {
		t.Errorf("frame got %q", got)
	}
	if got := eval(t, z, `[window.length, frames[0] === document.getElementById("f").contentWindow, window.kid === frames[0], frames[0].parent === window, frames[0].top === window, frames[0].closed].join()`); got != "1,true,true,true,true,false" {
		t.Errorf("window graph %q", got)
	}
	if got := eval(t, f.child, `[parent !== window, top === parent, window.name, window.length, parent.length].join()`); got != "true,true,kid,0,1" {
		t.Errorf("frame's graph %q", got)
	}
	if got := eval(t, z, `try { frames[0].location.href } catch (e) { e.name }`); got != "SecurityError" {
		t.Errorf("cross-origin href: %q", got)
	}
	if got := eval(t, z, `try { frames[0].postMessage(() => 1, "*") } catch (e) { e.name }`); got != "DataCloneError" {
		t.Errorf("function posted: %q", got)
	}
}

// Messages between same-origin windows (one engine, so the method that
// runs is the target's own): the source is the window that posted.
func TestFrameMessagesSameOrigin(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var log = [];
addEventListener("message", e => {
  var f = document.getElementById("f");
  log.push(e.origin + " " + JSON.stringify(e.data) + " " + (e.source === f.contentWindow) + " " + (e.source === window));
  if (e.data.hello) e.source.postMessage({reply: 1}, "/");
});
</script><iframe id=f src="/f"></iframe>`,
		"https://a.com/f": `<!doctype html><body><script>
var got = [];
addEventListener("message", e => got.push(e.origin + " " + JSON.stringify(e.data) + " " + (e.source === parent) + " " + (e.source === window)));
parent.postMessage({hello: "x"}, "/");
</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	f := onlyFrame(t, z)
	if got := eval(t, z, `log.join("|")`); got != `https://a.com {"hello":"x"} true false` {
		t.Errorf("parent got %q", got)
	}
	if got := eval(t, f.child, `got.join("|")`); got != `https://a.com {"reply":1} true false` {
		t.Errorf("frame got %q", got)
	}

	// A port and a buffer of the parent's, transferred through the
	// frame's own postMessage.
	eval(t, f.child, `onmessage = e => { if (e.ports.length) e.ports[0].postMessage("over the port " + e.data.buf.byteLength); }; 1`)
	eval(t, z, `var ch = new MessageChannel(), viaPort = "";
ch.port1.onmessage = e => { viaPort = e.data; };
var buf = new ArrayBuffer(8);
document.getElementById("f").contentWindow.postMessage({buf}, "/", [ch.port2, buf]);
buf.byteLength`)
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `viaPort + " " + buf.byteLength`); got != "over the port 8 0" {
		t.Errorf("transfer to a same-origin frame: %q", got)
	}
}

// A frame's window, kept, is the frame's window after it navigates (a
// WindowProxy), and per-document things are the new document's.
func TestFrameWindowFollowsNavigation(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body><iframe id=f src="/a"></iframe>`,
		"https://a.com/a": `<!doctype html><title>A</title>`,
		"https://a.com/b": `<!doctype html><title>B</title>`,
	})
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var f = document.getElementById("f"), w = f.contentWindow, ce = w.customElements; f.src = "/b";
var g = document.createElement("iframe"); document.body.appendChild(g); var gw = g.contentWindow, gce = gw.customElements; g.src = "/a"; 1`)
	z.Settle(testText, 800, 600, time.Second)
	want := "B,true,true,true,A,true,true"
	if got := eval(t, z, `[w.document.title, w === f.contentWindow, frames[0] === w, w.customElements !== ce,
gw.document.title, gw === g.contentWindow, gw.customElements !== gce].join()`); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A window's load waits for its frames': at onload, window[0] is there
// and the frame's document has loaded. An about:blank frame doesn't
// hold it back.
func TestFrameLoadBeforeWindowLoad(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><iframe src="/f"></iframe><iframe></iframe><script>var at = "";
onload = function () { at = [window.length, typeof window[0], frames[0].document.title, frames[0].document.readyState].join() }</script>`,
		"https://a.com/f": `<!doctype html><title>F</title>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `at`); got != "2,object,F,complete" {
		t.Errorf("at onload: %q", got)
	}
}

// A page navigates its frame by contentWindow.location, and a link's
// target names a frame.
func TestFrameNavigationTargets(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body style="margin:0"><a id=l href="/3" target=kid style="display:block;height:40px">go</a><iframe name=kid src="https://b.com/f"></iframe>`,
		"https://b.com/f": `<!doctype html><title>f</title>`,
		"https://b.com/2": `<!doctype html><title>two</title>`,
		"https://a.com/3": `<!doctype html><title>three</title>`,
	})
	eval(t, z, `frames[0].location = "https://b.com/2"; ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, onlyFrame(t, z).child, `document.title`); got != "two" {
		t.Errorf("after location: %q", got)
	}
	eval(t, z, `document.getElementById("l").click(); ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, onlyFrame(t, z).child, `document.title`); got != "three" {
		t.Errorf("after target link: %q", got)
	}
	if got := eval(t, z, `location.href`); got != "https://a.com/" {
		t.Errorf("the page navigated: %q", got)
	}
}

// A frame's form fields are the toolkit's controls too, placed where the
// frame is; their events and keys go to the frame.
func TestFrameControls(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body style="margin:0"><input id=top name=top style="display:block;width:100px;height:20px;border:0;margin:0">
<iframe src="https://b.com/i" style="border:0;margin-left:20px;width:300px;height:200px;display:block"></iframe>`,
		"https://b.com/i": `<!doctype html><body style="margin:0"><div style="height:30px"></div><input id=q style="display:block;margin-left:10px;width:100px;height:20px;border:0"><script>
var log = []; document.getElementById("q").addEventListener("keydown", e => log.push(e.key));
document.getElementById("q").addEventListener("input", e => log.push("input:" + e.target.value));
</script>`,
	})
	f := onlyFrame(t, z)
	q := f.child.fieldAt(f.child.cur.dom.ByID("q"))
	// Where painting would place it (tests have no painter).
	f.child.page.Placed = map[*dom.Node]layout.Placed{q.n: {X: 10, Y: 30, W: 100, H: 20, CX: 10, CY: 30, CW: 100, CH: 20, Clip: [4]float32{0, 0, 300, 200}}}
	ctls, gen := z.Controls(&zp.LightTheme)
	if len(ctls) != 1 {
		t.Fatalf("%d controls", len(ctls))
	}
	if c := ctls[0]; c.X != f.vx+10 || c.Y != f.vy+30 || f.vx != 20 {
		t.Errorf("the frame's field at %v,%v (the frame at %v,%v)", c.X, c.Y, f.vx, f.vy)
	}
	if z.frameFor(q.id) != f || z.frameFor(z.fieldAt(z.cur.dom.ByID("top")).id) != nil {
		t.Fatal("frameFor")
	}
	z.ControlEvent(zp.FocusMoved{ID: q.id})
	if z.frameFocus != f || f.child.focusEl == nil {
		t.Error("the focus didn't go into the frame")
	}
	z.ControlKey(q.id, zp.WebKey{Key: zp.Key('x'), Text: "x", Pressed: true})
	z.ControlEvent(zp.TextChanged{ID: q.id, Text: "x"})
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, f.child, `log.join() + " " + document.getElementById("q").value`); got != "x,input:x x" {
		t.Errorf("frame: %q", got)
	}
	f.child.form.gen++
	if z.ControlsGen() == gen {
		t.Error("the frame's controls changed, and the page's gen didn't")
	}
	// The focus back to the page's field leaves the frame's.
	z.ControlEvent(zp.FocusMoved{ID: z.fieldAt(z.cur.dom.ByID("top")).id})
	if z.frameFocus != nil || f.child.focusEl != nil {
		t.Error("the frame kept the focus")
	}
}

// A page that won't be framed (X-Frame-Options, frame-ancestors) isn't:
// the frame shows an error instead, and its scripts don't run.
func TestFrameRefused(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://a.com/":     `<!doctype html><body><iframe src="https://b.com/deny"></iframe><iframe src="https://b.com/anc"></iframe><iframe src="https://b.com/ok"></iframe><iframe src="https://a.com/same"></iframe>`,
		"https://b.com/deny": `<!doctype html><script>document.title = "ran"</script>`,
		"https://b.com/anc":  `<!doctype html><script>document.title = "ran"</script>`,
		"https://b.com/ok":   `<!doctype html><script>document.title = "ran"</script>`,
		"https://a.com/same": `<!doctype html><script>document.title = "ran"</script>`,
	}, heads: map[string]http.Header{
		"https://b.com/deny": {"X-Frame-Options": {"SAMEORIGIN"}},
		"https://b.com/anc":  {"Content-Security-Policy": {"default-src *; frame-ancestors 'self' https://c.com"}, "X-Frame-Options": {"ALLOWALL"}},
		"https://b.com/ok":   {"Content-Security-Policy": {"frame-ancestors https://*.a.com https://a.com"}, "X-Frame-Options": {"DENY"}},
		"https://a.com/same": {"X-Frame-Options": {"sameorigin"}},
	}}
	z := scripted(t, s, "https://a.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	got := map[string]string{}
	for _, f := range z.frames {
		got[f.el.Attr("src")] = eval(t, f.child, `document.title`)
	}
	for src, want := range map[string]string{"https://b.com/deny": "", "https://b.com/anc": "", "https://b.com/ok": "ran", "https://a.com/same": "ran"} {
		if got[src] != want && !(want == "" && got[src] != "ran") {
			t.Errorf("%s: title %q", src, got[src])
		}
	}
}

func TestFrameRefusedRules(t *testing.T) {
	u := func(s string) *url.URL { x, _ := url.Parse(s); return x }
	self := u("https://b.com/p")
	for _, c := range []struct {
		h    http.Header
		anc  []string
		deny bool
	}{
		{http.Header{}, []string{"https://x.com/"}, false},
		{http.Header{"X-Frame-Options": {"DENY"}}, []string{"https://b.com/"}, true},
		{http.Header{"X-Frame-Options": {"SAMEORIGIN"}}, []string{"https://b.com/", "https://x.com/"}, true},
		{http.Header{"X-Frame-Options": {"SAMEORIGIN"}}, []string{"https://b.com/q"}, false},
		{http.Header{"X-Frame-Options": {"SAMEORIGIN, DENY"}}, []string{"https://b.com/"}, true},
		{http.Header{"X-Frame-Options": {"ALLOW-FROM https://x.com"}}, []string{"https://y.com/"}, false},
		{http.Header{"Content-Security-Policy": {"frame-ancestors 'none'"}}, []string{"https://b.com/"}, true},
		{http.Header{"Content-Security-Policy": {"frame-ancestors *"}, "X-Frame-Options": {"DENY"}}, []string{"https://y.com/"}, false},
		{http.Header{"Content-Security-Policy": {"frame-ancestors https:"}}, []string{"http://y.com/"}, true},
		{http.Header{"Content-Security-Policy": {"frame-ancestors *.y.com"}}, []string{"https://w.y.com/"}, false},
		{http.Header{"Content-Security-Policy": {"frame-ancestors *.y.com"}}, []string{"https://y.com/"}, true},
		{http.Header{"Content-Security-Policy": {"frame-ancestors y.com:8443"}}, []string{"https://y.com:8443/"}, false},
		{http.Header{"Content-Security-Policy": {"frame-ancestors y.com"}}, []string{"https://y.com:8443/"}, true},
		{http.Header{"Content-Security-Policy": {"frame-ancestors *", "frame-ancestors 'self'"}}, []string{"https://y.com/"}, true},
	} {
		var anc []*url.URL
		for _, a := range c.anc {
			anc = append(anc, u(a))
		}
		if why := frameRefused(c.h, self, anc); (why != "") != c.deny {
			t.Errorf("%v in %v: %q", c.h, c.anc, why)
		}
	}
}

// Two cross-origin frames talk through the page, and to each other by
// parent.frames, as reCAPTCHA's anchor and challenge frames do.
func TestFrameSiblings(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
// (c says when it listens: frames load in any order, as in browsers)
var pend = null, cReady = false;
function flush() { if (pend && cReady) { frames.c.postMessage({from: "b via a", n: pend.n}, "https://c.com"); pend = null; } }
addEventListener("message", e => { if (e.data.to === "c") pend = e.data; if (e.data.ready) cReady = true; flush(); });
</script><iframe name=b src="https://b.com/"></iframe><iframe name=c src="https://c.com/"></iframe>`,
		"https://b.com/": `<!doctype html><script>var got = [];
addEventListener("message", e => got.push(e.origin + ":" + e.data.from + ":" + (e.source === parent.frames.c)));
parent.postMessage({to: "c", n: 1}, "*");</script>`,
		"https://c.com/": `<!doctype html><script>
addEventListener("message", e => { if (e.data.n === 1) parent.frames[0].postMessage({from: "c"}, "https://b.com"); });
parent.postMessage({ready: 1}, "*");</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	b := z.namedFrame("b", false)
	if b == nil {
		t.Fatal("no frame b")
	}
	if got := eval(t, b, `got.join()`); got != "https://c.com:c:true" {
		t.Errorf("b got %q", got)
	}
}

// Messages between windows to standard: ports in transfer lists (to a
// frame and back, with what was queued at them), buffers transferred,
// Blobs, a targetOrigin with a path, BroadcastChannel across windows of
// an origin, close, and the DataCloneErrors.
func TestFramePortsAndChannels(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var log = [], ch = new MessageChannel(), buf = new ArrayBuffer(8), back;
ch.port1.postMessage("queued before the move");
ch.port1.onmessage = function (e) {
  if (e.ports.length) {
    back = e.ports[0];
    back.onmessage = function (e) { log.push("back:" + e.data); };
    back.postMessage("ping");
  } else if (e.data instanceof Blob) {
    log.push("blob:" + e.data.type + ":" + e.data.size);
    e.data.text().then(function (s) { log.push("text:" + s); });
  } else log.push("port1:" + e.data);
};
var bc = new BroadcastChannel("news");
bc.onmessage = function (e) { log.push("bc:" + e.data + ":" + e.origin); };
var errs = [];
try { ch.port1.postMessage(1, [ch.port1]); } catch (e) { errs.push(e.name); }
try { new MessageChannel().port1.postMessage(new MessageChannel().port2); } catch (e) { errs.push(e.name); }
try { new MessagePort(); } catch (e) { errs.push(e.name); }
try { postMessage(1, "*", [{}]); } catch (e) { errs.push(e.name); }
function go() {
  var f = document.getElementById("b").contentWindow;
  f.postMessage({buf: buf}, "https://b.com/any/path?q", [ch.port2, buf]);
  log.push("detached:" + buf.detached + ":" + ch.port2.onmessage);
}
</script><iframe id=b src="https://b.com/" onload="go()"></iframe><iframe id=same src="/inner" onload="sameState = this.contentDocument.readyState + ':' + this.contentWindow.document.body.dataset.ok"></iframe>`,
		"https://a.com/inner": `<!doctype html><script>new BroadcastChannel("news").postMessage("from inner");</script>`,
		"https://b.com/": `<!doctype html><script>
var got = [];
addEventListener("message", function (e) {
  var p = e.ports[0];
  got.push(e.origin + ":" + e.data.buf.byteLength + ":" + e.ports.length + ":" + (e.ports[0] instanceof MessagePort));
  p.onmessage = function (m) { got.push("p:" + m.data); };
  var c = new MessageChannel();
  c.port1.onmessage = function (m) { c.port1.postMessage("pong:" + m.data); };
  p.postMessage("hi", [c.port2]);
  p.postMessage(new Blob(["héllo"], {type: "text/plain"}));
  p.addEventListener("close", function () { got.push("closed"); });
});</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `errs.join()`); got != "DataCloneError,DataCloneError,TypeError,DataCloneError" {
		t.Errorf("errors: %s", got)
	}
	b := z.namedFrame("", false)
	for _, f := range z.childFrames() {
		if f.el.ID() == "b" {
			b = f.child
		}
	}
	if b == nil {
		t.Fatal("no frame b")
	}
	if got := eval(t, b, `got.join(" ")`); got != "https://a.com:8:1:true p:queued before the move" {
		t.Errorf("b got %q", got)
	}
	want := map[string]bool{"detached:true:null": true, "back:pong:ping": true,
		"blob:text/plain:6": true, "text:héllo": true, "bc:from inner:https://a.com": true}
	got := eval(t, z, `log.join("|")`)
	for _, l := range strings.Split(got, "|") {
		delete(want, l)
	}
	if len(want) > 0 {
		t.Errorf("a's log %q lacks %v", got, want)
	}
	// Closing a's end: b's isn't told (Chrome has no close event).
	eval(t, z, `ch.port1.close()`)
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, b, `got.indexOf("closed")`); got != "-1" {
		t.Errorf("after close: %q", eval(t, b, `got.join()`))
	}
}

// Same-origin documents: a frame a script inserts has its document at
// once, which the page writes into (its scripts run in the frame, and
// reach back through parent.document); the page's listeners at the
// frame's nodes hear the frame's events; nodes move between the
// documents; geometry is the frame's. Cross-origin and sandboxed frames
// stay out of reach.
func TestFrameSameOrigin(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><p id=mine>mine</p><script>
var log = [];
var f = document.createElement("iframe");
f.id = "made";
document.body.appendChild(f);
var doc = f.contentDocument;
log.push("doc:" + (doc !== null) + ":" + (doc && doc.body !== null) + ":" + (f.contentWindow.document === doc) + ":" + (doc.defaultView === f.contentWindow));
doc.open();
doc.write("<!doctype html><html><head><style>p{width:120px;height:30px;margin:0}</style></head><body>");
doc.write("<p id=x>hi</p><script>document.getElementById('x').addEventListener('click', function () { parent.document.body.setAttribute('data-heard', 'frame'); }); parent.document.body.setAttribute('data-ran', frameElement.id + ':' + document.getElementById('x').textContent);<\/script></body></html>");
doc.close();
var x = doc.getElementById("x");
log.push("x:" + x.textContent + ":" + (x.ownerDocument === doc) + ":" + doc.compatMode);
x.addEventListener("click", function (e) { log.push("parent heard:" + (e.target === x) + ":" + (e.currentTarget === x)); });
x.click();
var b = doc.createElement("b");
log.push("created:" + (b.ownerDocument === doc));
doc.body.appendChild(document.getElementById("mine"));
log.push("moved:" + (doc.getElementById("mine") !== null) + ":" + (doc.getElementById("mine").ownerDocument === doc) + ":" + (document.getElementById("mine") === null));
log.push("frameElement:" + (f.contentWindow.frameElement === f));
</script><iframe id=same src="/inner" onload="sameState = this.contentDocument.readyState + ':' + this.contentWindow.document.body.dataset.ok"></iframe><iframe id=other src="https://b.com/"></iframe><iframe id=box sandbox="allow-scripts" srcdoc="<p>boxed"></iframe>`,
		"https://a.com/inner": `<!doctype html><title>Inner</title><p id=deep>deep</p><script>var mineEl = frameElement && frameElement.id;
parent.document.body.addEventListener("ping", function (e) { parent.document.body.setAttribute("data-pinged", e.type + ":" + (this === parent.document.body)); });
addEventListener("load", function () { document.body.dataset.ok = "yes"; });</script>`,
		"https://b.com/": `<!doctype html><script>var fe = String(frameElement), pd; try { pd = parent.document; } catch (e) { pd = e.name; }</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	want := "doc:true:true:true:true|x:hi:true:CSS1Compat|parent heard:true:true|created:true|moved:true:true:true|frameElement:true"
	if got := eval(t, z, `log.join("|")`); got != want {
		t.Errorf("log:\n got %s\nwant %s", got, want)
	}
	if got := eval(t, z, `document.body.dataset.ran + "|" + document.body.dataset.heard`); got != "made:hi|frame" {
		t.Errorf("the frame's script: %s", got)
	}
	if got := eval(t, z, `var r = document.getElementById("made").contentDocument.getElementById("x").getBoundingClientRect(); r.width + "x" + r.height`); got != "120x30" {
		t.Errorf("the frame's geometry: %s", got)
	}
	if got := eval(t, z, `var d = document.getElementById("same").contentDocument; d.title + ":" + d.getElementById("deep").textContent + ":" + d.URL + ":" + d.readyState`); got != "Inner:deep:https://a.com/inner:complete" {
		t.Errorf("a loaded same-origin frame: %s", got)
	}
	if got := eval(t, z, `sameState`); got != "complete:yes" {
		t.Errorf("the iframe's load came before its window's: %s", got)
	}
	if got := eval(t, z, `document.body.dispatchEvent(new Event("ping")); document.body.dataset.pinged`); got != "ping:true" {
		t.Errorf("the frame's listener at the page's node: %s", got)
	}
	if got := eval(t, z, `var o = document.getElementById("other"), s; try { o.contentWindow.document; s = "reached"; } catch (e) { s = e.name; } String(o.contentDocument) + ":" + s`); got != "null:SecurityError" {
		t.Errorf("a cross-origin frame: %s", got)
	}
	if got := eval(t, z, `String(document.getElementById("box").contentDocument)`); got != "null" {
		t.Errorf("a sandboxed frame: %s", got)
	}
	for _, f := range z.childFrames() {
		switch f.el.ID() {
		case "other":
			if got := eval(t, f.child, `fe + ":" + pd`); got != "null:SecurityError" {
				t.Errorf("in the cross-origin frame: %s", got)
			}
		case "same":
			if got := eval(t, f.child, `mineEl`); got != "same" {
				t.Errorf("in the same-origin frame, frameElement: %s", got)
			}
		}
	}
}

// A frame's first, blank document, kept after the frame went on to its
// page, has no window: its location and defaultView are null, and setting
// its location does nothing. (They were the page's: setting it sent the
// page itself to the frame's URL, as Google's account widget did.)
func TestFrameOldDocumentWindowless(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var f = document.createElement("iframe");
f.src = "https://b.com/";
document.body.appendChild(f);
var d = f.contentDocument;
var early = d.defaultView === f.contentWindow;
var parsed = new DOMParser().parseFromString("<p>x", "text/html");
</script>`,
		"https://b.com/": `<!doctype html><p>b</p>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	got := eval(t, z, `d.location = "https://b.com/"; early + ":" + d.location + ":" + d.defaultView + ":" + d.currentScript + "|" + parsed.location + ":" + parsed.defaultView`)
	if got != "true:null:null:null|null:null" {
		t.Errorf("got %s", got)
	}
	z.Settle(testText, 800, 600, time.Second)
	var s zp.WebState
	z.Update(&s)
	if s.URL != "https://a.com/" {
		t.Errorf("the page went to %s", s.URL)
	}
}

// A form whose target names a frame posts into that frame, not the page
// (a tracker's hidden frame and form.submit() sent the whole page to its
// endpoint). A submit button's formtarget wins over the form's.
func TestFrameFormTarget(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><div style="display:none"><iframe name=hid></iframe></div>
<form id=f method=post action="https://b.com/hit" target=hid><input name=v value=1></form>
<script>document.getElementById("f").submit();</script>`,
		"https://b.com/hit": `<!doctype html><p>got it</p>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	var s zp.WebState
	z.Update(&s)
	if s.URL != "https://a.com/" {
		t.Errorf("the page went to %s", s.URL)
	}
	if got := onlyFrame(t, z).child.pageURL(); got == nil || got.String() != "https://b.com/hit" {
		t.Errorf("the frame is at %v, want the form's action", got)
	}

	// As Dotmetrics does it: the frame and form made by script, and
	// posted at once.
	z = framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var d = document.createElement("div"); d.style.display = "none";
var f; try { f = document.createElement('<iframe name="dm0" style:"display:none;">'); } catch (e) { f = document.createElement("iframe"); f.setAttribute("name", "dm0"); }
f.id = "dm0";
var form = document.createElement("form"); form.setAttribute("action", "https://b.com/hit"); form.setAttribute("method", "post");
var i = document.createElement("input"); i.name = "v"; i.value = "x";
document.body.appendChild(d); d.appendChild(f); d.appendChild(form); form.appendChild(i);
form.target = "dm0";
form.submit();
</script>`,
		"https://b.com/hit": `<!doctype html><p>got it</p>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	z.Update(&s)
	if s.URL != "https://a.com/" {
		t.Errorf("a script's form: the page went to %s", s.URL)
	}
	if got := onlyFrame(t, z).child.pageURL(); got == nil || got.String() != "https://b.com/hit" {
		t.Errorf("a script's form: the frame is at %v", got)
	}
}

// An iframe put in with no src has its about:blank at once: its load
// fires before the insertion returns (login SDKs wait for it to set the
// frame's src), and again for what src then loads.
func TestFrameBlankLoadsAtInsertion(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var log = [];
window.addEventListener("load", function () {
  var f = document.createElement("iframe");
  f.addEventListener("load", function () {
    log.push("load " + (f.getAttribute("src") || "blank"));
    if (!f.getAttribute("src")) f.src = "https://b.com/sso";
  });
  document.body.appendChild(f);
  log.push("appended");
});
</script>`,
		"https://b.com/sso": `<!doctype html><p>sso`,
	})
	for i := 0; i < 5 && !strings.Contains(eval(t, z, `log.join()`), "b.com"); i++ {
		z.Settle(testText, 800, 600, 300*time.Millisecond)
	}
	if got, want := eval(t, z, `log.join(", ")`), "load blank, appended, load https://b.com/sso"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A src-less iframe in the page's own markup has its load where the
// parser makes it: before the scripts after it run, and once.
func TestFrameBlankLoadsAsParsed(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>var log = [];</script>
<iframe id=f onload="log.push('load ' + this.id)"></iframe><script>log.push("script")</script>
<iframe id=g src="about:blank#x" onload="log.push('load g')"></iframe>`,
	})
	for i := 0; i < 3; i++ {
		z.Settle(testText, 800, 600, 300*time.Millisecond)
	}
	if got := eval(t, z, `log.slice(0, 2).join(", ") + " | " + log.filter(function (x) { return x == "load f" }).length`); got != "load f, script | 1" {
		t.Errorf("got %s", got)
	}
}

// History's pushState and replaceState act on the History they're called
// on, not the one of the window they came from: a page that takes them
// from a frame's history (pristine copies) and binds them to its own
// changes its own URL. Called on what isn't a History, they throw.
func TestHistoryMethodsFromAnotherWindow(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var out = [];
var f = document.createElement("iframe");
f.src = "about:blank"; f.sandbox = "allow-same-origin"; f.style.display = "none";
document.body.appendChild(f);
var h = f.contentWindow.history;
try {
  h.replaceState.bind(window.history)({a: 1}, "", "/watch?v=1");
  h.pushState.call(window.history, {b: 2}, "", "/next");
  out.push(location.pathname + location.search, history.state && history.state.b, f.contentWindow.location.href);
} catch (e) { out.push("threw " + e.name + ": " + e.message); }
try { h.pushState.call({}, null, "", "/x"); out.push("no throw"); } catch (e) { out.push(e.name); }
</script>`,
	}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `out.join(" ")`); got != "/next 2 about:blank TypeError" {
		t.Errorf("got %s", got)
	}
}
