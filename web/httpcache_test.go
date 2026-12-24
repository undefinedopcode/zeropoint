package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fetchAs(t *testing.T, f Fetcher, r *Request, u string) (string, error) {
	t.Helper()
	r.URL, _ = url.Parse(u)
	resp, err := f.Fetch(context.Background(), r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// A response is handed on as it comes, not once it's all here.
func TestHTTPCacheStreams(t *testing.T) {
	more := make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=60")
		w.Header().Set("Content-Length", "10")
		io.WriteString(w, "first")
		w.(http.Flusher).Flush()
		<-more
		io.WriteString(w, "after")
	}))
	defer srv.Close()
	f := &NetFetcher{Cache: testCache(t)}
	u, _ := url.Parse(srv.URL + "/")
	r, err := f.Fetch(context.Background(), &Request{URL: u})
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 5)
	if _, err := io.ReadFull(r.Body, b); err != nil || string(b) != "first" {
		t.Fatalf("%q %v", b, err)
	}
	close(more)
	rest, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(rest) != "after" {
		t.Fatalf("rest %q", rest)
	}
	srv.Close()
	if _, body := get(t, f, srv.URL+"/"); body != "firstafter" {
		t.Errorf("from the cache: %q", body)
	}
}

// Fetch's cache modes, conditional and partial requests, Vary,
// anonymous requests, and what a POST changes.
func TestHTTPCacheModes(t *testing.T) {
	var n atomic.Int32
	var last atomic.Pointer[http.Request]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last.Store(r)
		if r.URL.Path == "/vary" {
			w.Header().Set("Vary", "Origin, Accept-Encoding")
		}
		if r.Header.Get("If-None-Match") == `"e"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"e"`)
		w.Header().Set("Cache-Control", "max-age=60")
		fmt.Fprint(w, n.Add(1))
	}))
	defer srv.Close()
	f := &NetFetcher{Cache: testCache(t)}
	h := func(kv ...string) http.Header { return http.Header{kv[0]: {kv[1]}} }
	for i, c := range []struct {
		path string
		r    Request
		want string
	}{
		{"/a", Request{}, "1"},
		{"/a", Request{}, "1"},
		{"/a", Request{CacheMode: "no-cache"}, "1"}, // (revalidated)
		{"/a", Request{CacheMode: "no-store"}, "2"},
		{"/a", Request{}, "1"},
		{"/a", Request{CacheMode: "reload"}, "3"},
		{"/a", Request{CacheMode: "only-if-cached"}, "3"},
		{"/a", Request{Header: h("Range", "bytes=0-")}, "4"},
		{"/a", Request{Header: h("If-None-Match", `"e"`)}, ""}, // (its 304)
		{"/a", Request{Anonymous: true}, "5"},
		{"/a", Request{Anonymous: true}, "5"},
		{"/a", Request{}, "3"},
		{"/a", Request{Method: "POST"}, "6"},
		{"/a", Request{}, "7"},
		{"/vary", Request{Header: h("Origin", "https://x.com")}, "8"},
		{"/vary", Request{Header: h("Origin", "https://x.com")}, "8"},
		{"/vary", Request{Header: h("Origin", "https://y.com")}, "9"},
	} {
		got, err := fetchAs(t, f, &c.r, srv.URL+c.path)
		if err != nil || got != c.want {
			t.Errorf("%d: %s %q: got %q (%v), want %q", i, c.path, c.r.CacheMode, got, err, c.want)
		}
	}
	if _, err := fetchAs(t, f, &Request{CacheMode: "only-if-cached"}, srv.URL+"/none"); err == nil {
		t.Error("only-if-cached went to the network")
	}
	// stale, force-cache is served all the same
	f.Cache.now = func() time.Time { return time.Now().Add(time.Hour) }
	last.Store(nil)
	if got, _ := fetchAs(t, f, &Request{CacheMode: "force-cache"}, srv.URL+"/a"); got != "7" || last.Load() != nil {
		t.Errorf("force-cache: %q, asked %v", got, last.Load() != nil)
	}
}

