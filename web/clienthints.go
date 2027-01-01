package web

// User-Agent client hints beyond the default three (Sec-CH-UA,
// -Mobile, -Platform), and user preference hints: sent only to what
// asked for them. A site asks in its pages' responses (Accept-CH, or a
// <meta http-equiv=accept-ch>), and its pages' requests then carry them:
// to its own origin, and to others its Permissions-Policy (or a
// <meta http-equiv=delegate-ch>) passes them to. A response that needs
// one it didn't get says so (Critical-CH), and is asked for again.

import (
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
)

// hintStore is what each top-level origin asked for (kept for the
// session).
type hintStore struct {
	mu sync.Mutex
	m  map[string]*hintPrefs
}

// hintPrefs are a top-level origin's: the hints it asked for (lower-case
// header names), and those it passes on to others (Permissions-Policy
// features, "ch-ua-arch", to their allowlists: "*", "self" or origins).
type hintPrefs struct {
	hints map[string]bool
	allow map[string][]string
}

func (hs *hintStore) get(origin string) *hintPrefs {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	return hs.m[origin]
}

// update sets what origin asks for: hints (an Accept-CH, nil to keep
// what it had), adding to them (a meta's), and its delegation.
func (hs *hintStore) update(origin string, hints []string, add bool, allow map[string][]string) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	if hs.m == nil {
		hs.m = map[string]*hintPrefs{}
	}
	p := hs.m[origin]
	if p == nil {
		p = &hintPrefs{hints: map[string]bool{}, allow: map[string][]string{}}
		hs.m[origin] = p
	}
	if hints != nil && !add {
		p.hints = map[string]bool{}
	}
	for _, h := range hints {
		if _, ok := hintValue(h, nil); ok {
			p.hints[h] = true
		}
	}
	if allow != nil {
		if !add {
			p.allow = map[string][]string{}
		}
		for k, v := range allow {
			p.allow[k] = append(p.allow[k], v...)
		}
	}
}

