package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// XMLHttpRequest's events, in Chrome's order, and what it answers when.
func TestXHREvents(t *testing.T) {
	var asked []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		if r.URL.Path == "/closed" {
			w.Header().Set("Access-Control-Allow-Origin", "https://else.example")
		}
		io.WriteString(w, "other")
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><body><script>var log = [];
				function watch(x, what) {
					["readystatechange", "loadstart", "progress", "load", "loadend", "abort", "error", "timeout"].forEach(function (k) {
						x.addEventListener(k, function (e) { what.push(k === "readystatechange" ? x.readyState : k + "(" + e.loaded + "," + e.total + ")"); });
						if (k !== "readystatechange") x.upload.addEventListener(k, function (e) { what.push("up." + k + "(" + e.loaded + "," + e.total + ")"); });
					});
				}</script>`)
		case "/echo":
			b, _ := io.ReadAll(r.Body)
			fmt.Fprintf(w, "%s %s %s", r.Method, r.Header.Get("Content-Type"), b)
		case "/to":
			w.Header().Set("Location", r.URL.Query().Get("u"))
			w.WriteHeader(http.StatusMovedPermanently)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	defer z.Close()
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 5*time.Second)
	run := func(name, js, want string) {
		t.Helper()
		eval(t, z, `log = []; done = false; (function () { `+js+` })(); 0`)
		waitJS(t, z, `done`)
		if got := eval(t, z, `log.join(" ")`); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	const go_ = `var x = new XMLHttpRequest(); watch(x, log); x.onloadend = function () { setTimeout(function () { done = true; }, 20); };`
	run("post", go_+`x.open("POST", "/echo"); x.setRequestHeader("Content-Type", "text/plain;charset=latin1"); x.send("h\u00e9llo"); x.addEventListener("load", function () { log.push(x.responseText); });`,
		"1 loadstart(0,0) up.loadstart(0,6) up.progress(6,6) up.load(6,6) up.loadend(6,6) 2 3 progress(36,36) 4 load(36,36) POST text/plain;charset=UTF-8 héllo loadend(36,36)")
	run("abort", go_+`x.open("GET", "/slow"); x.send(); x.abort(); log.push(x.readyState, x.status);`,
		"1 loadstart(0,0) 4 abort(0,0) loadend(0,0) 0 0")
	run("timeout", go_+`x.open("GET", "/slow"); x.timeout = 30; x.send();`,
		"1 loadstart(0,0) 4 timeout(0,0) loadend(0,0)")
	run("sync", `var x = new XMLHttpRequest(); watch(x, log); x.open("PUT", "/to?u=/echo", false); x.send("b"); log.push(x.responseText); done = true;`,
		"1 4 load(30,30) loadend(30,30) PUT text/plain;charset=UTF-8 b")
	run("no such thing", `var x = new XMLHttpRequest(), tries = [function () { x.open("TRACE", "/"); }, function () { x.send(); }, function () { x.setRequestHeader("a", "b"); },
		function () { x.open("GET", "/echo"); x.responseType = "json"; x.responseText; }, function () { x.responseXML; }, function () { x.open("GET", "/", false); }];
		tries.forEach(function (f) { try { f(); log.push("ok"); } catch (e) { log.push(e.name); } }); done = true;`,
		"SecurityError InvalidStateError InvalidStateError InvalidStateError InvalidStateError InvalidAccessError")

	// An upload that's listened to asks another origin first; so does a
	// redirect there of what isn't simple; a sandboxed frame is no origin.
	asked = nil
	run("upload elsewhere", `var x = new XMLHttpRequest(); x.upload.onload = function () {}; x.onloadend = function () { log.push(x.status); done = true; }; x.open("POST", "`+other.URL+`/up"); x.send("b");`, "200")
	run("redirected elsewhere", `var x = new XMLHttpRequest(); x.onloadend = function () { log.push(x.status); done = true; }; x.open("PUT", "/to?u=`+other.URL+`/moved"); x.send("b");`, "0")
	run("sandboxed", `var f = document.createElement("iframe"); f.sandbox = "allow-scripts"; onmessage = function (e) { log.push(e.data); done = true; };
		f.srcdoc = "<script>var x = new XMLHttpRequest(); x.onloadend = function () { parent.postMessage(x.status, '*'); }; x.open('GET', '`+srv.URL+`/echo'); x.send();<\/script>"; document.body.append(f);`, "0")
	if got, want := strings.Join(asked, ", "), "OPTIONS /up O, POST /up O, OPTIONS /moved O"; strings.ReplaceAll(got, srv.URL, "O") != want {
		t.Errorf("asked %s, want %s", got, want)
	}
}

func TestBlobRange(t *testing.T) {
	for _, c := range []struct {
		v        string
		from, to int
		ok       bool
	}{
		{"bytes=0-3", 0, 4, true}, {"bytes=2-", 2, 10, true}, {"bytes=-3", 7, 10, true}, {"bytes=5-99", 5, 10, true}, {"bytes = 1 - 2", 1, 3, true},
		{"bytes=-", 0, 0, false}, {"bytes=3-1", 0, 0, false}, {"bytes=10-", 0, 0, false}, {"bits=0-1", 0, 0, false}, {"bytes=0-1,3-4", 0, 0, false},
	} {
		if from, to, ok := blobRange(c.v, 10); ok != c.ok || ok && (from != c.from || to != c.to) {
			t.Errorf("%s: %d %d %v", c.v, from, to, ok)
		}
	}
}
