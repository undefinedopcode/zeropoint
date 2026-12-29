package web

// Whether a page lets the documents a frame is in show it: CSP's
// frame-ancestors, or (without it) X-Frame-Options, as the HTML spec
// checks them.

import (
	"net/http"
	"net/url"
	"strings"
)

// frameRefusal is the error a frame shows for a page that won't be in it.
type frameRefusal struct{ site, why string }

func (e *frameRefusal) Error() string {
	return e.site + " refused to be shown in a frame (" + e.why + ")"
}

// frameRefused says why a response from u, with header h, may not be
// shown in a frame in ancestors (nearest first), or "".
func frameRefused(h http.Header, u *url.URL, ancestors []*url.URL) string {
	if len(ancestors) == 0 {
		return ""
	}
	// frame-ancestors, in each enforced policy, wins over X-Frame-Options.
	csp := false
	for _, policy := range h.Values("Content-Security-Policy") {
		for _, p := range strings.Split(policy, ",") {
			for _, d := range strings.Split(p, ";") {
				f := strings.Fields(d)
				if len(f) == 0 || !strings.EqualFold(f[0], "frame-ancestors") {
					continue
				}
				csp = true
				for _, a := range ancestors {
					// (their origins, which no source with a path is)
					if !sourceMatches(f[1:], &url.URL{Scheme: a.Scheme, Host: a.Host}, u) {
						return "frame-ancestors " + strings.Join(f[1:], " ")
					}
				}
			}
		}
	}
	if csp {
		return ""
	}
	vals := map[string]bool{}
	for _, v := range h.Values("X-Frame-Options") {
		for _, x := range strings.Split(v, ",") {
			if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
				vals[x] = true
			}
		}
	}
	switch {
	case vals["deny"]:
		return "X-Frame-Options: DENY"
	case len(vals) > 1 && (vals["sameorigin"] || vals["allowall"]):
		return "X-Frame-Options: conflicting values" // the spec: invalid, refused
	case vals["sameorigin"]:
		for _, a := range ancestors {
			if origin(a) != origin(u) {
				return "X-Frame-Options: SAMEORIGIN"
			}
		}
	}
	return ""
}

// sourceMatches says whether CSP source list srcs allows a, for a
// response from self.
func sourceMatches(srcs []string, a, self *url.URL) bool { return sourcesMatch(srcs, a, self, true) }

// originMatches is sourceMatches without the sources' paths: for frames'
// ancestors, and where a redirect leads (they'd tell of them).
func originMatches(srcs []string, a, self *url.URL) bool { return sourcesMatch(srcs, a, self, false) }

func sourcesMatch(srcs []string, a, self *url.URL, paths bool) bool {
	if a == nil {
		return false
	}
	for _, s := range srcs {
		ls := strings.ToLower(s)
		switch {
		case ls == "'none'":
			return false
		case ls == "'self'":
			if self != nil && self.Scheme == "data" {
				continue // (an opaque origin is no other's)
			}
			if a.Scheme != "blob" && origin(httpOf(a)) == origin(self) || saferSelf(a, self) {
				return true
			}
		case ls == "*":
			if h := httpOf(a).Scheme; h == "http" || h == "https" || a.Scheme == self.Scheme {
				return true
			}
		case strings.HasSuffix(ls, ":") && !strings.Contains(ls, "/"):
			// a scheme: http: also lets https in
			if sch := strings.TrimSuffix(ls, ":"); a.Scheme == sch || sch == "http" && a.Scheme == "https" || sch == "ws" && a.Scheme == "wss" {
				return true
			}
		default:
			if hostSourceMatches(ls, a, self) && (!paths || pathMatches(s, a)) {
				return true
			}
		}
	}
	return false
}

// hostSourceMatches matches a host source: [scheme://]host[:port][/path].
func hostSourceMatches(s string, a, self *url.URL) bool {
	scheme := ""
	if i := strings.Index(s, "://"); i >= 0 {
		scheme, s = s[:i], s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	host, port := s, ""
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		host, port = s[:i], s[i+1:]
	}
	switch {
	case scheme == "":
		// The protected page's scheme, or more secure.
		if h := httpOf(a).Scheme; h != self.Scheme && !(self.Scheme == "http" && h == "https") {
			return false
		}
	case a.Scheme != scheme && !(scheme == "http" && a.Scheme == "https") && !(scheme == "ws" && a.Scheme == "wss"):
		return false
	}
	ah := strings.ToLower(a.Hostname())
	if host == "*" {
		// (any: "*:*", "*:8080", "https://*")
	} else if strings.HasPrefix(host, "*.") {
		if !strings.HasSuffix(ah, host[1:]) {
			return false
		}
	} else if ah != host {
		return false
	}
	switch port {
	case "*":
		return true
	case "":
		return a.Port() == "" || a.Port() == defaultPort(a.Scheme)
	}
	ap := a.Port()
	if ap == "" {
		ap = defaultPort(a.Scheme)
	}
	return ap == port || len(port) > 1 && ap == strings.TrimLeft(port, "0")
}

// httpOf is a, a WebSocket's address as the HTTP one it is to a source
// that doesn't name a scheme.
func httpOf(a *url.URL) *url.URL {
	if a.Scheme != "ws" && a.Scheme != "wss" {
		return a
	}
	b := *a
	b.Scheme = "http" + a.Scheme[2:]
	return &b
}

// saferSelf says whether a is self's host by a secure scheme, both at
// their schemes' own ports: 'self' takes that in.
func saferSelf(a, self *url.URL) bool {
	b := httpOf(a)
	return self != nil && self.Scheme == "http" && b.Scheme == "https" && strings.EqualFold(b.Hostname(), self.Hostname()) &&
		(b.Port() == "" || b.Port() == "443") && (self.Port() == "" || self.Port() == "80")
}

// pathMatches says whether a's path is the one host source s has, if it
// has one: that it's within, if it ends with a slash.
func pathMatches(s string, a *url.URL) bool {
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	i := strings.IndexByte(s, '/')
	if i < 0 || s[i:] == "/" {
		return true
	}
	p, err := url.PathUnescape(s[i:])
	if err != nil {
		p = s[i:]
	}
	if strings.HasSuffix(p, "/") {
		return strings.HasPrefix(a.Path, p)
	}
	return a.Path == p
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	}
	return ""
}
