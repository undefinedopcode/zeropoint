package web

// A service worker's static routes (InstallEvent.addRoutes): rules,
// kept with its version, each a condition on a request and where its
// answer's to come from (the network, a cache, the fetch event, or the
// network and the fetch event raced), followed before any fetch event's
// fired. zscript_sw.js checks them and hands over each URL pattern as
// its parts' regular expressions (URLPattern's own, which are RE2's too
// once a pattern has no regular expression groups of its own, as a
// route's mayn't).

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type swRoute struct {
	Condition swRouteCond `json:"condition"`
	Source    string      `json:"source"`
	CacheName *string     `json:"cacheName"`
}

type swRouteCond struct {
	URLPattern  map[string]swPatternPart `json:"urlPattern"`
	Method      string                   `json:"requestMethod"`
	Mode        string                   `json:"requestMode"`
	Destination *string                  `json:"requestDestination"`
	Running     string                   `json:"runningStatus"`
	Or          []swRouteCond            `json:"or"`
	Not         *swRouteCond             `json:"not"`

	parts map[string]*regexp.Regexp
}

type swPatternPart struct {
	Source     string `json:"source"`
	IgnoreCase bool   `json:"ignoreCase"`
}

// compile makes c's patterns' regular expressions (and its or's and
// not's).
func (c *swRouteCond) compile() error {
	if c.URLPattern != nil {
		c.parts = map[string]*regexp.Regexp{}
		for k, p := range c.URLPattern {
			src := p.Source
			if p.IgnoreCase {
				src = "(?i)" + src
			}
			rx, err := regexp.Compile(src)
			if err != nil {
				return err
			}
			c.parts[k] = rx
		}
	}
	for i := range c.Or {
		if err := c.Or[i].compile(); err != nil {
			return err
		}
	}
	if c.Not != nil {
		return c.Not.compile()
	}
	return nil
}

// swRouteReq is what a route's condition looks at.
type swRouteReq struct {
	u                  *url.URL
	method, mode, dest string
	running            bool
}

func (c *swRouteCond) matches(q *swRouteReq) bool {
	if c.Or != nil {
		for i := range c.Or {
			if c.Or[i].matches(q) {
				return true
			}
		}
		return false
	}
	if c.Not != nil {
		return !c.Not.matches(q)
	}
	if c.parts != nil {
		for k, v := range patternParts(q.u) {
			if rx := c.parts[k]; rx != nil && !rx.MatchString(v) {
				return false
			}
		}
	}
	if c.Method != "" && c.Method != q.method {
		return false
	}
	if c.Mode != "" && c.Mode != q.mode {
		return false
	}
	if c.Destination != nil && *c.Destination != q.dest {
		return false
	}
	if c.Running != "" && (c.Running == "running") != q.running {
		return false
	}
	return true
}

// patternParts is u's parts as URLPattern matches them (a URL's getters',
// without their ":", "?" and "#").
func patternParts(u *url.URL) map[string]string {
	h := u.Hostname()
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	port := u.Port()
	if d, ok := map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}[u.Scheme]; ok && port == d {
		port = ""
	}
	user, pass := "", ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	path := u.EscapedPath()
	if u.Opaque != "" {
		path = u.Opaque
	}
	return map[string]string{"protocol": u.Scheme, "username": user, "password": pass, "hostname": strings.ToLower(h),
		"port": port, "pathname": path, "search": u.RawQuery, "hash": u.EscapedFragment()}
}

// addRoutes keeps routes (JSON, as zscript_sw.js made them) with v, which
// must be installing.
func (v *swVersion) addRoutes(arg []byte) *swErr {
	var a struct {
		Routes []swRoute `json:"routes"`
	}
	if err := json.Unmarshal(arg, &a); err != nil {
		return swError("TypeError", err.Error())
	}
	for i := range a.Routes {
		if err := a.Routes[i].Condition.compile(); err != nil {
			return swError("TypeError", "Failed to execute 'addRoutes' on 'InstallEvent': "+err.Error())
		}
	}
	swState.Lock()
	defer swState.Unlock()
	for _, rt := range a.Routes {
		if !v.fetches && (rt.Source == "fetch-event" || rt.Source == "race-network-and-fetch-handler") {
			return swError("TypeError", "Failed to execute 'addRoutes' on 'InstallEvent': A '"+rt.Source+"' source needs a fetch event handler.")
		}
	}
	if v.state != "installing" {
		return swError("InvalidStateError", "Failed to execute 'addRoutes' on 'InstallEvent': The event is not active.")
	}
	v.routes = append(v.routes, a.Routes...)
	return nil
}

