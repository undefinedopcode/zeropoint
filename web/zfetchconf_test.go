package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The Fetch standard's Headers, Request and Response as pages use them:
// names and values checked and normalized, what a request may not set
// dropped, iteration sorted and combined; the constructors' checks; bad
// ports; data: URLs processed as the standard has them.
func TestFetchConformance(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><p>x`}}
	z := scripted(t, s, "https://i.test/")
	eval(t, z, `var out = [], done = false;
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
var h = new Headers([["B", " 2 "], ["a", "1"], ["b", "3"], ["Set-Cookie", "x"], ["set-cookie", "y"]]);
out.push(JSON.stringify(Array.from(h)), h.get("b"), h.getSetCookie().join("|"));
out.push(threw(function () { new Headers([["a"]]); }), threw(function () { h.append("a b", "x"); }), threw(function () { h.append("a", "x\ny"); }),
  threw(function () { h.append("a", "Ā"); }), threw(function () { Headers(); }), threw(function () { new Headers(null); }));
var r = new Request("/p", { method: "post", headers: { "Cookie": "c", "X-HTTP-Method-Override": "GET, trace", "X-Ok": "1", "Sec-X": "s" }, body: "b" });
out.push(r.method, r.url, r.headers.has("cookie"), r.headers.has("x-http-method-override"), r.headers.get("x-ok"), r.headers.has("sec-x"), r.headers.get("content-type"));
r.headers.append("x-http-method", "\",TRACE\","); out.push(r.headers.get("x-http-method"));
var nc = new Request("/n", { mode: "no-cors" }); nc.headers.append("x-a", "1"); nc.headers.append("accept", "text/html");
out.push(nc.headers.has("x-a"), nc.headers.get("accept"));
out.push(threw(function () { new Request("/", { method: "TRACE" }); }), threw(function () { new Request("/", { mode: "navigate" }); }),
  threw(function () { new Request("https://u:p@i.test/"); }), threw(function () { new Request("/", { body: "x" }); }),
  threw(function () { new Request("/", { cache: "only-if-cached" }); }), threw(function () { new Request("/", { mode: "no-cors", method: "PUT" }); }),
  new Request("/", { method: "patch" }).method);
out.push(threw(function () { new Response("", { status: 99 }); }), threw(function () { new Response("x", { status: 204 }); }),
  threw(function () { new Response("", { statusText: "a\nb" }); }), threw(function () { Response.redirect("/", 200); }),
  Response.redirect("/r").headers.get("location"), threw(function () { Response.error().headers.set("a", "b"); }),
  threw(function () { Response.json(undefined); }), Response.json({a: 1}).headers.get("content-type"));
var resp = new Response("", { headers: { "Set-Cookie": "s", "X": "y" } }); out.push(resp.headers.has("set-cookie"), resp.headers.get("x"));
var x = new XMLHttpRequest(); x.open("GET", "/"); out.push(threw(function () { x.setRequestHeader("a b", "c"); }));
var x2 = new XMLHttpRequest(); x2.open("patcH", "/x2"); x2.setRequestHeader("X-T", "t1"); x2.setRequestHeader("x-t", "t2"); x2.send();
Promise.all([
  fetch("http://i.test:25/").then(function () { return "fetched"; }, function (e) { return e.name; }),
  fetch("data:,X#X").then(function (r) { return r.text().then(function (t) { return r.headers.get("content-type") + "|" + t; }); }),
  fetch("data:text/HTML;charset=\"utf-8\";base64, SGk=").then(function (r) { return r.text().then(function (t) { return r.headers.get("content-type") + "|" + t; }); }),
  fetch("data:;base64,%20YQ").then(function (r) { return r.text().then(function (t) { return r.headers.get("content-type") + "|" + t; }); }),
  fetch("data:text/plain;base64,a").then(function () { return "fetched"; }, function (e) { return e.name; }),
  fetch("data:a/b;x=\"\\\"q\";y=1,%FFz").then(function (r) { return r.arrayBuffer().then(function (b) { return r.headers.get("content-type") + "|" + new Uint8Array(b).join(","); }); }),
  fetch("data:text/plain").then(function () { return "fetched"; }, function (e) { return e.name; }),
]).then(function (rs) { out = out.concat(rs); done = true; });`)
	waitJS(t, z, `done`)
	got := eval(t, z, `JSON.stringify(out)`)
	want := `["[[\"a\",\"1\"],[\"b\",\"2, 3\"],[\"set-cookie\",\"x\"],[\"set-cookie\",\"y\"]]","2, 3","x|y",` +
		`"TypeError","TypeError","TypeError","TypeError","TypeError","TypeError",` +
		`"POST","https://i.test/p",false,false,"1",false,"text/plain;charset=UTF-8","\",TRACE\",",` +
		`false,"text/html",` +
		`"TypeError","TypeError","TypeError","TypeError","TypeError","TypeError","patch",` +
		`"RangeError","TypeError","TypeError","RangeError","https://i.test/r","TypeError","TypeError","application/json",` +
		`false,"y","SyntaxError",` +
		`"TypeError","text/plain;charset=US-ASCII|X","text/html;charset=utf-8|Hi","text/plain;charset=US-ASCII|a","TypeError",` +
		`"a/b;x=\"\\\"q\";y=1|255,122","TypeError"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// XHR combines a header set twice, and keeps an unknown method's case.
	var x2 *Request
	for i := 0; i < 200 && x2 == nil; i++ {
		s.mu.Lock()
		for _, r := range s.asked {
			if r.URL.Path == "/x2" {
				x2 = r
			}
		}
		s.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	if x2 == nil {
		t.Fatal("XHR not sent")
	}
	if x2.Method != "patcH" || strings.Join(x2.Header.Values("X-T"), "|") != "t1, t2" {
		t.Errorf("XHR sent %s %q", x2.Method, x2.Header.Values("X-T"))
	}
}

// The CORS checks: "*" only without credentials, credentials needing
// the origin named and allowed; a preflight's methods (case and all) and
// headers, "*" not covering Authorization; what's asked about sorted.
func TestCORSChecks(t *testing.T) {
	const o = "https://a.test"
	h := func(kv ...string) http.Header {
		r := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			r.Add(kv[i], kv[i+1])
		}
		return r
	}
	for i, c := range []struct {
		h     http.Header
		creds bool
		want  bool
	}{
		{h("Access-Control-Allow-Origin", "*"), false, true},
		{h("Access-Control-Allow-Origin", "*"), true, false},
		{h("Access-Control-Allow-Origin", o), true, false},
		{h("Access-Control-Allow-Origin", o, "Access-Control-Allow-Credentials", "true"), true, true},
		{h("Access-Control-Allow-Origin", o, "Access-Control-Allow-Origin", o), false, false},
	} {
		if got := corsAllowed(c.h, o, c.creds); got != c.want {
			t.Errorf("corsAllowed %d: %v", i, got)
		}
	}
	req := h("X-Test", "1", "Accept", "*/*", "B-Two", "2")
	if got := preflightHeaders("PUT", req, o).Get("Access-Control-Request-Headers"); got != "b-two,x-test" {
		t.Errorf("asked about %q", got)
	}
	// Safelisted values count on their own, up to 1024 bytes all told.
	a128 := strings.Repeat("a", 128)
	big := h("Accept", a128, "Accept", a128, "Accept", a128, "Accept", a128, "Accept", a128, "Accept", a128, "Accept", a128, "Accept", a128)
	if got := preflightNames(big); len(got) != 0 {
		t.Errorf("1024 bytes: asked about %q", got)
	}
	big.Add("Content-Language", "a")
	if got := strings.Join(preflightNames(big), ","); got != "accept,content-language" {
		t.Errorf("1025 bytes: asked about %q", got)
	}
	// Methods other than the six normalized ones keep their case.
	if preflightOK(200, h("Access-Control-Allow-Origin", "*", "Access-Control-Allow-Methods", "PATCH"), "patcH", nil, o, false) {
		t.Error("PATCH allowed patcH")
	}
	if !preflightOK(200, h("Access-Control-Allow-Origin", "*", "Access-Control-Allow-Methods", "patcH"), "patcH", nil, o, false) {
		t.Error("patcH not allowed")
	}
	allow := func(m, hs string, extra ...string) http.Header {
		return h(append([]string{"Access-Control-Allow-Origin", o, "Access-Control-Allow-Credentials", "true", "Access-Control-Allow-Methods", m, "Access-Control-Allow-Headers", hs}, extra...)...)
	}
	for i, c := range []struct {
		rh     http.Header
		method string
		req    http.Header
		creds  bool
		want   bool
	}{
		{allow("get", "x-test"), "GET", h("X-Test", "1"), false, true},
		{allow("put", ""), "PUT", h(), false, false}, // (methods match by case)
		{allow("*", "*"), "SUPER", h("X-Test", "1"), false, true},
		{allow("*", "*"), "SUPER", h("X-Test", "1"), true, false},
		{allow("PUT", "*"), "PUT", h("Authorization", "x"), false, false},
		{allow("PUT", "authorization"), "PUT", h("Authorization", "x"), true, true},
		{allow("PUT", "x y"), "PUT", h(), false, false}, // (not a list of tokens)
	} {
		if got := preflightOK(200, c.rh, c.method, c.req, o, c.creds); got != c.want {
			t.Errorf("preflightOK %d: %v", i, got)
		}
	}
	if badPort(mustURL("http://a.test:25/")) != true || badPort(mustURL("http://a.test:8080/")) || badPort(mustURL("ftp://a.test:25/")) {
		t.Error("bad ports")
	}
}

// fetch's redirect modes: "manual" stops at a redirect and gives an
// opaque redirect (a page prefetching another origin's redirect, as
// sites do, gets no error), "error" fails, "follow" goes on.
func TestFetchRedirectModes(t *testing.T) {
	var page string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", page)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		http.Redirect(w, r, page+"/landed", http.StatusMovedPermanently)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<!doctype html><title>r</title>`)
		case "/hop":
			http.Redirect(w, r, "/landed", http.StatusFound)
		case "/landed":
			io.WriteString(w, "landed")
		}
	}))
	defer srv.Close()
	page = srv.URL
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 1e9)
	t.Cleanup(z.closeScripts)
	eval(t, z, `var log = {};
function got(k) { return function (r) { log[k] = r.type + " " + r.status + " " + r.redirected + " " + (r.url === "" ? "-" : new URL(r.url).pathname); }; }
function failed(k) { return function (e) { log[k] = e.name; }; }
fetch("`+other.URL+`/x", { redirect: "manual", cache: "reload" }).then(got("cross manual"), failed("cross manual"));
fetch("/hop", { redirect: "manual" }).then(got("same manual"), failed("same manual"));
fetch("/hop", { redirect: "error" }).then(got("same error"), failed("same error"));
fetch("/hop").then(got("same follow"), failed("same follow"));`)
	waitJS(t, z, `Object.keys(log).length >= 4`)
	if v := eval(t, z, `Object.keys(log).sort().map(function (k) { return k + ": " + log[k]; }).join("; ")`); v != "cross manual: opaqueredirect 0 false /x; same error: TypeError; same follow: basic 200 true /landed; same manual: opaqueredirect 0 false /hop" {
		t.Errorf("got %s", v)
	}
}
