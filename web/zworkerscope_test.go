package web

import (
	"testing"
	"time"
)

// A worker's global scope has its members where Chrome's has them, keeps
// its prototypes, and has animation frames.
func TestWorkerGlobals(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<script>var log = []; var w = new Worker("w.js", {name: "n"}); w.onmessage = e => log.push(e.data)</script>`,
		"https://e.com/w.js": `
var r = [], own = (o, k) => { var d = Object.getOwnPropertyDescriptor(o, k); return d ? (d.get ? "g" : "") + (d.set ? "s" : "") + ("value" in d ? "v" : "") + (d.enumerable ? "e" : "") : "-" };
var D = DedicatedWorkerGlobalScope.prototype, W = WorkerGlobalScope.prototype;
r.push(["name", "onmessage", "postMessage", "close", "requestAnimationFrame"].map(k => own(self, k) + own(D, k)).join());
r.push(["self", "location", "navigator", "origin", "fetch", "indexedDB", "performance"].map(k => own(W, k) + own(self, k)).join());
var t = f => { try { return f() } catch (e) { return e.message } };
r.push(t(() => W.self), t(() => WorkerLocation.prototype.href), t(() => WorkerNavigator.prototype.userAgent), t(() => Object.setPrototypeOf(self, {})));
r.push(name, (name = "m", name), t(() => atob()), t(() => postMessage()), own(WorkerNavigator.prototype, "userAgent"));
var n = 0, gone = requestAnimationFrame(() => r.push("cancelled one ran"));
cancelAnimationFrame(gone);
requestAnimationFrame(function f(at) {
  if (++n < 3) return requestAnimationFrame(f);
  r.push("frames " + (at <= performance.now()));
  postMessage(r.join("|"));
});`,
	}}, "https://e.com/")
	for end := time.Now().Add(5 * time.Second); eval(t, z, `log.length`) == "0" && time.Now().Before(end); {
		z.Settle(testText, 400, 300, 50*time.Millisecond)
	}
	want := "gse-,gse-,ve-,ve-,ve-|ge-,ge-,ge-,gse-,ve-,ge-,gse-|Illegal invocation|Illegal invocation|Illegal invocation|Immutable prototype object '#<DedicatedWorkerGlobalScope>' cannot have their prototype set|n|m|" +
		"Failed to execute 'atob' on 'WorkerGlobalScope': 1 argument required, but only 0 present.|Failed to execute 'postMessage' on 'DedicatedWorkerGlobalScope': 1 argument required, but only 0 present.|ge|frames true"
	if got := eval(t, z, `log.join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
