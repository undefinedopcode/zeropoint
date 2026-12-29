package web

import (
	"net/http"
	"testing"
	"time"
)

// A response's sandbox directive, and what a sandboxed frame passes on.
func TestSandboxPolicy(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><body><script>var log = []; onmessage = e => log.push(e.data)</script>
			<iframe src="/boxed"></iframe><iframe src="/quiet"></iframe>
			<iframe sandbox="allow-scripts" src="/outer"></iframe>`,
		"https://e.com/boxed": `<script>parent.postMessage("boxed " + self.origin, "*")</script>`,
		"https://e.com/quiet": `<script>parent.postMessage("quiet ran", "*")</script>`,
		"https://e.com/outer": `<body><iframe src="/inner"></iframe><script>
			try { top.location.href = "/gone"; parent.postMessage("top let", "*") } catch (e) { parent.postMessage("top " + e.name, "*") }</script>`,
		"https://e.com/inner": `<script>top.postMessage("inner " + self.origin, "*")</script>`,
		"https://e.com/gone":  "gone",
	}, heads: map[string]http.Header{
		"https://e.com/boxed": {"Content-Security-Policy": {"sandbox allow-scripts"}},
		"https://e.com/quiet": {"Content-Security-Policy": {"sandbox allow-same-origin"}},
	}}, "https://e.com/")
	waitJS(t, z, `log.length >= 3`)
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `log.sort().join()`); got != "boxed null,inner null,top SecurityError" {
		t.Error(got)
	}
}
