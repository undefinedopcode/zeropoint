package web

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

// Signing in to a site by HTTP itself (RFC 7235: a 401 answer's
// WWW-Authenticate), as routers and servers at home have it: Basic (RFC
// 7617) and Digest (RFC 7616). NetFetcher.Login asks the person, and
// what they give is kept (Logins) for as long as the app runs.

// LoginAsk is a site asking for a name and password.
type LoginAsk struct {
	URL   *url.URL // what's asked for
	Realm string   // what the site calls what they're for, if it does
	// Plain says anyone on the way could read the password: it's sent as
	// it is, over a connection that isn't encrypted.
	Plain bool
	// Again says the last ones given weren't right, and User is their
	// name.
	Again bool
	User  string
}

// Logins are the names and passwords given to sites, kept in memory;
// several fetchers (a browser's tabs) may share them.
type Logins struct {
	mu    sync.Mutex
	sites map[string]*siteLogins // by origin
}

type siteLogins struct {
	realms map[string]*httpLogin
	dirs   map[string]string // the folders known to be of a realm
	asks   map[string]*loginAsking
}

// loginAsking keeps a realm from being asked about by two at once.
type loginAsking struct {
	turn    chan struct{} // (holds one: whose turn it is)
	refused time.Time
}

type httpLogin struct {
	user, pass string
	digest     *digestState // nil: Basic
}

// digestState is a server's last Digest challenge, and how many
// requests have answered it.
type digestState struct {
	realm, nonce, opaque, alg string
	auth                      bool // qop=auth
	n                         int
}

// NewLogins has none yet.
func NewLogins() *Logins { return &Logins{sites: map[string]*siteLogins{}} }

// Clear forgets them.
func (l *Logins) Clear() {
	l.mu.Lock()
	l.sites = map[string]*siteLogins{}
	l.mu.Unlock()
}

// site is origin o's (l.mu held).
func (l *Logins) site(o string) *siteLogins {
	s := l.sites[o]
	if s == nil {
		s = &siteLogins{realms: map[string]*httpLogin{}, dirs: map[string]string{}, asks: map[string]*loginAsking{}}
		l.sites[o] = s
	}
	return s
}

// loginDir is the folder of u: what's in it is likely the same realm's.
func loginDir(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" || p[0] != '/' {
		p = "/" + p
	}
	return p[:strings.LastIndexByte(p, '/')+1]
}

// header is the Authorization for a request, and the login it's of:
// that of the nearest folder it's in that's known to need one.
func (l *Logins) header(method string, u *url.URL) (string, *httpLogin) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.sites[origin(u)]
	if s == nil {
		return "", nil
	}
	dir := loginDir(u)
	for d := dir; ; d = path.Dir(strings.TrimSuffix(d, "/")) {
		if !strings.HasSuffix(d, "/") {
			d += "/"
		}
		if realm, ok := s.dirs[d]; ok {
			if lg := s.realms[realm]; lg != nil {
				return lg.header(method, u), lg
			}
		}
		if d == "/" {
			return "", nil
		}
	}
}

// header is lg's Authorization for a request (Logins.mu held).
func (lg *httpLogin) header(method string, u *url.URL) string {
	d := lg.digest
	if d == nil {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(lg.user+":"+lg.pass))
	}
	var b [16]byte
	rand.Read(b[:])
	d.n++
	return d.answer(lg.user, lg.pass, method, u.RequestURI(), hex.EncodeToString(b[:]))
}

// answer is a Digest Authorization, for d's n-th request.
func (d *digestState) answer(user, pass, method, uri, cnonce string) string {
	sum := func(s string) string {
		var h hash.Hash = md5.New()
		if strings.HasPrefix(strings.ToUpper(d.alg), "SHA-256") {
			h = sha256.New()
		}
		io.WriteString(h, s)
		return hex.EncodeToString(h.Sum(nil))
	}
	a1 := sum(user + ":" + d.realm + ":" + pass)
	if strings.HasSuffix(strings.ToLower(d.alg), "-sess") {
		a1 = sum(a1 + ":" + d.nonce + ":" + cnonce)
	}
	a2 := sum(method + ":" + uri)
	nc := fmt.Sprintf("%08x", d.n)
	var resp string
	if d.auth {
		resp = sum(a1 + ":" + d.nonce + ":" + nc + ":" + cnonce + ":auth:" + a2)
	} else {
		resp = sum(a1 + ":" + d.nonce + ":" + a2)
	}
	q := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "").Replace(s) + `"`
	}
	out := "Digest username=" + q(user) + ", realm=" + q(d.realm) + ", nonce=" + q(d.nonce) + ", uri=" + q(uri)
	if d.alg != "" {
		out += ", algorithm=" + d.alg
	}
	out += ", response=" + q(resp)
	if d.opaque != "" {
		out += ", opaque=" + q(d.opaque)
	}
	if d.auth {
		out += ", qop=auth, nc=" + nc + ", cnonce=" + q(cnonce)
	} else if strings.HasSuffix(strings.ToLower(d.alg), "-sess") {
		out += ", cnonce=" + q(cnonce)
	}
	return out
}

