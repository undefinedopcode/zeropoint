package web

// The headers a browser sends with each request, from what it's for:
// Accept by destination, Fetch Metadata (Sec-Fetch-*), the referrer
// under the default policy, Upgrade-Insecure-Requests on navigations,
// and the default User-Agent client hints. Servers (and their bot
// checks) expect a browser's requests to carry them, consistently.

import (
	"cmp"
	"net/http"
	"net/url"
	"runtime"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// acceptFor is a destination's Accept, naming only what the engine can
// show.
func acceptFor(dest string) string {
	switch dest {
	case "document", "iframe", "frame", "object", "embed":
		// (Chrome's, but for signed exchanges, which we don't read; an
		// APNG's first frame shows, as a PNG)
		return "text/html,application/xhtml+xml,application/xml;q=0.9,image/jxl,image/avif,image/webp,image/apng,*/*;q=0.8"
	case "image":
		return "image/jxl,image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8"
	case "style":
		return "text/css,*/*;q=0.1"
	}
	return "*/*"
}

// chPlatform is Sec-CH-UA-Platform's value for this system.
func chPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	}
	return "Linux"
}

func secCHUA() string { return formatBrands(uaBrands(false)) }

// browserHeaders fills in h what r's destination, mode and initiator
// say a browser sends, keeping what's set already (the first hop's, with
// no client hints but the default ones).
func browserHeaders(h http.Header, r *Request, acceptLang string) {
	newHeaderState(r, nil).first(h, acceptLang)
}

// headerState is a request's headers through its redirects, as the
// Fetch standard sets them at each hop: the referrer (by the policy in
// force, which a redirect may change), Origin (null once a redirect
// has gone through another origin), Fetch Metadata (Sec-Fetch-Site the
// least related of the hops') and client hints, for each hop's URL.
type headerState struct {
	r       *Request
	from    *url.URL // the page that asked (Initiator, else Referrer)
	policy  string   // the referrer policy
	method  string
	site    string // Sec-Fetch-Site so far
	prev    *url.URL
	tainted bool
	cors    bool                         // its caller gave it an Origin (a CORS request's)
	hints   func(u *url.URL) http.Header // the client hints a hop asked for (nil: none)
	hinted  map[string]bool              // those the last hop was sent with
}

func newHeaderState(r *Request, hints func(*url.URL) http.Header) *headerState {
	from := r.Initiator
	if from == nil {
		from = r.Referrer
	}
	m := r.Method
	if m == "" {
		m = http.MethodGet
	}
	s := &headerState{r: r, from: from, policy: r.ReferrerPolicy, method: m, prev: r.URL, hints: hints, tainted: r.opaque}
	if c := r.chain; c != nil && c.prev != nil {
		// (a redirect's hop, the chain's next: as redirect has it)
		s.site, s.tainted = c.site, c.tainted
		if c.policy != "" {
			s.policy = c.policy
		}
		if !sameOrigin(c.prev, r.URL) && (s.from == nil || !sameOrigin(s.from, c.prev)) {
			s.tainted = true
		}
	}
	return s
}

// redirectChain is a headerState's, kept between the hops of a chain of
// redirects followed one at a time.
type redirectChain struct {
	prev    *url.URL
	policy  string
	site    string
	tainted bool
}

// save keeps s's state in its request's chain, if it has one.
func (s *headerState) save() {
	if c := s.r.chain; c != nil {
		c.prev, c.policy, c.site, c.tainted = s.prev, s.policy, s.site, s.tainted
	}
}

// step notes a hop to r.URL that no headerState saw (a service worker
// answered it).
func (c *redirectChain) step(r *Request) {
	from := r.Initiator
	if from == nil {
		from = r.Referrer
	}
	u := r.URL
	if c.prev != nil && !sameOrigin(c.prev, u) && (from == nil || !sameOrigin(from, c.prev)) {
		c.tainted = true
	}
	if trustworthy(u) {
		if site := fetchSite(from, u); c.site == "" || rank(site) > rank(c.site) {
			c.site = site
		}
	}
	c.prev = u
}

