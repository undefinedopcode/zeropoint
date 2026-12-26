package web

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// getComputedStyle gives what Chrome does for a page setting most of
// what it serialises (testdata/computed: Chrome's values recorded from
// page.html, at the same size).
func TestComputedStyleMatchesChrome(t *testing.T) {
	page, err := os.ReadFile("testdata/computed/page.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/computed/chrome.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(page)), "https://e.com/")
	var lines []string
	var q []string
	for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		id, rest, _ := strings.Cut(l, " ")
		prop, _, _ := strings.Cut(rest, " = ")
		lines = append(lines, l)
		q = append(q, `"`+id+` `+prop+` = " + getComputedStyle(document.getElementById(`+strconv.Quote(id)+`)).getPropertyValue(`+strconv.Quote(prop)+`)`)
	}
	got := strings.Split(eval(t, z, "["+strings.Join(q, ",\n")+`].join("\n")`), "\n")
	for i, w := range lines {
		if i >= len(got) || got[i] != w {
			g := ""
			if i < len(got) {
				g = got[i]
			}
			t.Errorf("Chrome: %s\n   got: %s", w, g)
		}
	}
}

// A computed style lists its properties: length, item(), indices, keys;
// camelCase names read as the hyphenated ones.
func TestComputedStyleEnumerates(t *testing.T) {
	z := scripted(t, onePage(`<div id=d style="order: 3">x</div>`), "https://e.com/")
	got := eval(t, z, `(function () {
		var cs = getComputedStyle(document.getElementById("d")), names = [];
		for (var i = 0; i < cs.length; i++) names.push(cs.item(i));
		return [cs.length > 150, names.indexOf("order") >= 0, cs[0] === cs.item(0), Object.keys(cs).length > cs.length && Object.keys(cs).indexOf("alignContent") >= cs.length,
			names.indexOf("align-content") < names.indexOf("z-index"), cs.item(cs.length - 1).charAt(0) === "-",
			cs.order, cs.getPropertyValue("order"), cs.cssFloat, cs.getPropertyPriority("order") === ""].join(",");
	})()`)
	if got != "true,true,true,true,true,true,3,3,none,true" {
		t.Errorf("got %s", got)
	}
}

// Sheets a script adds and takes away restyle what they reach (and only
// that, though that's not to be seen here): a rule added, a :root
// variable used everywhere, a sheet gone again.
func TestScriptSheetsRestyle(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p { color: blue }</style>
<p id=a class=x>a</p><p id=b>b</p><div id=c><span id=d style="color: var(--v, black)">d</span></div>`), "https://e.com/")
	got := func() string {
		z.relayout()
		return eval(t, z, `["a","b","d"].map(function (id) { return getComputedStyle(document.getElementById(id)).color }).join(" ")`)
	}
	if s := got(); s != "rgb(0, 0, 255) rgb(0, 0, 255) rgb(0, 0, 0)" {
		t.Fatalf("at first: %s", s)
	}
	eval(t, z, `var s1 = document.createElement("style"); s1.textContent = ".x { color: red }"; document.head.appendChild(s1); ""`)
	if s := got(); s != "rgb(255, 0, 0) rgb(0, 0, 255) rgb(0, 0, 0)" {
		t.Errorf("a class rule added: %s", s)
	}
	eval(t, z, `var s2 = document.createElement("style"); s2.textContent = ":root { --v: green }"; document.head.appendChild(s2); ""`)
	if s := got(); s != "rgb(255, 0, 0) rgb(0, 0, 255) rgb(0, 128, 0)" {
		t.Errorf("a variable added: %s", s)
	}
	eval(t, z, `s1.remove(); s2.remove(); ""`)
	if s := got(); s != "rgb(0, 0, 255) rgb(0, 0, 255) rgb(0, 0, 0)" {
		t.Errorf("the sheets gone: %s", s)
	}
}

// What scripts test for before using: rel tokens a <link> supports,
// window.external (an IE member looked for in it), every node type's
// interface (polyfills patch them all), a class's source as its
// toString (Polymer tests /class/ in it to know classes are native), and
// HTMLUnknownElement for tags no browser knows (but for custom elements').
func TestScriptFeatureChecks(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><link id=l rel=stylesheet href=x.css><div id=d class=a></div>`), "https://e.com/")
	got := eval(t, z, `[document.getElementById("l").relList.supports("prefetch"), document.getElementById("l").relList.supports("bogus"),
		(function () { try { document.getElementById("d").classList.supports("a"); return "no throw" } catch (e) { return e.name } })(),
		"msTrackingProtectionEnabled" in window.external, typeof window.external.AddSearchProvider,
		Object.getPrototypeOf(CDATASection.prototype) === Text.prototype, Object.getPrototypeOf(ProcessingInstruction.prototype) === CharacterData.prototype,
		String(class{}), String(class extends Object {}),
		["section", "mark", "foo", "blink", "x-foo", "div"].map(function (n) {
			var e = document.createElement(n); return e instanceof HTMLUnknownElement ? "U" : e instanceof HTMLElement ? "E" : "?" }).join("")].join(" ")`)
	if got != "true false TypeError false function true true class{} class extends Object {} EEUUEE" {
		t.Errorf("got %s", got)
	}
}

// A script past 8MB (sites' bundles are) runs whole, not cut short.
func TestScriptBig(t *testing.T) {
	big := "var pad = \"" + strings.Repeat("x", 9<<20) + "\"; var done = pad.length;"
	s := &site{pages: map[string]string{
		"https://e.com/":       `<!doctype html><script src="/big.js"></script>`,
		"https://e.com/big.js": big,
	}}
	z := scripted(t, s, "https://e.com/")
	if got := eval(t, z, `String(typeof done === "number" ? done : "not run")`); got != fmt.Sprint(9<<20) {
		t.Errorf("done = %s", got)
	}
}
