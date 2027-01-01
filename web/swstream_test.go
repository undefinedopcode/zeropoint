package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// swPage is a site whose page registers sw.js, and (reloaded) is its.
func swPage(t *testing.T, host, sw string, more map[string]string) (*site, *Zero) {
	t.Helper()
	s := &site{pages: map[string]string{host: `<body>hi</body>`, host + "sw.js": sw}, heads: map[string]http.Header{host + "sw.js": {"Content-Type": {"text/javascript"}}}}
	for k, v := range more {
		s.pages[k] = v
		if strings.HasSuffix(k, ".js") {
			s.heads[k] = http.Header{"Content-Type": {"text/javascript"}}
		}
	}
	z := scripted(t, s, host)
	eval(t, z, `var log = []; navigator.serviceWorker.addEventListener("controllerchange", () => log.push("controlled")); navigator.serviceWorker.register("/sw.js"); 1`)
	waitJS(t, z, `log.includes("controlled")`)
	return s, z
}

const swClaims = `oninstall = () => skipWaiting(); onactivate = e => e.waitUntil(clients.claim());`

// An answer's stream comes to the page as the worker gives it, and the
// page's losing interest in it is told to the worker.
func TestServiceWorkerStreams(t *testing.T) {
	_, z := swPage(t, "https://streams.test/", swClaims+`
		var go, gone = "";
		onmessage = e => e.data === "go" ? go() : e.source.postMessage(gone);
		onfetch = e => {
			if (e.request.url.endsWith("/slow")) e.respondWith(new Response(new ReadableStream({
				start(c) { c.enqueue(new TextEncoder().encode("one ")); go = () => { c.enqueue(new TextEncoder().encode("two")); c.close(); }; }
			})));
			if (e.request.url.endsWith("/endless")) e.respondWith(new Response(new ReadableStream({
				pull(c) { c.enqueue(new Uint8Array(65536)); }, cancel(why) { gone = why.name; }
			}), { statusText: "Fine" }));
		};`, nil)
	eval(t, z, `var got = ""; (async () => {
		var d = new TextDecoder(), r = (await fetch("/slow")).body.getReader(), x;
		x = await r.read(); got += d.decode(x.value);
		navigator.serviceWorker.controller.postMessage("go");
		while (!(x = await r.read()).done) got += d.decode(x.value);
		got += ".";
		var q = await fetch("/endless"); got += q.statusText + q.redirected + q.type;
		r = q.body.getReader(); await r.read(); await r.cancel();
		navigator.serviceWorker.onmessage = e => { if (e.data) got += " " + e.data; };
		setInterval(() => navigator.serviceWorker.controller.postMessage("gone?"), 20);
	})(); 1`)
	waitJS(t, z, `got.includes("Abort")`)
	if g := eval(t, z, `got.split(" ").slice(0, 3).join(" ")`); g != "one two.Finefalsebasic AbortError" {
		t.Errorf("got %q", g)
	}
}

