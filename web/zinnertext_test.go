package web

import (
	"strings"
	"sync"
	"testing"
)

// innerText is the text as it's rendered: what's hidden left out, line
// breaks where <br>s and blocks make them (two round a <p>), tabs
// between cells, white space collapsed, text-transform applied; an
// element not rendered has its textContent.
func TestInnerText(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><body>
<div id=a>  one   <b>two</b>
  three<br>four<p>para</p><div>block</div><span style="display:none">gone</span><span style="visibility:hidden">hid<i style="visibility:visible">shown</i></span>
<span style="text-transform:uppercase">up</span><pre>  kept
  spaces</pre></div>
<table id=t><tr><td>a<td>b</tr><tr><td>c<td>d</tr></table>
<div style="display:none"><span id=h>  not   rendered </span></div>
<ul id=u><li data-value="en-US" data-708c49e2-dcf0-4d62-b457-88577bfe3081="x" data-foo-bar="y">en</li></ul>`}}
	z := scripted(t, s, "https://i.test/")
	for _, c := range []struct{ src, want string }{
		{`document.getElementById("a").innerText`, "one two three\nfour\n\npara\n\nblock\nshown UP\n  kept\n  spaces"},
		{`document.getElementById("t").innerText`, "a\tb\nc\td"},
		{`document.getElementById("h").innerText`, "  not   rendered "},
		{`JSON.stringify(Object.keys(document.querySelector("li").dataset))`, `["value","708c49e2Dcf0-4d62B457-88577bfe3081","fooBar"]`},
		{`document.querySelector("li").dataset["708c49e2Dcf0-4d62B457-88577bfe3081"]`, "x"},
		{`var ds = document.querySelector("li").dataset; [ds["foo-bar"], "foo-bar" in ds, delete ds["foo-bar"], ds.fooBar].join()`, ",false,true,y"},
		{`var ds = document.querySelector("li").dataset; ds["a-B"] = 1; document.querySelector("li").getAttribute("data-a--b")`, "1"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// An SVG element's className, and an SVG link's href, are
// SVGAnimatedStrings, as pages' link handlers test for.
func TestSVGAnimatedString(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><svg><a id=a href="/x" class="k j"><rect/></a><a id=b xlink:href="/y"/><rect id="r"/></svg><p id=p class=q>`}}
	z := scripted(t, s, "https://i.test/")
	got := eval(t, z, `var a = document.getElementById("a"), b = document.getElementById("b"), r = document.getElementById("r");
var h = a.href, c = a.className;
c.baseVal = "m";
JSON.stringify([typeof SVGAnimatedString, h instanceof SVGAnimatedString, h.baseVal, h.animVal, b.href.baseVal,
  r.href === undefined, a.className === c, a.getAttribute("class"), typeof document.getElementById("p").className,
  Object.prototype.toString.call(h), (function () { try { new SVGAnimatedString(); return "made"; } catch (e) { return e.name; } })()])`)
	if want := `["function",true,"/x","/x","/y",true,true,"m","string","[object SVGAnimatedString]","TypeError"]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The console's format specifiers.
func TestConsoleFormat(t *testing.T) {
	strs := []string{"%c%s %d%% %i %f %o [%x] %s", "color: red", "WARNING!", "7.9", "-2.5", "0.5", "{a:1}", "extra", "more"}
	nums := map[int]float64{3: 7.9, 4: -2.5, 5: 0.5}
	got := strings.Join(consoleFormatted(true, strs, func(i int) float64 { return nums[i] }), " ")
	if want := "WARNING! 7% -2 0.5 {a:1} [%x] extra more"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := consoleFormatted(false, []string{"%s", "x"}, nil); len(got) != 2 {
		t.Errorf("a non-string first argument formatted: %q", got)
	}
}

// Logging an object doesn't run the page's code (its toJSON, getters,
// a proxy's traps), as Chrome's console doesn't: three.js's textures'
// toJSON encodes their images and warns when it can't.
func TestConsoleRunsNoPageCode(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/", func(o *ZeroOptions) {
		o.Console = func(level, msg string) {
			mu.Lock()
			lines = append(lines, msg)
			mu.Unlock()
		}
	})
	got := eval(t, z, `var ran = []; console.log("x", {a: 1, b: "s", c: [1, null, undefined], d: NaN, f: function () {}, toJSON: function () { ran.push("toJSON"); return 1; }, get g() { ran.push("getter"); return 2; }});
console.log(new Proxy({}, {ownKeys: function () { ran.push("ownKeys"); return []; }}));
ran.join()`)
	if got != "" {
		t.Errorf("logging ran %q", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := `x {"a":1,"b":"s","c":[1,null,null],"d":null}`; len(lines) < 1 || lines[len(lines)-2] != want {
		t.Errorf("logged %q, want %q first", lines, want)
	}
}
