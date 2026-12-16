package web

import (
	"strings"
	"testing"
)

// A service worker: registered, it installs (filling a cache), activates
// and claims its page; then it answers the page's requests (from the
// cache, made up, or not at all: the network's), its messages, and a
// new page's navigation in its scope; unregistered, it goes.
// (Registrations are the process's: each test has its own origin.)
func TestServiceWorker(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://sw1.test/": `<!doctype html><script>var log = [], states = [];
navigator.serviceWorker.onmessage = e => log.push(e.data + " from " + (e.source === navigator.serviceWorker.controller));
navigator.serviceWorker.register("sw.js").then(r => {
  log.push("reg " + r.scope + " " + (r.installing && r.installing.state));
  r.installing.onstatechange = e => states.push(e.target.state);
  return navigator.serviceWorker.ready;
}).then(r => log.push("ready " + r.active.state + " " + r.active.scriptURL), e => log.push("error " + e));
</script>`,
		"https://sw1.test/sw.js": `
self.addEventListener("install", e => e.waitUntil(caches.open("v1").then(c => c.put("/hello", new Response("cached hello", {headers: {"content-type": "text/plain"}})))));
self.addEventListener("activate", e => e.waitUntil(clients.claim()));
self.addEventListener("fetch", e => {
  const p = new URL(e.request.url).pathname;
  if (p === "/hello") e.respondWith(caches.match(e.request));
  else if (p === "/made") e.respondWith(e.request.text().then(b => new Response("made " + e.request.method + " " + b + " " + e.request.mode)));
  else if (p === "/page2") e.respondWith(new Response("<!doctype html><title>from the worker</title><script>var mode = '" + e.request.mode + "', rc = '" + e.resultingClientId + "'.length</script>", {headers: {"content-type": "text/html"}}));
});
self.addEventListener("message", e => e.source.postMessage("echo " + e.data + " " + String(self).slice(8, -1) + " " + typeof postMessage + " " + typeof XMLHttpRequest + " " + typeof skipWaiting));
`,
		"https://sw1.test/other": "network",
	}}
	z := scripted(t, s, "https://sw1.test/")
	waitJS(t, z, `log.length >= 2`)
	if got := eval(t, z, `log.join("|")`); got != "reg https://sw1.test/ installing|ready activated https://sw1.test/sw.js" {
		t.Fatalf("log: %s", got)
	}
	waitJS(t, z, `navigator.serviceWorker.controller !== null && states.length === 3`)
	if got := eval(t, z, `states.join()`); got != "installed,activating,activated" {
		t.Errorf("states: %s", got)
	}
	eval(t, z, `log = [];
Promise.all([fetch("/hello").then(r => r.text().then(t => t + " " + r.headers.get("content-type"))),
  fetch("/made", {method: "POST", body: "x=1"}).then(r => r.text()),
  fetch("/other").then(r => r.text()),
  caches.keys().then(k => k.join())]).then(a => log.push(a.join("|")), e => log.push("error " + e));
navigator.serviceWorker.controller.postMessage("hi");`)
	waitJS(t, z, `log.length >= 2`)
	got := eval(t, z, `log.sort().join("\n")`)
	want := "cached hello text/plain|made POST x=1 cors|network|v1\necho hi ServiceWorkerGlobalScope undefined undefined function from true"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// A new page in its scope: the worker answers its navigation, and
	// controls it.
	z2 := scripted(t, s, "https://sw1.test/page2")
	if got := eval(t, z2, `[document.title, mode, rc, navigator.serviceWorker.controller && navigator.serviceWorker.controller.state].join()`); got != "from the worker,navigate,36,activated" {
		t.Errorf("page2: %s", got)
	}

	eval(t, z, `log = [];
navigator.serviceWorker.getRegistration().then(r => r.unregister()).then(ok => navigator.serviceWorker.getRegistrations().then(rs => log.push(ok + " " + rs.length)));`)
	waitJS(t, z, `log.length >= 1`)
	if got := eval(t, z, `log.join()`); got != "true 0" {
		t.Errorf("unregister: %s", got)
	}
}

// What register() refuses: another origin's script, a scope above the
// script's directory, a script that isn't JavaScript, one that throws.
func TestServiceWorkerRefused(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://sw2.test/": `<!doctype html><script>var log = [];
function reg(u, o) { return navigator.serviceWorker.register(u, o).then(r => "ok " + r.scope, e => e.name); }
Promise.all([reg("https://other.test/sw.js"), reg("/a/sw.js", {scope: "/"}), reg("/page.json"), reg("/throws.js"), reg("/none.js"),
  reg("/a/sw.js", {type: "x"})]).then(a => log.push(a.join()));
</script>`,
		"https://sw2.test/a/sw.js":   ``,
		"https://sw2.test/page.json": `{}`,
		"https://sw2.test/throws.js": `throw new Error("no")`,
	}}
	z := scripted(t, s, "https://sw2.test/")
	waitJS(t, z, `log.length >= 1`)
	if got := eval(t, z, `log.join()`); got != "SecurityError,SecurityError,SecurityError,TypeError,TypeError,TypeError" {
		t.Errorf("got %s", got)
	}
	if got := eval(t, z, `[typeof caches, typeof CacheStorage, typeof ServiceWorkerContainer, String(navigator.serviceWorker)].join()`); !strings.HasPrefix(got, "object,function,function,[object ServiceWorkerContainer]") {
		t.Errorf("globals: %s", got)
	}
}

// Cache Storage, in a window: put, match (with its query options),
// matchAll, keys, delete.
func TestCacheStorage(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://cs.test/": `<!doctype html><script>var out = null;
(async () => {
  const c = await caches.open("a");
  await c.put("/x?q=1", new Response("one"));
  await c.put(new Request("/y"), new Response("two", {status: 201, headers: {"x-h": "v"}}));
  const r = [];
  r.push(await (await c.match("/x?q=1")).text());
  r.push(await c.match("/x") === undefined);
  r.push(await (await c.match("/x", {ignoreSearch: true})).text());
  const y = await caches.match("/y");
  r.push(y.status + " " + y.headers.get("x-h") + " " + y.url);
  r.push((await c.matchAll()).length);
  r.push((await c.keys()).map(q => q.url).join(" "));
  r.push(await c.delete("/y"), await c.delete("/y"));
  r.push(await c.put("/z", new Response("z", {status: 206})).then(() => "put", e => e.name));
  r.push(await c.put(new Request("/z", {method: "POST"}), new Response("z")).then(() => "put", e => e.name));
  r.push((await caches.keys()).join(), await caches.has("a"), await caches.delete("a"), await caches.has("a"));
  out = r.join("|");
})().catch(e => out = "error " + e);
</script>`}}, "https://cs.test/")
	waitJS(t, z, `out !== null`)
	want := "one|true|one|201 v |2|https://cs.test/x?q=1 https://cs.test/y|true|false|TypeError|TypeError|a|true|true|false"
	if got := eval(t, z, `out`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A navigation a service worker passes through (fetch(event.request))
// goes as the navigation (its mode, destination and referrer), and one
// it answers with navigation preload's response is that response.
func TestServiceWorkerNavigation(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://sw3.test/": `<!doctype html><script>var log = [];
navigator.serviceWorker.register("sw.js").then(() => navigator.serviceWorker.ready).then(r => log.push("ready"), e => log.push("error " + e));
</script>`,
		"https://sw3.test/sw.js": `
self.addEventListener("activate", e => e.waitUntil(registration.navigationPreload.enable().then(() => registration.navigationPreload.setHeaderValue("yes"))
  .then(() => registration.navigationPreload.getState()).then(s => self.state = s.enabled + " " + s.headerValue)));
self.addEventListener("fetch", e => {
  const p = new URL(e.request.url).pathname;
  if (p === "/pass") e.respondWith(fetch(e.request));
  else if (p === "/pre") e.respondWith(e.preloadResponse.then(r => r || new Response("no preload")));
});`,
		"https://sw3.test/pass": `<!doctype html><title>passed</title><script></script>`,
		"https://sw3.test/pre":  `<!doctype html><title>preloaded</title><script></script>`,
	}}
	z := scripted(t, s, "https://sw3.test/")
	waitJS(t, z, `log.length >= 1`)
	if got := eval(t, z, `log.join()`); got != "ready" {
		t.Fatalf("log: %s", got)
	}
	z2 := scripted(t, s, "https://sw3.test/pass")
	if got := eval(t, z2, `document.title`); got != "passed" {
		t.Errorf("pass: %s", got)
	}
	z3 := scripted(t, s, "https://sw3.test/pre")
	if got := eval(t, z3, `document.title`); got != "preloaded" {
		t.Errorf("pre: %s", got)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var pass, pre []string
	for _, r := range s.asked {
		switch r.URL.Path {
		case "/pass":
			pass = append(pass, r.Mode+" "+r.Dest)
		case "/pre":
			pre = append(pre, r.Mode+" "+r.Dest+" "+r.Header.Get("Service-Worker-Navigation-Preload"))
		}
	}
	if strings.Join(pass, ",") != "navigate document,navigate document" { // (preload's, and its own)
		t.Errorf("pass asked: %q", pass)
	}
	if strings.Join(pre, ",") != "navigate document yes" {
		t.Errorf("pre asked: %q", pre)
	}
}

// A frame in a worker's scope: its navigation's fetch event, answered a
// while later, can message the client it's making (clients.get waits for
// its document), and the frame loads.
func TestServiceWorkerFrame(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://sw4.test/": `<!doctype html><script>var log = [], t0;
navigator.serviceWorker.register("sw.js", {scope: "frame.html"}).then(r => new Promise(res => {
  const w = r.installing; w.onstatechange = () => w.state === "activated" && res();
})).then(() => {
  t0 = Date.now();
  const f = document.createElement("iframe");
  f.src = "frame.html";
  f.onload = () => log.push("loaded " + (Date.now() - t0 < 1500) + " " + f.contentWindow.messageData);
  document.body.appendChild(f);
}, e => log.push("error " + e));
</script>`,
		"https://sw4.test/sw.js": `
self.addEventListener("fetch", e => {
  if (!e.resultingClientId) return;
  e.respondWith(new Promise(async resolve => {
    const c = await clients.get(e.resultingClientId);
    if (c) c.postMessage(7);
    setTimeout(() => resolve(fetch(e.request)), 300);
  }));
});`,
		"https://sw4.test/frame.html": `<!doctype html><script>var messageData; navigator.serviceWorker.onmessage = e => messageData = e.data;</script>`,
	}}
	z := scripted(t, s, "https://sw4.test/")
	waitJS(t, z, `log.length >= 1`)
	if got := eval(t, z, `log.join()`); got != "loaded true 7" {
		t.Errorf("got %s", got)
	}
}
