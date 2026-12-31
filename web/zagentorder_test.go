package web

import (
	"testing"
	"time"
)

// Tasks run in the order they were queued, whichever of a page and its
// frames they're of.
func TestTaskOrderAcrossFrames(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><iframe id=f src=/b></iframe><script>
var r = [], done = 0;
onmessage = e => { r.push("top " + e.data); if (e.data === 1) { f.contentWindow.postMessage(3, "*"); postMessage(4, "*"); } if (e.data === 4) done = 1; };
function go() { f.contentWindow.postMessage(0, "*"); postMessage(1, "*"); f.contentWindow.postMessage(2, "*"); }
</script>`,
		"https://e.com/b": `<!doctype html><script>onmessage = e => parent.r.push("frame " + e.data)</script>`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `go(); 0`)
	turnTill(t, z, `done == 1`)
	if v := eval(t, z, `r.join()`); v != "frame 0,top 1,frame 2,frame 3,top 4" {
		t.Error(v)
	}
}

// A frame's steps through the history land where they're asked to, with
// its hashchange told before the page's next step.
func TestFrameHistorySteps(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><iframe id=f src=/b></iframe><script>
var r = [], done = 0;
async function go() {
  var w = f.contentWindow, on = k => new Promise(res => w.addEventListener(k, res, {once: true})), L = () => r.push(w.location.hash + history.length), p;
  w.location.hash = "a"; w.history.pushState("", ""); L();
  p = on("popstate"); history.back(); await p; L();
  p = on("hashchange"); history.go(-1); await p; L();
  p = on("hashchange"); history.go(2); await p; L();
  p = on("hashchange"); w.location.hash = "b"; await p; L();
  p = on("hashchange"); history.go(-1); await p; L();
  done = 1;
}
</script>`,
		"https://e.com/b": `<!doctype html>b`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `go(); 0`)
	turnTill(t, z, `done == 1`)
	if v := eval(t, z, `r.join()`); v != "#a3,#a3,3,#a3,#b4,#a4" {
		t.Error(v)
	}
}

// Another window's stream can't be kept as state, its Blob is copied, and
// a removed frame's step not yet begun is said to have failed.
func TestOtherWindowsState(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><iframe id=f src=/b></iframe><script>
var r = [], done = 0;
async function go() {
  var w = f.contentWindow, N = w.navigation, E = w.DOMException;
  try { N.updateCurrentEntry({state: new WritableStream()}); r.push("kept"); } catch (e) { r.push(e.name + (e instanceof E)); }
  var b = w.structuredClone(new File(["abc"], "n.txt"));
  r.push(b.name + b.size + (b instanceof w.File));
  await N.navigate("#1").committed;
  var t = N.traverseTo(N.entries()[N.entries().length - 2].key);
  f.remove();
  for (var p of [t.committed, t.finished]) await p.then(() => r.push("went"), e => r.push(e.name + (e instanceof E)));
  done = 1;
}
</script>`,
		"https://e.com/b": `<!doctype html>b`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `go().catch(e => { r.push(e); done = 1 }); 0`)
	turnTill(t, z, `done == 1`)
	if v := eval(t, z, `r.join()`); v != "DataCloneErrortrue,n.txt3true,AbortErrortrue,AbortErrortrue" {
		t.Error(v)
	}
}

// A form sent to a javascript: URL in a frame is run before the page's
// load.
func TestFrameJSForm(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><iframe name=test></iframe><form target=test action="javascript:parent.r.push('submit')"></form><a target=test onclick="document.forms[0].submit()">T</a><script>
var r = []; document.querySelector("a").click(); r.push("after"); onload = () => r.push("load");
</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	if v := eval(t, z, `r.join()`); v != "after,submit,load" {
		t.Error(v)
	}
}

// The page's and its frames' changes to and steps through the history are
// counted together: 200 in ten seconds.
func TestHistoryLimitShared(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><iframe id=g src=/b></iframe>`,
		"https://e.com/b": `<!doctype html>b`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `var n = 0; for (var i = 0; i < 150; i++) history.replaceState(i, ""); g.contentWindow.navigation.onnavigate = e => { n++; e.preventDefault() }; for (i = 0; i < 100; i++) g.contentWindow.history.go(0); 0`)
	z.Settle(testText, 400, 300, time.Second)
	if v := eval(t, z, `n`); v != "50" {
		t.Errorf("%s of its steps, not 50", v)
	}
}

// A page's load comes as its last frame's has, before the messages that
// frame sent it as it loaded: what the page goes to then is a new entry.
func TestLoadBeforeFramesMessage(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var r = [], n = 0, f = document.createElement("iframe");
onmessage = e => { r.push(e.data + history.length); if (++n == 1) f.src = "/c2"; if (n == 2) history.back(); };
onload = () => { f.src = "/c1"; document.body.append(f); };
</script>`,
		"https://e.com/c1": `<!doctype html><body><script>onmessage = e => parent.postMessage(document.readyState, "*")</script><iframe srcdoc="<script>onload = () => parent.postMessage(1, '*')</script>"></iframe>`,
		"https://e.com/c2": `<!doctype html><script>onload = () => parent.postMessage("c2", "*")</script>`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	turnTill(t, z, `n >= 3`)
	if v := eval(t, z, `r.join()`); v != "complete1,c22,complete2" {
		t.Error(v)
	}
}

// document.open leaves the times the page loaded at as they were.
func TestLoadTimesKept(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><iframe id=f src=/b></iframe>`,
		"https://e.com/b": `<!doctype html>b`,
	}}, "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `var T = () => JSON.stringify(f.contentWindow.performance.timing), was = T(); 0`)
	time.Sleep(20 * time.Millisecond)
	eval(t, z, `var d = f.contentDocument; d.open(); d.write("<p>new"); d.close(); 0`)
	z.Settle(testText, 400, 300, time.Second)
	if v := eval(t, z, `f.contentDocument.readyState + (was === T()) + (f.contentWindow.performance.timing.loadEventEnd > 0)`); v != "completetruetrue" {
		t.Error(v, eval(t, z, `was + T()`))
	}
}

// What a javascript: URL in a frame came to loads in the task that ran
// it: before the timers and messages waiting, as recorded from Chrome.
func TestJSURLLoadsAtOnce(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var r = [], n = 0, i = document.createElement("iframe");
onmessage = () => { r.push("msg"); n++ };
function go() {
  document.body.append(i);
  i.onload = () => r.push("load " + i.contentDocument.body.textContent);
  i.contentWindow.location.href = "javascript:parent.r.push('js');parent.postMessage(1,'*');Promise.resolve().then(()=>parent.r.push('micro'));'foo'";
}
</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `go(); 0`)
	turnTill(t, z, `n == 1`)
	z.Settle(testText, 400, 300, 200*time.Millisecond)
	if v := eval(t, z, `r.join()`); v != "js,micro,load foo,msg" {
		t.Error(v)
	}
}

// A message sent to a frame as its first page loads reaches it.
func TestMessageAsFrameLoads(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var r = [], i = document.createElement("iframe");
i.onload = () => { r.push("load"); i.contentWindow.postMessage(1, "*"); };
function go() {
  i.src = "javascript:'<script>onmessage=e=>parent.r.push(\"got \"+e.data+document.readyState);parent.r.push(\"ran\")<\/script>'";
  document.body.append(i);
}
</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `go(); 0`)
	turnTill(t, z, `r.length == 3`)
	if v := eval(t, z, `r + " " + (i.contentWindow.performance.getEntriesByType("navigation")[0].domContentLoadedEventStart > 0)`); v != "ran,load,got 1complete true" {
		t.Error(v)
	}
}
