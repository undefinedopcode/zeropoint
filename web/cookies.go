package web

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// CookieJar keeps cookies as browsers do (RFC 6265 and its revision,
// 6265bis): by domain and path, host-only or for a domain and its
// subdomains (never a public suffix), secure ones only over https, and
// until they expire. SameSite says which requests from other sites get
// them (none given is Lax); HttpOnly ones are never scripts'; Partitioned
// ones (CHIPS) are kept apart for each top-level site they're set under.
// Those that last beyond the session are saved to a file, if it has one,
// a moment after they change. It's safe for concurrent use.
type CookieJar struct {
	mu      sync.Mutex
	path    string
	cookies map[string]*jarCookie // by domain, path and name
	save    *time.Timer
	now     func() time.Time
	seq     uint64
	watches map[*cookieWatch]bool // who hears of changes (cookiestore.go)
}

// jarCookie is a cookie as the jar keeps it.
type jarCookie struct {
	Name, Value  string
	Domain, Path string
	HostOnly     bool
	Secure       bool
	HTTPOnly     bool
	Expires      time.Time // zero: for the session
	Created      time.Time
	Seq          uint64 // the order they were made in, for ties
	// SameSite is "strict", "lax", "none", or "default" (none given:
	// Lax); "" is a cookie kept before the jar knew SameSite (sent as
	// cookies were then, to every request).
	SameSite string `json:",omitempty"`
	// Partition is a partitioned cookie's top-level site (and " cross"
	// set under a frame of another site); "" for one that isn't.
	Partition string `json:",omitempty"`
}

func (c *jarCookie) key() string {
	d := c.Domain
	if !c.HostOnly {
		d = "." + d // (one for the host alone is another)
	}
	return c.Partition + ";" + d + ";" + c.Path + ";" + c.Name
}

// NewCookieJar is a jar saved to path (made when needed, readable only by
// the user), loading what it has; "" keeps cookies in memory only. A file
// that can't be read starts the jar empty.
func NewCookieJar(path string) *CookieJar {
	j := &CookieJar{path: path, cookies: map[string]*jarCookie{}, now: time.Now}
	if path == "" {
		return j
	}
	if b, err := os.ReadFile(path); err == nil {
		var saved []*jarCookie
		if json.Unmarshal(b, &saved) == nil {
			now := j.now()
			for _, c := range saved {
				if !c.Expires.IsZero() && c.Expires.After(now) {
					j.cookies[c.key()] = c
					j.seq = max(j.seq, c.Seq)
				}
			}
		}
	}
	return j
}

// SetCookies keeps the cookies a response from u set, as for a page of
// u's own (a top-level request of the same site).
func (j *CookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	cs := make([]setCookie, len(cookies))
	for i, c := range cookies {
		cs[i] = ofHTTP(c)
	}
	j.set(u, cs, topContext(u))
}

// set keeps the cookies set by a response from u or a script of its page,
// in cx. It says how many were refused.
func (j *CookieJar) set(u *url.URL, cookies []setCookie, cx cookieContext) (refused int) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return len(cookies)
	}
	host := canonicalHost(u.Host)
	now := j.now()
	var news []cookieChange
	j.mu.Lock()
	defer func() {
		tell := j.tellers(news)
		j.mu.Unlock()
		tell()
	}()
	changed := false
	refused = len(cookies)
	for _, hc := range cookies {
		c := &jarCookie{Name: hc.name, Value: hc.value, Secure: hc.secure, HTTPOnly: hc.httpOnly, Created: now, SameSite: hc.sameSite}
		if !hc.sized() || c.Name == "" && hiddenPrefix(c.Value) {
			continue
		}
		if cx.script && c.HTTPOnly {
			continue // (a script can't make one)
		}
		// SameSite=None and Partitioned need Secure; Lax and Strict ones
		// come only from a same-site request or a top-level navigation,
		// or a script of a page whose frames are all its top's site.
		if c.SameSite == "none" && !c.Secure || hc.partitioned && !c.Secure {
			continue
		}
		if c.SameSite != "none" && !cx.sameSite && (cx.script || !cx.topNav) {
			continue
		}
		if hc.partitioned {
			c.Partition = cx.partition
		}
		// Domain: host-only without one; else it must cover the host and
		// not be a public suffix (cookies for all of .co.uk).
		d := hc.domain
		switch {
		case d == "" || d == host && net.ParseIP(host) != nil:
			c.Domain, c.HostOnly = host, true
		case !domainMatch(host, d):
			continue
		default:
			c.Domain = d
			if ps, _ := publicsuffix.PublicSuffix(d); ps == d {
				if d != host {
					continue
				}
				c.HostOnly = true // (localhost: it has nothing below it)
			}
		}
		c.Path = hc.path
		if c.Path == "" || c.Path[0] != '/' {
			c.Path = defaultPath(u.EscapedPath())
		}
		if c.Secure && !trustworthy(u) {
			continue
		}
		if !prefixOK(c, hc.domain) {
			continue
		}
		if j.shadows(c, trustworthy(u), cx.script) {
			continue
		}
		refused--
		c.Expires = hc.until(now)
		k := c.key()
		j.seq++
		c.Seq = j.seq
		old := j.cookies[k]
		if old != nil && old.Value == c.Value { // (another value's another cookie, in their order)
			c.Created, c.Seq = old.Created, old.Seq
		}
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			if old != nil {
				delete(j.cookies, k)
				changed = true
				news = append(news, cookieChange{*old, true})
			}
			continue
		}
		j.cookies[k] = c
		if old == nil || !old.same(c) {
			news = append(news, cookieChange{*c, false})
		}
		changed = changed || !c.Expires.IsZero()
	}
	if changed {
		j.saveSoon()
	}
	return refused
}

