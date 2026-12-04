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
					if !sourceMatches(f[1:], a, u) {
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
func sourceMatches(srcs []string, a, self *url.URL) bool {
	if a == nil {
		return false
	}
	for _, s := range srcs {
		ls := strings.ToLower(s)
		switch {
		case ls == "'none'":
			return false
		case ls == "'self'":
			if origin(a) == origin(self) {
				return true
			}
		case ls == "*":
			if a.Scheme == "http" || a.Scheme == "https" || a.Scheme == self.Scheme {
				return true
			}
		case strings.HasSuffix(ls, ":") && !strings.Contains(ls, "/"):
			// a scheme: http: also lets https in
			if sch := strings.TrimSuffix(ls, ":"); a.Scheme == sch || sch == "http" && a.Scheme == "https" {
				return true
			}
		default:
			if hostSourceMatches(ls, a, self) {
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
		s = s[:i] // paths aren't matched for ancestors (they'd leak them)
	}
	host, port := s, ""
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		host, port = s[:i], s[i+1:]
	}
	switch {
	case scheme == "":
		// The protected page's scheme, or more secure.
		if a.Scheme != self.Scheme && !(self.Scheme == "http" && a.Scheme == "https") {
			return false
		}
	case a.Scheme != scheme && !(scheme == "http" && a.Scheme == "https"):
		return false
	}
	ah := strings.ToLower(a.Hostname())
	if strings.HasPrefix(host, "*.") {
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
	return ap == port
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}