// follows notes that a redirect (resp) is to be followed, by its
// Referrer-Policy.
func (c *redirectChain) follows(resp *Response) {
	if c == nil || resp == nil {
		return
	}
	if p := parseReferrerPolicy(resp.Header.Values("Referrer-Policy")); p != "" {
		c.policy = p
	}
}

func (s *headerState) mode() string {
	if s.r.Mode != "" {
		return s.r.Mode
	}
	switch s.dest() {
	case "document", "iframe", "frame", "object", "embed":
		return "navigate"
	}
	return "no-cors"
}

func (s *headerState) dest() string {
	if s.r.Dest == "" {
		return "empty"
	}
	return s.r.Dest
}

// first sets the first hop's headers.
func (s *headerState) first(h http.Header, acceptLang string) {
	set := func(k, v string) {
		if h.Get(k) == "" {
			h.Set(k, v)
		}
	}
	s.cors = h.Get("Origin") != ""
	switch {
	case s.r.saves(): // (a link's download: none, as Chrome's)
	case s.r.by == "link" && h.Get("Sec-Purpose") == "prefetch":
		set("Accept", acceptFor("document")) // (it's likely the next page)
	default:
		set("Accept", acceptFor(s.dest()))
	}
	set("Accept-Language", acceptLang)
	if h["Range"] != nil || s.dest() == "audio" || s.dest() == "video" {
		h.Set("Accept-Encoding", "identity") // (a range of the bytes themselves, as Chrome asks)
	} else {
		h.Set("Accept-Encoding", "gzip, deflate, br, zstd")
	}
	if s.mode() == "navigate" {
		set("Upgrade-Insecure-Requests", "1")
	}
	s.hop(h, s.r.URL)
}

// redirect sets the headers of the hop to req.URL (a redirect's): Go's
// client has copied the first hop's (and put in a Referer of its own).
func (s *headerState) redirect(req *http.Request, via []*http.Request) {
	if resp := req.Response; resp != nil {
		sameBody(req, resp, via)
		if p := parseReferrerPolicy(resp.Header.Values("Referrer-Policy")); p != "" {
			s.policy = p
		}
	}
	u := req.URL
	if !sameOrigin(s.prev, u) && (s.from == nil || !sameOrigin(s.from, s.prev)) {
		s.tainted = true
	}
	s.prev = u
	if req.Method != s.method && (req.Method == http.MethodGet || req.Method == http.MethodHead) {
		// a POST gone on as a GET (303): its body's headers go with it
		for _, k := range []string{"Content-Type", "Content-Encoding", "Content-Language", "Content-Location"} {
			req.Header.Del(k)
		}
	}
	s.method = req.Method
	s.hop(req.Header, u)
}

// sameBody undoes what Go's client does to a redirected request that
// browsers don't: only a POST becomes a GET at a 301 or a 302 (a PUT stays
// one, with its body), and what stays the same keeps its Content-* headers.
func sameBody(req *http.Request, resp *http.Response, via []*http.Request) {
	prev, first := via[len(via)-1], via[0]
	m := prev.Method
	switch c := resp.StatusCode; {
	case (c == 301 || c == 302) && m == http.MethodPost, c == 303 && m != http.MethodGet && m != http.MethodHead:
		m = http.MethodGet
	}
	if m == http.MethodGet && prev.Method != m {
		return
	}
	req.Method = m
	for _, k := range []string{"Content-Type", "Content-Encoding", "Content-Language", "Content-Location"} {
		if vs := prev.Header[k]; vs != nil && req.Header[k] == nil {
			req.Header[k] = vs
		}
	}
	if req.Body == nil && m == first.Method && m != http.MethodGet && m != http.MethodHead && first.GetBody != nil {
		if b, err := first.GetBody(); err == nil {
			req.Body, req.GetBody, req.ContentLength = b, first.GetBody, first.ContentLength
		}
	}
}

