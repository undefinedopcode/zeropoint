package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Resource Timing's entries, and preloads answering what wants them.
func TestResourceTiming(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.RequestURI()]++
		mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.RawQuery
		if strings.Contains(q, "tao") {
			w.Header().Set("Timing-Allow-Origin", "*")
		}
		if strings.Contains(q, "cors") {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Link", `</hdr.js>; rel=preload; as="script", </no.js>; rel=next`)
			_, _ = w.Write([]byte(`<!doctype html><head><link rel=stylesheet href=/a.css><script src=/a.js></script>
<link rel=preload as=script href=/pre.js onload="log.push('pre')"><link rel=preload as=image href=/x type=image/nope onload="log.push('never')">
<link rel=preload as=style href=/none.css media=print onload="log.push('never')"><link rel=prefetch href=/pf.bin onload="log.push('pf')">
<link rel=modulepreload href=/mod.js onload="log.push('mod')"><link rel=modulepreload as=font href=/f onerror="log.push('bad')"><body>`))
		case "/r":
			http.Redirect(w, r, "/b.js?redirected", http.StatusFound)
		case "/a.css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte("body{margin:0}"))
		case "/gone":
			w.WriteHeader(404)
		case "/a.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write([]byte("window.log = [];"))
		default:
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("Server-Timing", `db;dur=5.5;desc="x \"y", app`)
			_, _ = w.Write([]byte("1;"))
		}
	}))
	defer srv.Close()
	z := scripted(t, &site{}, srv.URL+"/", func(o *ZeroOptions) { o.Fetcher = &NetFetcher{} })
	until(t, z, "window.log && log.length == 4")
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	eval(t, z, `var seen = [], done = false;
new PerformanceObserver(l => l.getEntries().forEach(e => seen.push(e.name))).observe({ type: "resource" });
const add = (tag, o) => new Promise(r => { const n = Object.assign(document.createElement(tag), o); n.onload = n.onerror = r; document.head.append(n); });
const O = "`+other+`";
(async () => {
  for (const u of ["/b.js", "/r", "/gone", O + "/c.js?cors", O + "/c.js?cors-tao"]) await fetch(u).then(r => r.text());
  await add("script", { src: "/pre.js" }); await add("script", { src: "/hdr.js" }); await import("/mod.js");
  await add("script", { src: O + "/d.js" });
  await new Promise(r => { const x = new XMLHttpRequest; x.open("GET", "/xhr"); x.onloadend = r; x.send(); });
})().then(() => setTimeout(() => { done = true; }, 50), e => { done = String(e); }); 0`)
	until(t, z, "done")
	eval(t, z, `var by = u => performance.getEntriesByType("resource").filter(e => e.name.endsWith(u));
var say = u => by(u).map(e => [e.initiatorType, e.renderBlockingStatus, e.responseStatus, e.contentType, e.transferSize, e.decodedBodySize,
  e.requestStart > 0, e.redirectStart > 0, e.responseEnd >= e.responseStart && e.responseEnd > 0, e.serverTiming.length].join()).join("|"); 0`)
	for u, want := range map[string]string{
		"/a.css": "link,blocking,200,text/css,314,14,true,false,true,0", "/a.js": "script,blocking,200,text/javascript,316,16,true,false,true,0",
		"/pre.js": "link,non-blocking,200,text/javascript,302,2,true,false,true,2", "/hdr.js": "link,non-blocking,200,text/javascript,302,2,true,false,true,2",
		"/mod.js": "script,non-blocking,200,text/javascript,302,2,true,false,true,2", "/pf.bin": "link,non-blocking,200,text/javascript,302,2,true,false,true,2",
		"/b.js": "fetch,non-blocking,200,text/javascript,302,2,true,false,true,2", "/r": "fetch,non-blocking,200,text/javascript,302,2,true,true,true,2",
		"/gone": "fetch,non-blocking,404,,300,0,true,false,true,0", "?cors": "fetch,non-blocking,200,text/javascript,0,0,false,false,true,0",
		"?cors-tao": "fetch,non-blocking,200,text/javascript,302,2,true,false,true,2", "/d.js": "script,non-blocking,0,,0,0,false,false,true,0",
		"/xhr": "xmlhttprequest,non-blocking,200,text/javascript,302,2,true,false,true,2",
	} {
		if got := eval(t, z, "say(`"+u+"`)"); got != want {
			t.Errorf("%s: %s\nnot %s", u, got, want)
		}
	}
	for _, c := range [][2]string{
		{"log.slice().sort().join()", "bad,mod,pf,pre"},
		{"JSON.stringify(by('/b.js')[0].serverTiming)", `[{"name":"db","duration":5.5,"description":"x \"y"},{"name":"app","duration":0,"description":""}]`},
		{"String(seen.length)", "7"},
		{"performance.getEntriesByType('visibility-state').map(e => e.name).join()", "visible"},
		{"performance.clearResourceTimings(); performance.getEntriesByType('resource').length + ''", "0"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
	// The buffer: full, its event may make room.
	eval(t, z, `done = false; var full = 0; performance.setResourceTimingBufferSize(1);
performance.onresourcetimingbufferfull = () => { if (++full == 1) performance.setResourceTimingBufferSize(2); };
(async () => { for (const i of [1, 2, 3]) { await fetch("/n" + i).then(r => r.text()); await new Promise(r => setTimeout(r, 30)); } done = true; })(); 0`)
	until(t, z, "done")
	if got := eval(t, z, "full + ' ' + performance.getEntriesByType('resource').length"); got != "2 2" {
		t.Error("buffer:", got)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, u := range []string{"/pre.js", "/hdr.js", "/mod.js"} {
		if asked[u] != 1 {
			t.Errorf("%s asked for %d times", u, asked[u])
		}
	}
	if asked["/x"]+asked["/none.css"]+asked["/f"]+asked["/no.js"] != 0 {
		t.Error("asked for what shouldn't be:", asked)
	}
}

func TestParseLinks(t *testing.T) {
	got := parseLinks([]string{`<a,b;c>;rel="pre load"; AS=script ;crossorigin, <d> ; x="q\"," ;x=2,junk`, "nothing"})
	if len(got) != 2 || got[0]["href"] != "a,b;c" || got[0]["rel"] != "pre load" || got[0]["as"] != "script" || got[1]["x"] != `q",` {
		t.Errorf("%q", got)
	}
	if _, ok := got[0]["crossorigin"]; !ok {
		t.Error("no crossorigin")
	}
	for _, s := range []string{"<", "<a", "<a>;", "<a>;x=", `<a>;x="`, `<a>;x="\`, "<a>;=;", "<a>,,<b"} {
		parseLinks([]string{s})
	}
}

// A script's type, as HTML reads it.
func TestScriptType(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `[["type",""],["type"," "],["type"," text/JavaScript\n"],["type","text/javascript;charset=x"],["type","text/javascript\u00a0"],
["type","text/livescript"],["type","text/javascript1.5"],["type","text/javascript1.6"],["type","javascript"],["language","JavaScript"],["language","vbs"],["language",""],["type","text/plain"]]
.map(([k, v]) => { window.ran = 0; const s = document.createElement("script"); s.setAttribute(k, v); s.text = "ran = 1"; document.body.append(s); return ran; }).join("")`)
	if got != "1010011001010" {
		t.Error(got)
	}
}

// Event Timing and Long Tasks: a click whose listener is slow is told of,
// with the interaction it's part of; so is a slow timer; one event counted.
func TestEventTiming(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><button id=b style="width:200px;height:100px">b</button><script>
var seen = {}, tasks = [];
function busy(ms) { var t = performance.now(); while (performance.now() - t < ms); }
new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { seen[e.entryType + ":" + e.name] = e; }); }).observe({ type: "event", durationThreshold: 16 });
new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { seen[e.entryType] = e; }); }).observe({ type: "first-input" });
new PerformanceObserver(function (l) { tasks = tasks.concat(l.getEntries()); }).observe({ type: "longtask" });
b.addEventListener("click", function () { busy(120); });
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 20*time.Millisecond)
	now := time.Now()
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 50, Y: 50, Time: now})
	}
	eval(t, z, `setTimeout(function () { busy(80); }, 0); ""`)
	check := `var c = seen["event:click"] || {}, d = c.duration || 0;
[c.entryType, d >= 104, d % 8, c.interactionId > 0, c.processingEnd - c.processingStart >= 119, c.target === b, c.cancelable,
 !!seen["first-input"], performance.eventCounts.get("click"), performance.eventCounts.get("keydown"), performance.interactionCount,
 tasks.some(function (e) { return e.duration >= 79 && e.name === "self"; })].join()`
	want, got := "event,true,0,true,true,true,true,true,1,0,1,true", ""
	for i := 0; i < 50 && got != want; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		got = eval(t, z, check)
	}
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := eval(t, z, `PerformanceObserver.supportedEntryTypes.join()`),
		"event,first-input,largest-contentful-paint,layout-shift,long-animation-frame,longtask,mark,measure,navigation,paint,resource,visibility-state"; got != want {
		t.Errorf("entry types %s, want %s", got, want)
	}
}

// A page that goes is told: beforeunload, pagehide, then that it's hidden
// (no unload, as Chrome), whether it heard for itself or its parent did
// through the frame's window; a frame taken out has no beforeunload.
func TestPageLeaves(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe id=f srcdoc="a"></iframe><script>
var log = [], n = 0;
f.onload = function () {
  var w = f.contentWindow, d = f.contentDocument;
  if (n++ > 1) return;
  ["beforeunload", "pagehide", "unload"].forEach(function (k) {
    w.addEventListener(k, function (e) { log.push(k + (e.target === d) + e.bubbles + e.cancelable + e.persisted); });
  });
  d.addEventListener("visibilitychange", function () { log.push(d.visibilityState + d.hidden); });
  setTimeout(function () { if (n === 1) f.srcdoc = "b"; else { log.push("|"); f.remove(); } }, 0);
};
</script>`), "https://e.com/")
	want := "beforeunloadtruefalsetrueundefined,pagehidetruetruetruefalse,hiddentrue,|,pagehidetruetruetruefalse,hiddentrue"
	got := ""
	for end := time.Now().Add(20 * time.Second); got != want && time.Now().Before(end); time.Sleep(time.Millisecond) {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		got = eval(t, z, `log.join()`)
	}
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
