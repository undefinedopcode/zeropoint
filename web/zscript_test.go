package web

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// site serves pages, with headers, and records what was asked.
type site struct {
	pages map[string]string
	all   string // what any other address is ("": 404)
	heads map[string]http.Header
	mu    sync.Mutex
	asked []*Request
}

func (s *site) Fetch(ctx context.Context, r *Request) (*Response, error) {
	s.mu.Lock()
	s.asked = append(s.asked, r)
	s.mu.Unlock()
	src, ok := s.pages[r.URL.String()]
	if !ok && s.all != "" {
		src, ok = s.all, true
	}
	if !ok {
		return &Response{URL: r.URL, Status: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	h := s.heads[r.URL.String()]
	if h == nil {
		h = http.Header{}
	}
	ct := "text/html"
	if strings.HasSuffix(r.URL.Path, ".js") {
		ct = "text/javascript"
	} else if strings.HasSuffix(r.URL.Path, ".json") {
		ct = "application/json"
	} else if strings.HasSuffix(r.URL.Path, ".wasm") {
		ct = "application/wasm"
	}
	if v := h.Get("Content-Type"); v != "" {
		ct = v
	}
	return &Response{URL: r.URL, Status: 200, ContentType: ct, Charset: fixtureCharset(ct, src), Header: h, Body: &fixtureBody{r: strings.NewReader(src)}}, nil
}

// fixtureBody is a response's body that, as a network one, can't be
// read once closed.
type fixtureBody struct {
	r      io.Reader
	closed atomic.Bool
}

func (b *fixtureBody) Read(p []byte) (int, error) {
	if b.closed.Load() {
		return 0, errors.New("read on closed response body")
	}
	return b.r.Read(p)
}

func (b *fixtureBody) Close() error { b.closed.Store(true); return nil }

// fixtureCharset is a test page's charset, as its server would say: its
// text is Go's, UTF-8, unless it says otherwise itself.
func fixtureCharset(ct, src string) string {
	if ct != "text/html" || strings.Contains(src, "charset") {
		return ""
	}
	return "utf-8"
}

// scripted is a Zero running the scripts of the page at u (the first of
// the site's), laid out and settled.
func scripted(t *testing.T, s *site, u string, o ...func(*ZeroOptions)) *Zero {
	t.Helper()
	opts := ZeroOptions{Fetcher: s, Scripts: true}
	for _, f := range o {
		f(&opts)
	}
	z := NewZero(opts)
	t.Cleanup(z.Close) // (its scripts, players and timers go with the test)
	z.Load(u)
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	if z.js == nil {
		t.Fatal("no scripting")
	}
	return z
}

func onePage(src string) *site {
	return &site{pages: map[string]string{"https://e.com/": src}}
}

// eval runs JS in the page and gives its result as a string.
func eval(t *testing.T, z *Zero, src string) string {
	t.Helper()
	v, err := z.js.evalString(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return v
}

func TestScriptDOM(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><title>T</title>
<body><div id=a class="x y" data-user-id=7 style="color: red">Hello <b>there</b></div>
<ul id=list><li>1</li><li class=odd>2</li></ul>
<script>
var log = [];
document.addEventListener("DOMContentLoaded", function () { log.push("dcl:" + document.readyState); });
window.addEventListener("load", function () { log.push("load:" + document.readyState); });
log.push("run:" + document.readyState + ":" + document.currentScript.tagName);
var a = document.getElementById("a");
a.classList.add("z"); a.classList.remove("x"); a.classList.toggle("y");
a.dataset.mode = "dark";
a.style.backgroundColor = "blue";
var li = document.createElement("li");
li.textContent = "3";
li.setAttribute("id", "three");
document.querySelector("#list").appendChild(li);
document.title = "Changed";
</script>`), "https://e.com/")
	cases := map[string]string{
		`log.join(",")`:                                                                                                 "run:loading:SCRIPT,dcl:interactive,load:complete",
		`document.getElementById("a").className`:                                                                        "z",
		`document.getElementById("a").getAttribute("data-mode")`:                                                        "dark",
		`document.getElementById("a").dataset.userId`:                                                                   "7",
		`document.getElementById("a").style.cssText`:                                                                    "color: red; background-color: blue;",
		`document.getElementById("a").textContent`:                                                                      "Hello there",
		`document.getElementById("a").innerHTML`:                                                                        "Hello <b>there</b>",
		`document.querySelectorAll("#list li").length`:                                                                  "3",
		`document.querySelector("li.odd").nextElementSibling === document.getElementById("three")`:                      "true",
		`document.getElementById("a") === document.querySelector("div")`:                                                "true",
		`document.body instanceof HTMLBodyElement && document.body instanceof Element && document.body instanceof Node`: "true",
		`document.getElementById("a").closest("body").tagName`:                                                          "BODY",
		`document.title`: "Changed",
		`typeof fetch + typeof XMLHttpRequest + typeof URL`:    "functionfunctionfunction",
		`new URL("../b?q=1#h", "https://e.com/x/y/z").href`:    "https://e.com/x/b?q=1#h",
		`new URLSearchParams("a=1&b=two+words").get("b")`:      "two words",
		`getComputedStyle(document.getElementById("a")).color`: "rgb(255, 0, 0)",
	}
	for src, want := range cases {
		if got := eval(t, z, src); got != want {
			t.Errorf("%s = %q, want %q", src, got, want)
		}
	}
	if s := zupdate(z); s.Title != "Changed" {
		t.Errorf("title %q", s.Title)
	}
	// What scripts added is laid out.
	z.relayout()
	if _, ok := z.page.Places()[z.cur.dom.ByID("three")]; !ok {
		t.Error("the added item isn't laid out")
	}
	if c := style.Of(z.cur.dom.ByID("a")); c == nil || c.Background.Color.String() != "rgb(0, 0, 255)" {
		t.Errorf("inline style from script: %v", c)
	}
	// innerHTML: parsed, its scripts not run; an inserted script runs.
	eval(t, z, `var ran = 0; document.getElementById("a").innerHTML = "<i id=i>x</i><script>ran++<\/script>";`)
	eval(t, z, `var s = document.createElement("script"); s.textContent = "ran += 10"; document.body.appendChild(s);`)
	if got := eval(t, z, `ran + ":" + document.getElementById("i").tagName`); got != "10:I" {
		t.Errorf("scripts by markup and by node: %s", got)
	}
	// Geometry comes from a layout.
	if got := eval(t, z, `var r = document.getElementById("a").getBoundingClientRect(); r.width > 100 && r.height > 5`); got != "true" {
		t.Errorf("rect: %s", got)
	}
}

func TestScriptEvents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<div id=outer><a id=link href="/elsewhere">go <span id=in>in</span></a></div>
<button id=b onclick="clicks++; return false">B</button>
<script>
var clicks = 0, order = [];
var outer = document.getElementById("outer"), link = document.getElementById("link");
outer.addEventListener("click", function (e) { order.push("outer-capture:" + e.eventPhase); }, true);
outer.addEventListener("click", function (e) { order.push("outer-bubble:" + e.eventPhase); });
link.addEventListener("click", function (e) { order.push("link:" + e.eventPhase + ":" + e.target.id); e.preventDefault(); });
document.addEventListener("custom", function (e) { order.push("custom:" + e.detail); });
</script>`), "https://e.com/")
	// A click from the user, on the span in the link.
	x, y := centre(t, z, "in")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	if got := eval(t, z, `order.join(",")`); got != "outer-capture:1,link:3:in,outer-bubble:3" {
		t.Errorf("order: %s", got)
	}
	if s := zupdate(z); s.Loading || s.URL != "https://e.com/" {
		t.Errorf("the prevented link was followed: %+v", s)
	}
	eval(t, z, `order = []; document.getElementById("outer").dispatchEvent(new CustomEvent("custom", {bubbles: true, detail: 5}))`)
	if got := eval(t, z, `order.join(",")`); got != "custom:5" {
		t.Errorf("custom: %s", got)
	}
	// stopPropagation.
	eval(t, z, `order = []; link.addEventListener("click", function (e) { e.stopPropagation(); }); link.click()`)
	if got := eval(t, z, `order.join(",")`); got != "outer-capture:1,link:2:link" {
		t.Errorf("stopped: %s", got)
	}
	// An inline handler returning false.
	eval(t, z, `document.getElementById("b").click()`)
	if got := eval(t, z, `clicks`); got != "1" {
		t.Errorf("inline: %s", got)
	}
	// Keys go to the focused element, and can be prevented.
	eval(t, z, `var keys = []; document.addEventListener("keydown", function (e) { keys.push(e.key + ":" + e.code); if (e.key === "ArrowDown") e.preventDefault(); });`)
	z.Key(zp.WebKey{Key: zp.Key('q'), Text: "q", Pressed: true})
	if !z.Key(zp.WebKey{Key: zp.KeyDown, Pressed: true}) {
		t.Error("the prevented key went to the engine")
	}
	if got := eval(t, z, `keys.join(",")`); got != "q:KeyQ,ArrowDown:ArrowDown" {
		t.Errorf("keys: %s", got)
	}
}

func TestScriptTimers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var log = [];
setTimeout(function () { log.push("timeout"); }, 0);
Promise.resolve().then(function () { log.push("micro"); });
requestAnimationFrame(function (ts) { log.push("raf:" + (typeof ts)); });
var n = 0, iv = setInterval(function () { if (++n === 3) { clearInterval(iv); log.push("interval"); } }, 5);
var gone = setTimeout(function () { log.push("cleared"); }, 1); clearTimeout(gone);
log.push("sync");
</script>`), "https://e.com/")
	got := eval(t, z, `log.join(",")`)
	if !strings.HasPrefix(got, "sync,micro,") || !strings.Contains(got, "timeout") || !strings.Contains(got, "raf:number") ||
		!strings.Contains(got, "interval") || strings.Contains(got, "cleared") {
		t.Errorf("log: %s", got)
	}
}

func TestScriptBudget(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 100 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	z := scripted(t, onePage(`<!doctype html><body><p id=p>x</p><script>
var after = 0;
setTimeout(function () { after = 1; }, 0);
while (true) {}
</script>`), "https://e.com/")
	start := time.Now()
	z.Settle(testText, 800, 600, time.Second)
	if time.Since(start) > 900*time.Millisecond {
		t.Error("a busy script held the engine")
	}
	if got := eval(t, z, `after`); got != "1" {
		t.Errorf("tasks after the stopped one: %s", got)
	}
	found := false
	for _, l := range z.Console() {
		found = found || strings.Contains(l, "too long")
	}
	if !found {
		t.Errorf("console: %v", z.Console())
	}
}

func TestScriptNetwork(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script src="app.js"></script>`,
		"https://e.com/app.js": `var got = {}; fetch("/data.json").then(r => r.json()).then(d => got.same = d.n);
fetch("https://other.com/open.json").then(r => r.text()).then(t => got.open = t);
fetch("https://other.com/closed.json").then(() => got.closed = "read", e => got.closed = "refused");
fetch("file:///etc/passwd").then(() => got.file = "read", e => got.file = "refused");
var x = new XMLHttpRequest(); x.open("GET", "/data.json"); x.onload = function () { got.xhr = x.status + ":" + JSON.parse(x.responseText).n; }; x.send();
fetch("/data.json", {method: "PUT", headers: {"X-Custom": "1"}}).then(r => got.put = r.status);`,
		"https://e.com/data.json":       `{"n": 42}`,
		"https://other.com/open.json":   `open`,
		"https://other.com/closed.json": `secret`,
	}, heads: map[string]http.Header{"https://other.com/open.json": {"Access-Control-Allow-Origin": {"*"}}}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `JSON.stringify(got)`); got != `{"same":42,"closed":"refused","file":"refused","open":"open","xhr":"200:42","put":200}` &&
		!(strings.Contains(got, `"same":42`) && strings.Contains(got, `"open":"open"`) && strings.Contains(got, `"closed":"refused"`) &&
			strings.Contains(got, `"file":"refused"`) && strings.Contains(got, `"xhr":"200:42"`) && strings.Contains(got, `"put":200`)) {
		t.Errorf("got %s", got)
	}
	// The console has them, as a browser's would.
	con := strings.Join(z.Console(), "\n")
	for _, want := range []string{
		"net: GET https://e.com/data.json 200 (9 bytes,",
		"error: GET https://other.com/closed.json failed: Failed to fetch (the server didn't allow it: CORS)",
		"error: GET file:///etc/passwd failed:",
		"net: PUT https://e.com/data.json 200",
	} {
		if !strings.Contains(con, want) {
			t.Errorf("console lacks %q:\n%s", want, con)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked {
		if r.URL.Host == "other.com" && (!r.Anonymous || r.Header.Get("Origin") != "https://e.com") {
			t.Errorf("a cross-origin request sent as %+v", r)
		}
		if r.URL.Scheme == "file" {
			t.Error("a script read a file")
		}
	}
}

func TestScriptStorage(t *testing.T) {
	dir := t.TempDir()
	src := onePage(`<!doctype html><body><script>
localStorage.setItem("visits", String(Number(localStorage.getItem("visits") || 0) + 1));
sessionStorage.x = "1";
document.cookie = "a=1; path=/";
document.cookie = "b=2";
</script>`)
	jar := NewCookieJar("")
	jar.SetCookies(mustURL("https://e.com/"), []*http.Cookie{{Name: "secret", Value: "s", HttpOnly: true}})
	for i := 1; i <= 2; i++ {
		z := scripted(t, src, "https://e.com/", func(o *ZeroOptions) { o.StorageDir = dir })
		if got := eval(t, z, `localStorage.getItem("visits") + ":" + sessionStorage.getItem("x") + ":" + localStorage.length`); got != itoa(i)+":1:1" {
			t.Errorf("visit %d: %s", i, got)
		}
		// (no jar, so no cookies: document.cookie's are dropped)
		if got := eval(t, z, `navigator.cookieEnabled + ":" + JSON.stringify(document.cookie)`); got != `false:""` {
			t.Errorf("cookies without a jar: %s", got)
		}
		z.js.storage.Flush()
		z.Close()
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 || !strings.Contains(files[0], "https___e.com") {
		t.Errorf("stored: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !strings.Contains(string(b), `"visits":"2"`) {
		t.Errorf("file: %s", b)
	}
	// Cookies, through the jar (not HttpOnly ones).
	if got := jar.ScriptCookies(mustURL("https://e.com/")); got != "" {
		t.Errorf("script cookies: %q", got)
	}
	jar.SetScriptCookie(mustURL("https://e.com/"), "a=1; path=/")
	jar.SetScriptCookie(mustURL("https://e.com/"), "secret=hacked; HttpOnly")
	if got := jar.ScriptCookies(mustURL("https://e.com/")); got != "a=1" {
		t.Errorf("script cookies: %q", got)
	}
	if cs := jar.Cookies(mustURL("https://e.com/")); len(cs) != 2 {
		t.Errorf("cookies: %v", cs)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestScriptForms(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<form id=f action="/search"><input id=q name=q value=start><input type=checkbox id=c name=c><button id=go>Go</button></form>
<noscript><p id=ns>no scripts</p></noscript>
<script>
var submits = 0, inputs = 0;
var f = document.getElementById("f");
f.addEventListener("submit", function (e) { submits++; e.preventDefault(); });
document.getElementById("q").addEventListener("input", function () { inputs++; });
</script>`), "https://e.com/")
	if got := eval(t, z, `document.getElementById("q").value`); got != "start" {
		t.Errorf("value: %s", got)
	}
	eval(t, z, `document.getElementById("q").value = "set"; document.getElementById("c").checked = true;`)
	fm := z.form
	if v := fm.value(fm.byNode[z.cur.dom.ByID("q")]); v.text != "set" {
		t.Errorf("the field has %q", v.text)
	}
	if !z.cur.dom.ByID("c").IsChecked() {
		t.Error("not checked")
	}
	// Typing fires input; submitting fires submit, which the page stops.
	q := fm.byNode[z.cur.dom.ByID("q")]
	z.ControlEvent(zp.TextChanged{ID: q.id, Text: "typed"})
	z.ControlEvent(zp.Submit{ID: q.id})
	if got := eval(t, z, `inputs + ":" + submits + ":" + document.getElementById("q").value`); got != "1:1:typed" {
		t.Errorf("events: %s", got)
	}
	if s := zupdate(z); s.Loading {
		t.Error("the prevented form was submitted")
	}
	// noscript is hidden when scripts run.
	if _, ok := z.page.Places()[z.cur.dom.ByID("ns")]; ok {
		t.Error("noscript shown")
	}
	// A field a script adds is a field.
	eval(t, z, `var i = document.createElement("input"); i.id = "added"; i.name = "added"; f.appendChild(i);`)
	z.relayout()
	if z.form.byNode[z.cur.dom.ByID("added")] == nil {
		t.Error("the added field isn't one")
	}
	if v := z.form.value(z.form.byNode[z.cur.dom.ByID("q")]); v.text != "typed" {
		t.Errorf("the value went: %q", v.text)
	}
}

func TestNoScriptsShowNoscript(t *testing.T) {
	z := laidOut(t, `<!doctype html><noscript><p id=ns>no scripts</p></noscript><script>document.body.id = "x"</script>`)
	if _, ok := z.page.Places()[z.cur.dom.ByID("ns")]; !ok {
		t.Error("noscript not shown without scripts")
	}
	if z.js != nil || z.cur.dom.Body().ID() == "x" {
		t.Error("scripts ran")
	}
}

func TestScriptHeavy(t *testing.T) {
	for src, want := range map[string]bool{
		`<body><div id=root></div><script src=app.js></script>`:                   true,
		`<body><p>` + strings.Repeat("words ", 50) + `</p><script>var x</script>`: false,
		`<body><div id=root></div>`:                                               false,
	} {
		d, _ := dom.ParseString(src)
		if scriptHeavy(d) != want {
			t.Errorf("%s: %v", src, !want)
		}
	}
}

func TestScriptNavigation(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><body><a id=js href="javascript:document.body.className='hit'">x</a><script>history.pushState({a: 1}, "", "/pushed");</script>`,
		"https://e.com/b": `<!doctype html><title>B</title>`,
	}}
	z := scripted(t, s, "https://e.com/")
	if st := zupdate(z); st.URL != "https://e.com/pushed" || st.Loading {
		t.Errorf("pushState: %+v", st)
	}
	if got := eval(t, z, `location.pathname + ":" + history.state.a`); got != "/pushed:1" {
		t.Errorf("location: %s", got)
	}
	z.follow(z.resolve(z.cur.dom.ByID("js").Attr("href")), false)
	if got := eval(t, z, `document.body.className`); got != "" {
		t.Errorf("javascript: link ran at once, not a task later")
	}
	waitJS(t, z, `document.body.className === "hit"`)
	if got := eval(t, z, `document.body.className`); got != "hit" {
		t.Errorf("javascript: link: %s", got)
	}
	eval(t, z, `location.href = "/b"`)
	z.Settle(testText, 800, 600, time.Second)
	z.WaitLoaded(time.Second)
	if st := zupdate(z); st.Title != "B" {
		t.Errorf("location.href: %+v", st)
	}
}

func TestStructuredCloneScript(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><p id=p>x</p><script>
			var st = {m: new Map([[1, 2]])}; history.replaceState(st, "");
		</script>`,
	}}
	z := scripted(t, s, "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`const o = {d: new Date(3), m: new Map([["k", 1]])}; o.o = o; const c = structuredClone(o); [c.d.getTime(), c.m.get("k"), c.o === c].join()`, "3,1,true"},
		{`try { structuredClone({n: document.body}); "no" } catch (e) { e.name + ": " + (e instanceof DOMException) }`, "DataCloneError: true"},
		{`try { structuredClone(function () {}); "no" } catch (e) { e.name }`, "DataCloneError"},
		{`const f = new File(["hi"], "a.txt", {type: "text/plain"}); const c = structuredClone(f); [c !== f, c instanceof File, c.name, c.type, c.size].join()`, "true,true,a.txt,text/plain,2"},
		{`(history.state !== st) + " " + (history.state.m instanceof Map) + " " + history.state.m.get(1)`, "true true 2"},
	} {
		if got := eval(t, z, "{"+c.src+"}"); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// Sign-in pages (Microsoft's, after 2FA) post by building a form in a
// script and submitting it in the same task: its fields must go.
func TestScriptBuiltFormPosts(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><form id=f method=post action="/b"><input type=hidden name=ctx value=OLD><input name=user value=u0></form><script>
			var p = document.createElement("form");
			p.method = "post"; p.action = "/resume?skip=1";
			for (const [k, v] of [["ctx", "CTX123"], ["flowToken", "FT456"]]) {
				var i = document.createElement("input"); i.type = "hidden"; i.name = k; i.value = v; p.appendChild(i);
			}
			document.body.appendChild(p);
			p.submit();
		</script>`,
		"https://e.com/two": `<!doctype html><body><form id=f method=post action="/b"><input type=hidden name=ctx value=OLD><input name=user value=u0></form><script>
			var f = document.getElementById("f");
			f.querySelector("[name=ctx]").value = "NEW"; f.querySelector("[name=user]").value = "u1";
			var x = document.createElement("input"); x.type = "hidden"; x.name = "extra"; x.value = "E"; f.appendChild(x);
			f.requestSubmit();
		</script>`,
		"https://e.com/resume?skip=1": `<!doctype html><p>ok`,
		"https://e.com/b":             `<!doctype html><p>ok`,
	}}
	posted := func(u string) string {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			s.mu.Lock()
			for _, r := range s.asked {
				if r.Method == "POST" && r.URL.String() == u {
					b, _ := io.ReadAll(r.Body)
					s.mu.Unlock()
					return string(b)
				}
			}
			s.mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no POST to %s", u)
		return ""
	}
	scripted(t, s, "https://e.com/")
	if got := posted("https://e.com/resume?skip=1"); got != "ctx=CTX123&flowToken=FT456" {
		t.Errorf("built form posted %q", got)
	}
	scripted(t, s, "https://e.com/two")
	if got := posted("https://e.com/b"); got != "ctx=NEW&user=u1&extra=E" {
		t.Errorf("changed form posted %q", got)
	}
}

// $.ajax({async: false}) and the like read the response on the next line.
func TestScriptSyncXHR(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
			var x = new XMLHttpRequest(); var states = [];
			x.onreadystatechange = function () { states.push(x.readyState); };
			x.open("GET", "/data.json", false); x.send();
			var got = x.status + ":" + JSON.parse(x.responseText).n + ":" + states.join("");
			var y = new XMLHttpRequest(); y.open("GET", "/missing", false); y.send();
			got += ":" + y.status;
		</script>`,
		"https://e.com/data.json": `{"n": 42}`,
	}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `got`); got != "200:42:14:404" {
		t.Errorf("got %s", got)
	}
}

// An XHR's readyState 3 (LOADING) has the body received: Google's
// suggestions parse responseText then, and every one of them threw on
// an empty one. progress says how much came.
func TestScriptXHRLoading(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
			var seen = [], done = false;
			var x = new XMLHttpRequest();
			x.onreadystatechange = function () { seen.push(x.readyState + "=" + x.responseText.length); };
			x.onprogress = function (e) { seen.push("p" + e.loaded + (e.lengthComputable ? "c" : "")); };
			x.onloadend = function (e) { seen.push("e" + e.loaded); done = true; };
			x.open("GET", "/s?q=d"); x.send();
			var b = new XMLHttpRequest(), bs = [];
			b.responseType = "arraybuffer";
			b.onreadystatechange = function () { bs.push(b.readyState + ":" + (b.response === null ? "null" : b.response.byteLength)); };
			b.open("GET", "/s?q=d"); b.send();
		</script>`,
		"https://e.com/s?q=d": ")]}'\n[\"d\",[]]",
	}}
	z := scripted(t, s, "https://e.com/")
	deadline := time.Now().Add(2 * time.Second)
	for eval(t, z, `done && bs.length === 4`) != "true" && time.Now().Before(deadline) {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got, want := eval(t, z, `seen.join()`), "1=0,2=0,3=13,p13,4=13,e13"; got != want {
		t.Errorf("text: got %s, want %s", got, want)
	}
	if got, want := eval(t, z, `bs.join()`), "1:null,2:null,3:null,4:13"; got != want {
		t.Errorf("arraybuffer: got %s, want %s", got, want)
	}
}