// hop sets the headers that hang on the hop's URL u.
func (s *headerState) hop(h http.Header, u *url.URL) {
	if h.Del("Priority"); u.Scheme == "https" && !s.r.Upgrade {
		if p := s.r.priorityHeader(); p != "" {
			h.Set("Priority", p)
		}
	}
	h.Del("Referer")
	if ref := referrerFor(cmp.Or(s.r.refer, s.r.Referrer), u, s.policy); ref != "" && !s.r.unreferred {
		h.Set("Referer", ref)
	}
	s.setOrigin(h, u)
	for k := range h {
		if strings.HasPrefix(k, "Sec-Fetch-") || strings.HasPrefix(k, "Sec-Ch-") && (s.hinted != nil || !trustworthy(u)) || s.hinted[k] {
			delete(h, k) // (a service worker's own, of the page's request, stay)
		}
	}
	s.hinted = map[string]bool{}
	// Fetch Metadata and client hints go to secure origins only.
	if !trustworthy(u) {
		return
	}
	site := fetchSite(s.from, u)
	if s.r.opaque {
		site = "cross-site"
	}
	if s.site == "" || rank(site) > rank(s.site) {
		s.site = site
	}
	h.Set("Sec-Fetch-Site", s.site)
	h.Set("Sec-Fetch-Mode", s.mode())
	h.Set("Sec-Fetch-Dest", s.dest())
	if s.mode() == "navigate" && s.r.User {
		h.Set("Sec-Fetch-User", "?1")
	}
	if s.embedded(u) {
		h.Set("Sec-Fetch-Storage-Access", "active")
	}
	if s.r.bare {
		return
	}
	h.Set("Sec-CH-UA", secCHUA())
	h.Set("Sec-CH-UA-Mobile", "?0")
	h.Set("Sec-CH-UA-Platform", `"`+chPlatform()+`"`)
	if s.hints != nil {
		for k, v := range s.hints(u) {
			h[k] = v
			s.hinted[k] = true
		}
	}
	if CurrentIdentity().NoClientHints {
		dropUAHints(h)
	}
}

// embedded says whether a hop to u goes with cookies from under a page of
// another site: Sec-Fetch-Storage-Access then says it has them, as the
// jar lets it (cookieContext: third parties' aren't held back).
func (s *headerState) embedded(u *url.URL) bool {
	m := s.mode()
	if s.r.creds != "include" && (s.r.creds != "" || s.r.Anonymous || m != "no-cors" && m != "navigate") {
		return false
	}
	frames := s.r.Frames
	if len(frames) == 0 {
		if m == "navigate" || s.from == nil {
			return false // (the top level's)
		}
		frames = []*url.URL{s.from}
	}
	top, cross := chainSites(frames)
	return top != "" && (cross || cookieSite(u) != top)
}

// saves says whether r is a download link's: a navigation that shows
// nothing.
func (r *Request) saves() bool { return r.Mode == "navigate" && r.Dest == "" }

// forPage says whether r is for a page the person goes to, or a file
// they save.
func (r *Request) forPage() bool { return r.Dest == "document" || r.saves() }

// says says whether r, by CORS, names its page (Origin) to the page's own
// origin too: what elements with crossorigin, modules and fonts ask for
// does; a script's fetch() and media don't.
func (r *Request) says() bool {
	switch {
	case r.Mode != "cors":
		return false
	case r.by == "link":
		return true // (a preload)
	}
	switch r.Dest {
	case "script", "style", "image", "font", "track", "json", "text", "worker", "sharedworker", "audioworklet":
		return true
	}
	return false
}

// rank orders Sec-Fetch-Site's values, nearest first.
func rank(site string) int {
	switch site {
	case "same-origin":
		return 1
	case "same-site":
		return 2
	case "cross-site":
		return 3
	}
	return 0 // none
}

