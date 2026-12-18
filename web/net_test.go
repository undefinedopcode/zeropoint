package web

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func get(t *testing.T, f Fetcher, u string) (*Response, string) {
	t.Helper()
	pu, _ := url.Parse(u)
	r, err := f.Fetch(context.Background(), &Request{URL: pu})
	if err != nil {
		t.Fatalf("%s: %v", u, err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r, string(b)
}

func TestNetEncodings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		switch r.URL.Path {
		case "/gz":
			z := gzip.NewWriter(&buf)
			z.Write([]byte("gzipped"))
			z.Close()
			w.Header().Set("Content-Encoding", "gzip")
		case "/br":
			z := brotli.NewWriter(&buf)
			z.Write([]byte("brotlied"))
			z.Close()
			w.Header().Set("Content-Encoding", "br")
		case "/deflate":
			z := zlib.NewWriter(&buf)
			z.Write([]byte("deflated"))
			z.Close()
			w.Header().Set("Content-Encoding", "deflate")
		case "/zstd":
			z, _ := zstd.NewWriter(&buf)
			z.Write([]byte("zstded"))
			z.Close()
			w.Header().Set("Content-Encoding", "zstd")
		case "/redirect":
			http.Redirect(w, r, "/gz", http.StatusFound)
			return
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(buf.Bytes())
	}))
	defer srv.Close()
	f := &NetFetcher{}
	for path, want := range map[string]string{"/gz": "gzipped", "/br": "brotlied", "/deflate": "deflated", "/zstd": "zstded", "/redirect": "gzipped"} {
		r, body := get(t, f, srv.URL+path)
		if body != want || r.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: %q", path, body)
		}
		if path == "/redirect" && r.URL.Path != "/gz" {
			t.Errorf("redirect ended at %s", r.URL)
		}
	}
	u, _ := url.Parse(srv.URL + "/loop")
	if _, err := f.Fetch(context.Background(), &Request{URL: u}); err == nil {
		t.Error("a redirect loop didn't stop")
	}
}

func TestCookieJar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.json")
	j := NewCookieJar(path)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	j.now = func() time.Time { return now }
	u, _ := url.Parse("https://www.example.co.uk/a/b")
	j.SetCookies(u, []*http.Cookie{
		{Name: "host", Value: "1"},
		{Name: "dom", Value: "2", Domain: "example.co.uk", MaxAge: 3600},
		{Name: "suffix", Value: "x", Domain: "co.uk"},
		{Name: "other", Value: "x", Domain: "evil.com"},
		{Name: "deep", Value: "3", Path: "/a/b/c", Expires: now.Add(time.Hour)},
		{Name: "sec", Value: "4", Secure: true, MaxAge: 60},
	})
	names := func(s string) string {
		u, _ := url.Parse(s)
		out := ""
		for _, c := range j.Cookies(u) {
			out += c.Name + " "
		}
		return out
	}
	if got := names("https://www.example.co.uk/a/b/c/d"); got != "deep host dom sec " {
		t.Errorf("cookies for the page: %q", got)
	}
	if got := names("http://shop.example.co.uk/a/x"); got != "dom " {
		t.Errorf("a subdomain over http: %q", got)
	}
	if got := names("https://example.com/"); got != "" {
		t.Errorf("another site: %q", got)
	}
	// Expiry, and Max-Age<0 deleting.
	j.SetCookies(u, []*http.Cookie{{Name: "sec", MaxAge: -1, Secure: true}})
	now = now.Add(2 * time.Hour)
	if got := names("https://www.example.co.uk/a/b/c"); got != "host " {
		t.Errorf("after expiry: %q", got)
	}
	// Saved: only cookies that outlast the session, still alive.
	now = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	j.SetCookies(u, []*http.Cookie{{Name: "keep", Value: "k", MaxAge: 86400 * 365 * 10}})
	if err := j.Save(); err != nil {
		t.Fatal(err)
	}
	j2 := NewCookieJar(path)
	if got := j2.Cookies(u); len(got) != 1 || got[0].Name != "keep" {
		t.Errorf("loaded %v", got)
	}
}

func TestHTTPCache(t *testing.T) {
	var hits, revalidated atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/fresh":
			w.Header().Set("Cache-Control", "max-age=60")
		case "/etag":
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Cache-Control", "no-cache")
			if r.Header.Get("If-None-Match") == `"v1"` {
				revalidated.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
		case "/nostore":
			w.Header().Set("Cache-Control", "no-store, max-age=60")
		}
		w.Header().Set("Content-Type", "text/css")
		fmt.Fprintf(w, "body %s", r.URL.Path)
	}))
	defer srv.Close()
	f := &NetFetcher{Cache: NewHTTPCache(t.TempDir())}
	for range 3 {
		if _, body := get(t, f, srv.URL+"/fresh"); body != "body /fresh" {
			t.Fatalf("fresh: %q", body)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("a fresh response was fetched %d times", hits.Load())
	}
	hits.Store(0)
	for range 3 {
		r, body := get(t, f, srv.URL+"/etag")
		if body != "body /etag" || r.Status != 200 || r.ContentType != "text/css" {
			t.Fatalf("etag: %d %q %q", r.Status, body, r.ContentType)
		}
	}
	if hits.Load() != 3 || revalidated.Load() != 2 {
		t.Errorf("etag: %d requests, %d revalidated", hits.Load(), revalidated.Load())
	}
	hits.Store(0)
	get(t, f, srv.URL+"/nostore")
	get(t, f, srv.URL+"/nostore")
	if hits.Load() != 2 {
		t.Errorf("no-store kept: %d requests", hits.Load())
	}
	// Stale entries expire.
	f.Cache.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	hits.Store(0)
	get(t, f, srv.URL+"/fresh")
	if hits.Load() != 1 {
		t.Error("a stale response was served")
	}
}

