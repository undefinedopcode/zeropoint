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
	return c.Partition + ";" + c.Domain + ";" + c.Path + ";" + c.Name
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
	j.setCookies(u, cookies, topContext(u))
}

func (j *CookieJar) setCookies(u *url.URL, cookies []*http.Cookie, cx cookieContext) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return
	}
	host := canonicalHost(u.Host)
	now := j.now()
	j.mu.Lock()
	defer j.mu.Unlock()
	changed := false
	for _, hc := range cookies {
		c := &jarCookie{Name: hc.Name, Value: hc.Value, Secure: hc.Secure, HTTPOnly: hc.HttpOnly, Created: now,
			SameSite: sameSiteOf(hc.SameSite)}
		if c.Name == "" {
			continue
		}
		if cx.script && c.HTTPOnly {
			continue // (a script can't make one)
		}
		// SameSite=None and Partitioned need Secure; Lax and Strict ones
		// come only from a same-site request or a top-level navigation,
		// or a script of a page whose frames are all its top's site.
		if c.SameSite == "none" && !c.Secure || hc.Partitioned && !c.Secure {
			continue
		}
		if c.SameSite != "none" && !cx.sameSite && (cx.script || !cx.topNav) {
			continue
		}
		if hc.Partitioned {
			c.Partition = cx.partition
		}
		// Domain: host-only without one; else it must cover the host and
		// not be a public suffix (cookies for all of .co.uk).
		d := strings.ToLower(strings.TrimPrefix(hc.Domain, "."))
		switch {
		case d == "" || d == host && net.ParseIP(host) != nil:
			c.Domain, c.HostOnly = host, true
		case !domainMatch(host, d):
			continue
		default:
			if ps, _ := publicsuffix.PublicSuffix(d); ps == d && d != host {
				continue
			}
			c.Domain = d
		}
		c.Path = hc.Path
		if c.Path == "" || c.Path[0] != '/' {
			c.Path = defaultPath(u.Path)
		}
		if c.Secure && u.Scheme != "https" {
			continue
		}
		if !prefixOK(c, hc.Domain) {
			continue
		}
		if j.shadows(c, u.Scheme == "https", cx.script) {
			continue
		}
		switch {
		case hc.MaxAge < 0:
			c.Expires = now.Add(-time.Second)
		case hc.MaxAge > 0:
			c.Expires = now.Add(time.Duration(hc.MaxAge) * time.Second)
		case !hc.Expires.IsZero():
			c.Expires = hc.Expires
		}
		k := c.key()
		j.seq++
		c.Seq = j.seq
		if old, ok := j.cookies[k]; ok {
			c.Created, c.Seq = old.Created, old.Seq
		}
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			if _, ok := j.cookies[k]; ok {
				delete(j.cookies, k)
				changed = true
			}
			continue
		}
		j.cookies[k] = c
		changed = changed || !c.Expires.IsZero()
	}
	if changed {
		j.saveSoon()
	}
}

// Cookies are the cookies to send with a request to u from a page of
// its own site at the top level: the most specific paths first, then the
// oldest.
func (j *CookieJar) Cookies(u *url.URL) []*http.Cookie { return j.cookiesFor(u, topContext(u)) }

// ScriptCookies is document.cookie for a page at u at the top level.
func (j *CookieJar) ScriptCookies(u *url.URL) string { return j.DocumentCookies(u, nil) }

// DocumentCookies is document.cookie for a page at u in frames of the
// pages ancestors (nearest first; none for the top level): the cookies
// it would send, but not those for HTTP alone, nor Lax and Strict ones
// in a frame of another site than its top's.
func (j *CookieJar) DocumentCookies(u *url.URL, ancestors []*url.URL) string {
	var parts []string
	for _, c := range j.cookiesFor(u, documentContext(u, ancestors)) {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// SetScriptCookie is a page at u at the top level setting document.cookie.
func (j *CookieJar) SetScriptCookie(u *url.URL, line string) { j.SetDocumentCookie(u, nil, line) }

// SetDocumentCookie is a page at u in frames of ancestors (as
// DocumentCookies) setting document.cookie: never an HttpOnly cookie,
// nor one over an HttpOnly one.
func (j *CookieJar) SetDocumentCookie(u *url.URL, ancestors []*url.URL, line string) {
	c, err := http.ParseSetCookie(line)
	if err != nil {
		return
	}
	j.setCookies(u, []*http.Cookie{c}, documentContext(u, ancestors))
}

func (j *CookieJar) cookiesFor(u *url.URL, cx cookieContext) []*http.Cookie {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	host := canonicalHost(u.Host)
	path := u.Path
	if path == "" {
		path = "/"
	}
	now := j.now()
	j.mu.Lock()
	var found []*jarCookie
	for k, c := range j.cookies {
		if !c.Expires.IsZero() && !c.Expires.After(now) {
			delete(j.cookies, k)
			continue
		}
		if c.Secure && u.Scheme != "https" {
			continue
		}
		if c.HostOnly && c.Domain != host || !c.HostOnly && !domainMatch(host, c.Domain) {
			continue
		}
		if !pathMatch(path, c.Path) || cx.script && c.HTTPOnly || !cx.allows(c, now) {
			continue
		}
		found = append(found, c)
	}
	j.mu.Unlock()
	sort.Slice(found, func(a, b int) bool {
		if len(found[a].Path) != len(found[b].Path) {
			return len(found[a].Path) > len(found[b].Path)
		}
		if !found[a].Created.Equal(found[b].Created) {
			return found[a].Created.Before(found[b].Created)
		}
		return found[a].Seq < found[b].Seq
	})
	out := make([]*http.Cookie, len(found))
	for i, c := range found {
		out[i] = &http.Cookie{Name: c.Name, Value: c.Value}
	}
	return out
}

// Clear forgets every cookie (and saves that).
func (j *CookieJar) Clear() {
	j.mu.Lock()
	clear(j.cookies)
	j.saveSoon()
	j.mu.Unlock()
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
