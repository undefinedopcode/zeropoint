package web

import (
	"net/http"
	"net/url"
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
			if f.child.js != nil {
				t.Error("a sandboxed frame has scripts")
			}
		}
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
addEventListener("message", e => { if (e.data.to === "c") frames.c.postMessage({from: "b via a", n: e.data.n}, "https://c.com"); });
</script><iframe name=b src="https://b.com/"></iframe><iframe name=c src="https://c.com/"></iframe>`,
		"https://b.com/": `<!doctype html><script>var got = [];
addEventListener("message", e => got.push(e.origin + ":" + e.data.from + ":" + (e.source === parent.frames.c)));
parent.postMessage({to: "c", n: 1}, "*");</script>`,
		"https://c.com/": `<!doctype html><script>
addEventListener("message", e => { if (e.data.n === 1) parent.frames[0].postMessage({from: "c"}, "https://b.com"); });</script>`,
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