// What a worker imports is kept with it, and a change to it is an update.
func TestServiceWorkerImports(t *testing.T) {
	for _, kind := range []string{"classic", "module"} {
		t.Run(kind, func(t *testing.T) {
			sw, lib := `importScripts("lib.js");`, `var v = "one";`
			if kind == "module" {
				sw, lib = `import { v } from "./lib.js";`, `export var v = "one";`
			}
			host := "https://" + kind + ".com/"
			s := &site{pages: map[string]string{host: "hi", host + "sw.js": sw + `oninstall = () => skipWaiting(); onmessage = e => e.source.postMessage(v);`, host + "lib.js": lib},
				heads: map[string]http.Header{host + "sw.js": {"Content-Type": {"text/javascript"}}, host + "lib.js": {"Content-Type": {"text/javascript"}}}}
			z := scripted(t, s, host)
			eval(t, z, `var r, got = [], found = 0; navigator.serviceWorker.onmessage = e => got.push(e.data);
				navigator.serviceWorker.register("/sw.js", {type: "`+kind+`"}).then(x => { r = x; }); 1`)
			waitJS(t, z, `!!(r && r.active && r.active.state === "activated")`)
			eval(t, z, `r.addEventListener("updatefound", () => found++); r.update().then(() => got.push("same")); 1`)
			waitJS(t, z, `got.length === 1`)
			s.mu.Lock()
			s.pages[host+"lib.js"] = strings.Replace(lib, "one", "two", 1)
			s.mu.Unlock()
			eval(t, z, `var was = r.active; r.active.postMessage(""); 1`) // (still the one it was installed with)
			waitJS(t, z, `got.length === 2`)
			eval(t, z, `r.update(); 1`)
			waitJS(t, z, `found === 1 && r.active !== was && r.active.state === "activated"`)
			eval(t, z, `r.active.postMessage(""); 1`)
			waitJS(t, z, `got.length === 3`)
			if g := eval(t, z, `got.join()`); g != "same,one,two" {
				t.Errorf("got %s", g)
			}
		})
	}
}

// Messages sent to a page before its document's parsed come once it is;
// a fetch event says what the request is.
func TestServiceWorkerRequest(t *testing.T) {
	_, z := swPage(t, "https://requests.test/", swClaims+`onfetch = e => { var q = e.request; if (q.url.includes("/x")) e.respondWith(Response.json(
		[q.headers.get("accept"), q.headers.has("origin"), q.cache, q.credentials, q.mode, q.keepalive, q.referrer, q.referrerPolicy])); };`, nil)
	eval(t, z, `var got = ""; fetch("/x", {cache: "no-store", credentials: "omit", referrerPolicy: "origin", keepalive: true}).then(r => r.json()).then(j => { got = j.join(); }); 1`)
	waitJS(t, z, `got !== ""`)
	if g := eval(t, z, `got`); g != "*/*,false,no-store,omit,cors,true,https://requests.test/,origin" {
		t.Errorf("got %s", g)
	}
}

func TestCacheEmptyBodies(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://caches.com/": "hi"}}, "https://caches.com/")
	eval(t, z, `var got = ""; (async () => {
		var c = await caches.open("a"); await c.put("/x", new Response(null)); await c.put("/y", new Response(""));
		got = (await c.matchAll()).length + " " + await c.delete().catch(e => e.name) + " " + await caches.open().catch(e => e.name);
	})().catch(e => { got = String(e); }); 1`)
	waitJS(t, z, `got !== ""`)
	if g := eval(t, z, `got`); g != "2 TypeError TypeError" {
		t.Errorf("got %s", g)
	}
}

// A redirected style sheet's addresses, and its imports', are by where it
// came from.
func TestSheetRedirected(t *testing.T) {
	s := &site{pages: map[string]string{"https://sheets.test/": `<link rel=stylesheet href="/latest.css"><p id=p>x</p>`,
		"https://sheets.test/v2/main.css": `@import "more.css"; p { background-image: url(a.png) }`, "https://sheets.test/v2/more.css": `p { width: 77px }`}}
	f := FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		if r.URL.Path != "/latest.css" {
			return s.Fetch(ctx, r)
		}
		q := *r
		q.URL, _ = url.Parse("https://sheets.test/v2/main.css")
		resp, err := s.Fetch(ctx, &q)
		if err == nil {
			resp.URL = q.URL
		}
		return resp, err
	})
	z := scripted(t, s, "https://sheets.test/", func(o *ZeroOptions) { o.Fetcher = f })
	z.WaitLoaded(5 * time.Second)
	if g := eval(t, z, `var c = getComputedStyle(p); c.width + c.backgroundImage + document.styleSheets[0].href`); g != `77pxurl("https://sheets.test/v2/a.png")https://sheets.test/latest.css` {
		t.Errorf("got %s", g)
	}
}