func TestScriptRangeAndMessages(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><p id=p>hello <b>big</b> world</p><div id=d></div><script>
			var got = [];
			var p = document.getElementById("p"), r = document.createRange();
			r.setStart(p.firstChild, 2); r.setEnd(p.lastChild, 3);
			got.push(r.toString(), r.collapsed, r.commonAncestorContainer === p);
			got.push(r.cloneContents().textContent, p.textContent);
			r.deleteContents(); got.push(p.textContent);
			var r2 = document.createRange(); r2.selectNodeContents(document.getElementById("d"));
			r2.insertNode(r2.createContextualFragment("<i>x</i><i>y</i>"));
			got.push(document.getElementById("d").innerHTML, r2.getBoundingClientRect().width >= 0);
			var mc = new MessageChannel(); var msgs = [];
			mc.port1.onmessage = function (e) { msgs.push(e.data.n + (e.data.m instanceof Map ? "m" : "")); };
			mc.port2.postMessage({n: 1, m: new Map()}); mc.port2.postMessage({n: 2});
			addEventListener("message", function (e) { msgs.push("w" + e.data + (e.source === window)); });
			postMessage("hi", "*");
			var bare = 0; addEventListener("bare", function () { bare++; }); dispatchEvent(new Event("bare")); got.push(bare);
			got.push(msgs.length); // nothing yet: they come as tasks
		</script>`,
	}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `got.join("|")`); got != "llo big wo|false|true|llo big wo|hello big world|herld|<i>x</i><i>y</i>|true|1|0" {
		t.Errorf("range: %s", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for eval(t, z, `msgs.slice().sort().join()`) != "1m,2,whitrue" {
		if time.Now().After(deadline) {
			t.Fatalf("messages: %s", eval(t, z, `msgs.join()`))
		}
		z.Settle(testText, 800, 600, 100*time.Millisecond)
	}
}

// Geometry read while only absolutely positioned boxes changed (a chart
// library measuring text off-screen) comes without laying the page out
// again, and agrees with a full layout; an in-flow change lays it out.
// offsetTop and offsetLeft are from the offsetParent's padding edge.
func TestScriptMeasureOutOfFlow(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:8px">
<p id=before>Some text</p>
<div id=rel style="position:relative; padding:5px; border:3px solid">
 <div id=st>static</div><div id=ab style="position:absolute; top:10px; left:20px">abs</div>
</div>
<table><tr><td id=td><span id=sp style="display:inline-block">c</span></td></tr></table>`), "https://e.com/")
	eval(t, z, `var ab, st, sp, rel, before; ["ab", "st", "sp", "rel", "before"].forEach(function (k) { window[k] = document.getElementById(k); }); 0`)
	if got := eval(t, z, `[ab.offsetTop, ab.offsetLeft, st.offsetTop, st.offsetLeft, ab.offsetParent.id, sp.offsetParent.id].join()`); got != "10,20,5,5,rel,td" {
		t.Errorf("offsets: %s", got)
	}
	p0 := z.page
	const measure = `var ws = [];
for (var i = 0; i < 20; i++) {
  var m = document.createElement("div");
  m.style.cssText = "position:absolute; top:-4000px; white-space:pre; font:12px sans-serif";
  m.textContent = "x".repeat(i + 1);
  document.body.appendChild(m);
  ws.push(m.offsetWidth + "x" + m.offsetHeight + "@" + m.offsetLeft + "," + m.offsetTop);
  if (i < 19) m.remove();
}
ws.join(" ")`
	fast := eval(t, z, measure)
	if z.page != p0 {
		t.Error("measuring out of flow laid the page out")
	}
	ws := strings.Fields(fast)
	if len(ws) != 20 || ws[0] == ws[19] || !strings.HasPrefix(ws[0], "6x14@8,") {
		t.Fatalf("widths: %s", fast)
	}
	if got := eval(t, z, `rel.offsetTop + "," + ab.getBoundingClientRect().width`); z.page != p0 || got == "" {
		t.Errorf("reading in flow laid out: %v", z.page != p0)
	}
	// The last box, kept, as a full layout has it.
	last := ws[19]
	z.Settle(testText, 800, 600, time.Second)
	if z.page == p0 {
		t.Fatal("no layout after the change")
	}
	if got := eval(t, z, `m.offsetWidth + "x" + m.offsetHeight + "@" + m.offsetLeft + "," + m.offsetTop`); got != last {
		t.Errorf("measured %s, laid out %s", last, got)
	}
	// In flow: what follows moves.
	if got := eval(t, z, `var y0 = rel.offsetTop; var d = document.createElement("div"); d.style.height = "50px";
document.body.insertBefore(d, rel); var y1 = rel.offsetTop;
before.textContent = "much longer text ".repeat(200); (y1 - y0) + "," + (rel.offsetTop > y1 + 20)`); got != "50,true" {
		t.Errorf("in-flow changes: %s", got)
	}
}