// challenge is one of a WWW-Authenticate's.
type challenge struct {
	scheme string // lower case
	params map[string]string
}

// challenges reads WWW-Authenticate headers: schemes, each with
// parameters after it, all separated by commas.
func challenges(hs []string) (out []challenge) {
	for _, h := range hs {
		i := 0
		space := func() {
			for i < len(h) && (h[i] == ' ' || h[i] == '\t' || h[i] == ',') {
				i++
			}
		}
		token := func() string {
			j := i
			for i < len(h) && !strings.ContainsRune(" \t,=\"", rune(h[i])) {
				i++
			}
			return h[j:i]
		}
		for space(); i < len(h); space() {
			name := token()
			if name == "" {
				i++ // (what doesn't belong)
				continue
			}
			at := i
			for at < len(h) && (h[at] == ' ' || h[at] == '\t') {
				at++
			}
			if at >= len(h) || h[at] != '=' {
				out = append(out, challenge{strings.ToLower(name), map[string]string{}})
				continue
			}
			i = at + 1
			for i < len(h) && (h[i] == ' ' || h[i] == '\t') {
				i++
			}
			var v string
			if i < len(h) && h[i] == '"' {
				var b strings.Builder
				for i++; i < len(h) && h[i] != '"'; i++ {
					if h[i] == '\\' && i+1 < len(h) {
						i++
					}
					b.WriteByte(h[i])
				}
				i++
				v = b.String()
			} else {
				v = token()
			}
			if n := len(out); n > 0 {
				if _, dup := out[n-1].params[strings.ToLower(name)]; !dup {
					out[n-1].params[strings.ToLower(name)] = v
				}
			}
		}
	}
	return out
}

// wants is the challenge to answer: Digest before Basic, of those we
// can.
func wants(h http.Header) (c challenge, ok bool) {
	for _, x := range challenges(h.Values("Www-Authenticate")) {
		switch x.scheme {
		case "digest":
			alg := strings.TrimSuffix(strings.ToUpper(x.params["algorithm"]), "-SESS")
			qop := x.params["qop"]
			auth := false
			for _, q := range strings.Split(qop, ",") {
				auth = auth || strings.EqualFold(strings.TrimSpace(q), "auth")
			}
			if (alg == "" || alg == "MD5" || alg == "SHA-256") && (qop == "" || auth) && x.params["nonce"] != "" && (!ok || c.scheme != "digest") {
				c, ok = x, true
			}
		case "basic":
			if !ok {
				c, ok = x, true
			}
		}
	}
	return c, ok
}

// login is lg's answering c.
func (c challenge) login(user, pass string) *httpLogin {
	lg := &httpLogin{user: user, pass: pass}
	if c.scheme == "digest" {
		lg.digest = &digestState{realm: c.params["realm"], nonce: c.params["nonce"], opaque: c.params["opaque"],
			alg: c.params["algorithm"], auth: c.params["qop"] != ""}
	}
	return lg
}

// loginTransport gives requests the logins known for where they go,
// each redirect's its own.
type loginTransport struct {
	http.RoundTripper
	l    *Logins
	sent *httpLogin // the last request's
}

func (t *loginTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.sent = nil
	if h, lg := t.l.header(req.Method, req.URL); lg != nil && lg.suits(req.URL.User) {
		req = req.Clone(req.Context()) // (one's not to change what it's given)
		req.Header.Set("Authorization", h)
		t.sent = lg
	} else if req.URL.User != nil && req.Header.Get("Authorization") != "" {
		// (Go's client has put in the URL's own login, which browsers send
		// only once they're asked for one; see findLogin)
		req = req.Clone(req.Context())
		req.Header.Del("Authorization")
	}
	return t.RoundTripper.RoundTrip(req)
}

// suits says whether lg may go to a URL whose own login, if it has one,
// is u.
func (lg *httpLogin) suits(u *url.Userinfo) bool {
	if u == nil {
		return true
	}
	pass, _ := u.Password()
	return lg.user == u.Username() && lg.pass == pass
}

// withLogins is c sending r the logins kept, if it's one to have them;
// the transport says which it had.
func (f *NetFetcher) withLogins(c *http.Client, r *Request) (*http.Client, *loginTransport) {
	if f.Logins == nil || r.Anonymous || r.Header.Get("Authorization") != "" {
		return c, nil
	}
	rt := c.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	t := &loginTransport{RoundTripper: rt, l: f.Logins}
	cc := *c
	cc.Transport = t
	return &cc, t
}

// maxLogins is how many times over a request may be sent for its logins.
const maxLogins = 20

