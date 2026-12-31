package web

import (
	"strings"
	"testing"
)

// A page in windows-1252 has its frames', pictures' and links' queries in
// it, and document.all, options.add and an undefined message are as Chrome
// has them.
func TestQueryEncoding(t *testing.T) {
	page := "<!doctype html><meta charset=windows-1252><body background=\"b.png?\xff=\xe9#\xe9\"><iframe src=\"f.html?\xff\"></iframe><img src=\"i.png?\xff\">" +
		"<a id=a href=\"g.html?\xff\">x</a><div id=null></div><select id=s></select>"
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": page, "https://e.com/f.html?%FF": "in",
		"https://e.com/i.png?%FF": `x`}}, "https://e.com/")
	till(t, z, `frames[0].document.body && frames[0].document.body.textContent == "in" ? "x" : ""`)
	got := eval(t, z, `(() => {
	var r = [], t = (n, f) => { try { r.push(n + ": " + f()); } catch (e) { r.push(n + ": " + e.name + ": " + e.message); } };
	t("bg", () => getComputedStyle(document.body).backgroundImage);
	t("frame", () => frames[0].location.href);
	t("all", () => [document.all(null).id, document.all.item(undefined), document.all[""], document.all.namedItem("")]);
	t("add", () => s.options.add(document.createElement("p")));
	t("at", () => { s.add(new Option("a")); s.add(new Option("b"), 0); s.add(new Option("c"), -1); s.add(new Option("d"), "1"); return [...s.options].map(o => o.text); });
	return r.join("\n"); })()`)
	const want = `bg: url("https://e.com/b.png?%FF=%E9#%C3%A9")
frame: https://e.com/f.html?%FF
all: null,,,
add: TypeError: Failed to execute 'add' on 'HTMLOptionsCollection': The provided value is not of type '(HTMLOptGroupElement or HTMLOptionElement)'.
at: b,d,a,c`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	z.EvalScript(`var c = new MessageChannel(), u = "none"; c.port1.onmessage = e => u = String(e.data); c.port2.postMessage(undefined);`)
	till(t, z, `u == "undefined" ? "x" : ""`)
	if u := z.resolve("g.html?\u00ff"); !strings.HasSuffix(u, "?%FF") {
		t.Errorf("a link goes to %s", u)
	}
}