// <style>'s sheet and document.styleSheets, with rules a script inserts
// (as CSS-in-JS libraries do) styling the page; Image and its load
// events.
func TestScriptCSSOMAndImages(t *testing.T) {
	s := onePage(`<!doctype html><head><style id=s>p { color: red }</style></head>
<body><p id=p>x</p><div id=e class=e1>y</div>`)
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `var st = document.getElementById("s");
[document.styleSheets.length, st.sheet.cssRules.length, st.sheet.ownerNode === st, st.sheet === document.styleSheets[0],
 st.sheet.cssRules[0].selectorText].join()`); got != "1,1,true,true,p" {
		t.Errorf("sheets: %s", got)
	}
	if got := eval(t, z, `var t = document.createElement("style"); document.head.appendChild(t);
var sh = t.sheet; sh.insertRule(".e1 { width: 123px }", sh.cssRules.length); sh.insertRule(".e1 { height: 7px }", sh.cssRules.length);
var e = document.getElementById("e");
[document.styleSheets.length, t.textContent === "", e.offsetWidth, getComputedStyle(e).height, t.sheet === sh].join()`); got != "2,true,123,7px,true" {
		t.Errorf("inserted rules: %s", got)
	}
	if got := eval(t, z, `sh.deleteRule(0); e.offsetWidth > 123`); got != "true" {
		t.Errorf("deleted rule: %s", got)
	}

	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
	s.pages["https://e.com/dot.png"] = string(png)
	eval(t, z, `var log = []; var a = new Image(); var b = new Image(5, 6);
a.onload = function () { log.push("a:" + a.naturalWidth + "x" + a.naturalHeight + ":" + a.complete); };
b.addEventListener("error", function () { log.push("b:error"); });
log.push([a instanceof HTMLImageElement, a instanceof Image, b.width, b.height].join());
a.src = "dot.png"; b.src = "missing.png"; log.push("loading:" + a.complete);
a.decode().then(function () { log.push("decoded"); });
var o = new Option("One", "1", true); log.push(o.value + o.text + o.selected); 0`)
	var got string
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 100*time.Millisecond) // (which doesn't wait for images)
		got = eval(t, z, `log.slice().sort().join("|")`)
		if strings.Count(got, "|") >= 5 {
			break
		}
	}
	if got != strings.Join([]string{"1Onefalse", "a:1x1:true", "b:error", "decoded", "loading:false", "true,true,5,6"}, "|") {
		t.Errorf("images: %s", got)
	}
}

// Web Crypto: known answers, round trips, and the errors pages check
// for; secure random values; BroadcastChannel within the page.
func TestScriptWebCrypto(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `var out = {}; var te = new TextEncoder();
function hex(b) { return Array.prototype.map.call(new Uint8Array(b), function (x) { return (x + 256).toString(16).slice(1); }).join(""); }
var s = crypto.subtle;
(async function () {
  out.sha = hex(await s.digest("SHA-256", te.encode("abc")));
  var hk = await s.importKey("raw", te.encode("key"), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
  var mac = await s.sign("HMAC", hk, te.encode("The quick brown fox jumps over the lazy dog"));
  out.hmac = hex(mac) + ":" + (await s.verify("HMAC", hk, mac, te.encode("The quick brown fox jumps over the lazy dog"))) + ":" + hk.algorithm.hash.name + ":" + hk.algorithm.length;
  var pw = await s.importKey("raw", te.encode("password"), "PBKDF2", false, ["deriveBits", "deriveKey"]);
  out.pbkdf2 = hex(await s.deriveBits({ name: "PBKDF2", hash: "SHA-256", salt: te.encode("salt"), iterations: 1 }, pw, 256));
  var ak = await s.deriveKey({ name: "PBKDF2", hash: "SHA-256", salt: te.encode("salt"), iterations: 1 }, pw, { name: "AES-GCM", length: 256 }, true, ["encrypt", "decrypt"]);
  var iv = crypto.getRandomValues(new Uint8Array(12));
  var ct = await s.encrypt({ name: "AES-GCM", iv: iv }, ak, te.encode("secret"));
  out.gcm = new TextDecoder().decode(await s.decrypt({ name: "AES-GCM", iv: iv }, ak, ct)) + ":" + ct.byteLength + ":" + hex(await s.exportKey("raw", ak)).slice(0, 8);
  var ck = await s.generateKey({ name: "AES-CBC", length: 128 }, true, ["encrypt", "decrypt"]);
  var civ = new Uint8Array(16);
  out.cbc = new TextDecoder().decode(await s.decrypt({ name: "AES-CBC", iv: civ }, ck, await s.encrypt({ name: "AES-CBC", iv: civ }, ck, te.encode("sixteen bytes!!!"))));
  var ec = await s.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"]);
  var sig = await s.sign({ name: "ECDSA", hash: "SHA-256" }, ec.privateKey, te.encode("m"));
  var jwk = await s.exportKey("jwk", ec.publicKey);
  var pub2 = await s.importKey("jwk", jwk, { name: "ECDSA", namedCurve: "P-256" }, true, ["verify"]);
  out.ecdsa = sig.byteLength + ":" + (await s.verify({ name: "ECDSA", hash: "SHA-256" }, pub2, sig, te.encode("m"))) + ":" +
    (await s.verify({ name: "ECDSA", hash: "SHA-256" }, pub2, sig, te.encode("n"))) + ":" + jwk.kty + jwk.crv + ":" + ec.privateKey.usages.join("+") + ":" + ec.publicKey.usages.join("+");
  var rsa = await s.generateKey({ name: "RSASSA-PKCS1-v1_5", modulusLength: 1024, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256" }, true, ["sign", "verify"]);
  var spki = await s.exportKey("spki", rsa.publicKey);
  var rpub = await s.importKey("spki", spki, { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" }, true, ["verify"]);
  out.rsa = (await s.verify("RSASSA-PKCS1-v1_5", rpub, await s.sign("RSASSA-PKCS1-v1_5", rsa.privateKey, te.encode("x")), te.encode("x"))) + ":" + rsa.publicKey.algorithm.modulusLength + ":" + rpub.algorithm.publicExponent.join("");
  var a = await s.generateKey({ name: "ECDH", namedCurve: "P-384" }, false, ["deriveBits"]);
  var b = await s.generateKey({ name: "ECDH", namedCurve: "P-384" }, false, ["deriveBits"]);
  out.ecdh = hex(await s.deriveBits({ name: "ECDH", public: b.publicKey }, a.privateKey, 384)) === hex(await s.deriveBits({ name: "ECDH", public: a.publicKey }, b.privateKey, 384));
  var ed = await s.generateKey("Ed25519", false, ["sign", "verify"]);
  out.ed = await s.verify("Ed25519", ed.publicKey, await s.sign("Ed25519", ed.privateKey, te.encode("e")), te.encode("e"));
  out.errs = [await s.exportKey("raw", hk).catch(function (e) { return e.name; }), await s.digest("MD5", te.encode("")).catch(function (e) { return e.name; }),
    await s.sign("HMAC", pw, te.encode("")).catch(function (e) { return e.name; })].join();
  out.misc = [crypto instanceof Crypto, s instanceof SubtleCrypto, hk instanceof CryptoKey, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(crypto.randomUUID()),
    crypto.getRandomValues(new Uint32Array(4)).some(function (x) { return x !== 0; })].join();
  var c1 = new BroadcastChannel("ch"), c2 = new BroadcastChannel("ch");
  await new Promise(function (r) { c2.onmessage = function (e) { out.bc = e.data.x; r(); }; c1.postMessage({ x: 7 }); });
  out.done = true;
})().catch(function (e) { out.fail = String(e) + " " + e.stack; });
0`)
	var got string
	for i := 0; i < 50; i++ {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		got = eval(t, z, `JSON.stringify(out)`)
		if strings.Contains(got, `"done"`) || strings.Contains(got, `"fail"`) {
			break
		}
	}
	for _, w := range []string{
		`"sha":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"`,
		`"hmac":"f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8:true:SHA-256:24"`,
		`"pbkdf2":"120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"`,
		`"gcm":"secret:22:120fb6cf"`, `"cbc":"sixteen bytes!!!"`,
		`"ecdsa":"64:true:false:ECP-256:sign:verify"`, `"rsa":"true:1024:101"`, `"ecdh":true`, `"ed":true`,
		`"errs":"InvalidAccessError,NotSupportedError,InvalidAccessError"`, `"misc":"true,true,true,true,true"`, `"bc":7`, `"done":true`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in %s", w, got)
		}
	}
}

// A trace (ZEROPOINT_WEB_TRACE) tells of exceptions a page catches,
// clicks and whether anything heard them, and navigations.
func TestScriptTrace(t *testing.T) {
	t.Setenv("ZEROPOINT_WEB_TRACE", "1")
	z := scripted(t, onePage(`<!doctype html><body><button id=b class="sso x">Log in with SSO</button>
<script>
document.getElementById("b").addEventListener("click", function () {
  try { null.boom; } catch (e) {}
  location.href = "https://login.example/authorize";
});
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	b := z.cur.dom.ByID("b")
	z.mouse(b, "click", 1, 1, 0, 0)
	got := strings.Join(z.js.console, "\n")
	for _, w := range []string{`trace: click on button#b.sso.x "Log in with SSO" [position static pointer-events auto] in body < html: 1 listener calls`,
		"trace: thrown: TypeError: Cannot read propert", "'boom'", "trace: navigate to https://login.example/authorize"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
}

// The native value setter, where React and Radix look for it: the
// interface prototype's own property.
func TestScriptNativeValueSetter(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><select id=s><option>a</option><option>b</option></select><input id=i>`), "https://e.com/")
	got := eval(t, z, `var s = document.getElementById("s"), i = document.getElementById("i"), log = [];
s.addEventListener("change", function () { log.push("change:" + s.value); });
var set = Object.getOwnPropertyDescriptor(window.HTMLSelectElement.prototype, "value").set;
set.call(s, "b"); s.dispatchEvent(new Event("change", { bubbles: true }));
Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(i, "typed");
log.push(i.value, typeof Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "checked").get,
  Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, "value") === undefined);
log.join()`)
	if got != "change:b,typed,function,true" {
		t.Errorf("got %s", got)
	}
}

// A trace with ZEROPOINT_WEB_SNAPSHOT writes the document, with its
// boxes and computed styles, a while after a click.
func TestScriptSnapshot(t *testing.T) {
	t.Setenv("ZEROPOINT_WEB_TRACE", "1")
	snaps := t.TempDir()
	t.Setenv("ZEROPOINT_WEB_SNAPSHOT", snaps)
	defer func(d time.Duration) { snapDelay = d }(snapDelay)
	snapDelay = 10 * time.Millisecond
	z := scripted(t, onePage(`<!doctype html><body><button id=b class="sso x">Log in with SSO</button>
<script>document.getElementById("b").addEventListener("click", function () {});</script>`), "https://e.com/")
	z.mouse(z.cur.dom.ByID("b"), "click", 1, 1, 0, 0)
	var files []string
	for i := 0; i < 100 && len(files) == 0; i++ {
		time.Sleep(20 * time.Millisecond) // for the snapshot's timer
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		files, _ = filepath.Glob(filepath.Join(snaps, "snapshot-*.html"))
	}
	if len(files) != 1 {
		t.Fatalf("snapshots: %v", files)
	}
	snap, _ := os.ReadFile(files[0])
	for _, w := range []string{`<button id="b" class="sso x" data-zp="box `, `display: inline-block`, "after a click on button#b"} {
		if !strings.Contains(string(snap), w) {
			t.Errorf("snapshot lacks %q:\n%s", w, snap)
		}
	}
}