// loggedIn is resp, r's answer, or if that's 401 what the site answers
// once it has a login it takes: one kept, the URL's own, or the
// person's. Without, it's resp.
func (f *NetFetcher) loggedIn(ctx context.Context, r *Request, body func() io.Reader, resp *Response) (*Response, error) {
	own := false // the URL's own has been tried
	for range maxLogins {
		if resp.Status != http.StatusUnauthorized || f.Logins == nil || r.Anonymous || r.Upgrade || r.Header.Get("Authorization") != "" ||
			r.Body != nil && body == nil {
			return resp, nil
		}
		c, ok := wants(resp.Header)
		if !ok {
			return resp, nil
		}
		// (kept, to be the answer if there's no login: the connection, and
		// the host's slot, aren't held while the person's asked)
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(b))
		if !f.findLogin(ctx, r, resp, c, &own) {
			return resp, nil
		}
		rr := *r
		if body != nil {
			rr.Body = body()
		}
		next, err := f.fetchOnce(ctx, &rr)
		if err != nil {
			return nil, err
		}
		resp = next
	}
	return resp, nil
}

// findLogin sees that there's a login for challenge c, other than what
// resp was the answer to: false, there's none to be had.
func (f *NetFetcher) findLogin(ctx context.Context, r *Request, resp *Response, c challenge, own *bool) bool {
	l, o, realm, sent := f.Logins, origin(resp.URL), c.params["realm"], resp.login
	// known: there's one it hasn't had.
	known := func() bool {
		s := l.site(o)
		lg := s.realms[realm]
		if lg == nil {
			return false
		}
		if lg == sent {
			if lg.digest == nil || !strings.EqualFold(c.params["stale"], "true") {
				return false
			}
		}
		if lg == sent || (lg.digest != nil) != (c.scheme == "digest") || lg.digest != nil && lg.digest.nonce != c.params["nonce"] && sent == nil {
			s.realms[realm] = c.login(lg.user, lg.pass)
		}
		s.dirs[loginDir(resp.URL)] = realm
		return true
	}
	keep := func(user, pass string) {
		s := l.site(o)
		s.realms[realm] = c.login(user, pass)
		s.dirs[loginDir(resp.URL)] = realm
	}
	l.mu.Lock()
	u := resp.URL.User
	if u == nil && origin(r.URL) == o {
		u = r.URL.User
	}
	if u != nil && !*own {
		*own = true
		pass, _ := u.Password()
		keep(u.Username(), pass)
		l.mu.Unlock()
		return true
	}
	if known() {
		l.mu.Unlock()
		return true
	}
	if f.Login == nil || !r.mayAskLogin(resp.URL) {
		l.mu.Unlock()
		return false
	}
	s := l.site(o)
	a := s.asks[realm]
	if a == nil {
		a = &loginAsking{turn: make(chan struct{}, 1)}
		s.asks[realm] = a
	}
	began := time.Now()
	l.mu.Unlock()
	select {
	case a.turn <- struct{}{}:
		defer func() { <-a.turn }()
	case <-ctx.Done():
		return false
	}
	l.mu.Lock()
	if known() { // (given while this one waited)
		l.mu.Unlock()
		return true
	}
	if a.refused.After(began) || r.Dest != "document" && time.Since(a.refused) < time.Minute {
		l.mu.Unlock()
		return false
	}
	ask := LoginAsk{URL: resp.URL, Realm: realm, Plain: c.scheme == "basic" && resp.URL.Scheme == "http"}
	if sent != nil {
		ask.Again, ask.User = true, sent.user
	}
	l.mu.Unlock()
	user, pass, ok := f.Login(ctx, ask)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !ok || ctx.Err() != nil {
		a.refused = time.Now()
		if lg := l.site(o).realms[realm]; lg != nil && lg == sent {
			delete(l.site(o).realms, realm) // (it isn't right)
		}
		return false
	}
	keep(user, pass)
	return true
}

// mayAskLogin says whether the person may be asked for a login to u for
// r: for a page they go to, or what a page has from its own site. (A
// picture on another page could ask in that page's name.)
func (r *Request) mayAskLogin(u *url.URL) bool {
	if r.preload || r.life != nil {
		return false
	}
	if r.Dest == "document" {
		return true
	}
	page := r.Initiator
	if page == nil {
		page = r.Referrer
	}
	if n := len(r.Frames); n > 0 {
		page = r.Frames[n-1]
	}
	return page != nil && origin(page) != "null" && origin(page) == origin(u)
}

// again gives r's body over again, for another try (nil: it can't be).
func (r *Request) again() func() io.Reader {
	switch b := r.Body.(type) {
	case *bytes.Reader:
		at := *b
		return func() io.Reader { c := at; return &c }
	case *strings.Reader:
		at := *b
		return func() io.Reader { c := at; return &c }
	}
	return nil
}
