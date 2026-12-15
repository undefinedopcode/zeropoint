package web

import (
	"testing"
	"time"
)

// A shared worker: windows of an origin that ask for the same script and
// name share one (it counts their connections); another name is
// another; its scope has onconnect and no postMessage; it ends with the
// last window using it.
func TestSharedWorker(t *testing.T) {
	page := `<!doctype html><script>var log = [];
function use(name) {
  var w = new SharedWorker("sw.js", name);
  w.port.onmessage = function (e) { log.push(e.data); };
  w.onerror = function () { log.push("error"); };
  w.port.postMessage("hello");
  return w;
}</script>`
	s := &site{pages: map[string]string{
		"https://e.com/": page, "https://e.com/2": page,
		"https://e.com/sw.js": `var n = 0;
onconnect = function (e) {
  n++;
  var p = e.ports[0];
  p.onmessage = function (m) { p.postMessage(m.data + " " + n + " " + name + " " + (e.source === p) + " " + (typeof postMessage) + " " + String(self).slice(8, -1)); };
};`}}
	a := scripted(t, s, "https://e.com/")
	b := scripted(t, s, "https://e.com/2")
	eval(t, a, `use("x")`)
	waitJS(t, a, "log.length === 1")
	eval(t, b, `use("x"); use("y")`)
	waitJS(t, b, "log.length === 2")
	if got := eval(t, a, `log.join()`); got != "hello 1 x true undefined SharedWorkerGlobalScope" {
		t.Errorf("a: %s", got)
	}
	if got := eval(t, b, `log.sort().join()`); got != "hello 1 y true undefined SharedWorkerGlobalScope,hello 2 x true undefined SharedWorkerGlobalScope" {
		t.Errorf("b: %s", got)
	}
	if got := eval(t, a, `[typeof SharedWorker, String(new SharedWorker("sw.js", "x"))].join()`); got != "function,[object SharedWorker]" {
		t.Errorf("a: %s", got)
	}
	// The workers go when the last window using them does.
	var ws []*worker
	for w := range b.js.sharedUsed {
		ws = append(ws, w)
	}
	a.closeScripts()
	for _, w := range ws {
		if w.isGone() {
			t.Error("a shared worker ended with a window still using it")
		}
	}
	b.closeScripts()
	deadline := time.Now().Add(2 * time.Second)
	for _, w := range ws {
		for !w.isGone() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !w.isGone() {
			t.Error("a shared worker outlived its windows")
		}
	}
}
