package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// waitFor evaluates cond in the page until it's "true", pumping tasks.
func waitFor(t *testing.T, z *Zero, cond string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		z.js.pump(true)
		if eval(t, z, cond) == "true" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never: %s (console %q)", cond, z.Console())
}

func TestModules(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><div id=out></div>
<script type=importmap>{"imports": {"lib": "/js/lib.js", "pkg/": "/js/pkg/"},
  "scopes": {"/js/pkg/": {"lib": "/js/lib2.js"}}}</script>
<script>var order = ["classic"];</script>
<script type=module src="/js/main.js"></script>
<script type=module>
import { add } from "lib";
order.push("inline:" + add(1, 2) + ":" + import.meta.url);
</script>
<script defer src="/js/deferred.js"></script>
<script>order.push("classic2");</script>
<script nomodule>order.push("nomodule");</script>
<script type=module src="/js/broken.js"></script>
<script type=module src="/js/missing.js" onerror="order.push('missing-error')"></script>
`,
		"https://e.com/js/main.js": `import { add, count } from "lib";
import * as helper from "./helper.js";
import thing from "pkg/thing.js";
import { a } from "./cycle-a.js";
order.push("main:" + add(2, 3) + ":" + helper.twice(4) + ":" + thing + ":" + a() + ":" + count);
order.push("meta:" + import.meta.url + ":" + import.meta.resolve("./x.js"));
document.getElementById("out").textContent = "from a module";
`,
		"https://e.com/js/lib.js":       `export let count = 0; export function add(a, b) { count++; return a + b; }`,
		"https://e.com/js/lib2.js":      `export const which = "scoped";`,
		"https://e.com/js/helper.js":    `export const twice = (n) => n * 2;`,
		"https://e.com/js/pkg/thing.js": `import { which } from "lib"; export default "thing-" + which;`,
		"https://e.com/js/cycle-a.js":   `import { b } from "./cycle-b.js"; export function a() { return "a" + b(); }`,
		"https://e.com/js/cycle-b.js":   `import { a } from "./cycle-a.js"; export function b() { return "b"; }`,
		"https://e.com/js/deferred.js":  `order.push("deferred");`,
		"https://e.com/js/broken.js":    `import { nope } from "./helper.js"; order.push("broken ran");`,
	}}
	z := scripted(t, s, "https://e.com/")
	got := eval(t, z, `order.join(" | ")`)
	want := "classic | classic2 | main:5:8:thing-scoped:ab:1 | meta:https://e.com/js/main.js:https://e.com/js/x.js | " +
		"inline:3:https://e.com/ | deferred | missing-error"
	if got != want {
		t.Errorf("order:\n got %s\nwant %s\nconsole %q", got, want, z.Console())
	}
	if got := eval(t, z, `document.getElementById("out").textContent`); got != "from a module" {
		t.Errorf("out: %q", got)
	}
	// Each module fetched once.
	n := 0
	for _, r := range s.asked {
		if r.URL.Path == "/js/lib.js" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("lib.js fetched %d times", n)
	}
	// The broken one's error is logged, not run.
	if c := strings.Join(z.Console(), "\n"); !strings.Contains(c, "nope") {
		t.Errorf("console: %s", c)
	}
}

func TestDynamicImport(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var got = [];
import("/js/m.js").then(m => got.push("classic:" + m.v)).catch(e => got.push("err:" + e));
import("/js/none.js").then(() => got.push("none?"), e => got.push("missing:" + (e instanceof TypeError)));
import("bare").catch(e => got.push("bare:" + (e instanceof TypeError)));
</script><script type=module>
const m = await_free();
function await_free() { return import("./js/m.js").then(m => got.push("module:" + m.v + ":" + m.again)); }
</script>`,
		"https://e.com/js/m.js": `export const v = 7; export const again = await_free_count(); function await_free_count() { return (globalThis.loads = (globalThis.loads || 0) + 1); }`,
	}}
	z := scripted(t, s, "https://e.com/")
	waitFor(t, z, `got.length == 4`)
	got := eval(t, z, `got.slice().sort().join(",")`)
	if got != "bare:true,classic:7,missing:true,module:7:1" {
		t.Errorf("got %s; console %q", got, z.Console())
	}
}

func TestModuleFetchRules(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>var got = [];</script>
<script type=module src="https://cdn.com/ok.js"></script>
<script type=module src="https://other.com/no-cors.js" onerror="got.push('cors-error')"></script>
<script type=module src="/data.json" onerror="got.push('mime-error')"></script>`,
		"https://cdn.com/ok.js":        `got.push("cdn")`,
		"https://other.com/no-cors.js": `got.push("ran without CORS")`,
		"https://e.com/data.json":      `got.push("ran JSON")`,
	}, heads: map[string]http.Header{"https://cdn.com/ok.js": {"Access-Control-Allow-Origin": {"*"}}}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `got.join(",")`); got != "cdn,cors-error,mime-error" {
		t.Errorf("got %s", got)
	}
	for _, r := range s.asked {
		if r.URL.Host == "cdn.com" && (!r.Anonymous || r.Header.Get("Origin") != "https://e.com") {
			t.Errorf("cross-origin module request: anonymous %v origin %q", r.Anonymous, r.Header.Get("Origin"))
		}
	}
}

// A module a script inserts runs.
func TestInsertedModule(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var got = [];
var s = document.createElement("script"); s.type = "module"; s.src = "/m.js";
s.onload = () => got.push("load");
document.body.appendChild(s);
</script>`,
		"https://e.com/m.js": `got.push("ran")`,
	}}
	z := scripted(t, s, "https://e.com/")
	waitFor(t, z, `got.join(",") == "ran,load"`)
}

// A sheet a script links tells it when it's loaded (as webpack's CSS
// chunks wait for), after the page has.
func TestInsertedSheetEvents(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var got = [];
function add(href) {
  var l = document.createElement("link"); l.rel = "stylesheet"; l.href = href;
  l.onload = () => got.push("load " + href); l.onerror = () => got.push("error " + href);
  document.head.appendChild(l);
}
setTimeout(() => { add("/a.css"); add("/missing.css"); }, 50);
</script>`,
		"https://e.com/a.css": `body { color: rgb(1, 2, 3) }`,
	}}
	z := scripted(t, s, "https://e.com/")
	waitFor(t, z, `got.length == 2`)
	if got := eval(t, z, `got.sort().join()`); got != "error /missing.css,load /a.css" {
		t.Errorf("got %s", got)
	}
}

// Scripts and modules from data: URLs run, as feature tests' do: a
// module's own variables stay its own.
func TestDataURLScripts(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var got = [];
window.ran = function (what) { got.push(what); };
setTimeout(function () {
  var m = document.createElement("script");
  m.type = "module";
  m.src = "data:text/javascript;charset=utf-8,var scoped = 1; window.ran('module ' + (typeof window.scoped));";
  document.body.appendChild(m);
  var c = document.createElement("script");
  c.src = "data:text/javascript,window.ran('classic')";
  document.body.appendChild(c);
}, 10);
</script>`), "https://e.com/")
	waitFor(t, z, `got.length == 2`)
	if got := eval(t, z, `got.sort().join()`); got != "classic,module undefined" {
		t.Errorf("got %s", got)
	}
}
