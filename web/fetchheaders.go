package web

// The headers a browser sends with each request, from what it's for:
// Accept by destination, Fetch Metadata (Sec-Fetch-*), the referrer
// under the default policy, Upgrade-Insecure-Requests on navigations,
// and the default User-Agent client hints. Servers (and their bot
// checks) expect a browser's requests to carry them, consistently.

import (
	"net/http"
	"net/url"
	"runtime"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// acceptFor is a destination's Accept, naming only what the engine can
// show (no AVIF).
func acceptFor(dest string) string {
	switch dest {
	case "document", "iframe":
		return "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/svg+xml,*/*;q=0.8"
	case "image":
		return "image/webp,image/svg+xml,image/*,*/*;q=0.8"
	case "style":
		return "text/css,*/*;q=0.1"
	case "font":
		return "font/woff2,font/woff,*/*;q=0.5"
	}
	return "*/*"
}

// Brands are the engine's, for Sec-CH-UA and navigator.userAgentData:
// zeropoint's own, and a GREASE brand, as the client hints spec has
// browsers send (it isn't Chromium, so it doesn't say it is).
var brands = []struct{ Brand, Version string }{{"Not.A/Brand", "99"}, {"zeropoint", "0"}}

// chPlatform is Sec-CH-UA-Platform's value for this system.
func chPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	}
	return "Linux"
}

func secCHUA() string {
	var parts []string
	for _, b := range brands {
		parts = append(parts, `"`+b.Brand+`";v="`+b.Version+`"`)
	}
	return strings.Join(parts, ", ")
}

// browserHeaders fills in h what r's destination, mode and initiator
// say a browser sends, keeping what's set already.
func browserHeaders(h http.Header, r *Request, acceptLang string) {
	set := func(k, v string) {
		if h.Get(k) == "" {
			h.Set(k, v)
		}
	}
	dest := r.Dest
	if dest == "" {
		dest = "empty"
	}
	mode := r.Mode
	if mode == "" {
		mode = "no-cors"
		if dest == "document" || dest == "iframe" {
			mode = "navigate"
		}
	}
	set("Accept", acceptFor(dest))
	set("Accept-Language", acceptLang)
	h.Set("Accept-Encoding", "gzip, deflate, br")
	if ref := referrerFor(r.Referrer, r.URL); ref != "" && h.Get("Referer") == "" {
		h.Set("Referer", ref)
	}
	if mode == "navigate" {
		set("Upgrade-Insecure-Requests", "1")
		set("Priority", "u=0, i") // RFC 9218: the most urgent, shown as it arrives
	}
	// Fetch Metadata and client hints go to secure origins only.
	if !trustworthy(r.URL) {
		return
	}
	from := r.Initiator
	if from == nil {
		from = r.Referrer
	}
	set("Sec-Fetch-Site", fetchSite(from, r.URL))
	set("Sec-Fetch-Mode", mode)
	set("Sec-Fetch-Dest", dest)
	if mode == "navigate" && r.User {
		set("Sec-Fetch-User", "?1")
	}
	set("Sec-CH-UA", secCHUA())
	set("Sec-CH-UA-Mobile", "?0")
	set("Sec-CH-UA-Platform", `"`+chPlatform()+`"`)
}

// trustworthy is a potentially trustworthy URL: https, or the local host.
func trustworthy(u *url.URL) bool {
	if u.Scheme == "https" || u.Scheme == "wss" {
		return true
	}
	h := u.Hostname()
	return u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost"))
}

// fetchSite is Sec-Fetch-Site: how the page asking relates to where it
// asks, or "none" when no page did.
func fetchSite(from, to *url.URL) string {
	if from == nil || from.Scheme == "about" {
		return "none"
	}
	if sameOrigin(from, to) {
		return "same-origin"
	}
	if from.Scheme == to.Scheme && siteOf(from.Hostname()) == siteOf(to.Hostname()) {
		return "same-site"
	}
	return "cross-site"
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && portOf(a) == portOf(b)
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch u.Scheme {
	case "https", "wss":
		return "443"
	case "http", "ws":
		return "80"
	}
	return ""
}

// siteOf is a host's registrable domain (eTLD+1), or the host.
func siteOf(host string) string {
	host = strings.ToLower(host)
	if s, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return s
	}
	return host
}

// referrerFor is the Referer header for a request from page from to to
// under the default policy, strict-origin-when-cross-origin: the whole
// address (without its fragment or credentials) to the same origin, its
// origin to others, nothing from https to http.
func referrerFor(from, to *url.URL) string {
	if from == nil || (from.Scheme != "http" && from.Scheme != "https") {
		return ""
	}
	if from.Scheme == "https" && to.Scheme == "http" && !trustworthy(to) {
		return ""
	}
	if sameOrigin(from, to) {
		c := *from
		c.Fragment, c.RawFragment, c.User = "", "", nil
		return c.String()
	}
	return from.Scheme + "://" + from.Host + "/"
}
