package web

import (
	"net/http"
	"net/url"
	"testing"
)

// A browser's headers, from what a request is for.
func TestBrowserHeaders(t *testing.T) {
	u := func(s string) *url.URL { p, _ := url.Parse(s); return p }
	for _, c := range []struct {
		name string
		r    Request
		want map[string]string // "" : absent
	}{
		{"typed address", Request{URL: u("https://www.google.com/"), Dest: "document", Mode: "navigate"},
			map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Sec-Fetch-User": "",
				"Upgrade-Insecure-Requests": "1", "Referer": "", "Sec-CH-UA-Mobile": "?0", "Priority": "u=0, i"}},
		{"a link clicked, same origin", Request{URL: u("https://www.google.com/search?q=x"), Dest: "document", User: true,
			Referrer: u("https://www.google.com/#frag")},
			map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-User": "?1", "Referer": "https://www.google.com/"}},
		{"an image from a sibling host", Request{URL: u("https://img.example.com/a.png"), Dest: "image",
			Referrer: u("https://www.example.com/page?x=1")},
			map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "no-cors", "Sec-Fetch-Dest": "image",
				"Referer": "https://www.example.com/", "Accept": "image/avif,image/jxl,image/webp,image/svg+xml,image/*,*/*;q=0.8", "Upgrade-Insecure-Requests": ""}},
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
