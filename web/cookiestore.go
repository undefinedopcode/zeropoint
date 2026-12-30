package web

// The Cookie Store API (its script: zscript_webapis.js, and for service
// workers zscript_sw.js): the jar's cookies with what they were set with,
// and news of the changes to those a page or a service worker may see,
// whoever makes them.

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// cookieChange is a change to a cookie: it was set (to c), or it's gone
// (c is what it was).
type cookieChange struct {
	c    jarCookie
	gone bool
}

type cookieWatch struct{ tell func([]cookieChange) }

// watch has f called with each change to the jar's cookies, by whoever
// makes it (it mustn't wait), till stop is called.
func (j *CookieJar) watch(f func([]cookieChange)) (stop func()) {
	w := &cookieWatch{f}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.watches == nil {
		j.watches = map[*cookieWatch]bool{}
	}
	j.watches[w] = true
	return func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		delete(j.watches, w)
	}
}

// tellers is what tells those who watch of news (the jar's lock is held; run
// once it isn't).
func (j *CookieJar) tellers(news []cookieChange) func() {
	if len(news) == 0 || len(j.watches) == 0 {
		return func() {}
	}
	var fs []func([]cookieChange)
	for w := range j.watches {
		fs = append(fs, w.tell)
	}
	return func() {
		for _, f := range fs {
			f(news)
		}
	}
}

// same says whether setting c over o changes nothing a page could tell.
func (o *jarCookie) same(c *jarCookie) bool {
	return o.Value == c.Value && o.Secure == c.Secure && o.HTTPOnly == c.HTTPOnly && o.SameSite == c.SameSite && o.Expires.Equal(c.Expires)
}

// cookieItem is a CookieListItem (its members in Web IDL's order).
type cookieItem struct {
	Domain      *string  `json:"domain"`
	Expires     *float64 `json:"expires"`
	Name        string   `json:"name"`
	Partitioned bool     `json:"partitioned"`
	Path        string   `json:"path"`
	SameSite    string   `json:"sameSite"`
	Secure      bool     `json:"secure"`
	Value       string   `json:"value"`
}

// goneItem is a cookie that's gone: only what tells which it was.
type goneItem struct {
	Domain      *string `json:"domain"`
	Name        string  `json:"name"`
	Partitioned bool    `json:"partitioned"`
	Path        string  `json:"path"`
	SameSite    string  `json:"sameSite,omitempty"`
	Secure      bool    `json:"secure"`
}

func (c *jarCookie) item() cookieItem {
	it := cookieItem{Name: c.Name, Value: c.Value, Path: c.Path, Secure: c.Secure, Partitioned: c.Partition != "", SameSite: c.SameSite}
	if !c.HostOnly {
		it.Domain = &c.Domain
	}
	if !c.Expires.IsZero() {
		ms := float64(c.Expires.UnixMicro()) / 1000
		it.Expires = &ms
	}
	if it.SameSite == "" || it.SameSite == "default" {
		it.SameSite = "lax"
	}
	return it
}

func (c *jarCookie) goneItem() goneItem {
	it := c.item()
	g := goneItem{Domain: it.Domain, Name: it.Name, Partitioned: it.Partitioned, Path: it.Path, Secure: it.Secure}
	if c.SameSite != "" && c.SameSite != "default" {
		g.SameSite = c.SameSite
	}
	return g
}

// data is ch as an event has it.
func (ch *cookieChange) data() map[string]any {
	changed, deleted := []cookieItem{}, []goneItem{}
	if ch.gone {
		deleted = append(deleted, ch.c.goneItem())
	} else {
		changed = append(changed, ch.c.item())
	}
	return map[string]any{"changed": changed, "deleted": deleted}
}

// cookiePlace is whose cookies e's scripts see: the address they're for,
// and where it stands.
func (e *scriptEnv) cookiePlace() (*url.URL, cookieContext) {
	if v := e.swVer; v != nil {
		return v.scriptURL, v.base.cookies
	}
	if e.worker != nil || e.d == nil || e.d.url == nil {
		return nil, cookieContext{}
	}
	return e.d.url, documentContext(e.d.url, e.z.frameAncestors())
}

