package web

import (
	"net/http"
	"testing"
)

// A module that's fetched but isn't one tells the window, with the same
// error each time, and its element loads; one that can't be fetched tells
// its element alone.
func TestModuleErrors(t *testing.T) {
	js := http.Header{"Content-Type": {"text/javascript"}}
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><script type="importmap">{"imports": {"nul": null}}</script><script>
			var log = [], errs = [], done = 0;
			addEventListener("error", e => { log.push(e.message + "@" + e.filename.split("/").pop()); errs.push(e.error); e.preventDefault() });
			addEventListener("unhandledrejection", e => log.push("rejection"));
			for (let u of ["bad.js", "far.js", "spec.js", "null.js", "throws.js", "gone.js", ""]) {
				let s = document.createElement("script"); s.type = "module"; s.async = false; s.setAttribute("src", u);
				s.onload = s.onerror = e => { log.push(e.type + " " + u); done++ };
				document.head.append(s);
			}</script>`,
		"https://e.com/bad.js": "var x =;", "https://e.com/far.js": "import './bad.js'", "https://e.com/spec.js": "import 'foo'", "https://e.com/null.js": "import 'nul'",
		"https://e.com/throws.js": "throw new RangeError('q')",
	}, heads: map[string]http.Header{"https://e.com/bad.js": js, "https://e.com/far.js": js, "https://e.com/spec.js": js, "https://e.com/null.js": js, "https://e.com/throws.js": js}}, "https://e.com/")
	waitJS(t, z, `done == 7`)
	want := `error 
Uncaught SyntaxError: Unexpected token ';'@bad.js
load bad.js
Uncaught SyntaxError: Unexpected token ';'@bad.js
load far.js
Uncaught TypeError: Failed to resolve module specifier "foo". Relative references must start with either "/", "./", or "../".@spec.js
load spec.js
Uncaught TypeError: Failed to resolve module specifier "nul". Import Map: "nul" matches with "nul" but is blocked by a null value@null.js
load null.js
Uncaught RangeError: q@throws.js
load throws.js
error gone.js`
	if got := eval(t, z, `log.sort((a, b) => (b == "error ") - (a == "error ")).join("\n")`); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := eval(t, z, `errs[0] === errs[1]`); got != "true" {
		t.Error("the error isn't the same one")
	}
}

// import() in what a script evals goes by that script: what it's relative
// to, wherever the document's base is by then.
func TestImportBase(t *testing.T) {
	js := http.Header{"Content-Type": {"text/javascript"}}
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><script>var got = [], say = m => got.push(m.default)</script><script src="a/s.js"></script><script>
			document.head.insertAdjacentHTML("beforeend", '<base href="https://e.com/a/">');
			eval("import('./m.js')").then(say); Function("return import('./m.js')")().then(say); setTimeout("import('./m.js?t').then(say)");
			</script><script>import("./m.js?doc").then(say)</script>`,
		"https://e.com/a/s.js": "import('./m.js').then(say); eval(\"import('./m.js')\").then(say)",
		"https://e.com/m.js":   "export default 'top'", "https://e.com/m.js?t": "export default 'top'",
		"https://e.com/a/m.js": "export default 'a'", "https://e.com/a/m.js?doc": "export default 'a doc'",
	}, heads: map[string]http.Header{"https://e.com/m.js": js, "https://e.com/m.js?t": js, "https://e.com/a/m.js": js, "https://e.com/a/m.js?doc": js}}, "https://e.com/")
	waitJS(t, z, `got.length == 6`)
	if s := eval(t, z, `got.sort().join()`); s != "a,a,a doc,top,top,top" {
		t.Error(s)
	}
}

// The promise jobs a listener leaves run before the next listener does,
// unless a script is running; error listeners' wait for the script's end.
func TestListenerCheckpoints(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
		var log = [], p = k => () => { log.push(k); Promise.resolve().then(() => log.push(k + "'")) };
		for (let i of [1, 2]) { addEventListener("message", p("m" + i)); addEventListener("error", p("e" + i)); addEventListener("x", p("x" + i)) }
		addEventListener("error", e => e.preventDefault());
		postMessage(1, "*"); dispatchEvent(new Event("x")); setTimeout(() => { throw 1 }, 50);
	</script>`), "https://e.com/")
	waitJS(t, z, `log.length == 12`)
	if s := eval(t, z, `log.join()`); s != "x1,x2,x1',x2',m1,m1',m2,m2',e1,e2,e1',e2'" {
		t.Error(s)
	}
}

// Comments' text is as it's written, and observers hear of documents
// scripts made.
func TestCommentText(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><!--a&lt;b--><body><script>
		var d = document.createElement("div"); d.innerHTML = "<!--&amp;--></&lt;><?t a='&gt;'?>";
		var x = new DOMParser().parseFromString("<p>q", "text/html"), m = new MutationObserver(() => {}); m.observe(x, {subtree: true, childList: true, characterData: true});
		x.querySelector("p").firstChild.data = "r"; x.querySelector("p").append("s"); var had = m.takeRecords().length;
	</script>`), "https://e.com/")
	if s := eval(t, z, `[document.childNodes[1].data, ...Array.from(d.childNodes, n => n.data), d.lastChild.getAttribute("a"), had].join(" ")`); s != "a&lt;b &amp; &lt; a='&gt;' > 2" {
		t.Error(s)
	}
}