// ResizeObserver tells of a target's size once observed and as it
// changes; pointer events come before mouse events, and a cancelled
// pointerdown withholds mousedown and mouseup but not click (Radix
// opens its menus on pointerdown).
func TestScriptResizeAndPointer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0">
<div id=box style="width:100px;height:20px;padding:5px;border:2px solid">x</div><button id=b>Toggle</button>
<script>
var log = [];
var ro = new ResizeObserver(function (es) {
  es.forEach(function (en) { log.push("ro:" + en.contentRect.width + "x" + en.contentRect.height + "/" + en.borderBoxSize[0].inlineSize + "@" + en.contentRect.x); });
});
ro.observe(document.getElementById("box"));
var b = document.getElementById("b");
["pointerdown", "mousedown", "pointerup", "mouseup", "click"].forEach(function (t) {
  b.addEventListener(t, function (ev) {
    log.push(t + (ev.pointerType ? ":" + ev.pointerType + ev.button + "/" + ev.buttons : ""));
    if (t === "pointerdown") { ev.preventDefault(); b.setPointerCapture(ev.pointerId); log.push("cap:" + b.hasPointerCapture(1)); }
  });
});
</script>`), "https://e.com/")
	for i := 0; i < 20; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	eval(t, z, `document.getElementById("box").style.width = "150px"; 0`)
	for i := 0; i < 20; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	b := z.cur.dom.ByID("b")
	z.held = 1 // as Pointer has it
	z.mouse(b, "mousedown", 5, 40, 0, 0)
	z.held = 0
	z.mouse(b, "mouseup", 5, 40, 0, 0)
	z.mouse(b, "click", 5, 40, 0, 0)
	want := "ro:100x20/114@5,ro:150x20/164@5,pointerdown:mouse0/1,cap:true,pointerup:mouse0/0,click:mouse0/0"
	if got := eval(t, z, `log.join() + ",cap:" + b.hasPointerCapture(1)`); got != want+",cap:false" {
		t.Errorf("got  %s\nwant %s", got, want+",cap:false")
	}
}

// A ResizeObserver's first report comes even for a 0x0 target (one not
// shown), and its size once shown is a second: YouTube's grid lays out
// on the second only.
func TestResizeObserverReportsZeroFirst(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0">
<div id=box style="display:none;width:100px;height:20px">x</div>
<script>
var log = [];
new ResizeObserver(function (es) {
  es.forEach(function (en) { log.push(en.contentRect.width + "x" + en.contentRect.height); });
}).observe(document.getElementById("box"));
</script>`), "https://e.com/")
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	eval(t, z, `document.getElementById("box").style.display = "block"; 0`)
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	if got, want := eval(t, z, `log.join()`), "0x0,100x20"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// An element put in an absolutely positioned box since the last layout
// has its client and offset sizes at once (measured without laying the
// page out again), not 0: YouTube's grid reads clientWidth so.
func TestClientSizeInMeasuredBox(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0">
<div id=abs style="position:absolute;top:0;left:20px;width:300px"><p>old</p></div>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	got := eval(t, z, `var a = document.getElementById("abs");
var d = document.createElement("div");
d.style.cssText = "display:flex;padding:0 5px;border:2px solid;height:20px";
a.appendChild(d);
var p = a.querySelector("p"); p.style.width = "100px";
[d.clientWidth, d.offsetWidth, d.getBoundingClientRect().width, d.clientHeight, p.clientWidth, p.offsetWidth].join()`)
	if want := "296,300,300,20,100,100"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A drag's moves say the button's held (MouseEvent.buttons), as map
// libraries need to pan: they let go when it's not.
func TestScriptDragButtons(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div style="height:300px">x</div><script>
var log = [];
["mousedown", "mousemove", "mouseup", "pointermove"].forEach(function (t) {
  document.addEventListener(t, function (ev) { log.push(t + ":" + ev.button + "/" + ev.buttons); }, true);
});
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonRight, X: 10, Y: 10})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Held: true, Button: zp.ButtonRight, X: 20, Y: 10})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonRight, X: 20, Y: 10})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 30, Y: 10})
	want := "mousedown:2/2,pointermove:-1/2,mousemove:0/2,mouseup:2/0,pointermove:-1/0,mousemove:0/0"
	if got := eval(t, z, `log.join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A style a script changes and then measures, between frames, as
// Floating UI positions a menu (a transform, then getBoundingClientRect),
// still reaches the page: measuring restyled it without a layout, and
// the frame then thought nothing had changed.
func TestScriptRestyleMeasuredReachesPage(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div style="height:300px">top</div>
<div id=w style="position:fixed;left:0;top:0;transform:translate(0px,-200%)"><div style="height:135px">Light</div></div>`), "https://e.com/")
	w := z.cur.dom.ByID("w")
	for _, to := range [][2]float32{{500, 45}, {300, 10}} {
		// Restyled twice before the frame, as Radix does (the transform,
		// then its variables).
		got := eval(t, z, fmt.Sprintf(`var w = document.getElementById("w"); w.style.transform = "translate(%vpx, %vpx)";
			w.getBoundingClientRect(); w.style.setProperty("--avail", "%vpx");
			var r = w.getBoundingClientRect(); r.left + "," + r.top`, to[0], to[1], to[0]))
		if want := fmt.Sprintf("%v,%v", to[0], to[1]); got != want {
			t.Errorf("measured %s, want %s", got, want)
		}
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		if r := z.page.Rects()[w]; r[0] != to[0] || r[1] != to[1] {
			t.Errorf("laid out at %v, want %v", r, to)
		}
		if got := eval(t, z, `var r = document.getElementById("w").getBoundingClientRect(); r.left + "," + r.top`); got != fmt.Sprintf("%v,%v", to[0], to[1]) {
			t.Errorf("after the frame, measured %s, want %v", got, to)
		}
	}
}

// SVG attributes a script sets keep their case (React builds icons with
// setAttribute("viewBox", …)): lowercased, the icon wasn't scaled to its
// box and was cut off.
func TestScriptSVGAttributeCase(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d></div><script>
var ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg");
s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("width", "18");
document.getElementById("d").appendChild(s);
var h = document.createElement("div"); h.setAttribute("DATA-X", "1");
</script>`), "https://e.com/")
	want := "0 0 24 24,true,false,1,true"
	if got := eval(t, z, `[s.getAttribute("viewBox"), s.hasAttribute("viewBox"), s.hasAttribute("viewbox"), h.getAttribute("data-x"), h.hasAttribute("Data-X")].join()`); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := z.cur.dom.ByID("d").FirstChild.Attr("viewBox"); got != "0 0 24 24" {
		t.Errorf("viewBox in the tree: %q", got)
	}
}

// A canvas with a 2D context has no WebGL: getContext("webgl") says so
// (null), rather than not being there (Mapbox GL crashed on it); its size
// reflects its attributes. (The 2D context:
// zcanvas_test.go.)
func TestScriptCanvasElement(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><canvas id=c width=40></canvas><script>
var c = document.getElementById("c"), log = [];
log.push(c instanceof HTMLCanvasElement, c.width, c.height, String(c.getContext("2d")), c.getContext("webgl"), c.toDataURL().slice(0, 22));
c.height = 70.9; log.push(c.getAttribute("height"), c.height);
c.toBlob(function (b) { log.push("blob:" + b); });
</script>`), "https://e.com/")
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	want := "true,40,150,[object CanvasRenderingContext2D],,data:image/png;base64,,70,70,blob:[object Blob]"
	if got := eval(t, z, `log.join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// User Timing: marks and measures are kept, found and cleared (Next.js
// clears its hydration marks; a missing clearMarks blanked a page).
func TestScriptUserTiming(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
function all() { return performance.getEntries().filter(function (e) { return e.entryType !== "visibility-state"; }).length; }
var a = performance.mark("a", { startTime: 5, detail: { x: 1 } }), b = performance.mark("b", { startTime: 12 });
var m = performance.measure("a-b", "a", "b"), o = performance.measure("o", { start: 2, duration: 3 });
var log = [a instanceof PerformanceMark, a.entryType, a.detail.x, m.duration, m instanceof PerformanceMeasure, o.startTime, o.duration,
  performance.getEntriesByType("mark").length, performance.getEntriesByName("a-b")[0] === m, all()];
try { performance.measure("bad", "nope"); } catch (err) { log.push(err.name); }
performance.clearMarks("a"); log.push(performance.getEntriesByType("mark").length);
performance.clearMarks(); performance.clearMeasures(); log.push(all(), typeof performance.timing.navigationStart);
</script>`), "https://e.com/")
	want := "true,mark,1,7,true,2,3,2,true,5,SyntaxError,1,1,number" // the navigation entry stays
	if got := eval(t, z, `log.join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// isEqualNode compares nodes as the DOM does (Next.js updates the head
// with it).
func TestScriptIsEqualNode(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<div id=a class=x title=t><b>hi</b> there</div><div id=b title=t class=x><b>hi</b> there</div>
<div id=c class=x title=t><b>hi</b> there!</div><script>
function el(id) { return document.getElementById(id); }
el("b").id = "a";
var log = [el("a").isEqualNode(document.querySelectorAll("div")[1]), el("c").isEqualNode(document.querySelectorAll("div")[0]),
  el("c").isEqualNode(null), document.createTextNode("x").isEqualNode(document.createTextNode("x")),
  document.createElement("meta").isEqualNode(document.createElement("META"))];
</script>`), "https://e.com/")
	if got, want := eval(t, z, `log.join()`), "true,false,false,true,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Media elements given what can't be played (video isn't decoded yet)
