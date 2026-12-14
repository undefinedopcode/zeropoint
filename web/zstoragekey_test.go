package web

import (
	"net/url"
	"testing"
	"time"
)

// waitEval evaluates src in z's page till it gives something other than
// "", or a few seconds pass.
func waitEval(t *testing.T, z *Zero, src string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if got := eval(t, z, src); got != "" || time.Now().After(deadline) {
			return got
		}
	}
}

// A site's localStorage in another site's frame is its own under that
// site: not the one it has at the top level, nor under a third site; and
// it's there again under the same top-level site.
func TestStoragePartitioned(t *testing.T) {
	dir := t.TempDir()
	frame := `<!doctype html><script>
if (location.search == "?set") localStorage.setItem("x", "framed");
parent.postMessage(String(localStorage.getItem("x")), "*");
</script>`
	top := func(src string) string {
		return `<!doctype html><script>window.got = ""; addEventListener("message", e => got = e.data)</script>` +
			`<iframe src="` + src + `"></iframe>`
	}
	s := &site{pages: map[string]string{
		"https://a.test/":      top("https://b.test/f?set"),
		"https://a.test/again": top("https://b.test/f"),
		"https://c.test/":      top("https://b.test/f"),
		"https://b.test/f?set": frame,
		"https://b.test/f":     frame,
		"https://b.test/":      `<!doctype html><script>window.got = String(localStorage.getItem("x"))</script>`,
	}}
	opt := func(o *ZeroOptions) { o.StorageDir = dir }
	for _, c := range []struct{ page, want string }{
		{"https://a.test/", "framed"},      // b.test sets it, framed by a.test
		{"https://b.test/", "null"},        // b.test at the top: its own
		{"https://c.test/", "null"},        // b.test framed by c.test
		{"https://a.test/again", "framed"}, // framed by a.test again
	} {
		z := scripted(t, s, c.page, opt)
		if got := waitEval(t, z, `got`); got != c.want {
			t.Errorf("%s: b.test's x is %q, want %q", c.page, got, c.want)
		}
		z.Close()
	}
}

// sessionStorage lasts as long as the tab, through its navigations,
// kept for each origin.
func TestSessionStorageTab(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/1": `<!doctype html><script>sessionStorage.setItem("s", "kept")</script>`,
		"https://e.com/2": `<!doctype html><p>2`,
		"https://f.com/":  `<!doctype html><p>f`,
	}}
	z := scripted(t, s, "https://e.com/1")
	for _, c := range []struct{ page, want string }{{"https://e.com/2", "kept"}, {"https://f.com/", "null"}} {
		z.Load(c.page)
		if !z.WaitLoaded(2 * time.Second) {
			t.Fatal("not loaded")
		}
		if got := waitEval(t, z, `location.href == "`+c.page+`" ? String(sessionStorage.getItem("s")) : ""`); got != c.want {
			t.Errorf("%s: %q, want %q", c.page, got, c.want)
		}
	}
}

// A BroadcastChannel reaches its site's pages under the same top-level
// site, not those under another.
func TestBroadcastChannelPartitioned(t *testing.T) {
	frame := `<!doctype html><script>
var bc = new BroadcastChannel("c");
bc.onmessage = e => parent.postMessage("heard " + e.data, "*");
parent.postMessage("ready", "*");
</script>`
	top := `<!doctype html><script>window.got = []; addEventListener("message", e => got.push(e.data))</script>` +
		`<iframe src="https://b.test/f"></iframe>`
	s := &site{pages: map[string]string{
		"https://a.test/":  top,
		"https://c.test/":  top,
		"https://b.test/f": frame,
		"https://b.test/":  `<!doctype html><script>window.bc = new BroadcastChannel("c")</script>`,
	}}
	under := scripted(t, s, "https://a.test/")
	other := scripted(t, s, "https://c.test/")
	alone := scripted(t, s, "https://b.test/")
	for _, z := range []*Zero{under, other} {
		if got := waitEval(t, z, `got.includes("ready") ? "y" : ""`); got != "y" {
			t.Fatal("frame not ready")
		}
	}
	eval(t, alone, `bc.postMessage("top")`)
	z2 := scripted(t, &site{pages: map[string]string{"https://a.test/x": top, "https://b.test/f": `<!doctype html><script>
new BroadcastChannel("c").postMessage("a's");
</script>`}}, "https://a.test/x")
	time.Sleep(300 * time.Millisecond)
	for _, z := range []*Zero{under, other, alone, z2} {
		z.Settle(testText, 800, 600, 200*time.Millisecond)
	}
	if got := eval(t, under, `got.join()`); got != "ready,heard a's" {
		t.Errorf("b.test under a.test heard: %q", got)
	}
	if got := eval(t, other, `got.join()`); got != "ready" {
		t.Errorf("b.test under c.test heard: %q", got)
	}
}

// The HTTP cache keeps what's fetched apart by top-level site.
func TestCacheKeyPartitioned(t *testing.T) {
	u := func(s string) *url.URL { return mustURL(s) }
	cdn := u("https://cdn.test/lib.js")
	for _, c := range []struct {
		r    *Request
		want string
	}{
		{&Request{URL: u("https://a.test/"), Dest: "document"}, "https://a.test https://a.test/"},
		{&Request{URL: cdn, Referrer: u("https://a.test/p"), Dest: "script"}, "https://a.test https://cdn.test/lib.js"},
		{&Request{URL: cdn, Referrer: u("https://b.test/p"), Dest: "script"}, "https://b.test https://cdn.test/lib.js"},
		{&Request{URL: cdn, Frames: us("https://b.test/f", "https://a.test/"), Dest: "script"}, "https://a.test cross https://cdn.test/lib.js"},
		{&Request{URL: u("https://b.test/f"), Frames: us("https://a.test/"), Mode: "navigate", Dest: "iframe"}, "https://a.test cross https://b.test/f"},
		{&Request{URL: cdn, Dest: "script"}, "https://cdn.test https://cdn.test/lib.js"},
	} {
		if got := cacheKey(c.r); got != c.want {
			t.Errorf("%v: %q, want %q", c.r.URL, got, c.want)
		}
	}
}
