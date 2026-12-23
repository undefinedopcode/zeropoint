//go:build !sobek

package web

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// until runs page z until expression ok is true.
func until(t *testing.T, z *Zero, ok string) {
	t.Helper()
	for range 60 {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		if eval(t, z, "String("+ok+")") == "true" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never %s", ok)
}

// Modules of JSON, CSS and text, by import attributes.
func TestTypedModules(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script type=module>
import data, { default as again } from 'data:application/json,{"a":[1,2]}' with { type: "json", };
import sheet from "data:text/css,body{color:red}" with { "type": 'css' };
export { default as t } from "data:text/plain,hi" with { type: "text" };
window.got = [JSON.stringify(data), data === again, sheet instanceof CSSStyleSheet, sheet.cssRules.length].join();
</script>`), "https://e.com/")
	until(t, z, "!!window.got")
	if got := eval(t, z, "got"); got != `{"a":[1,2]},true,true,1` {
		t.Error(got)
	}
	eval(t, z, `var out = [], why = (u, o) => import(u, o).then(m => out.push(JSON.stringify(m.default)), e => out.push(e.name + ": " + e.message));
(async () => {
  await why("data:application/json,[1]", { with: { type: "json" } });
  await why("data:application/json,[1]");
  await why("data:text/javascript,1", { with: { type: "json" } });
  await why("data:application/json,{", { with: { type: "json" } });
  await why("data:text/javascript,1", { with: { type: "foo" } });
  await why("data:text/javascript,1", { with: { kind: "json" } });
  await why("data:text/javascript,let let");
  await why("bare");
  out.done = true;
})(); 0`)
	until(t, z, "out.done")
	got := strings.Split(eval(t, z, `out.join("\n")`), "\n")
	for i, w := range []string{"[1]", "TypeError: Failed to fetch dynamically imported module: data:application/json,[1]",
		"TypeError: Failed to fetch dynamically imported module: data:text/javascript,1", "SyntaxError: Expected property name or '}' in JSON at position 1 (line 1 column 2)",
		`TypeError: "foo" is not a valid module type.`, `TypeError: Invalid attribute key "kind".`, "SyntaxError: ", "TypeError: Failed to resolve module specifier 'bare'"} {
		if i >= len(got) || !strings.HasPrefix(got[i], w) {
			t.Errorf("%d: not %s in %q", i, w, got)
		}
	}
}

// Tasks of a scheduler: what's urgent, and what yielded, before timers;
// the background's last.
func TestSchedulerOrder(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `var l = [];
setTimeout(() => l.push("timer"), 0);
scheduler.postTask(() => l.push("bg"), { priority: "background" });
scheduler.postTask(() => l.push("visible"));
const c = new TaskController({ priority: "background" });
scheduler.postTask(() => l.push("raised"), { signal: c.signal });
c.setPriority("user-blocking");
scheduler.postTask(() => l.push("blocking"), { priority: "user-blocking" });
const a = new AbortController(); scheduler.postTask(() => l.push("never"), { signal: a.signal }).catch(() => l.push("aborted")); a.abort();
scheduler.yield().then(() => l.push("yielded")); 0`)
	until(t, z, "l.length > 6")
	if got := eval(t, z, "l.join()"); got != "aborted,raised,blocking,yielded,timer,visible,bg" {
		t.Error(got)
	}
}

// A canvas's text spacing in other units, its font's stretch and caps,
// and display-p3 pixels.
func TestCanvasProps(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for _, c := range [][2]string{
		{`x.font = "20px monospace"; let a = x.measureText("a b").width; x.wordSpacing = "1em"; let b = x.measureText("a b").width; x.font = "40px monospace"; [Math.round(b - a), Math.round(x.measureText("a b").width - 2 * a), x.wordSpacing].join()`, "20,40,1em"},
		{`x.letterSpacing = "2PX"; x.letterSpacing = "10%"; x.letterSpacing`, "2px"},
		{`x.fontVariantCaps = "small-caps"; x.fontStretch = "condensed"; let f = x.font + "," + x.fontStretch; x.font = "12px serif"; f + "," + x.fontVariantCaps + "," + x.fontStretch`, "small-caps 10px sans-serif,condensed,normal,normal"},
		{`x = document.createElement("canvas").getContext("2d", { colorSpace: "display-p3" }); x.fillStyle = "red"; x.fillRect(0, 0, 9, 9); let d = x.getImageData(0, 0, 1, 1), s = x.getImageData(0, 0, 1, 1, { colorSpace: "srgb" }); x.putImageData(d, 20, 20); [...d.data, d.colorSpace, ...s.data, ...x.getImageData(20, 20, 1, 1, { colorSpace: "srgb" }).data, structuredClone(d).colorSpace, structuredClone(d).data[1]].join()`,
			"234,51,35,255,display-p3,255,0,0,255,255,0,0,255,display-p3,51"},
		{`x = document.createElement("canvas").getContext("2d", { alpha: false }); x.clearRect(0, 0, 9, 9); x.getImageData(0, 0, 1, 1).data.join()`, "0,0,0,255"},
	} {
		if got := eval(t, z, `(() => { let x = document.createElement("canvas").getContext("2d"); return eval(`+"`"+c[0]+"`"+`) })()`); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
}

func TestCaretFromPoint(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace}</style><p id=p style="margin:0">hello there</p><div id=h></div>`), "https://e.com/")
	got := eval(t, z, `(() => {
  const w = p.firstChild, r = document.createRange(); r.setStart(w, 0); r.setEnd(w, 1); const cw = r.getBoundingClientRect().width;
  const s = h.attachShadow({ mode: "open" }); s.innerHTML = "<p style='margin:0'>shadow</p>";
  const c = document.caretPositionFromPoint(cw * 3.1, 15), g = document.caretRangeFromPoint(cw * 6.9, 15), y = h.getBoundingClientRect().top + 15;
  const o = document.caretPositionFromPoint(cw * 2.1, y), i = document.caretPositionFromPoint(cw * 2.1, y, { shadowRoots: [s] });
  return [c.offsetNode === w, c.offset, Math.round(c.getClientRect().x - 3 * cw), g.startOffset, g.collapsed, document.caretPositionFromPoint(-1, 5), o.offsetNode === document.body, i.offsetNode.data, i.offset].join();
})()`)
	if got != "true,3,0,7,true,,true,shadow,2" {
		t.Error(got)
	}
}

