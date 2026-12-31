package web

import (
	"net/http"
	"strings"
	"testing"
)

// What Chrome's sheets say of the rules they're given (recorded).
func TestSheetRules(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style id=s></style><script>
function rules(t) { s.textContent = t; return Array.from(s.sheet.cssRules).map(function (r) { return r.cssText; }).join(" / "); }
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`*.c,*#i,*::BEFORE{}`, `.c, #i, ::before { }`},
		{`a:before:hover{}`, ``},
		{`::view-transition-group(*.a):only-child{}`, `::view-transition-group(*.a):only-child { }`},
		{`a:Nth-Child(2N+1 of *.b){}`, `a:nth-child(2n+1 of .b) { }`},
		{`svg|a{}`, ``},
		{`@namespace svg url(x); svg|a, *|b, svg|*.k{}`, `@namespace svg url("x"); / svg|a, b, svg|*.k { }`},
		{`@namespace a 'q'; @namespace 'q'; a|b, a|*.k, *|*.k, |*.k [a|x]{}`, `@namespace a url("q"); / @namespace url("q"); / b, .k, *|*.k, |*.k [a|x] { }`},
		{`p{} @namespace svg url(x); svg|a{}`, `p { }`},
		{`@foo; p{} @bar{}`, `p { }`},
		{`@page :First{size:landscape A3;margin:1px;@top-left{content:'x'} @foo{} @Bottom-Right-Corner{margin:1px}}`,
			`@page :first { size: a3 landscape; margin: 1px; @top-left { content: "x"; } @bottom-right-corner { margin: 1px; } }`},
		{`@page{size:letter letter} @page{size:0}`, `@page { } / @page { size: 0px; }`},
		{`@supports not{} @supports (color:red) and{}`, ``},
	} {
		if got := eval(t, z, "rules("+quoteJS(c[0])+")"); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
}

func quoteJS(s string) string { return "`" + strings.ReplaceAll(s, "`", "\\`") + "`" }

// The all shorthand, properties that may be of the same side, and what's
// skipped in declarations.
func TestStyleDeclarations(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
function st(t, f) { var d = document.createElement("div"); d.style.cssText = t; var x = f && f(d.style); return (d.style.cssText + (x === undefined ? "" : " " + x)).trim(); }
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`st("all:revert;width:revert")`, `all: revert;`},
		{`st("width:1px;all:revert", s => s.width + s.all)`, `all: revert; revertrevert`},
		{`st("all:revert;width:1px", s => s.width + s.all + s.margin)`, `all: revert; width: 1px; 1pxrevert`},
		{`st("width:1px;direction:rtl;--x:1", s => { s.removeProperty("all"); })`, `direction: rtl; --x: 1;`},
		{`st("width:1px;inline-size:2px", s => { s.width = "3px"; })`, `inline-size: 2px; width: 3px;`},
		{`st("margin:1px;margin-block:2px", s => { s.margin = "4px"; })`, `margin-block: 2px; margin: 4px;`},
		{`st("@foo{a:b}color:red;x{y:z}top:1px;left:2px")`, `color: red; left: 2px;`},
		{`st("--a:1111111111111111111111111;z-index:1111111111111111111111111")`, `--a: 1111111111111111111111111; z-index: 2147483647;`},
		{`st("background-position:10px left")`, ``},
		{`["(color:red) and (top:1px)", "not not (color:red)", "((color:red) and)", "not foo(bar)"].map(c => CSS.supports(c)).join()`, `true,false,false,true`},
		{`(function () {
			var d = document.createElement("div"), n = 0, m = new MutationObserver(function () {});
			d.style.width = "1px"; m.observe(d, { attributes: true }); d.style.width = "1px"; n = m.takeRecords().length; d.style.width = "2px";
			return [n, m.takeRecords().length, getComputedStyle(d).length, getComputedStyle(d).width].join();
		})()`, `0,1,0,`},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
}

// Sheets made, adopted and imported.
func TestSheetsAdoptedAndImported(t *testing.T) {
	s := onePage(`<!doctype html><style id=s>@import "i.css";</style><link id=d rel="alternate stylesheet" title=x disabled href="d.css">
<p class=import>x</p><p class=d>x</p><script>
function err(f) { try { return String(f()); } catch (e) { return e.name; } }
</script>`)
	s.pages["https://e.com/i.css"] = `.import { color: red }`
	s.pages["https://e.com/d.css"] = `.d { color: red }`
	z := scripted(t, s, "https://e.com/")
	for _, c := range [][2]string{
		{`(function () { var a = document.adoptedStyleSheets, c = new CSSStyleSheet(); return [err(() => a.push(s.sheet)), err(() => a.push(1)), err(() => a.push(c, c)), err(() => delete a[0]), err(() => delete a[1]), a.length].join(); })()`,
			`NotAllowedError,TypeError,2,false,true,1`},
		{`(function () { var c = new CSSStyleSheet(); return [err(() => c.insertRule("@foo{}")), err(() => c.insertRule("x|a{}")), err(() => c.insertRule("@namespace x url(y)")), err(() => c.insertRule("x|a{}", 1)), err(() => c.deleteRule(0))].join(); })()`,
			`SyntaxError,SyntaxError,0,1,InvalidStateError`},
		{`getComputedStyle(document.querySelector(".import")).color`, `rgb(255, 0, 0)`},
		{`(function () { var i = s.sheet.cssRules[0].styleSheet; i.insertRule(".import { color: green }", 1); return i.parentStyleSheet === s.sheet; })()`, `true`},
		{`getComputedStyle(document.querySelector(".import")).color`, `rgb(0, 128, 0)`},
		{`(function () { var i = s.sheet.cssRules[0].styleSheet; s.sheet.deleteRule(0); return i.parentStyleSheet; })()`, `null`},
		{`document.styleSheets.length + "" + d.sheet`, `1null`},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
	// A link whose disabled was taken away applies, alternate or not.
	eval(t, z, `d.onload = function () { window.came = 1; }; d.disabled = false`)
	waitJS(t, z, `window.came === 1`)
	if got := eval(t, z, `getComputedStyle(document.querySelector(".d")).color + document.styleSheets.length`); got != "rgb(255, 0, 0)2" {
		t.Errorf("enabled: %s", got)
	}
}

// A sheet of another type is empty, though its load is told of; another
// origin's isn't for the page to read.
func TestSheetsOfOthers(t *testing.T) {
	s := onePage(`<!doctype html><script>
var log = {};
["t.txt", "https://o.com/a.css", "none.css"].forEach(function (u) {
  var l = document.createElement("link"); l.rel = "stylesheet"; l.href = u;
  l.onload = l.onerror = function (e) { var r; try { r = l.sheet.cssRules.length; } catch (x) { r = x.name; } l.sheet.media.appendMedium("print"); log[u] = e.type + " " + r; };
  document.head.append(l);
});</script>`)
	s.pages["https://e.com/t.txt"] = `p { color: red }`
	s.pages["https://o.com/a.css"] = `p { color: red }`
	s.heads = map[string]http.Header{"https://e.com/t.txt": {"Content-Type": {"text/plain"}}, "https://o.com/a.css": {"Content-Type": {"text/css"}}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `Object.keys(log).length === 3`)
	if got, want := eval(t, z, `JSON.stringify([log["t.txt"], log["https://o.com/a.css"], log["none.css"]])`), `["load 0","load SecurityError","error 0"]`; got != want {
		t.Errorf("%s, not %s", got, want)
	}
}
