package web

// Where a request or a script stands, for its cookies (RFC 6265bis's
// "same-site" and "site for cookies"; CHIPS's partition key), and the
// rules for setting them that hang on it: SameSite, the __Host- and
// __Secure- prefixes, and cookies that mustn't be overwritten.

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// cookieContext is where a request (one hop of it) or a script is, for
// its cookies.
type cookieContext struct {
	// sameSite: of the same site as its top-level page, every frame
	// between, and (a navigation) whoever started it, all the way. Only
	// then do Strict and Lax cookies go (and Lax ones may be set).
	sameSite bool
	// topNav: a top-level navigation, which takes Lax cookies across
	// sites by a safe method (GET), and may set them.
	topNav bool
	safe   bool // its method is safe (GET, HEAD...)
	script bool // document.cookie: no HttpOnly cookies
	// partition is the partitioned cookies it sees: its top-level site,
	// and " cross" under a frame of another site.
	partition string
}

// laxPOSTWindow is how long after it's made a cookie that gave no
// SameSite goes with a top-level POST from another site (Chrome's
// "Lax-allowing-unsafe", which sign-ins that POST back rely on).
const laxPOSTWindow = 2 * time.Minute

// allows says c goes with a request in cx (or is in document.cookie).
func (cx cookieContext) allows(c *jarCookie, now time.Time) bool {
	if c.Partition != "" && c.Partition != cx.partition {
		return false
	}
	if cx.sameSite {
		return true
	}
	switch c.SameSite {
	case "", "none":
		return true
	case "strict":
		return false
	case "default":
		return cx.topNav && (cx.safe || now.Sub(c.Created) < laxPOSTWindow)
	}
	return cx.topNav && cx.safe // lax
}

// topContext is a top-level page's own: same-site, and its site's
// partition.
func topContext(u *url.URL) cookieContext {
	return cookieContext{sameSite: true, topNav: true, safe: true, partition: cookieSite(u)}
}

// documentContext is document.cookie's for a page at u in frames of
// ancestors (nearest first).
func documentContext(u *url.URL, ancestors []*url.URL) cookieContext {
	top, cross := chainSites(append([]*url.URL{u}, ancestors...))
	if top == "" {
		top = cookieSite(u)
	}
	return cookieContext{sameSite: !cross, script: true, partition: partitionKey(top, cross)}
}

func partitionKey(top string, cross bool) string {
	if cross {
		return top + " cross"
	}
	return top
}

// cookieSite is u's site, schemeful (as browsers compare them now):
// its scheme and registrable domain (eTLD+1), or its host where it has
// none (an IP address, localhost). "" for a URL whose origin is another
// document's (about:, a blob: of no origin) or opaque.
func cookieSite(u *url.URL) string {
	if u == nil {
		return ""
	}
	if u.Scheme == "blob" {
		if inner, err := url.Parse(u.Opaque); err == nil && u.Opaque != "" {
			return cookieSite(inner)
		}
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ws" && u.Scheme != "wss" {
		return ""
	}
	scheme := u.Scheme
	switch scheme { // a WebSocket's is its page's kind
	case "ws":
		scheme = "http"
	case "wss":
		scheme = "https"
	}
	h := canonicalHost(u.Host)
	if net.ParseIP(h) == nil {
		if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
			h = d
		}
	}
	return scheme + "://" + h
}

// chainSites is the top-level site of a chain of pages (nearest first,
// the top level last), and whether any is of another site than it.
// Pages of no site of their own (about:blank) are their parents'.
func chainSites(chain []*url.URL) (top string, cross bool) {
	var sites []string
	for _, u := range chain {
		if s := cookieSite(u); s != "" {
			sites = append(sites, s)
		}
	}
	if len(sites) == 0 {
		return "", false
	}
	top = sites[len(sites)-1]
	for _, s := range sites {
		cross = cross || s != top
	}
	return top, cross
}

// requestTop is the top-level site a request is for, and whether it's
// from (or, a frame's navigation, for) a frame of another site than
// that: its partition, for the HTTP cache as for cookies.
func requestTop(r *Request) (top string, cross bool) {
	s := cookieSite(r.URL)
	nav := r.Mode == "navigate" || r.Mode == "" && (r.Dest == "document" || r.Dest == "iframe")
	frames := r.Frames
	if len(frames) == 0 {
		if nav {
			return s, false
		}
		page := r.Initiator
		if page == nil {
			page = r.Referrer
		}
		frames = []*url.URL{page}
	}
	top, cross = chainSites(frames)
	if top == "" {
		return s, false
	}
	return top, cross || nav && s != top
}