// behave as a browser's do: the load ends in error code 4 and an error
// event, then play()'s promise is rejected; a <video>'s canPlayType says
// "" (JW Player failed on a missing load()).
func TestScriptMediaElement(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><video id=v muted></video><audio id=a><source src=a.ogg></audio><script>
var v = document.getElementById("v"), a = document.getElementById("a"), log = [];
log.push(v instanceof HTMLMediaElement, a instanceof HTMLMediaElement, v instanceof HTMLElement, HTMLMediaElement.HAVE_NOTHING,
  v.readyState, v.networkState, v.paused, isNaN(v.duration), v.buffered.length, v.canPlayType("video/mp4"), v.muted, v.defaultMuted,
  v.videoWidth, v.textTracks.length);
v.addEventListener("loadstart", function () { log.push("loadstart"); });
v.addEventListener("error", function () { log.push("error:" + v.error.code + ":" + v.networkState); });
a.querySelector("source").addEventListener("error", function () { log.push("source-error"); });
v.src = "movie.mp4";
v.play().catch(function (err) { log.push("play:" + err.name); });
a.load();
try { v.volume = 2; } catch (err) { log.push(err.name); }
v.muted = false; log.push(v.muted, v.defaultMuted);
</script>`), "https://e.com/")
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	waitJS(t, z, `log.some(function (l) { return /^play:/.test(l); }) && log.indexOf("source-error") >= 0`) // (each load fails on its own goroutine: in either order)
	want := "true,true,true,0,0,0,true,true,0,maybe,true,true,0,0,IndexSizeError,false,true,loadstart,error:4:3,play:NotSupportedError,source-error"
	if got := eval(t, z, `log.filter(function (l) { return l !== "source-error"; }).concat("source-error").join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Keys typed in a form field reach the page first (keydown, keypress,
// keyup at the field), which may keep them from the control: Google's
// search box is a textarea whose Enter its keydown handler takes to
// search.
func TestScriptFieldKeys(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><form action="/search"><textarea id=q name=q></textarea></form><script>
var q = document.getElementById("q"), log = [];
["keydown", "keypress", "keyup"].forEach(function (t) {
  q.addEventListener(t, function (e) {
    log.push(t + ":" + e.key);
    if (t === "keydown" && e.key === "Enter") { e.preventDefault(); log.push("search:" + q.value); }
  });
});
</script>`), "https://e.com/")
	q := z.fieldAt(z.cur.dom.ByID("q"))
	if q == nil {
		t.Fatal("no field")
	}
	if z.ControlKey(q.id, zp.WebKey{Key: zp.Key('x'), Text: "x", Pressed: true}) {
		t.Error("a key the page didn't prevent was kept from the control")
	}
	z.ControlEvent(zp.TextChanged{ID: q.id, Text: "x"})
	z.ControlKey(q.id, zp.WebKey{Key: zp.Key('x')})
	if !z.ControlKey(q.id, zp.WebKey{Key: zp.KeyEnter, Pressed: true}) {
		t.Error("the Enter the page prevented went to the control")
	}
	want := "keydown:x,keypress:x,keyup:x,keydown:Enter,search:x"
	if got := eval(t, z, `log.join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A field keeps its control while the page changes around it (Google
// opens its suggestions under the search box as the first letter is
// typed): with a new ID, the control being typed in was another.
func TestScriptFieldKeepsControl(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><form><textarea id=q name=q></textarea></form><script>
document.getElementById("q").addEventListener("input", function () {
  var ul = document.createElement("ul"); ul.innerHTML = "<li><input name=other></li>"; document.body.appendChild(ul);
});
</script>`), "https://e.com/")
	q := z.fieldAt(z.cur.dom.ByID("q"))
	id := q.id
	z.ControlEvent(zp.TextChanged{ID: id, Text: "w"})
	z.Settle(testText, 800, 600, 20*time.Millisecond)
	if len(z.form.fields) != 2 {
		t.Fatalf("the page's new field isn't there: %d fields", len(z.form.fields))
	}
	if now := z.fieldAt(z.cur.dom.ByID("q")); now == nil || now.id != id {
		t.Fatalf("the field's control changed: %q, was %q", now.id, id)
	}
	z.ControlEvent(zp.TextChanged{ID: id, Text: "we"})
	if got := eval(t, z, `document.getElementById("q").value`); got != "we" {
		t.Errorf("value: %q", got)
	}
}

// A trace says when the page's script reloads it, and from where: it
// looked like a reload from nowhere (Google's challenge page).
func TestScriptTraceReload(t *testing.T) {
	t.Setenv("ZEROPOINT_WEB_TRACE", "1")
	z := scripted(t, onePage(`<!doctype html><body><script>
function again() { location.reload(); }
setTimeout(again, 0);
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 20*time.Millisecond)
	got := strings.Join(z.js.console, "\n")
	if !strings.Contains(got, "trace: reload, by the page's script\n\tat again (") {
		t.Errorf("no reload traced:\n%s", got)
	}
}

// A sheet's rules are of CSSOM's kinds (Google's page tests them with
// instanceof CSSStyleRule).
func TestScriptCSSRuleKinds(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
a.x, b { color: red; margin: 0 !important }
@media (min-width: 10px) { p { color: blue } }
@font-face { font-family: F; src: url(f.woff) }
@keyframes spin { from { opacity: 0 } to { opacity: 1 } }
</style><body>`), "https://e.com/")
	got := eval(t, z, `var r = document.styleSheets[0].cssRules; [
  r.length, r[0] instanceof CSSStyleRule, r[0] instanceof CSSRule, r[0].type, r[0].selectorText,
  r[0].style.getPropertyValue("color"), r[0].style.getPropertyPriority("margin"), r[0].style.length,
  r[1] instanceof CSSMediaRule, r[1] instanceof CSSGroupingRule, r[1].media.mediaText, r[1].cssRules[0].selectorText, r[1].cssRules[0].parentRule === r[1],
  r[2] instanceof CSSFontFaceRule, r[2].style.getPropertyValue("font-family"),
  r[3] instanceof CSSKeyframesRule, r[3].name, r[3].cssRules.length, r[3].findRule("to").style.getPropertyValue("opacity"),
  CSSRule.STYLE_RULE, r[0].parentStyleSheet === document.styleSheets[0],
  (function () { try { new CSSStyleRule(); return "made"; } catch (e) { return e.name; } })()].join()`)
	want := "4,true,true,1,a.x, b,red,important,5,true,true,(min-width: 10px),p,true,true,F,true,spin,2,1,1,true,TypeError"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// XMLSerializer (Google's search suggestions use it).
func TestScriptXMLSerializer(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd"><body><div id=d class="a&quot;b">x &lt; y<br><img src=i.png><!--c--><svg viewBox="0 0 2 2"><path d="M0 0"/></svg><p></p></div>`), "https://e.com/")
	got := eval(t, z, `var s = new XMLSerializer();
s.serializeToString(document.getElementById("d")) + "|" + s.serializeToString(document.createTextNode("a<b&c")) + "|" + s.serializeToString(document.doctype) + "|" + document.doctype.name`)
	want := `<div xmlns="http://www.w3.org/1999/xhtml" id="d" class="a&quot;b">x &lt; y<br /><img src="i.png" /><!--c--><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 2"><path d="M0 0"/></svg><p></p></div>|a&lt;b&amp;c|<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">|html`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// navigator says what the requests' headers say (Sec-CH-UA,
// no DNT), with the system's own values.
func TestScriptNavigatorHonest(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `var d = navigator.userAgentData, out = [d.brands.map(b => b.brand + "/" + b.version).join(" "), d.mobile, typeof d.platform,
  navigator.doNotTrack, navigator.hardwareConcurrency > 0, JSON.stringify(d).indexOf("zeropoint") > 0];
d.getHighEntropyValues(["bitness", "nonsense"]).then(v => out.push(v.bitness, "nonsense" in v));
out.join()`)
	if got != "zeropoint/"+strconv.Itoa(majorVersion())+" Not/A)Brand/8 Chromium/159,false,string,,true,true" {
		t.Errorf("got %s", got)
	}
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `out.slice(6).join()`); got != "64,false" && got != "32,false" {
		t.Errorf("high entropy: %s", got)
	}
}

// The browser's own functions are named by their properties and print
// as native code, whether written in Go or in the prelude; a page's
// don't.
func TestScriptBuiltinsNative(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `[String(document.createElement), String(fetch), fetch.name, String(Object.getOwnPropertyDescriptor(Document.prototype, "body").get),
  String(XMLSerializer), setTimeout.name, String(function mine() { return 1 })].join("|")`)
	want := "function createElement() { [native code] }|function fetch() { [native code] }|fetch|function get body() { [native code] }|function XMLSerializer() { [native code] }|setTimeout|function mine() { return 1 }"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The interfaces are as WebIDL makes them: tagged with their names, the
