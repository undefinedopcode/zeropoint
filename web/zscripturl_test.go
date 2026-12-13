package web

import "testing"

// URL, URLSearchParams and <a>'s parts in a page, as the URL Standard
// parses them: tabs and newlines dropped, backslashes, IDNA, IPv4's
// short forms, setters, and search params updating the query.
func TestScriptURLStandard(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><a id=a href="HTTP://EXAMPLE.com:80/a/../b?x#y">l</a>`), "https://e.com/")
	got := eval(t, z, `(function () {
var r = [];
r.push(new URL("http://example\t.\norg").href);
r.push(new URL("\\\\x\\y", "http://h/").href);
r.push(new URL("http://0x7f.1/").host);
r.push(new URL("https://faß.de/").hostname);
r.push(URL.canParse("http://a b/"), URL.canParse("x", "http://h/"));
var u = new URL("https://user:pw@h.com:8080/p?a=1&b=2#f");
u.port = "443"; r.push(u.host);
u.searchParams.append("c", "a b"); r.push(u.search);
u.search = "?q=%41+"; r.push(u.searchParams.get("q") + "|");
u.host = "x.org:99999"; r.push(u.host);
var a = document.getElementById("a");
r.push(a.href, a.pathname, a.port === "");
a.username = "me"; r.push(a.href);
r.push(new URLSearchParams([["a", "1"]]).toString(), new URLSearchParams({"é": "~ *"}).toString());
try { new URLSearchParams([["a"]]); r.push("no throw") } catch (e) { r.push(e.name) }
return r.join(" ");
})()`)
	want := "http://example.org/ http://x/y 127.0.0.1 xn--fa-hia.de false true h.com " +
		"?a=1&b=2&c=a+b A | x.org http://example.com/b?x#y /b true http://me@example.com/b?x#y " +
		"a=1 %C3%A9=%7E+* TypeError"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
