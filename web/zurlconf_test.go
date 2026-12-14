package web

import "testing"

// URLs as the URL Standard and HTML have them in pages: links resolved
// against the <base> as it is now; a link that doesn't parse has ":" for
// its protocol; what takes a URL throws for one that doesn't parse; form
// data decoded with a U+FFFD for each bad byte; URLs not cloned; the
// interfaces' lengths as WebIDL has them.
func TestURLConformance(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/dir/page": `<!doctype html><base id=b href="https://a.test/x/"><a id=a href="y">y</a><a id=bad href="http://f:b/c">bad</a>`}}
	z := scripted(t, s, "https://i.test/dir/page")
	got := eval(t, z, `var a = document.getElementById("a"), bad = document.getElementById("bad"), out = [a.href];
document.getElementById("b").href = "https://b.test/z/";
out.push(a.href, document.baseURI);
document.getElementById("b").removeAttribute("href");
out.push(a.href);
document.getElementById("b").setAttribute("href", "data:text/plain,x");
out.push(a.href, bad.protocol, bad.host, bad.href);
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
out.push(threw(function () { new XMLHttpRequest().open("GET", "http://a b/"); }),
  threw(function () { navigator.sendBeacon("http://a b/"); }),
  threw(function () { open("http://a b/"); }),
  threw(function () { structuredClone(new URL("https://x.test/")); }),
  threw(function () { structuredClone(new URLSearchParams("a=1")); }),
  new URLSearchParams("%FE%FF").get("��") === "",
  URL.length, URLSearchParams.length, URL.parse.length, Object.getOwnPropertyDescriptor(URL, "prototype").writable,
  new FormData().constructor === FormData);
JSON.stringify(out)`)
	want := `["https://a.test/x/y","https://b.test/z/y","https://b.test/z/","https://i.test/dir/y","https://i.test/dir/y",":","","http://f:b/c",` +
		`"SyntaxError","TypeError","SyntaxError","DataCloneError","DataCloneError",true,1,0,1,false,true]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Frames whose iframes were removed give their places up at once: a
// script making and removing more than the limit of them in a loop gets
// a window for each.
func TestRemovedFramesFreed(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><p>x`}}
	z := scripted(t, s, "https://i.test/")
	got := eval(t, z, `var n = 0; for (var i = 0; i < 66; i++) { var f = document.body.appendChild(document.createElement("iframe")); if (f.contentWindow) n++; f.remove(); } n`)
	if got != "66" {
		t.Errorf("windows: %s of 66", got)
	}
}

// Requests resolve their URLs on the script's thread: the base URL is the
// document tree's, which changes while earlier requests are under way (a
// fetch's goroutine once read it, and wrote its memo, at the same time).
func TestFetchURLsResolvedOnScriptThread(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><base id=b href="https://i.test/d/">`, "https://i.test/d/x": "x", "https://i.test/e/x": "y"}}
	z := scripted(t, s, "https://i.test/")
	eval(t, z, `var done = 0, got = {};
for (var i = 0; i < 200; i++) {
  document.getElementById("b").href = i % 2 ? "https://i.test/d/" : "https://i.test/e/";
  document.body.appendChild(document.createElement("p"));
  fetch("x").then(function (r) { return r.text(); }).then(function (t) { got[t] = (got[t] || 0) + 1; done++; });
  document.body.appendChild(document.createElement("p"));
}
var a = document.body.appendChild(document.createElement("a"));
for (var j = 0; j < 300; j++) {
  var x = new XMLHttpRequest(); x.open("GET", "https://i.test/d/x"); x.send();
  for (var k = 0; k < 20; k++) { document.body.appendChild(document.createElement("i")); a.href = "z"; a.href; }
}`)
	waitJS(t, z, `done === 200`)
	if got := eval(t, z, `got.x + "," + got.y`); got != "100,100" {
		t.Errorf("got %s", got)
	}
}
