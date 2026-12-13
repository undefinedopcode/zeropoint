package web

import (
	"net/url"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// URLs as scripts see them (URL, <a>'s and location's parts), by the
// URL Standard's parser (internal/wurl).

// urlPart is a part of u as location and <a> give it.
func urlPart(u *url.URL, part string) string {
	if u == nil {
		return ""
	}
	return urlPartOf(u.String(), part)
}

// urlPartOf is a part of the URL href ("" if href doesn't parse).
func urlPartOf(href, part string) string {
	u, err := wurl.Parse(href, nil)
	if err != nil {
		return ""
	}
	return wurlPart(u, part)
}

func wurlPart(u *wurl.URL, part string) string {
	switch part {
	case "href":
		return u.Href()
	case "origin":
		return u.Origin()
	case "protocol":
		return u.Protocol()
	case "username":
		return u.Username
	case "password":
		return u.Password
	case "host":
		return u.HostPort()
	case "hostname":
		return u.Hostname()
	case "port":
		return u.PortString()
	case "pathname":
		return u.Pathname()
	case "search":
		return u.Search()
	case "hash":
		return u.Hash()
	}
	return ""
}

// setURLPartOf is href with part set to v, as URL's setters do; false
// if href doesn't parse (or, for "href", v doesn't).
func setURLPartOf(href, part, v string) (string, bool) {
	u, err := wurl.Parse(href, nil)
	if err != nil {
		return "", false
	}
	if !setWURLPart(u, part, v) {
		return "", false
	}
	return u.Href(), true
}

func setWURLPart(u *wurl.URL, part, v string) bool {
	switch part {
	case "href":
		n, err := wurl.Parse(v, nil)
		if err != nil {
			return false
		}
		*u = *n
	case "protocol":
		u.SetProtocol(v)
	case "username":
		u.SetUsername(v)
	case "password":
		u.SetPassword(v)
	case "host":
		u.SetHost(v)
	case "hostname":
		u.SetHostname(v)
	case "port":
		u.SetPort(v)
	case "pathname":
		u.SetPathname(v)
	case "search":
		u.SetSearch(v)
	case "hash":
		u.SetHash(v)
	case "query": // URLSearchParams' update: v is already encoded
		u.SetQueryEncoded(v)
	default:
		return false
	}
	return true
}

// urlPartNames are the parts urlParts gives, in order.
var urlPartNames = []string{"href", "origin", "protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash"}

// urlParts is URL's parts of the parsed URL (nil: it doesn't parse).
func urlParts(u *wurl.URL) []any {
	out := make([]any, len(urlPartNames))
	for i, p := range urlPartNames {
		out[i] = wurlPart(u, p)
	}
	return out
}

// newURLParts is new URL(input, base)'s parts (nil if it throws).
func newURLParts(input string, base *string) []any {
	var b *wurl.URL
	if base != nil {
		var err error
		if b, err = wurl.Parse(*base, nil); err != nil {
			return nil
		}
	}
	u, err := wurl.Parse(input, b)
	if err != nil {
		return nil
	}
	return urlParts(u)
}

// setURLParts is the parts of href with part set to v (nil: href
// doesn't parse, or for "href", v doesn't).
func setURLParts(href, part, v string) []any {
	u, err := wurl.Parse(href, nil)
	if err != nil || !setWURLPart(u, part, v) {
		return nil
	}
	return urlParts(u)
}

// resolveAgainst is s resolved against base as documents resolve (s as it
// is, trimmed, if it doesn't parse).
func resolveAgainst(base *url.URL, s string) string { return resolveIn(base, s, nil) }

// resolveIn is resolveAgainst for a document in encoding enc (nil:
// UTF-8), its URLs' queries encoded in it.
func resolveIn(base *url.URL, s string, enc *wurl.Encoding) string {
	var b *wurl.URL
	if base != nil {
		b, _ = wurl.Parse(base.String(), nil)
	}
	u, err := wurl.ParseIn(s, b, enc)
	if err != nil {
		return s
	}
	return u.Href()
}

// docEncoding is the encoding d's URLs and forms are encoded in (nil:
// UTF-8).
func docEncoding(d *dom.Document) *wurl.Encoding {
	if d == nil || d.Charset == "" || d.Charset == "utf-8" {
		return nil
	}
	return wurl.LookupEncoding(d.Charset)
}
