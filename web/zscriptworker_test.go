package web

import (
	"strings"
	"testing"
	"time"
)

// workerSite is a page and the scripts its workers run.
func workerSite(page string) *site {
	return &site{pages: map[string]string{
		"https://e.com/": page,
		"https://e.com/w.js": `
			importScripts("lib.js");
			var scope = [typeof window, typeof document, typeof Node, typeof localStorage, typeof alert,
				self === globalThis, self instanceof WorkerGlobalScope, self instanceof DedicatedWorkerGlobalScope,
				Object.prototype.toString.call(self), location.href, location instanceof WorkerLocation, name,
				typeof fetch, typeof setTimeout, typeof importScripts, typeof TextDecoder, typeof crypto.subtle,
				typeof Worker, typeof WorkerNavigator, typeof navigator.userAgent].join(",");
			onmessage = function (e) {
				var d = e.data;
				if (d === "scope") postMessage(scope);
				else if (d === "lib") postMessage(libValue);
				else if (d && d.buf) { var u = new Uint8Array(d.buf); postMessage({sum: u.reduce(function (a, b) { return a + b; }, 0), len: d.buf.byteLength}); }
				else if (d && d.port) { d.port.onmessage = function (m) { d.port.postMessage("port got " + m.data); }; }
				else if (d === "throw") { setTimeout(function () { throw new Error("boom"); }); }
				else if (d === "fetch") { fetch("/data.json").then(function (r) { return r.json(); }).then(function (j) { postMessage("fetched " + j.x); }); }
				else if (d === "close") { postMessage("closing"); close(); postMessage("after close"); setTimeout(function () { postMessage("timer after close"); }); }
				else if (d === "spin") { postMessage("spinning"); for (;;) {} }
				else postMessage("echo " + JSON.stringify(d));
			};`,
		"https://e.com/lib.js":    `var libValue = "from lib";`,
		"https://e.com/data.json": `{"x": 42}`,
		"https://e.com/mod.js":    `import { twice } from "./dep.js"; self.onmessage = function (e) { postMessage(twice(e.data) + " " + typeof importScripts); };`,
		"https://e.com/dep.js":    `export function twice(x) { return x * 2; }`,
		"https://e.com/bad.js":    `syntax error here(`,
	}}
}

func TestWorkers(t *testing.T) {
	s := workerSite(`<script>
		var log = [];
		function on(w, tag) {
			w.onmessage = function (e) { log.push(tag + ":" + (typeof e.data === "object" ? JSON.stringify(e.data) : e.data)); };
			w.onerror = function (e) { log.push(tag + " error:" + (e.message || e.type) + (e.lineno ? "@" + e.lineno : "")); };
			return w;
		}
		var w = on(new Worker("w.js", {name: "first"}), "w");
		w.postMessage("scope");
		w.postMessage("lib");
		w.postMessage({a: [1, 2], m: new Map([["k", 1]])});
		var buf = new Uint8Array([1, 2, 3, 4]).buffer;
		w.postMessage({buf: buf}, [buf]);
		var detached = buf.byteLength;
		var ch = new MessageChannel();
		ch.port1.onmessage = function (e) { log.push("port:" + e.data); };
		w.postMessage({port: ch.port2}, [ch.port2]);
		ch.port1.postMessage("hi");
		w.postMessage("fetch");
		w.postMessage("throw");

		var mod = on(new Worker("mod.js", {type: "module"}), "mod");
		mod.postMessage(21);

		var blob = new Blob(["onmessage = function (e) { postMessage('blob ' + e.data + ' ' + location.protocol); };"], {type: "text/javascript"});
		var bw = on(new Worker(URL.createObjectURL(blob)), "blob");
		bw.postMessage("hi");

		var dw = on(new Worker("data:text/javascript,postMessage('data says ' + self.origin)"), "data");

		var bad = on(new Worker("bad.js"), "bad");
		var missing = on(new Worker("nope.js"), "missing");

		var cross = "none";
		try { new Worker("https://other.com/w.js"); } catch (e) { cross = e.name; }
	</script>`)
	z := scripted(t, s, "https://e.com/")
	want := []string{
		"w:undefined,undefined,undefined,undefined,undefined,true,true,true,[object DedicatedWorkerGlobalScope],https://e.com/w.js,true,first,function,function,function,function,object,function,function,string",
		"w:from lib",
		`w:echo {"a":[1,2],"m":{}}`,
		`w:{"sum":10,"len":4}`,
		"port:port got hi",
		"w:fetched 42",
		"w error:Uncaught Error: boom@14",
		"mod:42 function",
		"blob:blob hi blob:",
		"data:data says null",
		"bad error:Uncaught SyntaxError: Unexpected identifier",
		"missing error:error",
	}
	waitJS(t, z, `log.length >= `+itoa(len(want)))
	got := eval(t, z, `log.join("\n")`)
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
	if v := eval(t, z, `detached`); v != "0" {
		t.Errorf("the transferred buffer has %s bytes here", v)
	}
	if v := eval(t, z, `cross`); v != "SecurityError" {
		t.Errorf("a worker of another origin: %s", v)
	}
	// Its console lines are the page's, marked as the worker's.
	var seen bool
	for _, l := range z.ConsoleSince(0) {
		if l.Frame == "https://e.com/w.js" && strings.Contains(l.Text, "boom") {
			seen = true
		}
	}
	if !seen {
		t.Error("the worker's error isn't in the page's console")
	}
}