// constructors chained as the prototypes are, and nothing internal to
// be seen on nodes and events.
func TestScriptInterfaceShape(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d></div>`), "https://e.com/")
	for js, want := range map[string]string{
		`Object.prototype.toString.call(document.getElementById("d"))`: "[object HTMLDivElement]",
		`String(document)`: "[object HTMLDocument]",
		`Object.prototype.toString.call(new MouseEvent("click"))`: "[object MouseEvent]",
		`Object.getPrototypeOf(HTMLDivElement) === HTMLElement && Object.getPrototypeOf(HTMLElement) === Element && Object.getPrototypeOf(Element) === Node && Object.getPrototypeOf(Node) === EventTarget`: "true",
		`Object.getPrototypeOf(MouseEvent) === UIEvent && Object.getPrototypeOf(UIEvent) === Event`:                                                                                                         "true",
		`Object.getPrototypeOf(EventTarget) === Function.prototype`:                                                                                                                                         "true",
		`Object.getOwnPropertySymbols(document.body).length + Object.getOwnPropertySymbols(new Event("x")).length`:                                                                                          "0",
		`Object.prototype.toString.call([])`: "[object Array]",
		`String(CSS)`:                        "[object CSS]",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s: %s, want %s", js, got, want)
		}
	}
}

// Events made by scripts have their kinds' fields, from the dictionary
// or the defaults, on the interfaces' prototypes; isTrusted is their own.
func TestScriptEventFields(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for js, want := range map[string]string{
		`var m = new MouseEvent("click", {clientX: 5, ctrlKey: 1, button: 2, foo: 1}); [m.clientX, m.pageX, m.x, m.ctrlKey, m.shiftKey, m.button, m.which, m.foo, m.getModifierState("Control"), m.relatedTarget].join()`: "5,5,5,true,false,2,3,,true,",
		`var k = new KeyboardEvent("keydown", {key: "a", keyCode: 65}); [k.key, k.code, k.keyCode, k.which, k.repeat, KeyboardEvent.DOM_KEY_LOCATION_NUMPAD].join()`:                                                      "a,,65,65,false,3",
		`[new CustomEvent("x").detail, new CustomEvent("x", {detail: 7}).detail, new PointerEvent("pointerdown").width, new WheelEvent("wheel", {deltaY: 100}).wheelDeltaY].join()`:                                       ",7,1,-100",
		`Object.getOwnPropertyNames(new Event("x", {bubbles: true})).join() + " " + ("type" in Event.prototype) + " " + new Event("x", {bubbles: true}).bubbles`:                                                          "isTrusted true true",
		`["clientX" in MouseEvent.prototype, Object.getOwnPropertyDescriptor(MouseEvent.prototype, "clientX").get.name, Event.BUBBLING_PHASE].join()`:                                                                     "true,get clientX,3",
		`try { new Event(); "made" } catch (e) { e.name }`: "TypeError",
		`var c = new MouseEvent("x"); c.initMouseEvent("click", true, true, null, 0, 0, 0, 9, 0); [c.type, c.bubbles, c.clientX].join()`:                                      "click,true,9",
		`[new MessageEvent("message", {data: 1, origin: "o"}).origin, new MessageEvent("message").ports.length, typeof TransitionEvent, typeof PromiseRejectionEvent].join()`: "o,0,function,function",
		`var s = new Event("x"); s.cancelBubble = true; s.cancelBubble`:                                                                                                       "true",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// The objects the platform hands out are of their interfaces, with the
// members on the prototypes and nothing extra of their own.
func TestScriptPlatformInterfaces(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><form name=f><input id=q name=q required></form><p class=c>a</p><p class=c>b</p>`), "https://e.com/")
	for js, want := range map[string]string{
		`[navigator instanceof Navigator, Object.getOwnPropertyNames(navigator).length, typeof Object.getOwnPropertyDescriptor(Navigator.prototype, "userAgent").get, String(navigator), navigator.plugins.length, navigator.pdfViewerEnabled].join()`: "true,0,function,[object Navigator],5,true",
		`Object.getOwnPropertyNames(Object.prototype).sort().join()`:                                       "__defineGetter__,__defineSetter__,__lookupGetter__,__lookupSetter__,__proto__,constructor,hasOwnProperty,isPrototypeOf,propertyIsEnumerable,toLocaleString,toString,valueOf",
		`try { Navigator.prototype.userAgent } catch (e) { e.name }`:                                       "TypeError",
		`try { new Navigator() } catch (e) { e.message.replace("Failed to construct 'Navigator': ", "") }`: "Illegal constructor",
		`[screen instanceof Screen, screen instanceof EventTarget, history instanceof History, performance instanceof Performance, location instanceof Location, Object.keys(location).includes("href"), window instanceof Window, String(window)].join()`:                "true,true,true,true,true,true,true,[object Window]",
		`var l = document.querySelectorAll("p"); [l instanceof NodeList, Array.isArray(l), l.length, l.item(1).textContent, typeof l.forEach, l.forEach === Array.prototype.forEach, [...l].length].join()`:                                                               "true,false,2,b,function,true,2",
		`var h = document.getElementsByClassName("c"); [h instanceof HTMLCollection, h.length, typeof h.forEach, document.forms.f.tagName, document.forms.namedItem("f") === document.forms[0], document.forms[0].elements instanceof HTMLFormControlsCollection].join()`: "true,2,undefined,FORM,true,true",
		`localStorage.setItem("k", "v"); [localStorage instanceof Storage, Object.keys(localStorage).join(), localStorage.length, localStorage.getItem("k"), "getItem" in Storage.prototype].join()`:                                                                      "true,k,1,v,true",
		`var q = document.getElementById("q"); var a = q.attributes; [a instanceof NamedNodeMap, a.length, a[0] instanceof Attr, a.getNamedItem("name").value, a.name.ownerElement === q, q.attributes[0] === q.attributes[0], a[0].nodeType].join()`:                     "true,3,true,q,true,true,2",
		`var q = document.getElementById("q"); [q.validity instanceof ValidityState, q.validity.valueMissing, q.validity.valid].join()`:                                                                                                                                   "true,true,false",
		`var q = document.getElementById("q"), r = q.getBoundingClientRect(); [r instanceof DOMRect, r instanceof DOMRectReadOnly, typeof r.toJSON().width, q.getClientRects() instanceof DOMRectList, new DOMRect(1, 2, 3, 4).right].join()`:                             "true,true,number,true,4",
		`var m = matchMedia("(min-width: 1px)"); var hits = 0; m.addListener(() => hits++); m.dispatchEvent(new Event("change")); [m instanceof MediaQueryList, m.matches, m.media, hits].join()`:                                                                         "true,true,(min-width: 1px),1",
		`var s = getSelection(); s.selectAllChildren(document.querySelector("p")); [s instanceof Selection, s.rangeCount, s.type, String(s), s === document.getSelection()].join()`:                                                                                       "true,1,Range,a,true",
		`var x = new DOMException("m", "NotFoundError"); [x.code, DOMException.NOT_FOUND_ERR, x.name, x.message, x instanceof Error, Object.keys(x).length, Object.prototype.toString.call(x)].join()`:                                                                    "8,8,NotFoundError,m,true,0,[object DOMException]",
		`[typeof GoError, "onclick" in document.createTextNode("x"), "onclick" in document.body, "onclick" in window, "oncopy" in window, "ontouchstart" in window].join()`:                                                                                               "undefined,false,true,true,false,false",
		`[typeof Object.getOwnPropertyDescriptor(window, "document").get, Node.DOCUMENT_POSITION_CONTAINED_BY, document.body.DOCUMENT_POSITION_FOLLOWING, screenX].join()`:                                                                                                "function,16,4,0",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// createElement and setAttribute throw for names that aren't names, as
// pages' old IE paths count on (createElement('<iframe name="x">') is
// meant to throw, and the page then makes the iframe and names it).
func TestScriptInvalidNames(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	js := `function err(f) { try { f(); return "ok"; } catch (e) { return e.name; } }
[err(() => document.createElement('<iframe name="x">')), err(() => document.createElement("1a")), err(() => document.createElement("")),
 err(() => document.createElement("my-el")), err(() => document.createElement("a:b")), err(() => document.createElementNS("http://www.w3.org/2000/svg", "svg:rect")),
 err(() => document.body.setAttribute("a b", "")), err(() => document.body.setAttribute("x=", "")), err(() => document.body.toggleAttribute("")),
 err(() => document.body.setAttribute("data-x", "1")), err(() => document.body.setAttribute("@click", "1"))].join()`
	if got, want := eval(t, z, js), "InvalidCharacterError,InvalidCharacterError,InvalidCharacterError,ok,ok,ok,InvalidCharacterError,InvalidCharacterError,InvalidCharacterError,ok,ok"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// DOMPoint and DOMMatrix: made from nothing, 6 or 16 values, a CSS
// transform or an init; the operations, in the order WebIDL gives; the
// read-only kinds' copies; and a canvas's transform as one.
func TestScriptGeometry(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for js, want := range map[string]string{
		`var m = new DOMMatrix(); [m.is2D, m.isIdentity, String(m), m instanceof DOMMatrixReadOnly, WebKitCSSMatrix === DOMMatrix].join()`:                   "true,true,matrix(1, 0, 0, 1, 0, 0),true,true",
		`var m = new DOMMatrix([1, 2, 3, 4, 5, 6]), p = m.transformPoint({x: 1, y: 1}); [m.a, m.d, m.m41, m.f, p.x, p.y, p.w, p instanceof DOMPoint].join()`: "1,4,5,6,9,12,1,true",
		`String(new DOMMatrix().translate(10, 20).scale(2))`:                         "matrix(2, 0, 0, 2, 10, 20)",
		`String(new DOMMatrix().scale(2).multiply(new DOMMatrix().translate(5, 0)))`: "matrix(2, 0, 0, 2, 10, 0)",
		`String(new DOMMatrix([1, 2, 3, 4, 5, 6]).flipX())`:                          "matrix(-1, -2, 3, 4, 5, 6)",
		`var m = new DOMMatrix().rotate(90); [m.a, m.b, m.c, m.d].map(v => Math.round(v * 1e6) / 1e6 + 0).join(" ") + "," + m.is2D + "," + new DOMMatrix().rotate(10, 0, 0).is2D`: "0 1 -1 0,true,false",
		`String(new DOMMatrix([2, 0, 0, 4, 6, 8]).inverse())`: "matrix(0.5, 0, 0, 0.25, -3, -2)",
		`var n = new DOMMatrix([0, 0, 0, 0, 0, 0]).inverse(); [isNaN(n.a), n.is2D, (() => { try { String(n) } catch (e) { return e.name } })()].join()`:                                                                                                                                                               "true,false,InvalidStateError",
		`var m = new DOMMatrix([1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 2, 3, 4, 1]).inverse(); [m.m41, m.m42, m.m43, m.is2D].join()`:                                                                                                                                                                                     "-2,-3,-4,false",
		`[String(new DOMMatrix("translate(10px, 5px) scale(2)")), new DOMMatrix("rotateX(0deg)").is2D, new DOMMatrix("none").isIdentity, (() => { try { new DOMMatrix("translate(1em)") } catch (e) { return e.name } })()].join()`:                                                                                   "matrix(2, 0, 0, 2, 10, 5),false,true,SyntaxError",
		`var m = new DOMMatrix().translate(0, 0, 5); [m.is2D, m.m43, String(m).slice(0, 9)].join()`:                                                                                                                                                                                                                   "false,5,matrix3d(",
		`[DOMMatrix.fromMatrix({a: 2, m11: 2}).a, (() => { try { DOMMatrix.fromMatrix({a: 1, m11: 2}) } catch (e) { return e.name } })(), DOMMatrixReadOnly.fromMatrix({}) instanceof DOMMatrix, DOMMatrix.fromFloat32Array(new Float32Array([1, 0, 0, 1, 3, 4])).e, new DOMMatrix().toFloat64Array().length].join()`: "2,TypeError,false,3,16",
		`var r = new DOMMatrixReadOnly([1, 0, 0, 1, 0, 0]), t = r.translate(1, 2); [t instanceof DOMMatrix, r.e, t.e, typeof r.translateSelf, "a" in r].join()`:                                                                                                                                                       "true,0,1,undefined,true",
		`var m = new DOMMatrix(); m.e = 7; m.m33 = 2; [m.e, m.m41, m.is2D, new DOMMatrix(m).m33].join()`:                                                                                                                                                                                                              "7,7,false,2",
		`var p = new DOMPoint(1, 2), q = new DOMPointReadOnly(1, 2, 3); p.x = 5; [p.x, p.w, JSON.stringify(q), q.matrixTransform(new DOMMatrix().scale(3)).y, DOMPoint.fromPoint({y: 4}).y].join()`:                                                                                                                   `5,1,{"x":1,"y":2,"z":3,"w":1},6,4`,
		`var x = document.createElement("canvas").getContext("2d"); x.setTransform(new DOMMatrix().translate(3, 4)); var t = x.getTransform(); [t instanceof DOMMatrix, t.e, t.f].join()`:                                                                                                                             "true,3,4",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// What the platform's script objects showed that browsers' don't (own
// fields, underscore internals), and the members and answers they lacked.
func TestScriptPlatformGaps(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><form><label for=i>L</label><label>M <input id=i value=hello required></label><input type=number id=n min=0 max=10 step=2 value=4><input type=date id=d value=2026-12-04><input type=file id=f><textarea id=t>abc</textarea></form>`), "https://e.com/")
	for js, want := range map[string]string{
		// Nothing of their own: fields are prototype accessors, internals private.
		`var x = new XMLHttpRequest(); x.open("GET", "/"); var mc = new MessageChannel(); [x, new URL("https://a.b/?q"), new Response("r"), new Request("/q"), new Blob(["b"]), new File(["f"], "n"), document.createRange(), new Headers({a: "1"}), new FormData(), mc.port1, performance.mark("m")].map(function (o) { return Object.getOwnPropertyNames(o).length + Object.getOwnPropertySymbols(o).length; }).join("")`: "00000000000",
		`try { Response.prototype.status } catch (e) { e.message }`:                                                                                                                                     "Illegal invocation",
		`[Response, URL, Headers, FormData, XMLHttpRequest].every(function (C) { return C.prototype.constructor === C; })`:                                                                              "true",
		`[CSS.supports("display", "grid"), CSS.supports("display", "nope"), CSS.supports("(display: flex) and (not (color: zzz))"), CSS.supports("gap: 1px"), CSS.supports("selector(:is(a))")].join()`: "true,false,true,true,true",
		`try { null.x } catch (e) { e.message }`: "Cannot read properties of null (reading 'x')",
		`[HTMLElement.name, String(Node), MouseEvent.name, Object.keys(window).filter(function (k) { return /^[A-Z]/.test(k); }).length, Object.getPrototypeOf(DOMException) === Function.prototype, Object.keys(new DOMParser()).length, typeof new DOMParser().parseFromString("<p>", "text/html")].join()`:                                                                                            "HTMLElement,function Node() { [native code] },MouseEvent,0,true,0,object",
		`var r = document.createRange(); r.selectNodeContents(document.body); ["startContainer" in AbstractRange.prototype, Object.getOwnPropertyNames(Range.prototype).includes("endOffset"), r.endContainer === document.body, r.collapsed, new StaticRange({startContainer: document.body, startOffset: 0, endContainer: document.body, endOffset: 0}).collapsed].join()`:                             "false,false,true,false,true",
		`[URL.parse("nope"), URL.parse("https://a.b/x").pathname, new Request("/").isReloadNavigation, new File([], "f", {lastModified: 5}).lastModified, typeof new Blob([]).bytes].join()`:                                                                                                                                                                                                             ",/x,false,5,function",
		`[(n => Math.abs(n - Math.round(n)) < 1e-5)(performance.now() * 10), performance.getEntriesByType("navigation")[0] instanceof PerformanceNavigationTiming, performance.getEntriesByType("navigation")[0].type, performance.getEntriesByType("navigation")[0].domInteractive > 0, performance.timing.navigationStart === Math.round(performance.timeOrigin), performance.navigation.type].join()`: "true,true,navigate,true,true,0",
		`var q = new Request("/a", {method: "POST", body: "hi"}); [q.method, q.url, q.headers.get("content-type"), q.bodyUsed, q.signal instanceof AbortSignal, typeof q.text, q.body].join()`:                                                                                                                                                                                                           "POST,https://e.com/a,text/plain;charset=UTF-8,false,true,function,[object ReadableStream]",
		`try { new Request("/a", {body: "x"}) } catch (e) { e.name }`:                                         "TypeError",
		`var b = new Blob(["héllo"], {type: "t/x"}); [b.size, b.type, new File(["ab"], "n.txt").name].join()`: "6,t/x,n.txt",
		`var i = document.createElement("input"); i.value = "hello"; [i.selectionStart, (i.setSelectionRange(1, 3), i.selectionStart + "-" + i.selectionEnd), (i.setRangeText("XY"), i.value + ":" + i.selectionStart + "-" + i.selectionEnd), (i.select(), i.selectionEnd), (i.value = "z", i.selectionStart)].join()`: "5,1-3,hXYlo:1-3,5,1",
		`var i = document.getElementById("i"); i.value = "v"; [i.labels.length, i.willValidate, i.validationMessage, (i.value = "", i.validationMessage), i.checkValidity()].join("|")`:                                                                                                                                 "2|true||Please fill out this field.|false",
		`var n = document.getElementById("n"); [n.valueAsNumber, (n.stepUp(), n.value), (n.stepUp(5), n.value), n.selectionStart, (n.valueAsNumber = 3, n.value)].join()`:                                                                                                                                               "4,6,10,,3",
		`var d = document.getElementById("d"); [d.valueAsDate.toISOString(), (d.stepUp(), d.value)].join()`:                                                                                                                                                                                                             "2026-12-04T00:00:00.000Z,2026-12-05",
		`var f = document.getElementById("f"); [f.files instanceof FileList, f.files.length, document.getElementById("i").files, document.getElementById("t").textLength, "min" in document.body, "select" in document.body].join()`:                                                                                    "true,0,,3,false,false",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// Properties that are writable in browsers are writable here too: strict
// code assigning one threw (GitHub's React app set <meta>'s content and
// fell to its error page). An element without one gets its own.
func TestScriptWritableReflections(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><head><meta name=route content=a></head><body>`), "https://e.com/")
	got := eval(t, z, `"use strict"; var out = [];
var m = document.querySelector("meta"); m.content = "b"; out.push(m.getAttribute("content"));
var a = document.createElement("a"); a.href = "https://x.com:8080/p?q=1#h";
a.hash = "z"; a.search = "?k=2"; a.pathname = "n/m"; a.port = "443"; a.hostname = "y.org"; a.protocol = "http:"; out.push(a.href);
a.port = ""; a.host = "w.net:81"; out.push(a.href);
var d = document.createElement("div"); d.hash = "x"; d.content = 1; d.length = 3; out.push(d.hash, d.content, d.length, Object.keys(d).join("+"));
d.contentEditable = "true"; out.push(d.getAttribute("contenteditable"), d.contentEditable); d.contentEditable = "inherit"; out.push(d.hasAttribute("contenteditable"));
try { d.contentEditable = "bad" } catch (e) { out.push(e.name) }
d.draggable = true; out.push(d.getAttribute("draggable"));
var s = document.createElement("select"); s.length = 2; out.push(s.options.length); s.length = 1; out.push(s.options.length);
var p = document.createElement("p"); document.body.appendChild(p); var b = document.createElement("b"); p.appendChild(b); b.outerText = "x\ny"; out.push(p.innerHTML);
try { document.createElement("template").content = 1 } catch (e) { out.push(e.name) }
out.join(" | ")`)
	want := "b | http://y.org/n/m?k=2#z | http://w.net:81/n/m?k=2#z | x | 1 | 3 | hash+content+length | true | true | false | SyntaxError | true | 2 | 1 | x<br>y | TypeError"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// clientWidth and clientHeight are the padding box (borders left out),
// clientLeft and clientTop the borders, and scrollWidth and scrollHeight
// at least that and as far as the content reaches. Google's search box
// (a textarea with an 8px bottom border) took its border for text that
// didn't fit, and grew to two rows.
func TestScriptClientAndScrollSizes(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0">
<div id=a style="width:100px;height:50px;padding:5px;border:3px solid;border-left-width:7px;overflow:hidden"><div style="height:200px;width:300px"></div></div>
<textarea id=q rows=1 style="line-height:22px;padding:14px 0 3px;border:0;border-bottom:8px solid;width:300px;white-space:nowrap;overflow:hidden">one</textarea>
<textarea id=r rows=1 style="line-height:22px;padding:0;border:0;width:300px">one
two</textarea>
<span id=s>inline</span>`), "https://e.com/")
	got := eval(t, z, `["a", "q", "r", "s"].map(function (i) { var e = document.getElementById(i);
	  return [e.clientWidth, e.clientHeight, e.clientLeft, e.clientTop, e.scrollWidth, e.scrollHeight, e.offsetHeight].join(" "); }).join(", ")`)
	want := "110 60 7 3 310 210 66, 300 39 0 0 300 39 47, 300 22 0 0 300 44 22, 0 0 0 0 0 0 17"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A text field's selection is the user's: the control's caret reaches
// the page (with selectionchange and select), and a script's
// setSelectionRange goes to the control. Offsets are UTF-16 units to
// the script, runes to the control.
func TestScriptSelectionShared(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><input id=q value="a😀bc">
<script>
var log = [], q = document.getElementById("q");
q.addEventListener("select", function () { log.push("select") });
q.addEventListener("selectionchange", function () { log.push("change " + q.selectionStart + "-" + q.selectionEnd + " " + q.selectionDirection) });
</script>`), "https://e.com/")
	q := z.form.byNode[z.cur.dom.ByID("q")]
	// The caret after the emoji (2 runes in, 3 units).
	z.ControlEvent(zp.SelectionChanged{ID: q.id, Anchor: 2, Caret: 2})
	if got := eval(t, z, `q.selectionStart + " " + q.selectionEnd + " " + q.selectionDirection`); got != "3 3 "+noDirection {
		t.Errorf("caret: %s", got)
	}
	// Shift+Left over the emoji.
	z.ControlEvent(zp.SelectionChanged{ID: q.id, Anchor: 2, Caret: 1})
	if got := eval(t, z, `q.selectionStart + " " + q.selectionEnd + " " + q.selectionDirection`); got != "1 3 backward" {
		t.Errorf("selection: %s", got)
	}
	// The same again says nothing.
	z.ControlEvent(zp.SelectionChanged{ID: q.id, Anchor: 2, Caret: 1})
	z.js.pump(true) // the events are tasks
	if got := eval(t, z, `log.join("; ")`); got != "change 1-3 backward; select" {
		t.Errorf("events: %s", got)
	}
	// Setting the value to what it is keeps the caret; a new value moves it to the end.
	if got := eval(t, z, `q.value = q.value; q.selectionStart`); got != "1" {
		t.Errorf("same value: %s", got)
	}
	// A script's selection goes to the control, in runes: "bc" is runes 2-4.
	zupdate(z)
	eval(t, z, `q.setSelectionRange(3, 5)`)
	v := z.form.value(q)
	if v.sel != [2]int{2, 4} || v.sels != 1 {
		t.Errorf("selected: %v, %d", v.sel, v.sels)
	}
	eval(t, z, `q.setSelectionRange(0, 1, "backward")`)
	if v.sel != [2]int{1, 0} || v.sels != 2 {
		t.Errorf("backward: %v, %d", v.sel, v.sels)
	}
	// What the control says from before that is late.
	z.ControlEvent(zp.SelectionChanged{ID: q.id, Anchor: 3, Caret: 3, Edition: 1})
	if got := eval(t, z, `q.selectionStart + " " + q.selectionEnd`); got != "0 1" {
		t.Errorf("after a late caret: %s", got)
	}
	if got := eval(t, z, `q.value = "new"; q.selectionStart`); got != "3" {
		t.Errorf("new value: %s", got)
	}
}

// Named access: a form's controls by name and id (before its own
// members), elements as window globals (after real globals and vars),
// the document's forms and images by name, and on<type> attributes'
// scope of element, form and document.
func TestScriptNamedAccess(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<form id=f name=login><input name=user value=ada><input id=pw value=secret>
<input type=radio name=r value=1><input type=radio name=r value=2 checked>
<input name=action value=act oninput="got = value + ' ' + form.id + ' ' + user.value + ' ' + typeof submit">
<button id=b onclick="got = typeof close + ' ' + (close === document.close) + ' ' + typeof form">x</button></form>
<img name=pic><div id=box onclick="got = typeof form + ' ' + typeof value"></div><div id=mine></div><div id=navigator></div>
<script>var mine = 1, got;</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`document.forms.login.user.value + " " + document.forms.f.pw.value + " " + document.forms[0][1].value`, "ada secret secret"},
		{`var r = document.forms[0].r; r.length + " " + r.value + " " + (r instanceof RadioNodeList)`, "2 2 true"},
		{`var r = document.forms[0].elements.r; r.value = "1"; r.value + " " + r[0].checked`, "1 true"},
		{`document.forms[0].action.value + " " + ("user" in document.forms[0]) + " " + document.forms[0].length`, "act true 6"},
		{`new FormData(document.forms[0]).get("action")`, "act"},
		{`typeof f + " " + (window.f === document.forms[0]) + " " + box.id + " " + window.pic.tagName + " " + ("box" in window)`, "object true box IMG true"},
		{`mine + " " + (navigator.userAgent !== undefined) + " " + typeof nothere`, "1 true undefined"},
		{`try { nothere; "no" } catch (e) { e.name }`, "ReferenceError"},
		{`document.login.id + " " + document.pic.tagName + " " + typeof document.box + " " + typeof document.title`, "f IMG undefined string"},
		{`box.id = "crate"; typeof box + " " + crate.id`, "undefined crate"},
		{`var fm = document.forms[0]; fm.expando = 5; fm.expando + " " + (fm === document.getElementById("f"))`, "5 true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	for _, c := range [][2]string{
		{`document.forms[0].action.dispatchEvent(new Event("input"))`, "act f ada function"},
		{`document.getElementById("b").click()`, "function true object"},
		{`crate.click()`, "undefined undefined"},
	} {
		if got := eval(t, z, c[0]+"; got"); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

// A console line's source is short, however long the script's name.
func TestConsoleShortSource(t *testing.T) {
	for in, want := range map[string]string{
		"https://e.com/js/app.js": "app.js",
		"https://e.com/ (inline)": "e.com (inline)",
		"https://www.google.com/xjs/_/js/k=xjs.s.en_GB/m=UHlNBe,PkZyff,xrA8of,rPoQob,j4oDHb,VlsItc,O921Td,oSkQOe,DoXgpb/d=1": "d=1",
		"https://www.google.com/xjs/m=UHlNBe,PkZyff,xrA8of,rPoQob,j4oDHb,VlsItc,O921Td,oSkQOe,DoXgpb,entflc":                 "m=UHlNBe,PkZyff,xrA8of,rPoQob,…",
		"blob:https://e.com/5142d3e2-6ee5-47d5-9b2e-8b8d64658994":                                                            "blob:5142d3e2…",
		"data:text/javascript,postMessage('data says ' + self.origin)":                                                       "data:text/javascript,postMessa…",
	} {
		if got := shortSource(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// An IntersectionObserver reports what's observed, together, with
// itself as this; what's unobserved or disconnected before the report
// isn't (pages tear observers down in between: Google's did, and its
// callback then threw).
func TestIntersectionObserverDisconnect(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p id=a>a</p><p id=b>b</p><p id=c>c</p><script>
var log = [];
var io = new IntersectionObserver(function (es, o) { log.push("io:" + es.map(function (e) { return e.target.id; }).join() + ":" + (this === io) + ":" + (o === io)); });
io.observe(a); io.observe(b); io.observe(c); io.observe(a);
io.unobserve(b);
var gone = new IntersectionObserver(function () { log.push("gone called"); });
gone.observe(a);
gone.disconnect();
var taken = new IntersectionObserver(function () { log.push("taken called"); });
taken.observe(c);
log.push("took:" + taken.takeRecords().length);
var err = "";
try { io.observe("x"); } catch (e) { err = e.name; }
</script>`), "https://e.com/")
	zupdate(z)
	z.js.pump(true)
	if got := eval(t, z, `log.join("|") + "|" + err`); got != "took:0|io:a,c:true:true|taken called|TypeError" {
		t.Errorf("got %s", got)
	}
}

// Permissions and geolocation: the engine can't share where the user is,
// and says so as a browser whose user blocked it would.
func TestPermissionsAndGeolocation(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [];
navigator.permissions.query({name: "geolocation"}).then(function (s) { log.push("geo:" + s.state + ":" + s.name + ":" + (s instanceof PermissionStatus)); });
navigator.permissions.query({name: "nope"}).catch(function (e) { log.push("nope:" + e.name); });
navigator.geolocation.getCurrentPosition(function () { log.push("position!"); }, function (e) {
  log.push("denied:" + e.code + ":" + (e.code === e.PERMISSION_DENIED) + ":" + (e instanceof GeolocationPositionError));
});
var id = navigator.geolocation.watchPosition(function () {});
navigator.geolocation.clearWatch(id);
</script>`), "https://e.com/")
	zupdate(z)
	z.js.pump(true)
	if got := eval(t, z, `log.sort().join("|") + "|" + typeof id`); got != "denied:1:true:true|geo:denied:geolocation:true|nope:TypeError|number" {
		t.Errorf("got %s", got)
	}
}

// createHTMLDocument with no title has none (it crashed the engine:
// Google's results call it so).
func TestCreateHTMLDocumentNoTitle(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/")
	got := eval(t, z, `var a = document.implementation.createHTMLDocument(), b = document.implementation.createHTMLDocument("T"), c = document.implementation.createHTMLDocument("");
[a.title, a.querySelector("title"), b.title, c.querySelector("title") !== null, a.body.nodeName].join("|")`)
	if got != "||T|true|BODY" {
		t.Errorf("got %s", got)
	}
}

// :checked is the box's checkedness as a script set it, at once: not its
// checked attribute.
func TestScriptCheckedMatches(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><input type=checkbox id=a checked><input type=radio name=r id=r1 checked><input type=radio name=r id=r2>`), "https://e.com/")
	js := `var a = document.getElementById("a"), r2 = document.getElementById("r2");
var before = a.matches(":checked");
a.checked = false; r2.checked = true;
[before, a.matches(":checked"), a.hasAttribute("checked"), [...document.querySelectorAll(":checked")].map(e => e.id).join("+")].join()`
	if got, want := eval(t, z, js), "true,false,true,r2"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Each message a port gets is a task of its own: what the first one's
// handler queues as a microtask runs before the second arrives (React's
// scheduler yields by posting itself a message, the page drawn between).
func TestScriptPortMessageTasks(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
		var order = [];
		var mc = new MessageChannel();
		mc.port1.onmessage = function (e) {
			order.push("m" + e.data);
			Promise.resolve().then(function () { order.push("p" + e.data); });
		};
		mc.port2.postMessage(1); mc.port2.postMessage(2); mc.port2.postMessage(3);
	</script>`), "https://e.com/")
	deadline := time.Now().Add(2 * time.Second)
	for eval(t, z, `order.length`) != "6" {
		if time.Now().After(deadline) {
			break
		}
		z.Settle(testText, 800, 600, 100*time.Millisecond)
	}
	if got := eval(t, z, `order.join()`); got != "m1,p1,m2,p2,m3,p3" {
		t.Errorf("order %s", got)
	}
}

// The DOM's core node operations: processing instructions,
// CharacterData's edits (in UTF-16 units), splitText, the checks on
// inserting, created attributes and doctypes, and token lists' sets.
func TestScriptDOMCore(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d class="a b a c"></div>`), "https://e.com/")
	got := eval(t, z, `(function () {
var r = [], d = document.getElementById("d");
function t(f) { try { r.push(String(f())) } catch (e) { r.push(e.name) } }
var pi = document.createProcessingInstruction("x-y", "z");
t(() => [pi.nodeType, pi.nodeName, pi.target, pi.data, pi instanceof CharacterData].join());
t(() => document.createProcessingInstruction("x", "?>"));
var tx = document.createTextNode("h\u{1F600}w");
t(() => [tx.length, tx.substringData(1, 2), (tx.replaceData(0, 1, "H"), tx.data), (tx.deleteData(1, 2), tx.data)].join());
t(() => tx.insertData(9, "x"));
d.appendChild(tx);
t(() => { var n = tx.splitText(1); return [tx.data, n.data, tx.wholeText].join() });
t(() => tx.appendChild(document.createTextNode("x")));
t(() => document.appendChild(document.createElement("p")));
var a = document.createAttribute("Foo"); a.value = "v";
t(() => { d.setAttributeNode(a); return [a.name, d.getAttribute("foo"), a.ownerElement === d, d.getAttributeNode("foo") === a].join() });
t(() => document.createElement("p").setAttributeNode(a));
var dt = document.implementation.createDocumentType("html", "p", "s");
t(() => [dt.nodeType, dt.name, dt.publicId, dt.systemId].join());
t(() => d.classList.length);
return r.join(" ");
})()`)
	want := "7,x-y,x-y,z,true InvalidCharacterError 4,😀,H😀w,Hw IndexSizeError H,w,Hw HierarchyRequestError HierarchyRequestError foo,v,true,true InUseAttributeError 10,html,p,s 3"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A page in a legacy encoding says so (characterSet), and its URLs'
// queries are in it.
func TestScriptDocumentEncoding(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><meta charset="shift_jis"><a id=a></a>`), "https://e.com/")
	got := eval(t, z, `var a = document.getElementById("a"); a.href = "/x?q=あ가"; [document.characterSet, document.charset, a.search, new URL("?あ", location).search].join()`)
	if want := "Shift_JIS,Shift_JIS,?q=%82%A0%26%2344032%3B,?%E3%81%82"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The app going dark restyles the page (prefers-color-scheme) and fires