// route is the route v's rules give a request (m, of q), if one does.
func (v *swVersion) route(q *Request, m *swRequestMeta) *swRoute {
	swState.Lock()
	routes := v.routes
	running := v.run != nil && !v.run.isGone()
	swState.Unlock()
	if len(routes) == 0 {
		return nil
	}
	rq := &swRouteReq{u: q.URL, method: m.Method, mode: m.Mode, dest: m.Destination, running: running}
	for i := range routes {
		if routes[i].Condition.matches(rq) {
			return &routes[i]
		}
	}
	return nil
}

// fromCache is a route's cache source: the first response a cache of
// key's (the one named, or any) has for m.
func fromCache(key string, name *string, m *swRequestMeta) *Response {
	cacheState.Lock()
	defer cacheState.Unlock()
	st := cacheState.stores[key]
	if st == nil {
		return nil
	}
	names := st.names
	if name != nil {
		names = []string{*name}
	}
	for _, n := range names {
		c := st.caches[n]
		if c == nil {
			continue
		}
		for _, en := range c.entries {
			if en.matches(m, cacheQuery{}) {
				return en.response(m)
			}
		}
	}
	return nil
}

// response is a cached response as a fetch's.
func (en *cacheItem) response(m *swRequestMeta) *Response {
	if en.hidden != nil {
		if r, err := en.hidden.response(); err == nil {
			return r
		}
	}
	rm := en.resp
	u, _ := url.Parse(m.URL)
	if rm.URL != "" {
		if x, err := url.Parse(rm.URL); err == nil {
			u = x
		}
	}
	st := rm.Status
	if st == 0 && rm.Type != "opaque" {
		st = 200
	}
	resp := &Response{URL: u, Status: st, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(en.body)), swType: rm.Type}
	for _, h := range rm.Headers {
		resp.Header.Add(h[0], h[1])
	}
	resp.ContentType, resp.Charset = mediaType(resp.Header.Get("Content-Type"))
	return resp
}

// raceRoute is the race-network-and-fetch-handler source: the network's
// answer and the fetch event's, whichever comes first (the other's, if
// that one failed).
func raceRoute(q *Request, body []byte, fetch func(*Request) (*Response, error), event func() (*Response, bool, error)) (*Response, bool, error) {
	type res struct {
		resp *Response
		ok   bool
		err  error
		net  bool
	}
	ch := make(chan res, 2)
	go func() {
		nq := *q
		nq.NoSW = true
		if body != nil {
			nq.Body = bytes.NewReader(body)
		}
		r, err := fetch(&nq)
		// (one that isn't ok waits for the fetch event's)
		ch <- res{resp: r, ok: err == nil && r.Status >= 200 && r.Status < 300, err: err, net: true}
	}()
	go func() {
		r, ok, err := event()
		ch <- res{resp: r, ok: ok && err == nil, err: err}
	}()
	var first res
	for i := 0; i < 2; i++ {
		x := <-ch
		if x.ok {
			if i == 0 {
				go func() {
					// (the loser's answer, thrown away)
					if y := <-ch; y.resp != nil {
						y.resp.Body.Close()
					}
				}()
			}
			return x.resp, true, nil
		}
		if i == 0 || x.net && x.resp != nil {
			if first.resp != nil {
				first.resp.Body.Close()
			}
			first = x
		}
	}
	// (neither ok: the network's, if it answered at all)
	if first.net && first.resp != nil {
		return first.resp, true, nil
	}
	if first.err != nil {
		return nil, true, first.err
	}
	return nil, false, nil
}