// setupCookieStore gives the script its operations.
func (e *scriptEnv) setupCookieStore() {
	if e.hostObj == nil {
		return
	}
	host := e.hostObj
	host.Set("cookieStoreOK", js.Bool(e.worker == nil || e.swVer != nil))
	host.Set("cookieWorker", js.Bool(e.swVer != nil))
	jar := func() (*CookieJar, *url.URL, cookieContext) {
		u, cx := e.cookiePlace()
		if u == nil {
			return nil, nil, cx
		}
		return e.z.jar(), u, cx
	}
	host.SetOperation("cookieList", 0, func(js.Call) js.Value {
		out := []cookieItem{}
		if j, u, cx := jar(); j != nil {
			for _, c := range j.find(u, cx) {
				out = append(out, c.item())
			}
		}
		b, _ := json.Marshal(out)
		return js.Str(string(b))
	})
	// cookieSet(json): a cookie that's been checked
	host.SetOperation("cookieSet", 0, func(c js.Call) js.Value {
		var a struct {
			Name, Value, Domain, Path, SameSite string
			Expires                             *float64
			Partitioned                         bool
		}
		if json.Unmarshal([]byte(c.Arg(0).String()), &a) != nil {
			return js.False
		}
		sc := setCookie{name: a.Name, value: a.Value, domain: a.Domain, path: a.Path, sameSite: a.SameSite, partitioned: a.Partitioned, secure: true}
		if a.Expires != nil {
			ms := math.Max(math.Min(*a.Expires, 8.64e15), 0)
			sc.expires = time.UnixMicro(int64(ms * 1000))
		}
		j, u, cx := jar()
		if j == nil {
			return js.True
		}
		return js.Bool(j.set(u, []setCookie{sc}, cx) == 0)
	})
	// cookieWatch(f): f(json) is told of each change to come
	host.SetOperation("cookieWatch", 0, func(c js.Call) js.Value {
		j, u, cx := jar()
		f := c.Arg(0)
		if j == nil || e.cookieStop != nil {
			return js.Undefined
		}
		e.cookieStop = j.watch(func(news []cookieChange) {
			for i := range news {
				if !news[i].c.seenAt(u, cx, j.now()) {
					continue
				}
				b, _ := json.Marshal(news[i].data())
				e.post(func() { e.call(f, js.Undefined, js.Str(string(b))) })
			}
		})
		return js.Undefined
	})
}

// ----------------------------------------- service workers' subscriptions --

// cookieSub is a service worker registration's interest in the cookies
// seen at URL: those called Name, or (nil) all.
type cookieSub struct {
	Name *string `json:"name,omitempty"`
	URL  string  `json:"url"`
}

func (s cookieSub) is(o cookieSub) bool {
	return s.URL == o.URL && (s.Name == nil) == (o.Name == nil) && (s.Name == nil || *s.Name == *o.Name)
}

// subscribe adds subs to r's (or takes them from them); jar is where its
// cookies are.
func (r *swRegistration) subscribe(jar *CookieJar, cx cookieContext, subs []cookieSub, off bool) {
	swState.Lock()
	defer swState.Unlock()
	for _, s := range subs {
		at := -1
		for i, o := range r.cookieSubs {
			if o.is(s) {
				at = i
			}
		}
		switch {
		case off && at >= 0:
			r.cookieSubs = append(r.cookieSubs[:at:at], r.cookieSubs[at+1:]...)
		case !off && at < 0:
			r.cookieSubs = append(r.cookieSubs, s)
		}
	}
	if len(r.cookieSubs) == 0 {
		r.unsubscribeAll()
	} else if r.cookieStop == nil && jar != nil {
		r.cookieStop = jar.watch(func(news []cookieChange) { r.cookiesChanged(news, cx, jar.now()) })
	}
}

// unsubscribeAll ends r's subscriptions (swState's lock; a jar's lock may
// be taken under it, never the other way).
func (r *swRegistration) unsubscribeAll() {
	r.cookieSubs = nil
	if r.cookieStop != nil {
		r.cookieStop()
		r.cookieStop = nil
	}
}

// cookiesChanged has r's service worker told of the changes it's
// subscribed to: an event for each, one after another.
func (r *swRegistration) cookiesChanged(news []cookieChange, cx cookieContext, now time.Time) {
	swState.Lock()
	defer swState.Unlock()
	for i := range news {
		ch := &news[i]
		for _, s := range r.cookieSubs {
			if s.Name != nil && *s.Name != ch.c.Name {
				continue
			}
			if u, err := url.Parse(s.URL); err == nil && ch.c.seenAt(u, cx, now) {
				r.cookieNews = append(r.cookieNews, ch.data())
				break
			}
		}
	}
	if len(r.cookieNews) == 0 || r.cookieBusy {
		return
	}
	r.cookieBusy = true
	go func() {
		for {
			swState.Lock()
			if len(r.cookieNews) == 0 {
				r.cookieBusy = false
				swState.Unlock()
				return
			}
			d, v := r.cookieNews[0], r.live
			r.cookieNews = r.cookieNews[1:]
			swState.Unlock()
			if v != nil {
				v.event("cookiechange", d)
			}
		}
	}()
}

// hiddenPrefix says whether a nameless cookie's value passes for a name
// that has a prefix with a promise.
func hiddenPrefix(value string) bool {
	v := strings.ToLower(value)
	return strings.HasPrefix(v, "__secure-") || strings.HasPrefix(v, "__host-") || strings.HasPrefix(v, "__http-")
}
