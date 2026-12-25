package web

import (
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/block"
)

// What the lists block is never asked for, whatever asks for it: the
// parser, scripts, style sheets, workers, frames, redirects; and what's
// hidden is, as the page changes.
func TestBlocking(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch p := r.URL.Path; {
		case p == "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><link rel=stylesheet href=/ads/a.css><link rel=stylesheet href=/ok.css>
<div id=one class="x promo">ad</div><div id=two class=x>text</div><div id=gad_1>ad</div><div id=shown class=fine>x</div><a id=link href="https://x.adclick.net/1">x</a>
<img id=im src=/ads/i.png width=30 height=30><img id=good src=/good.png><img id=re src=/go?to=/ads/r.png width=9 height=9>
<iframe id=fr src=/ads/f.html></iframe><iframe id=fr2 src=/frame.html></iframe>
<script src=/ads/s.js onerror="serr = 1"></script><script src=/ads/standin.js onload="sok = 1"></script>
<script>
var res = {}, serr, sok;
fetch("/ads/x").then(() => res.fetch = "came", e => res.fetch = e.name);
fetch("/go?to=/ads/y").then(() => res.redirect = "came", e => res.redirect = e.name);
fetch("/fine").then(() => res.fine = "came", e => res.fine = e.name);
new Worker(URL.createObjectURL(new Blob(["fetch('`+"http://"+r.Host+`/ads/w').then(() => postMessage('came'), e => postMessage(e.name))"]))).onmessage = e => res.worker = e.data;
navigator.sendBeacon("/ads/b", "x");
new WebSocket("ws://`+r.Host+`/ads/ws").onerror = () => res.socket = "error";
res.popup = window.open("/pop/up") === null;
</script>`)
		case p == "/go":
			http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
		case p == "/ok.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, `@import "/ads/i.css"; #two { background: url(/ads/bg.png) } .promo { display: block !important }`)
		case p == "/frame.html":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><img src=/ads/inframe.png><p class=promo>x`)
		case strings.HasSuffix(p, ".png"):
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, image.NewRGBA(image.Rect(0, 0, 9, 7)))
		default:
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "x")
		}
	}))
	defer srv.Close()
	e := block.NewEngine("/ads/*\n/ads/standin.js$script,important,redirect=noopjs\n/pop/$popup\n##.promo\n##div[id^=\"gad_\"]\n##.fine\n127.0.0.1#@#.fine\n##.later\n##a[href*=\".adclick.net/\"]")
	z := scripted(t, &site{}, "about:blank", func(o *ZeroOptions) { o.Fetcher, o.Blocker = &NetFetcher{}, e })
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 3e9)
	waitFor(t, z, `!!(res.fetch && res.redirect && res.fine && res.worker && res.socket)`)
	z.Settle(testText, 800, 600, 1e9)
	if got, want := eval(t, z, `JSON.stringify([res.fetch, res.redirect, res.fine, res.worker, res.socket, res.popup, serr, sok])`),
		`["TypeError","TypeError","came","TypeError","error",true,1,1]`; got != want {
		t.Errorf("the page saw %s, want %s", got, want)
	}
	shown := func() string {
		return eval(t, z, `["one","two","gad_1","shown","im","good","re","fr","fr2"].filter(i => getComputedStyle(document.getElementById(i)).display != "none").join()`)
	}
	if got := shown(); got != "two,shown,good,fr2" {
		t.Errorf("shown: %s", got)
	}
	if got := eval(t, z, `var l = document.getElementById("link"), was = getComputedStyle(l).display; l.href = "/fine"; was + getComputedStyle(l).display`); got != "noneinline" {
		t.Errorf("a link: %s", got)
	}
	eval(t, z, `one.className = "x"; two.className = "x later"; shown.id = "gad_2"; 0`)
	if got := eval(t, z, `[one, two, document.getElementById("gad_2")].map(e => getComputedStyle(e).display).join()`); got != "block,none,none" {
		t.Errorf("after changing: %s", got)
	}
	mu.Lock()
	for _, p := range asked {
		if strings.HasPrefix(p, "/ads/") || strings.HasPrefix(p, "/pop/") {
			t.Errorf("asked for %s", p)
		}
	}
	for _, p := range []string{"/fine", "/frame.html", "/good.png"} {
		if !slices.Contains(asked, p) {
			t.Errorf("didn't ask for %s: %q", p, asked)
		}
	}
	mu.Unlock()
	if n := z.Blocked(); n < 12 {
		t.Errorf("%d blocked", n)
	}
	// (the user's own way there isn't)
	z.Load(srv.URL + "/ads/page")
	if ok := z.WaitLoaded(3e9); !ok || z.Blocked() != 0 {
		t.Errorf("a page gone to: loaded %v, %d blocked", ok, z.Blocked())
	}
}
