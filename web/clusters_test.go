package web

import (
	"net/http"
	"testing"
)

// What doesn't leave its agent cluster, how workers' errors are told of,
// and a service worker's messages in the order they were posted, as
// Chrome has them.
func TestAgentClusters(t *testing.T) {
	js := http.Header{"Content-Type": {"text/javascript"}}
	z := scripted(t, &site{
		pages: map[string]string{
			"https://e.com/": `<!doctype html><title>x</title><iframe></iframe>`,
			"https://e.com/shared.js": `const once = 1; onconnect = e => { var p = e.ports[0];
				p.onmessageerror = x => p.postMessage("error " + x.data);
				p.onmessage = x => p.postMessage("got " + x.data + " " + typeof VideoFrame); };`,
			"https://e.com/bad.js":   `1 + ;`,
			"https://e.com/throw.js": `throw new Error("x")`,
			"https://e.com/sw.js": `var port, l = []; onmessage = e => { if (e.data.port) port = e.data.port; else if (e.data.end) port.postMessage(l.join("")); else l.push(e.data.n); };
				oninstall = e => e.waitUntil(new Promise(y => setTimeout(y, 50)));`,
		},
		heads: map[string]http.Header{"https://e.com/shared.js": js, "https://e.com/bad.js": js, "https://e.com/throw.js": js, "https://e.com/sw.js": js},
	}, "https://e.com/")
	z.EvalScript(`var out = "", log = s => { out += s + "\n"; };
var failed = (C, u, o) => new Promise(y => { new C(u, o).onerror = e => { e.preventDefault(); y(e.constructor.name); }; });
(async () => {
	var w = new SharedWorker("shared.js"), heard = [], c = document.createElement("canvas"); c.width = c.height = 1;
	var all = new Promise(y => { w.port.onmessage = e => { heard.push(e.data); if (heard.length === 3) y(); }; });
	w.port.postMessage(new VideoFrame(c, { timestamp: 1 }));
	w.port.postMessage(new EncodedVideoChunk({ type: "key", timestamp: 1, data: new Uint8Array(2) }));
	w.port.postMessage(1);
	await all; log(heard);
	log([await failed(Worker, "bad.js"), await failed(Worker, "bad.js", { type: "module" }), await failed(Worker, "throw.js", { type: "module" }), await failed(SharedWorker, "bad.js")]);
	var chunk = structuredClone(new EncodedAudioChunk({ type: "key", timestamp: 7, data: new Uint8Array([1, 2]) }));
	log([chunk, chunk.timestamp, chunk.byteLength]);
	var f = document.querySelector("iframe").contentWindow;
	try { f.postMessage(() => 1, "*"); } catch (e) { log(["realm", e instanceof DOMException, e instanceof f.DOMException, e.name]); }
	var r = await navigator.serviceWorker.register("sw.js"), ch = new MessageChannel(), sw = r.installing;
	var got = new Promise(y => { ch.port1.onmessage = e => y(e.data); });
	sw.postMessage({ port: ch.port2 }, [ch.port2]);
	for (var n = 0; n < 10; n++) sw.postMessage({ n });
	sw.postMessage({ end: true });
	log(await got);
	log("done");
})().catch(e => { log("" + e); log("done"); });`)
	turnTill(t, z, `out.endsWith("done\n")`)
	want := `error null,error null,got 1 undefined
ErrorEvent,Event,ErrorEvent,Event
[object EncodedAudioChunk],7,2
realm,false,true,DataCloneError
0123456789
done
`
	if got := eval(t, z, `out`); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
