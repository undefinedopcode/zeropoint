package web

import (
	"testing"
	"time"
)

// A page's animation frames wait for what says blocking="render", and for
// what a rel=expect points at, not for one put in once the body's there.
func TestRenderBlocking(t *testing.T) {
	for _, c := range []struct{ name, head, body, want string }{
		{"script", `<script async blocking=render src=/a.js></script>`, `<p>x`, "a.js true"},
		{"inserted", `<script>var s = document.createElement("script"); s.blocking = "render"; s.src = "/a.js"; document.head.append(s)</script>`, `<p>x`, "a.js true"},
		{"sheet", `<script>var s = document.createElement("link"); s.rel = "stylesheet"; s.blocking = "render"; s.href = "/a.css"; document.head.append(s)</script>`, `<p>x`, "undefined true rgb(1, 2, 3)"},
		{"expect", `<link rel=expect href="#q" blocking=render>`, `<p>x<script src=/a.js></script><p id=q>`, "a.js true"},
		{"no target", `<link rel=expect href="#none" blocking=render>`, `<p>x<script src=/a.js></script>`, "a.js true"},
		{"another page", `<link rel=expect href="/b#q" blocking=render>`, `<p>x`, "undefined true"},
	} {
		s := &site{pages: map[string]string{
			"https://e.com/":      `<!DOCTYPE html><title>t</title><script>var log = []; requestAnimationFrame(() => log.push(window.got + " " + !!document.body + (window.s && s.rel ? " " + getComputedStyle(document.body).color : "")))</script>` + c.head + `<body>` + c.body,
			"https://e.com/a.js":  `var got = "a.js"`,
			"https://e.com/a.css": `body { color: rgb(1, 2, 3) }`,
		}}
		z := unloaded(t, s)
		z.Load("https://e.com/")
		z.WaitLoaded(5 * time.Second)
		z.Settle(testText, 400, 300, 3*time.Second)
		if got := eval(t, z, `log.join()`); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
