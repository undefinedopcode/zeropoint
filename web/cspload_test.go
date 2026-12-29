package web

import (
	"net/http"
	"testing"
	"time"
)

const redDot = `<svg xmlns="http://www.w3.org/2000/svg" width="5" height="5"/>`

// Pictures, fonts, media, workers, imports and bases come only from where
// the page's policy says; each refused is told of.
func TestPolicyLoads(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><base href="https://bad.com/"><body><form id=f action="https://e.com/form"></form><script>
			var log = [], L = log, V = [], n = 0, note = (k, ok) => { L.push(k + ok); n++ };
			document.addEventListener("securitypolicyviolation", e => V.push(e.effectiveDirective));
			L.push(document.baseURI);
			var img = (k, u) => { var i = new Image; i.onload = () => note(k, 1); i.onerror = () => note(k, 0); i.src = u };
			img("ok", "https://e.com/ok/a.svg"); img("bad", "https://e.com/no/a.svg"); img("data", "data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='5' height='5'/>");
			var a = new Audio("https://e.com/a.mp3"); a.onerror = () => note("audio", 0);
			new Worker("https://e.com/w.js").onerror = () => note("worker", 0);
			new FontFace("x", "url(https://e.com/f.woff)").load().then(() => note("font", 1), () => note("font", 0));
			import("https://e.com/m.js").then(() => note("import", 1), () => note("import", 0));
			import("https://other.com/m.js").then(() => note("other", 1), () => note("other", 0));
			f.submit();
			</script>`,
		"https://e.com/ok/a.svg": redDot, "https://e.com/no/a.svg": redDot, "https://e.com/w.js": "", "https://e.com/m.js": "export {}", "https://other.com/m.js": "export {}",
		"https://e.com/form": "gone",
	}, heads: map[string]http.Header{
		"https://e.com/":         {"Content-Security-Policy": {"base-uri 'self'; form-action 'none'; img-src https://e.com/ok/; media-src 'none'; font-src 'none'; worker-src 'none'; script-src 'self' 'unsafe-inline'"}},
		"https://e.com/ok/a.svg": {"Content-Type": {"image/svg+xml"}}, "https://e.com/no/a.svg": {"Content-Type": {"image/svg+xml"}},
		"https://e.com/m.js": {"Content-Type": {"text/javascript"}}, "https://other.com/m.js": {"Content-Type": {"text/javascript"}, "Access-Control-Allow-Origin": {"*"}},
	}}, "https://e.com/")
	waitJS(t, z, `n >= 8`)
	if got := eval(t, z, `L.sort().join()`); got != "audio0,bad0,data0,font0,https://e.com/,import1,ok1,other0,worker0" {
		t.Error(got)
	}
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `V.sort().join()`); got != "base-uri,font-src,form-action,img-src,img-src,media-src,script-src-elem,worker-src" {
		t.Error(got)
	}
}

// A page with a policy keeps its nonces from being read, and compiles no
// WebAssembly it doesn't let; a synchronous request refused throws.
func TestPolicyNoncesAndWasm(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script nonce=abc id=s>var log = [];
			var c = s.cloneNode(), d = document.createElement("div");
			d.setAttribute("nonce", "x"); log.push(d.getAttribute("nonce")); document.body.append(d);
			log.push(s.getAttribute("nonce") + "|" + s.nonce, c.getAttribute("nonce") + "|" + c.nonce, d.getAttribute("nonce") + "|" + d.nonce);
			try { new WebAssembly.Module(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0])); log.push("compiled") } catch (e) { log.push(e.name) }
			var x = new XMLHttpRequest; x.open("GET", "https://o.com/", false); try { x.send(); log.push("sent") } catch (e) { log.push(e.name) }
			</script>`,
	}, heads: map[string]http.Header{
		"https://e.com/": {"Content-Security-Policy": {"connect-src 'self'; script-src 'nonce-abc'"}},
	}}, "https://e.com/")
	if got := eval(t, z, `log.join()`); got != "x,|abc,|abc,|x,CompileError,NetworkError" {
		t.Error(got)
	}
}