// setOrigin sets (or takes away) a hop's Origin: a CORS or WebSocket
// request's (its caller sets it), and every request's but a GET's or a
// HEAD's, as the referrer policy lets it be told; "null" once tainted.
func (s *headerState) setOrigin(h http.Header, u *url.URL) {
	cors := s.cors || s.r.says() || s.mode() == "websocket"
	if !cors && (s.method == http.MethodGet || s.method == http.MethodHead) {
		h.Del("Origin")
		return
	}
	if s.from == nil {
		return // the user's own (no page's)
	}
	o := origin(s.from)
	switch {
	case s.tainted:
		o = "null"
	case cors:
	case s.policy == "no-referrer":
		o = "null"
	case s.policy == "same-origin" && !sameOrigin(s.from, u):
		o = "null"
	case (s.policy == "" || s.policy == "no-referrer-when-downgrade" || s.policy == "strict-origin" ||
		s.policy == "strict-origin-when-cross-origin") && s.from.Scheme == "https" && !trustworthy(u):
		o = "null"
	}
	h.Set("Origin", o)
}

// trustworthy is a potentially trustworthy URL: https, or the local host.
func trustworthy(u *url.URL) bool {
	if u.Scheme == "https" || u.Scheme == "wss" {
		return true
	}
	h := u.Hostname()
	return u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost"))
}

// fetchSite is Sec-Fetch-Site: how the page asking relates to where it
// asks, or "none" when no page did.
func fetchSite(from, to *url.URL) string {
	if from == nil || from.Scheme == "about" {
		return "none"
	}
	if sameOrigin(from, to) {
		return "same-origin"
	}
	if from.Scheme == "blob" { // (its page's)
		if in, err := url.Parse(from.Opaque); err == nil && in.Host != "" {
			from = in
		}
	}
	if from.Scheme == to.Scheme && siteOf(from.Hostname()) == siteOf(to.Hostname()) {
		return "same-site"
	}
	return "cross-site"
}

func sameOrigin(a, b *url.URL) bool {
	if a.Scheme == "blob" || b.Scheme == "blob" { // (its page's)
		o := origin(a)
		return o != "null" && o == origin(b)
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && portOf(a) == portOf(b)
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch u.Scheme {
	case "https", "wss":
		return "443"
	case "http", "ws":
		return "80"
	}
	return ""
}

// siteOf is a host's registrable domain (eTLD+1), or the host.
func siteOf(host string) string {
	host = strings.ToLower(host)
	if s, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return s
	}
	return host
}

// referrerPolicies are the referrer policies there are.
var referrerPolicies = map[string]bool{"no-referrer": true, "no-referrer-when-downgrade": true, "same-origin": true,
	"origin": true, "strict-origin": true, "origin-when-cross-origin": true, "strict-origin-when-cross-origin": true,
	"unsafe-url": true}

// parseReferrerPolicy is the policy a Referrer-Policy header (its
// values) or a meta's content says: the last it knows, or "".
func parseReferrerPolicy(values []string) string {
	p := ""
	for _, v := range values {
		for _, t := range strings.Split(v, ",") {
			if t = strings.ToLower(strings.TrimSpace(t)); referrerPolicies[t] {
				p = t
			}
		}
	}
	return p
}

// referrerFor is the Referer header for a request from page from to to
// under policy ("": the default, strict-origin-when-cross-origin), as
// the Referrer Policy spec has it: the whole address (without its
// fragment or credentials; its origin alone if that's past 4096 bytes),
// its origin, or nothing.
func referrerFor(from, to *url.URL, policy string) string {
	if from == nil || (from.Scheme != "http" && from.Scheme != "https") {
		return ""
	}
	c := *from
	c.Fragment, c.RawFragment, c.User = "", "", nil
	full, orig := c.String(), from.Scheme+"://"+from.Host+"/"
	if len(full) > 4096 {
		full = orig
	}
	downgrade := from.Scheme == "https" && to.Scheme != "https" && to.Scheme != "wss" // (the local host's no exception)
	same := sameOrigin(from, to)
	switch policy {
	case "no-referrer":
		return ""
	case "unsafe-url":
		return full
	case "origin":
		return orig
	case "strict-origin":
		if downgrade {
			return ""
		}
		return orig
	case "same-origin":
		if same {
			return full
		}
		return ""
	case "origin-when-cross-origin":
		if same {
			return full
		}
		return orig
	case "no-referrer-when-downgrade":
		if downgrade {
			return ""
		}
		return full
	}
	switch {
	case same:
		return full
	case downgrade:
		return ""
	}
	return orig
}
