package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// A browser's headers, from what a request is for.
func TestBrowserHeaders(t *testing.T) {
	u := func(s string) *url.URL { p, _ := url.Parse(s); return p }
	for _, c := range []struct {
		name string
		r    Request
		want map[string]string // "" : absent
	}{
		{"typed address", Request{URL: u("https://www.google.com/"), Dest: "document", Mode: "navigate", User: true},
			map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Sec-Fetch-User": "?1",
				"Upgrade-Insecure-Requests": "1", "Referer": "", "Sec-CH-UA-Mobile": "?0", "Priority": "u=0, i"}},
		{"a navigation the user didn't start", Request{URL: u("https://www.google.com/"), Dest: "document", Mode: "navigate"},
			map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-User": ""}},
		{"a link clicked, same origin", Request{URL: u("https://www.google.com/search?q=x"), Dest: "document", User: true,
			Referrer: u("https://www.google.com/#frag")},
			map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-User": "?1", "Referer": "https://www.google.com/"}},
		{"an image from a sibling host", Request{URL: u("https://img.example.com/a.png"), Dest: "image",
			Referrer: u("https://www.example.com/page?x=1")},
			map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "image",
				"Referer": "https://www.example.com/", "Accept": "image/jxl,image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8", "Upgrade-Insecure-Requests": ""}},
		{"a cross-site frame", Request{URL: u("https://www.google.com/recaptcha/api2/anchor"), Dest: "iframe",
			Initiator: u("https://shop.example/"), Referrer: u("https://shop.example/cart")},
			map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Dest": "iframe", "Sec-Fetch-Mode": "navigate", "Referer": "https://shop.example/"}},
		{"a script's fetch", Request{URL: u("https://api.example.com/x"), Mode: "cors", Referrer: u("https://www.example.com/")},
			map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Accept": "*/*"}},
		{"plain http: no metadata, no referrer from https", Request{URL: u("http://old.example/"), Dest: "document",
			Referrer: u("https://www.example.com/")},
			map[string]string{"Sec-Fetch-Site": "", "Sec-CH-UA": "", "Referer": "", "Upgrade-Insecure-Requests": "1"}},
	} {
		h := http.Header{}
		browserHeaders(h, &c.r, "en-AU,en;q=0.9")
		for k, v := range c.want {
			if got := h.Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", c.name, k, got, v)
			}
		}
	}
}

// An address given to Load (typed) is the user's navigation: it says so
// (Sec-Fetch-User), as Chrome's does.
func TestLoadIsUserNavigation(t *testing.T) {
	got := make(chan http.Header, 4)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			got <- r.Header.Clone()
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<!doctype html><title>x</title>")
	}))
	defer s.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}})
	defer z.Close()
	z.Load(s.URL + "/")
	select {
	case h := <-got:
		if h.Get("Sec-Fetch-User") != "?1" || h.Get("Sec-Fetch-Site") != "none" {
			t.Errorf("Sec-Fetch-User %q, Sec-Fetch-Site %q", h.Get("Sec-Fetch-User"), h.Get("Sec-Fetch-Site"))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no request")
	}
}

// The window's reload and back button are the user's navigations too.
func TestReloadBackAreUserNavigations(t *testing.T) {
	got := make(chan http.Header, 8)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Clone()
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<!doctype html><title>x</title>")
	}))
	defer s.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}})
	defer z.Close()
	next := func(what string) http.Header {
		t.Helper()
		select {
		case h := <-got:
			return h
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no request", what)
		}
		return nil
	}
	z.Load(s.URL + "/a")
	next("load")
	z.WaitLoaded(5e9)
	z.Load(s.URL + "/b")
	next("load b")
	z.WaitLoaded(5e9)
	z.Reload()
	if h := next("reload"); h.Get("Sec-Fetch-User") != "?1" || h.Get("Cache-Control") != "max-age=0" {
		t.Errorf("reload: Sec-Fetch-User %q, Cache-Control %q", h.Get("Sec-Fetch-User"), h.Get("Cache-Control"))
	}
	z.WaitLoaded(5e9)
	z.Back()
	if h := next("back"); h.Get("Sec-Fetch-User") != "?1" {
		t.Errorf("back: Sec-Fetch-User %q", h.Get("Sec-Fetch-User"))
	}
}
