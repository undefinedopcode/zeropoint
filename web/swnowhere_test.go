package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A redirect that doesn't say where to is shown as it is, a service
// worker's answer or not (it was followed to itself, for ever).
func TestRedirectNowhere(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/sw.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`oninstall = () => skipWaiting();
				onactivate = e => e.waitUntil(registration.navigationPreload.enable().then(() => clients.claim()));
				onfetch = e => {
					let u = e.request.url;
					if (u.endsWith("manual")) e.respondWith(fetch(new Request(u, {redirect: "manual"})));
					if (u.endsWith("through")) e.respondWith(fetch(e.request));
					if (u.endsWith("preload")) e.respondWith(e.preloadResponse);
				};`))
		case "/nowhere":
			w.WriteHeader(302)
			w.Write([]byte("<p>here " + r.URL.RawQuery))
		default:
			w.Write([]byte(`<body><script>var log = []</script>`))
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	defer z.Close()
	z.Load(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/")
	z.WaitLoaded(3 * time.Second)
	z.Settle(testText, 500, 400, 100*time.Millisecond)
	eval(t, z, `function frame(s) {
			return new Promise(r => {
				let f = document.createElement("iframe");
				f.onload = () => r(f.contentDocument.body.textContent);
				f.src = s;
				document.body.append(f);
			});
		}
		(async () => {
			log.push(await frame("/nowhere?net"));
			let claimed = new Promise(r => navigator.serviceWorker.oncontrollerchange = r);
			await navigator.serviceWorker.register("/sw.js");
			await claimed;
			for (let w of ["manual", "through", "preload"]) log.push(await frame("/nowhere?" + w));
			log.push("end");
		})(); 1`)
	for range 300 {
		if strings.Contains(eval(t, z, `log.join()`), "end") {
			break
		}
		z.Settle(testText, 500, 400, 20*time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if g := eval(t, z, `log.join()`); g != "here net,here manual,here through,here preload,end" {
		t.Errorf("got %s", g)
	}
}

// A page whose sandbox leaves it no origin may not ask for
// navigator.serviceWorker.
func TestServiceWorkerBoxed(t *testing.T) {
	_, z := swPage(t, "https://swboxed.test/", swClaims, map[string]string{
		"https://swboxed.test/f": `<script>let g; try { g = "ok " + !!navigator.serviceWorker } catch (e) { g = e.name } parent.postMessage(g, "*")</script>`})
	eval(t, z, `onmessage = e => log.push(e.data); var f = document.createElement("iframe"); f.sandbox = "allow-scripts"; f.src = "/f"; document.body.append(f); 1`)
	waitJS(t, z, `log.length >= 2`)
	eval(t, z, `f = document.createElement("iframe"); f.sandbox = "allow-scripts allow-same-origin"; f.src = "/f"; document.body.append(f); 1`)
	waitJS(t, z, `log.length >= 3`)
	if g := eval(t, z, `log.slice(1).join()`); g != "SecurityError,ok true" {
		t.Errorf("got %s", g)
	}
}