// Cookies are the cookies to send with a request to u from a page of
// its own site at the top level: the most specific paths first, then the
// oldest.
func (j *CookieJar) Cookies(u *url.URL) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range j.find(u, topContext(u)) {
		out = append(out, &http.Cookie{Name: c.Name, Value: c.Value})
	}
	return out
}

// ScriptCookies is document.cookie for a page at u at the top level.
func (j *CookieJar) ScriptCookies(u *url.URL) string { return j.DocumentCookies(u, nil) }

// DocumentCookies is document.cookie for a page at u in frames of the
// pages ancestors (nearest first; none for the top level): the cookies
// it would send, but not those for HTTP alone, nor Lax and Strict ones
// in a frame of another site than its top's.
func (j *CookieJar) DocumentCookies(u *url.URL, ancestors []*url.URL) string {
	return cookieLine(j.find(u, documentContext(u, ancestors)))
}

// SetScriptCookie is a page at u at the top level setting document.cookie.
func (j *CookieJar) SetScriptCookie(u *url.URL, line string) { j.SetDocumentCookie(u, nil, line) }

// SetDocumentCookie is a page at u in frames of ancestors (as
// DocumentCookies) setting document.cookie: never an HttpOnly cookie,
// nor one over an HttpOnly one.
func (j *CookieJar) SetDocumentCookie(u *url.URL, ancestors []*url.URL, line string) {
	if c, ok := parseSetCookie(line); ok {
		j.set(u, []setCookie{c}, documentContext(u, ancestors))
	}
}

// seenAt says whether a request to u in cx, or a script of its page, has c.
func (c *jarCookie) seenAt(u *url.URL, cx cookieContext, now time.Time) bool {
	if u.Scheme != "http" && u.Scheme != "https" || c.Secure && !trustworthy(u) {
		return false
	}
	host, path := canonicalHost(u.Host), u.EscapedPath() // (a path's as it's written: "%20" and " " are two)
	if path == "" {
		path = "/"
	}
	if c.HostOnly && c.Domain != host || !c.HostOnly && !domainMatch(host, c.Domain) {
		return false
	}
	return pathMatch(path, c.Path) && !(cx.script && c.HTTPOnly) && cx.allows(c, now)
}

// find is the cookies for a request to u in cx: the most specific paths
// first, then the oldest. (They're not to be changed.)
func (j *CookieJar) find(u *url.URL, cx cookieContext) []*jarCookie {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	now := j.now()
	var news []cookieChange
	j.mu.Lock()
	var found []*jarCookie
	for k, c := range j.cookies {
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			delete(j.cookies, k)
			news = append(news, cookieChange{*c, true})
			continue
		}
		if c.seenAt(u, cx, now) {
			found = append(found, c)
		}
	}
	tell := j.tellers(news)
	j.mu.Unlock()
	tell()
	sort.Slice(found, func(a, b int) bool {
		if len(found[a].Path) != len(found[b].Path) {
			return len(found[a].Path) > len(found[b].Path)
		}
		if !found[a].Created.Equal(found[b].Created) {
			return found[a].Created.Before(found[b].Created)
		}
		return found[a].Seq < found[b].Seq
	})
	return found
}

// Clear forgets every cookie (and saves that).
func (j *CookieJar) Clear() {
	j.forget(func(string, *jarCookie) bool { return true })
}

// forget drops the cookies which says to (and saves that).
func (j *CookieJar) forget(which func(key string, c *jarCookie) bool) {
	var news []cookieChange
	j.mu.Lock()
	for k, c := range j.cookies {
		if which(k, c) {
			delete(j.cookies, k)
			news = append(news, cookieChange{*c, true})
		}
	}
	j.saveSoon()
	tell := j.tellers(news)
	j.mu.Unlock()
	tell()
}

// Len is how many cookies the jar holds.
func (j *CookieJar) Len() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.cookies)
}

// saveSoon saves the jar a second from now (changes come in bursts).
func (j *CookieJar) saveSoon() {
	if j.path == "" || j.save != nil {
		return
	}
	j.save = time.AfterFunc(time.Second, func() {
		j.mu.Lock()
		j.save = nil
		j.mu.Unlock()
		j.Save()
	})
}

// Save writes the cookies that outlast the session to the jar's file.
func (j *CookieJar) Save() error {
	if j.path == "" {
		return nil
	}
	j.mu.Lock()
	var keep []*jarCookie
	now := j.now()
	for _, c := range j.cookies {
		if !c.Expires.IsZero() && c.Expires.After(now) {
			keep = append(keep, c)
		}
	}
	j.mu.Unlock()
	sort.Slice(keep, func(a, b int) bool { return keep[a].key() < keep[b].key() })
	b, err := json.Marshal(keep)
	if err != nil {
		return err
	}
	return writeFileAtomic(j.path, b)
}

// writeFileAtomic writes b to path by way of a temporary file, readable
// only by the user.
func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o600)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// canonicalHost is a URL's host without its port, in lower case.
func canonicalHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.Trim(h, "[]"))
}

// domainMatch says whether host is domain or below it.
func domainMatch(host, domain string) bool {
	if host == domain {
		return true
	}
	return net.ParseIP(host) == nil && strings.HasSuffix(host, "."+domain)
}

// pathMatch says whether a request path is within a cookie's path.
func pathMatch(path, cp string) bool {
	if path == cp {
		return true
	}
	if !strings.HasPrefix(path, cp) {
		return false
	}
	return strings.HasSuffix(cp, "/") || path[len(cp)] == '/'
}

// defaultPath is a cookie's path when it gives none: the request path's
// directory.
func defaultPath(p string) string {
	if p == "" || p[0] != '/' {
		return "/"
	}
	i := strings.LastIndex(p, "/")
	if i == 0 {
		return "/"
	}
	return p[:i]
}