// cacheKey is r's key in the HTTP cache: its URL, kept apart for each
// top-level site (and a frame of another site under it), as browsers
// keep theirs, so that one site can't tell from what's quick to load
// which others were visited.
func cacheKey(r *Request) string {
	top, cross := requestTop(r)
	k := partitionKey(top, cross) + " "
	if r.Anonymous { // (what's sent without cookies may differ)
		k += "anonymous "
	}
	u := *r.URL
	u.Fragment, u.RawFragment = "", ""
	return k + u.String()
}

// requestJar is the jar as a request sees it, hop by hop through its
// redirects (cookieTransport sends by it).
type requestJar struct {
	j *CookieJar
	// frames: for a page's request, that page and the frames it's in
	// (nearest first); for a frame's navigation, the pages the frame's
	// in; none for a top-level navigation.
	frames    []*url.URL
	nav       bool
	initiator string // a navigation's starter's site; "" for the user

	mu      sync.Mutex
	method  string
	crossed bool // a hop so far was of another site
}

// requestCookies is the jar for r, sent by method.
func (j *CookieJar) requestCookies(r *Request, method string) *requestJar {
	rj := &requestJar{j: j, frames: r.Frames, method: method,
		nav: r.Mode == "navigate" || r.Mode == "" && (r.Dest == "document" || r.Dest == "iframe")}
	page := r.Initiator
	if page == nil {
		page = r.Referrer
	}
	if rj.nav {
		rj.initiator = cookieSite(page)
	} else if len(rj.frames) == 0 && page != nil {
		rj.frames = []*url.URL{page}
	}
	return rj
}

// redirected notes the next hop's request (its method may have changed:
// a POST answered 303 goes on as a GET).
func (rj *requestJar) redirected(req *http.Request) {
	rj.mu.Lock()
	rj.method = req.Method
	rj.mu.Unlock()
}

// context is where the hop to u stands. Once a hop has gone to another
// site, those after it are cross-site too.
func (rj *requestJar) context(u *url.URL) cookieContext {
	rj.mu.Lock()
	defer rj.mu.Unlock()
	s := cookieSite(u)
	cx := cookieContext{safe: safeMethod(rj.method)}
	if rj.nav && len(rj.frames) == 0 {
		if rj.initiator != "" && s != rj.initiator {
			rj.crossed = true
		}
		cx.topNav, cx.sameSite, cx.partition = true, !rj.crossed, s
		return cx
	}
	top, cross := chainSites(rj.frames)
	if top == "" {
		top = s // nothing known of where it's from: as the top level's own
	}
	if s != top {
		rj.crossed = true
	}
	cx.sameSite = !cross && !rj.crossed
	// a frame's document is in its own frame: of another site, it's under one
	cx.partition = partitionKey(top, cross || rj.nav && s != top)
	return cx
}

func safeMethod(m string) bool {
	switch m {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}

// sameSiteOf is the jar's word for a cookie's SameSite.
func sameSiteOf(m http.SameSite) string {
	switch m {
	case http.SameSiteStrictMode:
		return "strict"
	case http.SameSiteLaxMode:
		return "lax"
	case http.SameSiteNoneMode:
		return "none"
	}
	return "default"
}

// prefixOK says c keeps its name's prefix's promise (any case):
// __Secure- ones are Secure; __Host- ones are Secure, host-only (they
// gave no Domain) and for the whole site (Path=/); __Http- and
// __Host-Http- ones are HttpOnly besides.
func prefixOK(c *jarCookie, domainAttr string) bool {
	n := strings.ToLower(c.Name)
	switch {
	case strings.HasPrefix(n, "__http-"):
		return c.Secure && c.HTTPOnly
	case strings.HasPrefix(n, "__host-http-"):
		return c.Secure && c.HTTPOnly && domainAttr == "" && c.Path == "/"
	case strings.HasPrefix(n, "__secure-"):
		return c.Secure
	case strings.HasPrefix(n, "__host-"):
		return c.Secure && domainAttr == "" && c.Path == "/"
	}
	return true
}

// shadows says c mustn't be set over a cookie the jar has of the same
// name whose domain is c's or covers it or is covered by it, and whose
// path c's is within: a Secure one, from a page that isn't (6265bis's
// "leave secure cookies alone"), or an HttpOnly one, from a script. The
// jar's lock is held.
func (j *CookieJar) shadows(c *jarCookie, secure, script bool) bool {
	for _, o := range j.cookies {
		if o.Name != c.Name || !(o.Secure && !secure || o.HTTPOnly && script) {
			continue
		}
		if (domainMatch(c.Domain, o.Domain) || domainMatch(o.Domain, c.Domain)) && pathMatch(c.Path, o.Path) {
			return true
		}
	}
	return false
}