// change at the MediaQueryLists listening, whichever way they listen;
// a resize does for width queries.
func TestScriptMediaQueryChange(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p{color:rgb(1,1,1)} @media (prefers-color-scheme: dark){p{color:rgb(2,2,2)}}</style><p id=p>x</p><script>
var log = [];
var mq = matchMedia("(prefers-color-scheme: dark)");
mq.addEventListener("change", function (e) { log.push("listener " + e.matches + " " + e.media + " " + (e instanceof MediaQueryListEvent)); });
matchMedia("(prefers-color-scheme: dark)").addListener(function (e) { log.push("legacy " + e.matches); });
matchMedia("(prefers-color-scheme: light)").onchange = function (e) { log.push("light " + e.matches); };
matchMedia("(min-width: 700px)").onchange = function (e) { log.push("wide " + e.matches); };
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	z.SetDark(true)
	z.Settle(testText, 800, 600, 300*time.Millisecond)
	if got, want := eval(t, z, `getComputedStyle(p).color + " | " + log.join(", ")`),
		"rgb(2, 2, 2) | listener true (prefers-color-scheme: dark) true, legacy true, light false"; got != want {
		t.Errorf("dark:\ngot  %s\nwant %s", got, want)
	}
	eval(t, z, `log = []; 0`)
	z.Settle(testText, 600, 600, 300*time.Millisecond)
	if got := eval(t, z, `log.join(", ")`); got != "wide false" {
		t.Errorf("resize: %s", got)
	}
}

