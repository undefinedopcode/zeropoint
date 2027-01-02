package web

// User-Agent client hints beyond the default three (Sec-CH-UA,
// -Mobile, -Platform), and user preference hints: sent only to what
// asked for them. A site asks in its pages' responses (Accept-CH, or a
// <meta http-equiv=accept-ch>), and its pages' requests then carry them:
// to its own origin, and to others its Permissions-Policy (or a
// <meta http-equiv=delegate-ch>) passes them to. A response that needs
// one it didn't get says so (Critical-CH), and is asked for again.

import (
	"maps"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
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

// hintView is what client hints say of a page's window, in CSS px: its
// viewport, the device's pixels per px, and for an image how wide it's to
// be (0: not known).
type hintView struct{ w, h, scale, width, rtt, kbps float64 }

// pagePrefs are the hints a page at u that a response of head h made has:
// what its origin asked for, by now, passed on as its policy says.
func (hs *hintStore) pagePrefs(u *url.URL, h http.Header) *hintPrefs {
	p := &hintPrefs{hints: map[string]bool{}, allow: map[string][]string{}}
	if u == nil || !trustworthy(u) {
		return p
	}
	hs.mu.Lock()
	if of := hs.m[origin(u)]; of != nil {
		maps.Copy(p.hints, of.hints)
	}
	hs.mu.Unlock()
	maps.Copy(p.allow, parsePermissionsPolicy(h.Values("Permissions-Policy")))
	return p
}

// with is p with a <meta>'s hints and delegation.
func (p *hintPrefs) with(hints []string, allow map[string][]string) *hintPrefs {
	n := &hintPrefs{hints: map[string]bool{}, allow: map[string][]string{}}
	if p != nil {
		maps.Copy(n.hints, p.hints)
		maps.Copy(n.allow, p.allow)
	}
	for _, h := range hints {
		if _, ok := hintValue(h, nil); ok {
			n.hints[h] = true
		}
	}
	for k, v := range allow {
		n.allow[k] = append(slices.Clip(n.allow[k]), v...)
	}
	return n
}

func (hs *hintStore) get(origin string) *hintPrefs {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	return hs.m[origin]
}

// update sets what origin asks for: hints (an Accept-CH, nil to keep
// what it had), and its delegation.
func (hs *hintStore) update(origin string, hints []string, allow map[string][]string) {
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
	if hints != nil {
		p.hints = map[string]bool{}
	}
	for _, h := range hints {
		if _, ok := hintValue(h, nil); ok {
			p.hints[h] = true
		}
	}
	if allow != nil {
		p.allow = allow
	}
}

// hintTokens are the hint names a header's values list (Accept-CH,
// Critical-CH), lower-case.
func hintTokens(values []string) []string {
	out := []string{}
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
	out, _ := parsePolicyEnds(values, keep)
	return out
}

// parsePolicyEnds is parsePolicy, with the names of where each feature's
// violations are to be told (its report-to), if it says.
func parsePolicyEnds(values []string, keep func(string) bool) (out map[string][]string, ends map[string]string) {
	out, ends = map[string][]string{}, map[string]string{}
	for _, v := range values {
		for _, item := range splitOutside(v, ',') {
			k, list, ok := strings.Cut(strings.TrimSpace(item), "=")
			if !ok || !keep(k) {
				continue
			}
			parts := splitOutside(list, ';') // (what's after the list are parameters)
			list = strings.TrimSpace(parts[0])
			for _, p := range parts[1:] {
				if name, v, _ := strings.Cut(strings.TrimSpace(p), "="); name == "report-to" {
					ends[k] = strings.Trim(v, `"`)
				}
			}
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
	return out, ends
}

// delegated are the hints a delegate-ch's content names, lower-case: it
// asks for them as it passes them on.
func delegated(content string) []string {
	var out []string
	for _, part := range strings.Split(content, ";") {
		if f := strings.Fields(part); len(f) > 0 {
			out = append(out, strings.ToLower(f[0]))
		}
	}
	return out
}

// widthWanted says whether z's page asked how wide its images are to be.
func (z *Zero) widthWanted() bool {
	p := z.topEngine().pageHints.Load()
	return p != nil && (p.hints["sec-ch-width"] || p.hints["width"])
}

// noteWidth keeps how wide the image at u is to be, for the hint.
func (z *Zero) noteWidth(u string, w float64) {
	if w <= 0 {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.imageWidths == nil {
		z.imageWidths = map[string]float64{}
	}
	z.imageWidths[u] = w
}

func (z *Zero) imageWidth(u string) float64 {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.imageWidths[u]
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
	p := r.page // (what no page's engine asks for carries none)
	if r.Mode == "navigate" && r.Dest != "iframe" && len(r.Frames) == 0 || r.Mode == "" && r.Dest == "document" {
		if p = hs.get(top); r.boxed {
			p = nil
		}
	}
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
	case "sec-ch-device-memory", "device-memory":
		m := deviceMemory()
		return hintNumber(m), m > 0
	case "sec-ch-dpr", "dpr", "sec-ch-viewport-width", "viewport-width", "sec-ch-viewport-height", "sec-ch-width", "width":
		if r == nil {
			return "", true
		}
		v := r.view
		switch {
		case strings.HasSuffix(name, "dpr"):
			return hintNumber(v.scale), v.scale > 0
		case strings.HasSuffix(name, "viewport-width"):
			return hintNumber(math.Ceil(v.w)), v.w > 0
		case strings.HasSuffix(name, "viewport-height"):
			return hintNumber(math.Ceil(v.h)), v.h > 0
		}
		return hintNumber(math.Ceil(v.width * max(v.scale, 1))), v.width > 0
	case "rtt", "downlink", "ect":
		if r == nil {
			return "", true
		}
		rtt, down, kind := connection(r.view.rtt, r.view.kbps)
		switch name {
		case "rtt":
			return hintNumber(math.Round(rtt/50) * 50), true // (coarser than navigator.connection's)
		case "downlink":
			return hintNumber(down), true
		}
		return kind, true
	case "sec-ch-prefers-reduced-transparency":
		return "no-preference", true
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

func hintNumber(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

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
	hs.update(origin(u), hints, allow)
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
