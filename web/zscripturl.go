package web

import (
	"cmp"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
	"golang.org/x/net/html/atom"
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

// resolveInW is s resolved against base (nil: s as it is), as
// resolveIn.
func resolveInW(base *wurl.URL, s string, enc *wurl.Encoding) string {
	if base == nil {
		return s
	}
	u, err := wurl.ParseIn(s, base, enc)
	if err != nil {
		return s
	}
	return u.Href()
}

// refURL is address s of a page's, against base, to fetch.
func refURL(base *url.URL, s string) (*url.URL, error) { return wurl.Ref(base, s) }

// unserializable are the platform's interfaces (made in script, so
// structured clone would copy them as plain objects) that HTML doesn't
// make serializable: cloning one is a DataCloneError.
var unserializable = []string{"URL", "URLSearchParams", "Headers", "Request", "Response", "FormData", "EventTarget",
	"Event", "AbortController", "TextEncoder", "TextDecoder", "ReadableStream", "WritableStream", "TransformStream"}

// parses says s parses as a URL against the document's base.
func (e *scriptEnv) parses(s string) bool {
	base := e.baseOf(e.d.dom)
	if base == nil {
		_, err := wurl.Parse(s, nil)
		return err == nil
	}
	_, err := wurl.ParseIn(s, base, nil)
	return err == nil
}

// parseFor is element n's href, parsed against its document's base
// (nil: it has none, or it doesn't parse).
func (e *scriptEnv) parseFor(n *dom.Node) *wurl.URL {
	v, ok := attrValue(n, "href")
	if !ok {
		return nil
	}
	d := n.Doc()
	if d == nil {
		d = e.d.dom
	}
	base := e.baseOf(d)
	if base == nil {
		return nil
	}
	u, err := wurl.ParseIn(v, base, docEncoding(d))
	if err != nil {
		return nil
	}
	return u
}

// hyperlinkPart is a part of an <a>'s or <area>'s URL u, as the HTML
// Standard's HTMLHyperlinkElementUtils give it: a URL that's not there
// (no href, or one that doesn't parse) has ":" for its protocol and
// nothing for the rest.
func hyperlinkPart(u *wurl.URL, part string) string {
	if u == nil {
		if part == "protocol" {
			return ":"
		}
		return ""
	}
	return wurlPart(u, part)
}

// baseMemo is a document's base URL, as it was while its tree's shape
// (elements, and attributes as href) was the one counted.
type baseMemo struct {
	shape uint64
	url   *wurl.URL
	at    *url.URL // the document's hereURL
}

// baseOf is document d's base URL (the URL Standard's "document base
// URL"): its first <base href>'s, resolved against its fallback (the
// page's URL), unless that's a data: or javascript: URL or fails to
// parse; else the fallback. It follows the tree as scripts change it.
func (e *scriptEnv) baseOf(d *dom.Document) *wurl.URL {
	var fallback *wurl.URL
	if u := cmp.Or(e.openedAt, e.d.hereURL()); u != nil {
		fallback, _ = wurl.Parse(u.String(), nil)
	}
	if d == nil || d.Root == nil {
		return fallback
	}
	if d != e.d.dom && strings.HasPrefix(d.URL, "http") { // (an XMLHttpRequest's, say)
		if u, err := wurl.Parse(d.URL, nil); err == nil {
			fallback = u
		}
	}
	if m, ok := e.bases[d]; ok && m.shape == d.Shape && m.at == e.d.here {
		return m.url
	}
	u := fallback
	if b := d.Root.Find(func(n *dom.Node) bool {
		return n.Type == dom.ElementNode && n.Is(atom.Base) && n.Namespace == "" && n.HasAttr("href")
	}); b != nil && fallback != nil {
		if p, err := wurl.ParseIn(b.Attr("href"), fallback, docEncoding(d)); err == nil &&
			p.Scheme != "data" && p.Scheme != "javascript" {
			u = p
			if d.BaseOK != nil {
				if at, err := url.Parse(p.String()); err == nil && !d.BaseOK(b, at) {
					u = fallback
				}
			}
		}
	}
	if e.bases == nil {
		e.bases = map[*dom.Document]baseMemo{}
	}
	e.bases[d] = baseMemo{d.Shape, u, e.d.here}
	return u
}

// docEncoding is the encoding d's URLs and forms are encoded in (nil:
// UTF-8).
func docEncoding(d *dom.Document) *wurl.Encoding {
	if d == nil || d.Charset == "" || d.Charset == "utf-8" {
		return nil
	}
	return wurl.LookupEncoding(d.Charset)
}
