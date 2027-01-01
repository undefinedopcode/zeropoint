package web

import "testing"

// Messages between service workers, and from one to itself: from a
// ServiceWorker. One unregistered still hears its clients, and goes (its
// registration's workers none) once it's nothing to do.
func TestServiceWorkerMessages(t *testing.T) {
	_, z := swPage(t, "https://swmsg.test/", swClaims+`
		registration; var early = [], go;
		serviceWorker.postMessage("start");
		onmessage = e => {
			if (e.data === "start" || e.data === "self") { early.push(e.data + e.source.constructor.name + (e.source === serviceWorker)); return; }
			if (e.data === "loop") { registration.active.postMessage("self"); return; }
			if (e.data === "wait") { e.waitUntil(new Promise(r => go = r)); return; }
			if (e.data === "go") { go(); return; }
			if (e.data === "what") e.source.postMessage(early.join());
			if (e.data === "bye") e.waitUntil(registration.unregister().then(r => e.source.postMessage("bye " + r)));
		};
		onfetch = e => { if (e.request.url.endsWith("/i")) e.respondWith(new Response(e.request.integrity + "|" + e.request.mode)); };`, nil)
	eval(t, z, `var reg, sw; navigator.serviceWorker.onmessage = e => log.push(e.data);
		navigator.serviceWorker.ready.then(r => { reg = r; sw = r.active; sw.postMessage("loop"); setTimeout(() => sw.postMessage("what"), 50); }); 1`)
	waitJS(t, z, `log.some(x => x.startsWith("start"))`)
	if g := eval(t, z, `log.at(-1)`); g != "startServiceWorkertrue,selfServiceWorkertrue" {
		t.Errorf("heard %s", g)
	}
	eval(t, z, `fetch("/i", {integrity: "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="}).catch(e => log.push("refused")); 1`)
	waitJS(t, z, `log.includes("refused")`) // (it's told what it's to be; and it isn't)
	eval(t, z, `var states = []; sw.onstatechange = () => states.push(sw.state + reg.active); sw.postMessage("wait"); sw.postMessage("bye"); 1`)
	waitJS(t, z, `log.includes("bye true")`)
	eval(t, z, `reg.update().catch(e => log.push(e.name)); 1`)
	waitJS(t, z, `log.includes("TypeError")`)
	if g := eval(t, z, `navigator.serviceWorker.controller === sw && states.length == 0`); g != "true" {
		t.Error("gone while its page is open")
	}
}

// A new version waits for the old one's events, though it's asked to skip
// waiting; skipWaiting's promise is done while it's activating.
func TestServiceWorkerActivationWaits(t *testing.T) {
	s, z := swPage(t, "https://swact.test/", swClaims+`
		var go; onmessage = e => { if (e.data === "wait") e.waitUntil(new Promise(r => go = r)); else go(); };`, nil)
	s.mu.Lock()
	s.pages["https://swact.test/sw.js"] = `var seen = false; onactivate = () => seen = true;
		onmessage = e => skipWaiting().then(() => e.source.postMessage([seen, registration.active.state].join()));`
	s.mu.Unlock()
	eval(t, z, `var reg, old, fresh, states = []; navigator.serviceWorker.onmessage = e => log.push(e.data);
		navigator.serviceWorker.ready.then(async r => { reg = r; old = r.active; old.postMessage("wait"); await r.update();
			fresh = r.installing || r.waiting; fresh.onstatechange = () => { states.push(fresh.state);
				if (fresh.state === "installed") { fresh.postMessage("skip"); setTimeout(() => { log.push("waits " + (reg.waiting === fresh)); old.postMessage("go"); }, 100); } }; }); 1`)
	waitJS(t, z, `log.length >= 4 || log.includes("true,activating") && states.at(-1) === "activated"`)
	if g := eval(t, z, `log.slice(1).join(" ") + "|" + states.join()`); g != "waits true controlled true,activating|installed,activating,activated" && g != "waits true true,activating controlled|installed,activating,activated" {
		t.Errorf("got %s", g)
	}
}

// A srcdoc frame has its page's controller, a blob: one none (as Chrome).
func TestServiceWorkerInherited(t *testing.T) {
	_, z := swPage(t, "https://swdoc.test/", swClaims+`onfetch = e => { if (e.request.url.endsWith("/x")) e.respondWith(new Response("worker's")); };`, nil)
	eval(t, z, `onmessage = e => log.push(e.data);
		var doc = n => "<script>parent.postMessage('" + n + " ' + !!navigator.serviceWorker.controller, '*')<\/script>";
		for (var box of ["", "allow-scripts"]) { var f = document.createElement("iframe"); if (box) f.sandbox = box;
			f.srcdoc = box ? "<script>var r; try { r = !!navigator.serviceWorker.controller } catch (e) { r = e.name } parent.postMessage('boxed ' + r, '*')<\/script>" : doc("srcdoc") + "<script>fetch('/x').then(r => r.text()).then(t => parent.postMessage(t, '*'))<\/script>"; document.body.append(f); }
		f = document.createElement("iframe"); f.src = URL.createObjectURL(new Blob([doc("blob")], {type: "text/html"})); document.body.append(f); 1`)
	waitJS(t, z, `log.length >= 5`)
	if g := eval(t, z, `log.slice(1).sort().join()`); g != "blob false,boxed SecurityError,srcdoc true,worker's" && g != "blob false,boxed false,srcdoc true,worker's" {
		t.Errorf("got %s", g)
	}
}

// Of several Content-Types of a page a service worker answers with, the
// last counts, as of the network's.
func TestServiceWorkerTypes(t *testing.T) {
	_, z := swPage(t, "https://swtype.test/", swClaims+`
		onfetch = e => { if (e.request.url.endsWith("/two")) e.respondWith(new Response("<script>parent.postMessage('ran', '*')<\/script>", {headers: [["content-type", "application/json"], ["content-type", "text/html; charset=utf-8"]]})); };`, nil)
	eval(t, z, `onmessage = e => log.push(e.data); var f = document.createElement("iframe"); f.onload = () => log.push(f.contentDocument.contentType); f.src = "/two"; document.body.append(f); 1`)
	waitJS(t, z, `log.length >= 3`)
	if g := eval(t, z, `log.slice(1).join()`); g != "text/html,ran" {
		t.Errorf("got %s", g)
	}
}

// A frame whose window a script has reached before its page came is that
// page's service worker's all the same.
func TestServiceWorkerFrameReached(t *testing.T) {
	_, z := swPage(t, "https://swreach.test/", swClaims, map[string]string{"https://swreach.test/f": `<!doctype html>f`})
	eval(t, z, `var f = document.createElement("iframe"); f.src = "/f"; document.body.append(f);
		f.contentWindow.addEventListener("load", () => log.push(f.contentDocument.URL + " " + (f.contentWindow.navigator.serviceWorker.controller !== null)), {once: true}); 1`)
	waitJS(t, z, `log.length >= 2`)
	if g := eval(t, z, `log[1]`); g != "https://swreach.test/f true" {
		t.Errorf("got %s", g)
	}
}
