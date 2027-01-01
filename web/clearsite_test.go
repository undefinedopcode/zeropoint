package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// What Clear-Site-Data clears, by what it says (recorded from Chrome 159).
func TestClearSiteDataHeader(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, _ := url.QueryUnescape(r.URL.RawQuery)
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<p>hi"))
		case "/n":
			n++
			w.Header().Set("Cache-Control", "max-age=1000")
			w.Write([]byte{byte('a' + n)})
		case "/c":
			w.Header().Set("Clear-Site-Data", q)
		case "/r":
			w.Header().Set("Clear-Site-Data", q)
			http.Redirect(w, r, "/z", http.StatusFound)
		}
	}))
	defer srv.Close()
	jar, cache := NewCookieJar(""), NewHTTPCache(t.TempDir())
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Cookies: jar, Cache: cache}, Scripts: true, StorageDir: t.TempDir()})
	defer z.Close()
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	eval(t, z, `var log = [], got; async function run(h, o, path) {
		got = "";
		localStorage.a = 1; sessionStorage.a = 1; document.cookie = "a=1"; await caches.open("x");
		await new Promise(f => { var q = indexedDB.open("d"); q.onsuccess = () => { q.result.close(); f(); }; });
		var n = await (await fetch("/n")).text();
		await fetch(path + encodeURIComponent(h), o);
		got = [localStorage.length, sessionStorage.length, document.cookie.length, (await caches.keys()).length,
			(await indexedDB.databases()).length, +(await (await fetch("/n")).text() === n)].join("");
	} 1`)
	for _, c := range []struct{ h, o, path, want string }{
		{`"storage"`, "{}", "/c?", "003001"},
		{`"cookies"`, "{}", "/c?", "110111"},
		{`"cache"`, "{}", "/c?", "113110"},
		{`"*"`, "{}", "/c?", "000000"},
		{`storage`, "{}", "/c?", "113111"},
		{`"storage", "nope"`, "{}", "/c?", "003001"},
		{`"Storage"`, "{}", "/c?", "113111"},
		{`"storage"`, `{credentials: "omit"}`, "/c?", "113111"},
		{`"cookies""storage"`, "{}", "/c?", "113111"},
		{`"storage"`, "{}", "/r?", "003001"},
	} {
		eval(t, z, "run(`"+c.h+"`, "+c.o+", `"+c.path+"`).catch(e => { got = String(e); }); 1")
		waitJS(t, z, `got !== ""`)
		if g := eval(t, z, `got`); g != c.want {
			t.Errorf("%s %s %s: %s, want %s", c.path, c.h, c.o, g, c.want)
		}
	}
}

// What an origin had cleared stays so for a cache opened again.
func TestCacheClearedOrigin(t *testing.T) {
	dir := t.TempDir()
	c := NewHTTPCache(dir)
	for _, u := range []string{" https://a.test/x", "https://top.test https://a.test/y", " https://b.test/x"} {
		c.put(&cacheEntry{URL: u, Status: 200, Stored: time.Now(), body: []byte("x")})
	}
	c.clearOrigin("https://a.test")
	c.put(&cacheEntry{URL: " https://a.test/new", Status: 200, Stored: time.Now().Add(time.Millisecond), body: []byte("x")})
	c.Flush()
	for _, c := range []*HTTPCache{c, NewHTTPCache(dir)} {
		if c.get(" https://a.test/x") != nil || c.get("https://top.test https://a.test/y") != nil {
			t.Error("still there")
		}
		if c.get(" https://b.test/x") == nil || c.get(" https://a.test/new") == nil {
			t.Error("gone too")
		}
	}
}

// A page whose service worker is cleared has no controller any more; what
// the origin has under another site is its own.
func TestClearStorageControlled(t *testing.T) {
	const host = "https://cleared.test/"
	_, z := swPage(t, host, swClaims, nil)
	here, _ := url.Parse(host)
	other, _ := url.Parse("https://other.test/")
	eval(t, z, `localStorage.a = 1; log = []; 1`)
	z.clearStorage(here, []*url.URL{other})
	if g := eval(t, z, `localStorage.length + "," + !!navigator.serviceWorker.controller`); g != "1,true" {
		t.Errorf("cleared under another site: %s", g)
	}
	z.clearStorage(here, nil)
	waitJS(t, z, `log.includes("controlled")`)
	eval(t, z, `var n = ""; navigator.serviceWorker.getRegistrations().then(r => { n = String(r.length); }); 1`)
	waitJS(t, z, `n !== ""`)
	if g := eval(t, z, `[localStorage.length, navigator.serviceWorker.controller, n].join()`); g != "0,,0" {
		t.Errorf("cleared: %s", g)
	}
}
