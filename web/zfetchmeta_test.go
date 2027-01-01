package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// metaServer is a server on two sites (localhost and 127.0.0.1) that
// remembers what it was asked for with.
func metaServer(t *testing.T, pages map[string]string) (a, b string, seen func(path string) http.Header) {
	var mu sync.Mutex
	got := map[string]http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		if o := r.Header.Get("Origin"); o != "" && !strings.Contains(r.URL.Path, "refused") {
			w.Header().Set("Access-Control-Allow-Origin", o)
		}
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, ".js"):
			w.Header().Set("Content-Type", "text/javascript")
		default:
			w.Header().Set("Content-Type", "text/html")
			http.SetCookie(w, &http.Cookie{Name: "strict", Value: "1", SameSite: http.SameSiteStrictMode, Path: "/"})
		}
		w.Write([]byte(pages[r.URL.Path]))
	}))
	t.Cleanup(srv.Close)
	b = srv.URL
	return strings.Replace(b, "127.0.0.1", "localhost", 1), b, func(path string) http.Header {
		mu.Lock()
		defer mu.Unlock()
		h := got[path]
		delete(got, path)
		return h
	}
}

func metaWait(t *testing.T, z *Zero, seen func(string) http.Header, path string) http.Header {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 400, 300, 20*time.Millisecond)
		if h := seen(path); h != nil {
			return h
		}
	}
	t.Fatalf("%s wasn't asked for", path)
	return nil
}

// What each kind of load says of itself (recorded from Chrome 159).
func TestFetchMetaKinds(t *testing.T) {
	a, b, seen := metaServer(t, map[string]string{
		"/w.js": `importScripts("/imp.js")`, "/mw.js": `import "./dep.js"; import("./dyn.js")`,
	})
	page := `<!DOCTYPE html><body><embed src="/embed"><object data="B/object"></object><iframe src="B/iframe"></iframe>
<video src="B/video" crossorigin></video><video crossorigin><track src="/track" default></video>
<script src="/co.js" crossorigin></script><script type=module src="/mod.js"></script><script src="B/plain.js"></script>
<img src="/img" crossorigin><script>
document.querySelector("track").track.mode = "showing";
new Worker("/w.js"); new Worker("/mw.js", {type: "module"}); new SharedWorker("/shared.js");
new Worker(URL.createObjectURL(new Blob(["importScripts('B/far.js')"])));
new OfflineAudioContext(1, 128, 44100).audioWorklet.addModule("/worklet.js");
fetch("/fetch"); fetch("B/fetch-inc", {credentials: "include"});
</script>`
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	defer z.Close()
	z.LoadHTML(strings.ReplaceAll(page, "B/", b+"/"), a+"/")
	for _, c := range []struct{ path, mode, dest, origin, access string }{
		{"/embed", "navigate", "embed", "", ""},
		{"/object", "navigate", "object", "", "active"},
		{"/iframe", "navigate", "iframe", "", "active"},
		{"/video", "cors", "video", a, ""},
		{"/track", "cors", "track", a, ""},
		{"/co.js", "cors", "script", a, ""},
		{"/mod.js", "cors", "script", a, ""},
		{"/plain.js", "no-cors", "script", "", "active"},
		{"/img", "cors", "image", a, ""},
		{"/w.js", "same-origin", "worker", "", ""},
		{"/imp.js", "no-cors", "script", "", ""},
		{"/far.js", "no-cors", "script", "", "active"},
		{"/mw.js", "same-origin", "worker", "", ""},
		{"/dep.js", "cors", "worker", a, ""},
		{"/dyn.js", "cors", "script", a, ""},
		{"/shared.js", "same-origin", "sharedworker", "", ""},
		{"/worklet.js", "cors", "audioworklet", a, ""},
		{"/fetch", "cors", "empty", "", ""},
		{"/fetch-inc", "cors", "empty", a, "active"},
	} {
		h := metaWait(t, z, seen, c.path)
		for k, want := range map[string]string{"Sec-Fetch-Mode": c.mode, "Sec-Fetch-Dest": c.dest, "Origin": c.origin, "Sec-Fetch-Storage-Access": c.access} {
			if got := h.Get(k); got != want {
				t.Errorf("%s: %s %q, want %q", c.path, k, got, want)
			}
		}
	}
}

// A page gone back to, or reloaded, is asked for as it first was: by the
// page that sent the window there, with no Strict cookies if that's
// another site's.
func TestFetchMetaHistory(t *testing.T) {
	a, b, seen := metaServer(t, map[string]string{"/a": "<p>a", "/b": "<p>b", "/c": "<p>c"})
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Cookies: NewCookieJar("")}, Scripts: true})
	defer z.Close()
	check := func(what, path, site, referer, cookie string) {
		t.Helper()
		h := metaWait(t, z, seen, path)
		if h.Get("Sec-Fetch-Site") != site || h.Get("Referer") != referer || h.Get("Cookie") != cookie {
			t.Errorf("%s: Sec-Fetch-Site %q, Referer %q, Cookie %q; want %q, %q, %q", what, h.Get("Sec-Fetch-Site"), h.Get("Referer"), h.Get("Cookie"), site, referer, cookie)
		}
		waitEval(t, z, `document.readyState === "complete" && location.pathname === "`+path+`"`)
		if got := eval(t, z, `document.referrer`); got != referer {
			t.Errorf("%s: document.referrer %q, want %q", what, got, referer)
		}
	}
	z.Load(b + "/b")
	check("typed", "/b", "none", "", "")
	z.Load(a + "/a")
	check("typed", "/a", "none", "", "")
	eval(t, z, `location.href = "`+b+`/b"; 1`)
	check("sent to another site", "/b", "cross-site", a+"/", "")
	z.Reload()
	check("reloaded", "/b", "cross-site", a+"/", "")
	eval(t, z, `location.href = "/c"; 1`)
	check("sent on", "/c", "same-origin", b+"/b", "strict=1")
	eval(t, z, `history.back(); 1`)
	check("back", "/b", "cross-site", a+"/", "")
	eval(t, z, `location.reload(); 1`)
	check("reloaded itself", "/b", "same-origin", b+"/b", "strict=1")
	eval(t, z, `history.back(); 1`)
	check("back to what was typed", "/a", "none", "", "strict=1")
	eval(t, z, `history.forward(); 1`)
	check("forward", "/b", "same-origin", b+"/b", "strict=1")
}