func TestCustomPropertySource(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="--a: calc( 1px+2px ) ;--b:a/**/b;--c:1px +2px;--d:-1">`), "https://e.com/")
	if got := eval(t, z, `["--a","--b","--c","--d"].map(k => getComputedStyle(document.body).getPropertyValue(k)).join("|")`); got != "calc( 1px+2px )|a/**/b|1px +2px|-1" {
		t.Error(got)
	}
}

// Integrity: scripts, modules, sheets and fetches that aren't what they
// should be don't load.
func TestIntegrity(t *testing.T) {
	const good, bad = "sha256-", "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	js, css := "window.ran = (window.ran || 0) + 1;", "body { width: 77px }"
	hash := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return good + base64.StdEncoding.EncodeToString(h[:])
	}
	data := func(ct, s string) string {
		return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString([]byte(s))
	}
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `var out = [];
const add = (tag, o) => new Promise(r => { const n = Object.assign(document.createElement(tag), o); n.onload = () => r("load"); n.onerror = () => r("error"); document.head.append(n); });
const J = "`+data("text/javascript", js)+`", C = "`+data("text/css", css)+`", W = () => getComputedStyle(document.body).width === "77px";
(async () => {
  out.push(await add("script", { src: J, integrity: "`+hash(js)+`" }) + ran);
  out.push(await add("script", { src: J, integrity: "`+bad+`" }) + ran);
  out.push(await add("script", { src: J, integrity: "`+bad+` `+hash(js)+` md5-x" }) + ran);
  out.push(await add("script", { src: J + "#2", type: "module", integrity: "`+bad+`" }) + ran);
  out.push(await add("script", { src: J + "#3", type: "module", integrity: "`+hash(js)+`" }) + ran);
  out.push(await add("link", { rel: "stylesheet", href: C, integrity: "`+bad+`" }) + W());
  out.push(await add("link", { rel: "stylesheet", href: C + "#2", integrity: "`+hash(css)+`" }) + W());
  out.push(await fetch(J, { integrity: "`+bad+`" }).catch(e => e.name));
  out.push(await fetch(J, { integrity: "`+hash(js)+`" }).then(r => r.text()).then(t => t.length));
  out.done = true;
})().catch(e => { out.push(e); out.done = true; }); 0`)
	until(t, z, "out.done")
	if got := eval(t, z, "out.join()"); got != "load1,error1,load2,error2,load3,errorfalse,loadtrue,TypeError,35" {
		t.Error(got)
	}
}