// close() stops a worker after what it's running (what it sent first
// still arrives); terminate() stops one that never stops.
func TestWorkerCloseAndTerminate(t *testing.T) {
	s := workerSite(`<script>
		var log = [];
		var w = new Worker("w.js");
		w.onmessage = function (e) { log.push(e.data); };
		w.postMessage("close");
		w.postMessage("later");
		var spin = new Worker("w.js");
		spin.onmessage = function (e) { log.push(e.data); if (e.data === "spinning") { spin.terminate(); log.push("terminated"); } };
		spin.postMessage("spin");
	</script>`)
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.indexOf("terminated") >= 0 && log.indexOf("after close") >= 0`)
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	got := eval(t, z, `log.join(",")`)
	if strings.Contains(got, "timer after close") || strings.Contains(got, "echo") {
		t.Errorf("a closed worker went on: %s", got)
	}
	// The spinning worker's runtime was interrupted: its goroutine ends.
	for _, w := range z.js.workers {
		if w.obj != nil && !w.isGone() {
			t.Error("a worker's still running")
		}
	}
}

// A worker the page's runtime closing takes with it.
func TestWorkersEndWithThePage(t *testing.T) {
	s := workerSite(`<script>var w = new Worker("w.js"); w.postMessage("spin");</script>`)
	z := scripted(t, s, "https://e.com/")
	var ws []*worker
	for _, w := range z.js.workers {
		ws = append(ws, w)
	}
	z.closeScripts()
	deadline := time.Now().Add(2 * time.Second)
	for _, w := range ws {
		for !w.isGone() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if !w.isGone() {
			t.Error("a worker outlived its page")
		}
	}
}

// Blob URLs: fetch and scripts load them; revoked, they're gone.
func TestBlobURLs(t *testing.T) {
	z := scripted(t, onePage(`<script>
		var log = [];
		var u = URL.createObjectURL(new Blob(["héllo"], {type: "text/plain"}));
		fetch(u).then(function (r) { return r.text(); }).then(function (t) {
			log.push(t);
			URL.revokeObjectURL(u);
			return fetch(u);
		}).catch(function (e) { log.push(e.name); });
		var s = document.createElement("script");
		s.src = URL.createObjectURL(new Blob(["log.push('script ran')"]));
		document.head.appendChild(s);
	</script>`), "https://e.com/")
	waitJS(t, z, `log.length >= 3`)
	got := eval(t, z, `[u.slice(0, 19), log.sort().join(",")].join(" ")`)
	if got != "blob:https://e.com/ TypeError,héllo,script ran" {
		t.Errorf("got %s", got)
	}
}

// TestWorkerMatchesWindow checks that a worker says what its window does
// of the device, as fingerprinting pages compare: navigator's memory,
// storage and connection, fonts and FontFace, Notification, and canvas
// text; and that its navigator is a WorkerNavigator's.
func TestWorkerMatchesWindow(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var out = null, win = null, log = [];
var src = `+"`"+`
async function probe() {
  const q = (await navigator.storage.estimate()).quota;
  const c = navigator.connection;
  const x = new OffscreenCanvas(100, 50).getContext("2d");
  x.font = "14px sans-serif";
  const f = await new FontFace("Some Font", 'local("Some Font")').load().then(f => f.family, () => "rejected");
  const ua = await navigator.userAgentData.getHighEntropyValues(["fullVersionList"]);
  return [navigator.deviceMemory, navigator.appCodeName, q > 0, c.effectiveType, typeof c.rtt, typeof c.downlink, c.saveData,
    x.measureText("mwmwm").width, typeof (self.document ? document : self).fonts.check, f, typeof Notification.permission,
    JSON.stringify(ua.fullVersionList.map(b => Object.keys(b)))].join();
}
`+"`"+`;
eval(src); probe().then(r => win = r, e => log.push("window: " + e));
var w = new Worker(URL.createObjectURL(new Blob([src + `+"`"+`probe().then(r => postMessage([r, String(navigator), "plugins" in navigator, "geolocation" in navigator, "cookieEnabled" in navigator, typeof Notification.requestPermission, isSecureContext].join(" ")))`+"`"+`])));
w.onmessage = e => out = e.data;
w.onerror = e => log.push("worker: " + e.message);
</script>`), "https://e.com/")
	waitJS(t, z, `out !== null && win !== null`)
	w := eval(t, z, `win`)
	if strings.Count(w, ",") < 11 || !strings.Contains(w, ",Mozilla,true,") || strings.HasPrefix(w, ",") {
		t.Fatalf("window: %s", w)
	}
	want := w + " [object WorkerNavigator] false false false undefined true"
	if got := eval(t, z, `out`); got != want {
		t.Errorf("worker:\n got  %s\n want %s", got, want)
	}
}