// What's kept is there for the next run, a revalidation changing only
// its head; Clear forgets it, and compiled modules.
func TestHTTPCacheDisk(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "http")
	c := NewHTTPCache(dir)
	body := strings.Repeat("x", 3<<20) // (too big for memory)
	e := &cacheEntry{URL: "u", Status: 200, Header: http.Header{"Etag": {"1"}}, body: []byte(body)}
	c.put(e)
	if got := c.get("u"); got == nil || len(got.body) != len(body) {
		t.Fatal("not there at once")
	}
	c.Flush()
	was, err := os.Stat(c.file("u"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"2", strings.Repeat("3", 2*headSlack)} { // (the second doesn't fit)
		n := *e
		n.Header = http.Header{"Etag": {tag}}
		c.touch(&n)
		c.Flush()
		got := NewHTTPCache(dir).get("u")
		if got == nil || got.Header.Get("ETag") != tag || string(got.body) != body {
			t.Fatalf("after revalidating: %v", got != nil)
		}
		if is, _ := os.Stat(c.file("u")); os.SameFile(is, was) != (tag == "2") {
			t.Errorf("etag of %d: written anew: %v", len(tag), !os.SameFile(is, was))
		}
	}
	c.put(&cacheEntry{URL: "v", body: []byte("v")})
	c.drop("v")
	c.Flush()
	if c.get("v") != nil || NewHTTPCache(dir).get("v") != nil {
		t.Error("dropped, it's there")
	}
	mod := filepath.Join(c.wasmDir(), "ver", "m")
	os.MkdirAll(filepath.Dir(mod), 0o700)
	os.WriteFile(mod, []byte("code"), 0o600)
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mod); err == nil || c.get("u") != nil {
		t.Error("cleared, there's something left")
	}
	c.put(e)
	c.Flush()
	if NewHTTPCache(dir).get("u") == nil {
		t.Error("nothing's kept after Clear")
	}
}

// Many at once, for the race detector, within what memory may hold.
func TestHTTPCacheConcurrent(t *testing.T) {
	c := testCache(t)
	done := make(chan bool)
	for g := range 8 {
		go func() {
			for i := range 60 {
				k := fmt.Sprint(i % 7)
				switch (i + g) % 4 {
				case 0:
					c.put(&cacheEntry{URL: k, body: make([]byte, 1<<20)})
				case 1:
					c.drop(k)
				case 2:
					if e := c.get(k); e != nil {
						c.touch(e)
					}
				default:
					c.get(k)
				}
			}
			done <- true
		}()
	}
	for range 8 {
		<-done
	}
	c.Flush()
	if c.queued != 0 || len(c.pending) != 0 || c.memory > cacheMemory {
		t.Errorf("queued %d, pending %d, in memory %d", c.queued, len(c.pending), c.memory)
	}
}

// A reload asks again for the page; a hard one for what it uses too.
func TestReloadPastCache(t *testing.T) {
	var page, css atomic.Int32
	var hdr atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=600")
		if r.URL.Path == "/s.css" {
			css.Add(1)
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "p { color: red }")
			return
		}
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		page.Add(1)
		hdr.Store(r.Header.Get("Cache-Control"))
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<link rel=stylesheet href=/s.css><p>hi<script>1</script>`)
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Scripts: true, Fetcher: &NetFetcher{Cache: testCache(t)}})
	defer z.Close()
	load := func(what string, f func(), wantPage, wantCSS int32, h string) {
		t.Helper()
		f()
		if !z.WaitLoaded(3 * time.Second) {
			t.Fatal("not loaded")
		}
		z.Settle(testText, 800, 600, 2*time.Second)
		if page.Load() != wantPage || css.Load() != wantCSS || hdr.Load() != h {
			t.Errorf("%s: page %d, css %d, Cache-Control %q; want %d, %d, %q", what, page.Load(), css.Load(), hdr.Load(), wantPage, wantCSS, h)
		}
	}
	load("load", func() { z.Load(srv.URL + "/") }, 1, 1, "")
	load("reload", z.Reload, 2, 1, "max-age=0")
	load("hard reload", z.ReloadPastCache, 3, 2, "no-cache")
	load("reload", z.Reload, 4, 2, "max-age=0")
}

// testCache is a cache in a directory of its own, done writing before
// that's removed.
func testCache(t *testing.T) *HTTPCache {
	c := NewHTTPCache(t.TempDir())
	t.Cleanup(c.Flush)
	return c
}
