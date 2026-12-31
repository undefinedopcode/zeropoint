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

// A tab's history has 50 steps at most, its frames' with its own: the
// oldest go, at once for history's length and a task later for the
// Navigation API, as in Chrome.
func TestHistoryMost(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><body><p>x<script>var r = [], gone = 0; navigation.currentEntry.ondispose = () => gone++</script>`, "https://e.com/f": `<p>f<script>1</script>`}}
	z := scripted(t, s, "https://e.com/")
	z.Settle(testText, 400, 300, 200*time.Millisecond)
	if got := eval(t, z, `for (let i = 0; i < 60; i++) history.pushState(i, "", "#" + i); [history.length, navigation.entries().length, gone] + ""`); got != "50,61,0" {
		t.Error("just pushed:", got)
	}
	turnTill(t, z, `gone == 1`)
	if got := eval(t, z, `[history.length, navigation.entries().length, navigation.currentEntry.index, new URL(navigation.entries()[0].url).hash] + ""`); got != "50,50,49,#10" {
		t.Error("a task later:", got)
	}
	eval(t, z, `history.go(-49); 0`)
	turnTill(t, z, `location.hash == "#10"`)
	eval(t, z, `history.go(3); 0`)
	turnTill(t, z, `location.hash == "#13"`)
	if got := eval(t, z, `history.pushState(0, "", "#n"); history.length + ""`); got != "5" {
		t.Error("pushed from the middle:", got)
	}
	eval(t, z, `var f = document.createElement("iframe"), in_ = 0; f.onload = () => in_ = 1; f.src = "/f"; document.body.append(f); 0`)
	turnTill(t, z, `in_ == 1`)
	if got := eval(t, z, `for (let i = 0; i < 60; i++) f.contentWindow.history.pushState(i, "", "#f" + i); history.length + ""`); got != "50" {
		t.Error("with a frame's:", got)
	}
	turnTill(t, z, `navigation.entries().length == 1`)
	eval(t, z, `history.go(-49); 0`)
	turnTill(t, z, `f.contentWindow.location.hash == "#f10"`)
	if got := eval(t, z, `location.hash`); got != "#n" {
		t.Error("the page went too:", got)
	}
}

// A frame of another site may send the page it's in only to the page's
// own site, while the person's done nothing in it, as in Chrome.
func TestFrameSendsPage(t *testing.T) {
	for _, c := range [][2]string{
		{`top.location.replace("https://e.com/2")`, "gone"},
		{`top.location.href = "https://e.com/2"`, "gone"},
		{`top.location.replace("https://o.com/x")`, "SecurityError"},
		{`top.location.href = "javascript:1"`, "SecurityError"},
		{`parent.postMessage(open("https://o.com/x", "_top") === null ? "null" : "opened", "*")`, "null"},
		{`document.write("<a id=a target=_top href=https://e.com/2>"); a.click()`, "gone"},
		{`document.write("<a id=a target=_top href=https://o.com/x>"); a.click(); setTimeout(() => parent.postMessage("stays", "*"), 300)`, "stays"},
		{`document.write("<form id=a target=_top action=https://o.com/x>"); a.submit(); setTimeout(() => parent.postMessage("stays", "*"), 300)`, "stays"},
	} {
		s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><script>var r = ""; onmessage = e => r = e.data</script><iframe src="https://o.com/f"></iframe>`,
			"https://e.com/2": `<p>2<script>var r = "gone"</script>`, "https://o.com/x": `<p>x<script>var r = "elsewhere"</script>`,
			"https://o.com/f": `<script>try { ` + c[0] + ` } catch (e) { parent.postMessage(e.name, "*") }</script>`}}
		z := scripted(t, s, "https://e.com/")
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && eval(t, z, `r`) == ""; {
			z.Settle(testText, 400, 300, 50*time.Millisecond)
		}
		if got := eval(t, z, `r`); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
}

// Where history.go goes is settled as it's called: what's pushed right
// after doesn't change it, nor does it go to what a push took away.
func TestGoThenPush(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p>x`), "https://e.com/")
	z.Settle(testText, 400, 300, 200*time.Millisecond)
	for _, c := range [][3]string{
		{`for (const h of ["#a", "#b", "#c"]) location.hash = h; history.go(-1); history.pushState("p", "", "#p")`, "#b", "2"},
		{`history.go(-1); history.replaceState("q", "", "#q")`, "#a", "1"},
		{`history.go(1); history.pushState("s", "", "#s"); history.pushState("t", "", "#t")`, "#t", "3"},
		{`history.go(-1); history.go(-1)`, "#a", "1"},
	} {
		eval(t, z, c[0]+`; var told = 0; setTimeout(() => setTimeout(() => told = 1, 30), 30); 0`)
		turnTill(t, z, `told == 1`)
		if got := eval(t, z, `location.hash + " " + navigation.currentEntry.index`); got != c[1]+" "+c[2] {
			t.Errorf("%s: at %s, not %s %s", c[0], got, c[1], c[2])
		}
	}
}
