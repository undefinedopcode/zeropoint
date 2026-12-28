package web

import (
	"net/http"
	"testing"
)

// A blob: URL revoked as soon as it's used still loads (as in Chrome),
// and one used once it's revoked doesn't; a page from one runs, as its
// maker's origin, by its maker's policy.
func TestBlobRevoked(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": `<!doctype html><script nonce=n>
	var got = {}, n = 0;
	function url(s, type) { return URL.createObjectURL(new Blob([s], {type: type})); }
	function say(k, v) { got[k] = String(v); if (++n == 8) window.out = JSON.stringify(got); }
	var u = url("postMessage('ran')", "text/javascript"), w = new Worker(u);
	URL.revokeObjectURL(u);
	w.onmessage = e => say("worker", e.data);
	w.onerror = e => say("worker", "failed");
	u = url("words", "text/plain");
	fetch(u).then(r => r.text()).then(s => say("fetch", s), e => say("fetch", e));
	var req = new Request(u);
	var x = new XMLHttpRequest(); x.open("GET", u); x.onloadend = () => say("xhr", x.responseText);
	URL.revokeObjectURL(u);
	x.send();
	fetch(req).then(r => r.text()).then(s => say("request", s), e => say("request", e));
	fetch(u).then(r => say("late", "loaded"), e => say("late", e.name));
	u = url("window.fromScript = 'yes'", "text/javascript");
	var s = document.createElement("script"); s.src = u; s.nonce = "n"; document.head.append(s); URL.revokeObjectURL(u);
	s.onload = () => say("script", window.fromScript); s.onerror = () => say("script", "failed");
	u = url("<!doctype html><script nonce=n>window.r = 'ran'<\/script><script>window.r = 'against the policy'<\/script>", "text/html");
	var f = document.createElement("iframe"); f.src = u; document.documentElement.append(f); URL.revokeObjectURL(u);
	f.onload = () => say("frame", f.contentWindow.r + " " + f.contentWindow.origin);
	var g = document.createElement("iframe"); document.documentElement.append(g);
	u = url("<!doctype html><script nonce=n>window.r = 'gone to'<\/script>", "text/html");
	g.contentWindow.location = u;
	g.onload = () => { if (g.contentWindow.r) say("location", g.contentWindow.r); };
</script>`}, heads: map[string]http.Header{"https://a.test/": {"Content-Security-Policy": {"script-src 'nonce-n'; worker-src blob:"}}}}, "https://a.test/")
	want := `{"fetch":"words","frame":"ran https://a.test","late":"TypeError","location":"gone to","request":"words","script":"yes","worker":"ran","xhr":"words"}`
	if got := waitEval(t, z, `window.out ? JSON.stringify(Object.fromEntries(Object.entries(got).sort())) : ""`); got != want {
		t.Errorf("got\n%s\nnot\n%s", got, want)
	}
}
