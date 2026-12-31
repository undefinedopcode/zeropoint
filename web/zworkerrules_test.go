package web

import (
	"net/http"
	"testing"
)

// Workers' scripts as Chrome takes them: errors that nobody handles go to
// the owner's window, importScripts refuses what's no script, a shared
// worker asked for differently is refused, and timers count from 1.
func TestWorkerRules(t *testing.T) {
	s := onePage(`<!doctype html><script>
var log = {}, n = 0;
function say(k, v) { log[k] = v; n++; }
window.onerror = function (m) { say("window", m); return true; };
new Worker("throws.js");
new Worker("imports.js").onmessage = function (e) { say("imports", e.data); };
new Worker("timer.js").onmessage = function (e) { say("timer", e.data); };
new SharedWorker("shared.js", "a").port.onmessage = function () {
  new SharedWorker("shared.js", { name: "a", credentials: "omit", type: "module" }).onerror = function (e) { say("shared", e.type); };
};
</script>`)
	js := http.Header{"Content-Type": {"text/javascript"}}
	s.pages["https://e.com/throws.js"] = `throw new Error("oops")`
	s.pages["https://e.com/imports.js"] = `try { importScripts("text.txt"); } catch (e) { postMessage(e.name); }`
	s.pages["https://e.com/text.txt"] = `1`
	s.pages["https://e.com/timer.js"] = `postMessage(setTimeout(function () {}, 1))`
	s.pages["https://e.com/shared.js"] = `onconnect = function (e) { e.ports[0].postMessage(1); }`
	s.heads = map[string]http.Header{"https://e.com/text.txt": {"Content-Type": {"text/plain"}}, "https://e.com/throws.js": js}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `n >= 4`)
	if got, want := eval(t, z, `JSON.stringify([log.window, log.imports, log.timer, log.shared])`), `["Uncaught Error: oops","NetworkError",1,"error"]`; got != want {
		t.Errorf("%s, not %s", got, want)
	}
}

// A frame's link to a data: address goes there; the page's wouldn't.
func TestDataLinkInFrame(t *testing.T) {
	s := onePage(`<!doctype html><iframe id=f src="in.html"></iframe><script>var got; onmessage = function (e) { got = e.data; };</script>`)
	s.pages["https://e.com/in.html"] = `<!doctype html><a id=a href="data:text/html,<script>parent.postMessage('there','*')</script>">x</a>`
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `f.contentDocument.getElementById("a") !== null`)
	eval(t, z, `f.contentDocument.getElementById("a").click()`)
	waitJS(t, z, `got === "there"`)
}

// Every name under localhost is as good as https.
func TestLocalhostNamesAreSecure(t *testing.T) {
	s := &site{pages: map[string]string{"http://a.localhost/": `<!doctype html>`, "http://a.test/": `<!doctype html>`}}
	for u, want := range map[string]string{"http://a.localhost/": "true", "http://a.test/": "false"} {
		if got := eval(t, scripted(t, s, u), `isSecureContext`); got != want {
			t.Errorf("%s: %s", u, got)
		}
	}
}

// Insets are said in pixels, of the box they're of.
func TestResolvedInsets(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>#c { position: relative; width: 200px; height: 100px; padding: 10px }</style>
<div id=c><div id=r style="position:relative;left:10%;top:10%"></div><div id=a style="position:absolute;left:10%;bottom:10%;width:20px;height:10px"></div><div id=n style="left:10%"></div></div>
<script>function q(e) { var s = getComputedStyle(e); return [s.top, s.right, s.bottom, s.left].join(" "); }</script>`), "https://e.com/")
	for id, want := range map[string]string{"r": "10px -20px -10px 20px", "a": "98px 178px 12px 22px", "n": "auto auto auto 10%"} {
		if got := eval(t, z, `q(document.getElementById("`+id+`"))`); got != want {
			t.Errorf("%s: %s, not %s", id, got, want)
		}
	}
}