func TestPerHostLimit(t *testing.T) {
	var cur, most atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		cur.Add(-1)
		w.Write([]byte("x"))
	}))
	defer srv.Close()
	f := &NetFetcher{PerHost: 2}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			get(t, f, fmt.Sprintf("%s/%d", srv.URL, i))
		}()
	}
	wg.Wait()
	if most.Load() > 2 {
		t.Errorf("%d at once (limit 2)", most.Load())
	}
}

// A host that answers over HTTP/2 takes many requests at once, as
// browsers send them, not HTTP/1's six: those asked for together, before
// it first answered, go as soon as it has (a page's images, all from one
// host, waited their turn for a second and more).
func TestPerHostLimitH2(t *testing.T) {
	var cur, most atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
		cur.Add(-1)
		w.Write([]byte(r.Proto))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	f := &NetFetcher{Client: srv.Client()}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, got := get(t, f, fmt.Sprintf("%s/%d", srv.URL, i)); got != "HTTP/2.0" {
				t.Errorf("over %s", got)
			}
		}()
	}
	wg.Wait()
	t.Logf("most at once: %d", most.Load())
	if most.Load() <= 6 {
		t.Errorf("at most %d at once over HTTP/2", most.Load())
	}
}

func TestBrowserFetcherPaths(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(d, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	t.Setenv("HOME", d)
	cache, err := os.UserCacheDir() // (on macOS, ~/Library/Caches, whatever XDG says)
	if err != nil {
		t.Fatal(err)
	}
	f := NewBrowserFetcher("app")
	if f.Cookies.path != filepath.Join(d, "data/app/web/cookies.json") || f.Cache.dir != filepath.Join(cache, "app/web") {
		t.Errorf("cookies %s, cache %s", f.Cookies.path, f.Cache.dir)
	}
}

// A compressed response that's small on the wire but bigger decoded than
// the cache keeps comes whole, not cut off at the cache's limit.
func TestCompressedBiggerThanCacheMax(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), (cacheMax+4096)/16)
	var buf bytes.Buffer
	z := brotli.NewWriter(&buf)
	z.Write(body)
	z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Header().Set("Content-Length", fmt.Sprint(buf.Len()))
		w.Write(buf.Bytes())
	}))
	defer srv.Close()
	f := &NetFetcher{Cache: NewHTTPCache(t.TempDir())}
	for i := range 2 {
		_, got := get(t, f, srv.URL+"/big.js")
		if got != string(body) {
			t.Fatalf("fetch %d: got %d bytes, want %d", i, len(got), len(body))
		}
	}
}

// A response bigger than what's read whole (a 60 MB wasm module, say)
// is kept as it's read: the next fetch revalidates it (no-cache) and
// gets it from the cache. One bigger than an eighth of the cache isn't.
func TestHTTPCacheBig(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), (20<<20)/16)
	var full, revalidated int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const mod = "Tue, 06 Oct 2026 01:56:23 GMT"
		if r.Header.Get("If-Modified-Since") == mod {
			revalidated++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full++
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Last-Modified", mod)
		w.Header().Set("Content-Type", "application/wasm")
		if r.URL.Path == "/sized.wasm" {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		}
		w.Write(body)
	}))
	defer srv.Close()
	for _, path := range []string{"/sized.wasm", "/chunked.wasm"} {
		full, revalidated = 0, 0
		f := &NetFetcher{Cache: NewHTTPCache(t.TempDir())}
		for i := range 2 {
			if _, got := get(t, f, srv.URL+path); got != string(body) {
				t.Fatalf("%s fetch %d: got %d bytes, want %d", path, i, len(got), len(body))
			}
		}
		if full != 1 || revalidated != 1 {
			t.Errorf("%s: %d full fetches and %d revalidations, want 1 and 1", path, full, revalidated)
		}
	}
	full, revalidated = 0, 0
	f := &NetFetcher{Cache: &HTTPCache{dir: t.TempDir(), MaxBytes: 64 << 20, now: time.Now}}
	for range 2 {
		get(t, f, srv.URL+"/sized.wasm")
	}
	if full != 2 {
		t.Errorf("past the entry limit: %d full fetches, want 2", full)
	}
}
