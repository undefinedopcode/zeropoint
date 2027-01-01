package web

import "testing"

// A window with nothing more to come has its load event, and its iframe
// its own, before the tasks its scripts queued: what it posts the page as
// it's parsed is heard by what listens once it's loaded (Chrome's order,
// recorded). A script of its own file puts the load in a task of its own.
func TestLoadBeforeTasks(t *testing.T) {
	const host = "https://e.com/"
	z := scripted(t, &site{pages: map[string]string{
		host:                     `<!doctype html><body>x`,
		host + "a":               `<script>parent.postMessage("a", "*")</script>`,
		host + "b":               `<script>parent.postMessage("a", "*"); setTimeout(() => parent.postMessage("t", "*")); onload = () => parent.postMessage("own", "*")</script><p>t`,
		host + "s":               `<script src=s.js></script>`,
		host + "s.js":            `parent.postMessage("s", "*")`,
		"https://other.example/": `<script>parent.postMessage("far", "*")</script>`,
	}}, host)
	eval(t, z, `var log = []; onmessage = e => log.push(e.data); var f; function go(src, doc) {
		log = []; f = document.createElement("iframe"); if (doc) f.srcdoc = doc; else f.src = src;
		f.onload = () => log.push("load"); document.body.append(f); } 1`)
	for _, c := range [][2]string{
		{`go("a")`, "load,a"},
		{`go("b")`, "load,a,own,t"},
		{`go("s")`, "s,load"},
		{`go("https://other.example/")`, "load,far"},
		{`go("", "<script>parent.postMessage('doc', '*')<\/script>")`, "load,doc"},
	} {
		z.EvalScript(c[0])
		waitJS(t, z, `log.join() == "`+c[1]+`" || log.length >= `+map[bool]string{true: "4", false: "2"}[c[0] == `go("b")`])
		if g := eval(t, z, `log.join()`); g != c[1] {
			t.Errorf("%s: %s, not %s", c[0], g, c[1])
		}
	}
}

// Scripts of data: URLs run in the order they're put in, async or not.
func TestDataScriptOrder(t *testing.T) {
	for range 40 {
		z := scripted(t, onePage(`<!doctype html><script>var log = [];
			onload = () => { for (let i = 0; i < 4; i++) { let s = document.createElement("script"); s.src = "data:text/javascript,log.push(" + i + ")"; document.head.append(s); if (i % 2) s.remove(); } };</script>`), "https://e.com/")
		waitJS(t, z, `log.length == 4`)
		if g := eval(t, z, `log.join()`); g != "0,1,2,3" {
			t.Fatalf("ran in the order %s", g)
		}
		z.Close()
	}
}