// hintTokens are the hint names a header's values list (Accept-CH,
// Critical-CH), lower-case.
func hintTokens(values []string) []string {
	var out []string
	for _, v := range values {
		for _, t := range strings.Split(v, ",") {
			if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

// hintFeature is the Permissions-Policy feature that passes hint h on.
func hintFeature(h string) string { return "ch-" + strings.TrimPrefix(h, "sec-ch-") }

// parsePermissionsPolicy is a Permissions-Policy header's client hint
// features' allowlists: ch-ua-arch=(self "https://cdn.example"), ch-dpr=*.
func parsePermissionsPolicy(values []string) map[string][]string {
	return parsePolicy(values, func(k string) bool { return strings.HasPrefix(k, "ch-") })
}

// parsePolicy is a Permissions-Policy header's allowlists, of the
// features keep keeps: camera=(), microphone=(self), geolocation=*.
func parsePolicy(values []string, keep func(string) bool) map[string][]string {
	out := map[string][]string{}
	for _, v := range values {
		for _, item := range splitOutside(v, ',') {
			k, list, ok := strings.Cut(strings.TrimSpace(item), "=")
			if !ok || !keep(k) {
				continue
			}
			list = strings.TrimSpace(list)
			if list == "*" {
				out[k] = []string{"*"}
				continue
			}
			var allow []string
			for _, m := range strings.Fields(strings.Trim(list, "()")) {
				allow = append(allow, strings.Trim(m, `"`))
			}
			out[k] = allow
		}
	}
	return out
}

// parseDelegateCH is a <meta http-equiv=delegate-ch>'s content:
// "sec-ch-ua-arch https://cdn.example; sec-ch-dpr https://img.example".
func parseDelegateCH(content string) map[string][]string {
	out := map[string][]string{}
	for _, part := range strings.Split(content, ";") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		k := hintFeature(strings.ToLower(f[0]))
		out[k] = append(out[k], f[1:]...)
	}
	return out
}

// splitOutside splits s at sep outside parentheses and quotes.
func splitOutside(s string, sep byte) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// allowed says the top-level origin top's hints go to a request to u.
func (p *hintPrefs) allowed(h string, u *url.URL, top string) bool {
	if origin(u) == top {
		return true
	}
	for _, a := range p.allow[hintFeature(h)] {
		switch {
		case a == "*":
			return true
		case a == "self":
		case strings.TrimSuffix(a, "/") == origin(u):
			return true
		}
	}
	return false
}

// topOrigin is the origin whose hints a request (its hop to u) carries:
// a top-level navigation's own; else its top-level page's.
func topOrigin(r *Request, u *url.URL) string {
	nav := r.Mode == "navigate" || r.Mode == "" && (r.Dest == "document" || r.Dest == "iframe")
	if len(r.Frames) > 0 {
		return origin(r.Frames[len(r.Frames)-1])
	}
	if nav {
		return origin(u)
	}
	if r.Initiator != nil {
		return origin(r.Initiator)
	}
	if r.Referrer != nil {
		return origin(r.Referrer)
	}
	return origin(u)
}

// hintsFor are the hints a request's hop to u carries.
func (hs *hintStore) hintsFor(r *Request, u *url.URL) http.Header {
	top := topOrigin(r, u)
	p := hs.get(top)
	if p == nil {
		return nil
	}
	h := http.Header{}
	hs.mu.Lock()
	defer hs.mu.Unlock()
	for name := range p.hints {
		if !p.allowed(name, u, top) {
			continue
		}
		if v, ok := hintValue(name, r); ok {
			h.Set(name, v)
		}
	}
	return h
}

// hintValue is hint name's value for r (nil: whether it's a hint the
// engine knows).
func hintValue(name string, r *Request) (string, bool) {
	q := func(s string) string { return `"` + s + `"` }
	switch name {
	case "sec-ch-ua-arch":
		a, _ := archBits()
		return q(a), true
	case "sec-ch-ua-bitness":
		_, b := archBits()
		return q(b), true
	case "sec-ch-ua-full-version":
		return q(Version), true
	case "sec-ch-ua-full-version-list":
		return formatBrands(uaBrands(true)), true
	case "sec-ch-ua-model":
		return q(""), true
	case "sec-ch-ua-platform-version":
		return q(platformVersion()), true
	case "sec-ch-ua-wow64":
		return "?0", true
	case "sec-ch-ua-form-factors":
		return q("Desktop"), true
	case "sec-ch-prefers-color-scheme":
		if r == nil {
			return "", true
		}
		if r.ColorScheme == "" {
			return "", false
		}
		return r.ColorScheme, true
	case "sec-ch-prefers-reduced-motion":
		if r != nil && r.ReducedMotion {
			return "reduce", true
		}
		return "no-preference", true
	}
	return "", false
}

// archBits is the CPU's architecture and bitness, as client hints and
// navigator.userAgentData name them.
func archBits() (arch, bits string) {
	arch, bits = "x86", "64"
	switch runtime.GOARCH {
	case "arm64":
		arch = "arm"
	case "arm":
		arch, bits = "arm", "32"
	case "386":
		bits = "32"
	}
	return arch, bits
}

// learnHints takes what a response to r says of its origin's hints: a
// top-level page's (over https), its Accept-CH and Permissions-Policy.
// It says whether a hint the response names as critical (Critical-CH)
// wasn't sent with it (sent: the request's headers), and can be.
func (hs *hintStore) learnHints(r *Request, u *url.URL, h http.Header, sent http.Header) bool {
	nav := r.Mode == "navigate" || r.Mode == "" && r.Dest == "document"
	if !nav || r.Dest == "iframe" || len(r.Frames) > 0 || !trustworthy(u) {
		return false
	}
	var hints []string
	if v := h.Values("Accept-CH"); v != nil {
		hints = hintTokens(v)
	}
	allow := parsePermissionsPolicy(h.Values("Permissions-Policy"))
	if hints == nil && len(allow) == 0 {
		return false
	}
	hs.update(origin(u), hints, false, allow)
	had := map[string]bool{} // (their names as sent aren't canonical: sec-ch-ua)
	for k, v := range sent {
		had[strings.ToLower(k)] = len(v) > 0 && v[0] != ""
	}
	for _, c := range hintTokens(h.Values("Critical-CH")) {
		if CurrentIdentity().NoClientHints && isUAHint(c) {
			continue // (it's not sent next time either)
		}
		if v, ok := hintValue(c, r); ok && v != "" && !had[c] {
			for _, a := range hints {
				if a == c {
					return true
				}
			}
		}
	}
	return false
}