// window.event is the event whose listener runs (undefined otherwise),
// and a script may set it ([Replaceable]).
func TestWindowEvent(t *testing.T) {
	s := &site{pages: map[string]string{"https://w.test/": `<!doctype html><div id=d></div><script>
var log = [];
d.addEventListener("x", function (e) { log.push(window.event === e, event.type); d.dispatchEvent(new Event("y")); log.push(event.type); });
d.onclick = function () { log.push(event.type); };
d.addEventListener("y", function () { log.push(event.type); });
d.dispatchEvent(new Event("x"));
d.click();
log.push(typeof window.event);
window.event = 5;
log.push(window.event);
</script>`}}
	z := scripted(t, s, "https://w.test/")
	if got := eval(t, z, `log.join()`); got != "true,x,y,x,click,undefined,5" {
		t.Errorf("got %s", got)
	}
}

// A CSSStyleDeclaration is as Blink's (Chrome 159): the CSS names are its
// own properties (listed camel-cased, answered to as written too), names
// it doesn't take ordinary properties of the object, its items its
// indices, and logical properties read from their physical sides. Its
// prototype has the interface's members alone, which refuse others.
func TestStyleDeclarationNames(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="direction: rtl">`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`var P = CSSStyleDeclaration.prototype, S = document.createElement("i").style; ["color", "backgroundColor", "background-color", "float", "webkitTransform", "-webkit-transform", "marginInlineStart", "src"].filter(function (k) { return !Object.getOwnPropertyDescriptor(S, k) || k in P }).join()`, ""},
		{`Object.getOwnPropertyNames(P).join()`, "cssText,length,parentRule,cssFloat,getPropertyPriority,getPropertyValue,item,removeProperty,setProperty,constructor"},
		{`["cssText", "length", "cssFloat"].map(function (k) { try { return P[k] } catch (e) { return e.message } }).concat(String(P.color), S.hasOwnProperty("cssFloat"), Object.keys(S).filter(function (k) { return /-/.test(k) }).length, Object.keys(S).length > 300).join()`,
			"Illegal invocation,Illegal invocation,Illegal invocation,undefined,false,0,true"},
		{`S.color = "red"; S.cssFloat = "left"; [delete S.color, S.color, delete S[0], S[0], S.float, Object.getOwnPropertyDescriptor(S, 0).writable].join()`, "true,red,false,color,left,false"},
		{`Object.defineProperty(S, "color", { get: function () { return 7 }, configurable: true }); var a = S.color; Object.defineProperty(S, "color", { value: "blue" }); [a, S.color, S.cssText].join()`, "7,blue,color: blue; float: left;"},
		{`try { getComputedStyle(document.body).color = "red" } catch (e) { e.name + ": " + e.message }`, "NoModificationAllowedError: Failed to set a named property 'color' on 'CSSStyleDeclaration': These styles are computed, and therefore the 'color' property is read-only."},
		{`var cs = getComputedStyle(document.body); ["fooBar" in cs, "color" in cs, "--x" in cs, cs.fooBar, cs.constructor === CSSStyleDeclaration].join()`, "false,true,false,,true"},
		{`var s = document.body.style; s.color = "red"; s.fooBar = 1; s.marginInlineStart = "3px";
[s.cssText, s[1], s.fooBar, Object.keys(s).slice(0, 5).join(" "), s.length].join("|")`, "direction: rtl; color: red; margin-inline-start: 3px;|color|1|0 1 2 fooBar accentColor|3"},
		{`var cs = getComputedStyle(document.body); [cs.marginInlineStart, cs.marginRight, cs.getPropertyValue("margin-inline-start")].join()`, "3px,3px,3px"},
		{`var cs = getComputedStyle(document.body), ns = []; for (var i = 0; i < cs.length; i++) ns.push(cs[i]); ["inset-block-start", "border-inline-end-color", "inline-size", "border-start-start-radius"].filter(function (n) { return ns.indexOf(n) < 0 }).join()`, ""},
		{`var o = []; try { Object.getOwnPropertyDescriptor(CSSStyleDeclaration.prototype, "cssText").get.call({}) } catch (e) { o.push(e.message) }
try { getComputedStyle(document.body).setProperty("color", "red") } catch (e) { o.push(e.name) }
o.push(Object.getOwnPropertyDescriptor(CSSStyleDeclaration.prototype, "length").get.call(document.body.style)); o.join()`, "Illegal invocation,NoModificationAllowedError,3"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// The font-variant longhands, font-feature-settings and
// font-variation-settings read back as Chrome gives them, and font
// and font-variant serialize from them.
func TestFontVariantValues(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div id=d></div>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`var d = document.getElementById("d"), cs = getComputedStyle(d);
d.style.fontVariant = "tabular-nums no-contextual small-caps slashed-zero";
[cs.fontVariantNumeric, cs.fontVariantLigatures, cs.fontVariantCaps, cs.fontVariant].join("|")`,
			"tabular-nums slashed-zero|no-contextual|small-caps|no-contextual small-caps tabular-nums slashed-zero"},
		{`d.style.fontVariant = "none"; d.style.fontVariant = "normal tabular-nums"; [cs.fontVariant, cs.fontVariantLigatures].join("|")`,
			"none|none"},
		{`d.style.fontVariant = "none"; [cs.fontVariant, cs.fontVariantLigatures, cs.fontVariantNumeric].join("|")`, "none|none|normal"},
		{`d.style.fontFeatureSettings = '"liga" 0, "tnum", "ss01" on, "kern" off'; d.style.fontVariationSettings = '"wght" 650.5, "wdth" 80';
[cs.fontFeatureSettings, cs.webkitFontFeatureSettings, cs.fontVariationSettings].join("|")`,
			`"liga" 0, "tnum", "ss01", "kern" 0|"liga" 0, "tnum", "ss01", "kern" 0|"wdth" 80, "wght" 650.5`},
		{`d.style.fontFeatureSettings = '"lig" 1'; d.style.fontVariationSettings = '"wght"'; d.style.fontKerning = "none"; d.style.fontOpticalSizing = "none";
[cs.fontFeatureSettings, cs.fontVariationSettings, cs.fontKerning, cs.fontOpticalSizing, cs.font].join("|")`,
			`"liga" 0, "tnum", "ss01", "kern" 0|"wdth" 80, "wght" 650.5|none|none|`},
		{`d.style.cssText = "font: 12px serif"; [cs.font, cs.fontKerning, cs.fontVariant].join("|")`, "12px serif|auto|normal"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// 3D transforms read back as Chrome gives them: matrix3d() when they
// aren't 2D, and perspective, its origin, transform-style and
// backface-visibility.
func TestTransform3DValues(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div id=d style="width: 100px; height: 50px"></div>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`var d = document.getElementById("d"), cs = getComputedStyle(d); d.style.transform = "rotateX(40deg)"; cs.transform`,
			"matrix3d(1, 0, 0, 0, 0, 0.766044, 0.642788, 0, 0, -0.642788, 0.766044, 0, 0, 0, 0, 1)"},
		{`d.style.transform = "translateZ(0)"; cs.transform`, "matrix(1, 0, 0, 1, 0, 0)"},
		{`d.style.transform = "translate3d(10px, 20%, 5px) scale3d(2, 1, 1)"; cs.transform`,
			"matrix3d(2, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 10, 10, 5, 1)"},
		{`d.style.transform = "perspective(100px)"; cs.transform`,
			"matrix3d(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, -0.01, 0, 0, 0, 1)"},
		{`d.style.cssText += "; perspective: 300px; perspective-origin: 0 0; transform-style: preserve-3d; -webkit-backface-visibility: hidden; transform-origin: 10px 10px 5px";
[cs.perspective, cs.perspectiveOrigin, cs.transformStyle, cs.backfaceVisibility, cs.webkitPerspective, cs.transformOrigin].join("|")`,
			"300px|0px 0px|preserve-3d|hidden|300px|10px 10px 5px"},
		{`d.style.cssText = "width: 100px; height: 50px"; [cs.perspective, cs.perspectiveOrigin, cs.transformStyle, cs.backfaceVisibility].join("|")`,
			"none|50px 25px|flat|visible"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// zoom draws an element larger: its lengths, font size and images'
// natural sizes times its effective zoom (its own times its parent's).
// Lengths read back unzoomed, the boxes as laid out.
func TestZoom(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin: 0; font: 10px sans-serif">
<div id=o style="zoom: 2; width: 100px; padding: 5px; border: thin solid"><div id=i style="zoom: 150%; width: 10px; height: 2em"></div></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var o = document.getElementById("o"), i = document.getElementById("i"), co = getComputedStyle(o), ci = getComputedStyle(i);
[co.zoom, ci.zoom, co.width, co.fontSize, ci.fontSize, ci.height, o.getBoundingClientRect().width, i.getBoundingClientRect().width, i.getBoundingClientRect().height].join("|")`)
	if want := "2|1.5|100px|10px|10px|20px|224|30|60"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Scroll containers snap where their scroll-snap-type says (a script's
// scrollBy to the next snap position its way, a wheel when it stops), and
// scrollIntoView keeps clear of scroll-padding and scroll-margin.
func TestScrollSnap(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><html style="scroll-padding-top: 50px"><body style="margin: 0">
<div id=c style="width: 200px; height: 100px; overflow-x: scroll; display: flex; scroll-snap-type: x mandatory">
<div style="flex: none; width: 200px; scroll-snap-align: start"></div><div style="flex: none; width: 200px; scroll-snap-align: start"></div>
<div style="flex: none; width: 200px; scroll-snap-align: start"></div></div>
<div style="height: 2000px"></div><div id=t style="height: 10px; scroll-margin-top: 5px"></div><div style="height: 2000px"></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var c = document.getElementById("c"), out = [];
c.scrollBy(30, 0); out.push(c.scrollLeft);
c.scrollTo({left: 380}); out.push(c.scrollLeft);
document.getElementById("t").scrollIntoView(); out.push(scrollY);
out.push(getComputedStyle(c).scrollSnapType, getComputedStyle(document.documentElement).scrollPaddingTop);
out.join("|")`)
	if want := "200|400|2045|x mandatory|50px"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// A wheel's turn past a snap position goes on to the next when it stops.
	eval(t, z, `scrollTo(0, 0); c.scrollLeft = 0`)
	z.relayout()
	z.px, z.py = 100, 50
	z.doWheel(40, 0, 0)
	z.endSnap(z.snapGen)
	if got := eval(t, z, `String(c.scrollLeft)`); got != "200" {
		t.Errorf("after a wheel: %s", got)
	}
}

// Multi-column: content in columns of balanced height, what avoids
// breaking inside kept whole, its rects where it shows.
func TestMulticol(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin: 0">
<div id=m style="columns: 3; column-gap: 10px; width: 320px; column-rule: 1px solid">
<div style="height: 50px; break-inside: avoid"></div><div id=b style="height: 50px; break-inside: avoid"></div>
<div id=c style="height: 50px; break-inside: avoid"></div></div><div id=after style="height: 5px"></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var r = id => { var b = document.getElementById(id).getBoundingClientRect(); return [b.x, b.y, b.width].join(","); };
[r("m"), r("b"), r("c"), r("after"), getComputedStyle(m).columnRuleStyle, getComputedStyle(m).breakInside].join("|")`)
	if want := "0,0,320|110,0,100|220,0,100|0,50,800|solid|auto"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// column-span: all lays a box the multicol box's width between sets of
// columns, each balanced on its own.
func TestColumnSpan(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin: 0">
<div id=m style="columns: 2; column-gap: 0; width: 200px">
<div style="height: 40px"></div><div id=a style="height: 40px"></div>
<h2 id=s style="column-span: all; margin: 10px 0; height: 20px"></h2>
<div id=b style="height: 30px"></div><div id=c style="height: 30px"></div></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var r = id => { var b = document.getElementById(id).getBoundingClientRect(); return [b.x, b.y, b.width].join(","); };
[r("m"), r("a"), r("s"), r("b"), r("c"), m.offsetHeight, getComputedStyle(s).columnSpan].join("|")`)
	if want := "0,0,200|100,0,100|0,50,200|0,80,100|100,80,100|110|all"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Scrollbars, overscroll-behavior, image-rendering, skip-ink,
// font-size-adjust and font-synthesis: their values, and a wheel at a
// contained box's end not scrolling the page.
func TestRenderingProps(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin: 0">
<div id=c style="width: 200px; height: 100px; overflow-y: scroll; overscroll-behavior: contain; scrollbar-width: thin;
 scrollbar-color: red blue; scrollbar-gutter: stable; image-rendering: pixelated; text-decoration-skip-ink: none;
 font-size-adjust: cap-height 0.7; font-synthesis: weight"><div style="height: 300px"></div></div>
<div style="height: 2000px"></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var s = getComputedStyle(c);
[s.overscrollBehaviorX, s.overscrollBehavior, s.scrollbarWidth, s.scrollbarColor, s.scrollbarGutter, s.imageRendering,
 s.textDecorationSkipInk, s.fontSizeAdjust, s.fontSynthesis, s.fontSynthesisStyle].join("|")`)
	if want := "contain|contain|thin|rgb(255, 0, 0) rgb(0, 0, 255)|stable|pixelated|none|cap-height 0.7|weight|none"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	eval(t, z, `c.scrollTop = 200`)
	z.relayout()
	z.px, z.py = 100, 50
	z.doWheel(0, 100, 0)
	if got := eval(t, z, `c.scrollTop + "," + scrollY`); got != "200,0" {
		t.Errorf("a wheel at a contained box's end: %s", got)
	}
}
