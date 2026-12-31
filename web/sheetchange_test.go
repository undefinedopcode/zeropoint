package web

import "testing"

// A style element has another sheet each time its own children change; a
// link keeps the one it had till the next has come; markup's sheets are
// told of (all as Chrome's).
func TestSheetsChanged(t *testing.T) {
	z := scripted(t, &site{
		pages: map[string]string{
			"https://e.com/":      `<!doctype html><title>x</title><p id=a>a</p><div id=d></div>`,
			"https://e.com/a.css": `#a{color:rgb(1,0,0)}`,
			"https://e.com/b.css": `#a{color:rgb(2,0,0)}`,
			"https://e.com/i.css": `@import "none.css";#a{color:rgb(3,0,0)}`,
			"https://e.com/j.css": `@import "i.css";`,
		},
	}, "https://e.com/")
	z.EvalScript(`var out = "", col = () => getComputedStyle(a).color.match(/\d+/)[0];
var log = (n, v) => out += n + "=" + v + "\n";
var on = (l) => new Promise(y => { l.onload = () => y("load"); l.onerror = () => y("error"); });
(async () => {
	var l = document.createElement("link"); l.rel = "stylesheet"; l.href = "a.css";
	var p = on(l); document.head.append(l); log("first", col()); log("first", await p + col());
	p = on(l); l.href = "b.css"; log("next", l.sheet.href.slice(-5) + col()); log("next", await p + col());
	l.type = "x"; log("type", l.sheet + col()); p = on(l); l.type = ""; await p;
	p = on(l); l.href = "i.css"; log("import", await p + col());
	p = on(l); l.href = "j.css"; log("nested", await p + col()); l.remove();
	var s = document.createElement("style"); s.textContent = "#a{color:rgb(5,0,0)}"; document.head.append(s);
	s.sheet.insertRule("#a{color:rgb(6,0,0)}", 1); var was = s.sheet; log("rule", col());
	s.append(new Comment("x")); log("comment", (s.sheet === was) + col()); was = s.sheet;
	s.firstChild.data = s.firstChild.data; log("data", s.sheet === was); was = s.sheet;
	s.type = " text/css"; log("type", s.sheet + col()); s.type = "TEXT/css"; log("type", col());
	s.append(document.createElement("i")); s.lastChild.append("#a{color:rgb(7,0,0)}"); log("child", col()); s.remove();
	d.innerHTML = "<style>#a{color:rgb(8,0,0)}</style><link rel=stylesheet href=a.css>";
	log("markup", await on(d.firstChild) + await on(d.lastChild));
	var m = document.createElement("meta"); m.httpEquiv = "content-language"; m.content = "de"; document.body.append(m); m.remove();
	log("lang", !!document.querySelector(":root:lang(de)"));
	out += "over";
})()`)
	till(t, z, `out.endsWith("over") ? "x" : ""`)
	const want = `first=0
first=load1
next=a.css1
next=load2
type=null0
import=error3
nested=load3
rule=6
comment=false5
data=false
type=null0
type=5
child=5
markup=loadload
lang=true
over`
	if got := eval(t, z, "out"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
