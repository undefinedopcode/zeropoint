package web

// Sites, for the Origin interface's isSameSite: a host's registrable
// domain (siteOf), or for an IP address the address itself.

import (
	"net/netip"
	"net/url"
	"strings"
)

func originSite(host string) string {
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil || host == "" {
		return host
	}
	return siteOf(strings.TrimSuffix(host, "."))
}

// canRewriteURL is HTML's "can have its URL rewritten": whether
// history.pushState and replaceState may change a document's URL, doc,
// to target. Only its fragment may change, except in an http(s)
// document, whose path and query may too.
func canRewriteURL(doc, target *url.URL) bool {
	if doc.Scheme != target.Scheme || doc.User.String() != target.User.String() || doc.Host != target.Host {
		return false
	}
	if doc.Scheme == "http" || doc.Scheme == "https" {
		return true
	}
	return doc.Opaque == target.Opaque && doc.EscapedPath() == target.EscapedPath() && doc.RawQuery == target.RawQuery && doc.ForceQuery == target.ForceQuery
}

// shownURL is the URL z's document has for scripts: its session history
// entry's (about:blank for a frame's first document, whose origin is
// its parent's; what pushState made it).
func (z *Zero) shownURL() string {
	z.mu.Lock()
	var cur string
	if h, ok := z.hist.Current(); ok {
		cur = h.URL
	}
	z.mu.Unlock()
	if cur != "" {
		return cur
	}
	if u := z.pageURL(); u != nil {
		return u.String()
	}
	return ""
}
