package web

import (
	"errors"
	"net/http"
	"net/url"
)

// Cross-Origin-Resource-Policy: a server says who may have what it sends
// without CORS (pictures, scripts, a no-cors fetch()).

// corpCheck is the check of the answer u gave (h) to r, a redirect or the
// last: an error if it isn't the asking page's to have.
func corpCheck(r *Request, u *url.URL, h http.Header) error {
	if r.Mode != "" && r.Mode != "no-cors" {
		return nil
	}
	if r.Mode == "" {
		switch r.Dest {
		case "", "document", "iframe", "frame", "object", "embed":
			return nil // (the user's, or a navigation)
		}
		if r.Header.Get("Origin") != "" {
			return nil // (a CORS request)
		}
	}
	from := r.Initiator
	if from == nil {
		from = r.Referrer
	}
	if from == nil || u == nil || sameOrigin(from, u) {
		return nil
	}
	p := h.Values("Cross-Origin-Resource-Policy")
	if len(p) != 1 {
		return nil // (none, or not one policy: as if there weren't any)
	}
	switch p[0] {
	case "same-origin":
	case "same-site":
		if siteOf(from.Hostname()) == siteOf(u.Hostname()) && (from.Scheme == "https" || u.Scheme != "https") {
			return nil
		}
	default:
		return nil
	}
	return errors.New("its server keeps it from other sites: Cross-Origin-Resource-Policy")
}
