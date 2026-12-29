package web

// Rules of the Fetch standard both engines' requests follow.

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// badPorts are the ports the Fetch standard blocks (port blocking): the
// well-known ports of protocols a request could be made to speak to.
var badPorts = map[int]bool{}

func init() {
	for _, p := range []int{0, 1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95,
		101, 102, 103, 104, 109, 110, 111, 113, 115, 117, 119, 123, 135, 137, 139, 143, 161, 179, 389, 427, 465,
		512, 513, 514, 515, 526, 530, 531, 532, 540, 548, 554, 556, 563, 587, 601, 636, 989, 990, 993, 995,
		1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679,
		6697, 10080} {
		badPorts[p] = true
	}
}

// badPort says u is an HTTP(S) URL to a blocked port.
func badPort(u *url.URL) bool {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	ps := u.Port()
	if ps == "" {
		return false
	}
	p, err := strconv.Atoi(ps)
	return err == nil && badPorts[p]
}

// simpleHeader says a request header is CORS-safelisted: it needs no
// preflight.
func simpleHeader(k, v string) bool {
	if len(v) > 128 {
		return false
	}
	unsafe := func(v string) bool {
		for i := 0; i < len(v); i++ {
			c := v[i]
			if c < 0x20 && c != '\t' || c == 0x7f || strings.IndexByte(`"():<>?@[\]{}`, c) >= 0 {
				return true
			}
		}
		return false
	}
	switch strings.ToLower(k) {
	case "accept":
		return !unsafe(v)
	case "accept-language", "content-language":
		for i := 0; i < len(v); i++ {
			c := v[i]
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || strings.IndexByte(" *,-.;=", c) >= 0) {
				return false
			}
		}
		return true
	case "save-data": // (client hints)
		return v == "on"
	case "device-memory", "dpr", "width", "viewport-width", "rtt", "downlink":
		n, err := strconv.ParseFloat(v, 64)
		return err == nil && n >= 0
	case "ect":
		return v == "slow-2g" || v == "2g" || v == "3g" || v == "4g"
	case "range":
		from, to, ok := strings.Cut(strings.TrimPrefix(v, "bytes="), "-")
		a, err := strconv.ParseUint(from, 10, 63)
		b, err2 := strconv.ParseUint(to, 10, 63)
		return ok && strings.HasPrefix(v, "bytes=") && err == nil && (to == "" || err2 == nil && a <= b)
	case "content-type":
		if unsafe(v) {
			return false
		}
		m, ok := parseMIMEType(v)
		if !ok {
			return false
		}
		mt := m.typ + "/" + m.sub
		return mt == "application/x-www-form-urlencoded" || mt == "multipart/form-data" || mt == "text/plain"
	}
	return false
}

// forbiddenHeader is a header scripts may not set (the prelude drops
// them first; this is so for whatever comes past it).
func forbiddenHeader(k string) bool {
	k = strings.ToLower(k)
	switch k {
	case "accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method",
		"connection", "content-length", "cookie", "cookie2", "date", "dnt", "expect", "host", "keep-alive",
		"origin", "referer", "set-cookie", "te", "trailer", "transfer-encoding", "upgrade", "via", "user-agent":
		return true
	}
	return strings.HasPrefix(k, "proxy-") || strings.HasPrefix(k, "sec-")
}

// corsOK says a response lets the page's origin read it (no credentials).
func corsOK(h http.Header, from string) bool { return corsAllowed(h, from, false) }

// corsAllowed is the CORS check: the response allows from, and with
// credentials, allows them (and names the origin, not "*").
func corsAllowed(h http.Header, from string, creds bool) bool {
	vs := h.Values("Access-Control-Allow-Origin")
	if len(vs) != 1 {
		return false
	}
	a := vs[0]
	if a == "*" && !creds {
		return true
	}
	if a != from {
		return false
	}
	return !creds || h.Get("Access-Control-Allow-Credentials") == "true"
}

// preflightNames are a request's headers a preflight asks about: the
// ones not safelisted, lowercased and sorted. Each value is safelisted
// on its own, and when the safelisted ones come to more than 1024 bytes
// all told, they're asked about as well.
func preflightNames(h http.Header) []string {
	var names, safe []string
	size := 0
	for k, vs := range h {
		lk := strings.ToLower(k)
		if lk == "origin" {
			continue
		}
		ok := true
		for _, v := range vs {
			if simpleHeader(k, v) {
				size += len(v)
			} else {
				ok = false
			}
		}
		if ok {
			safe = append(safe, lk)
		} else {
			names = append(names, lk)
		}
	}
	if size > 1024 {
		names = append(names, safe...)
	}
	sort.Strings(names)
	return names
}

func preflightHeaders(method string, h http.Header, page string) http.Header {
	ph := http.Header{"Origin": {page}, "Access-Control-Request-Method": {method}, "Accept": {"*/*"}}
	if names := preflightNames(h); len(names) > 0 {
		ph.Set("Access-Control-Request-Headers", strings.Join(names, ","))
	}
	return ph
}

// preflightOK is the CORS-preflight check of its response: an ok status,
// the CORS check, and the method and headers allowed.
func preflightOK(status int, rh http.Header, method string, h http.Header, page string, creds bool) bool {
	if status < 200 || status >= 300 || !corsAllowed(rh, page, creds) {
		return false
	}
	list := func(k string) ([]string, bool) {
		var out []string
		for _, v := range rh.Values(k) {
			for _, x := range strings.Split(v, ",") {
				x = strings.Trim(x, " \t")
				if x == "" {
					continue
				}
				if !httpToken(x) {
					return nil, false // (not a list of tokens: the preflight fails)
				}
				out = append(out, x)
			}
		}
		return out, true
	}
	ms, ok1 := list("Access-Control-Allow-Methods")
	hs, ok2 := list("Access-Control-Allow-Headers")
	if !ok1 || !ok2 {
		return false
	}
	has := func(l []string, s string, fold bool) bool {
		for _, x := range l {
			if x == s || fold && strings.EqualFold(x, s) {
				return true
			}
		}
		return false
	}
	switch {
	case method == http.MethodGet || method == http.MethodHead || method == http.MethodPost:
	case has(ms, method, false):
	case !creds && has(ms, "*", false):
	default:
		return false
	}
	for _, n := range preflightNames(h) {
		if has(hs, n, true) {
			continue
		}
		if !creds && n != "authorization" && has(hs, "*", false) {
			continue
		}
		return false
	}
	return true
}
