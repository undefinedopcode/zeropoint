package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Clear-Site-Data: what a response has the browser forget of its site (at
// signing out, say). As Chrome reads it: from secure origins only, of
// requests with cookies, a redirect's too; "*" is all of it.

// clearing is what h says to clear: each kind quoted, in a list. What isn't
// one of them says nothing.
func clearing(h http.Header) (cookies, storage, cache, hints bool) {
	for _, v := range h.Values("Clear-Site-Data") {
		for _, k := range strings.Split(v, ",") {
			switch strings.Trim(k, " \t") {
			case `"cookies"`:
				cookies, hints = true, true
			case `"storage"`:
				storage = true
			case `"cache"`:
				cache, hints = true, true
			case `"clientHints"`:
				hints = true
			case `"*"`:
				return true, true, true, true
			}
		}
	}
	return
}

// clears does what h, the head of an answer from u to r, says to clear.
func (f *NetFetcher) clears(r *Request, rj *requestJar, u *url.URL, h http.Header) {
	if h["Clear-Site-Data"] == nil || r.Anonymous || !trustworthy(u) {
		return
	}
	cookies, storage, cache, hints := clearing(h)
	if cookies && rj != nil {
		// (its whole site's, but not those it has under other sites)
		site, under := siteOf(canonicalHost(u.Host)), rj.context(u).partition
		f.Cookies.forget(func(_ string, c *jarCookie) bool {
			return siteOf(c.Domain) == site && (c.Partition == "" || c.Partition == under)
		})
	}
	if storage && r.clearStorage != nil {
		r.clearStorage(u, rj.above())
	}
	if cache && f.Cache != nil {
		f.Cache.clearOrigin(origin(u))
	}
	if hints {
		f.hints.forget(origin(u))
	}
}

func (hs *hintStore) forget(origin string) {
	hs.mu.Lock()
	delete(hs.m, origin)
	hs.mu.Unlock()
}

// above are the pages that what's asked for is for, nearest first: none for
// a page at the top level.
func (rj *requestJar) above() []*url.URL {
	if rj == nil {
		return nil
	}
	return rj.frames
}

// clearStorage forgets what u's origin has stored as a page in frames of
// above has it (under another site, what it has there).
func (z *Zero) clearStorage(u *url.URL, above []*url.URL) {
	name := storageKeyIn(u, above)
	if name == "null" {
		return
	}
	z.storageOf(name).clear(nil)
	z.sessionOf(name).clear(nil)

	key := z.storageDir + "\x00" + name
	of := func(k string) bool { return k == key || strings.HasPrefix(k, key+"\x00") }
	opfsReg.Lock()
	forgetKeys(opfsReg.stores, of)
	if !inMemory(z.storageDir) {
		for _, p := range originFiles(z.storageDir) {
			if b, err := os.ReadFile(p); err == nil && string(b) == name {
				os.RemoveAll(strings.TrimSuffix(p, originFile))
				os.Remove(filepath.Clean(p))
			}
		}
	}
	opfsReg.Unlock()

	cacheState.Lock()
	forgetKeys(cacheState.stores, of)
	cacheState.Unlock()
	localReg.Lock()
	forgetKeys(localReg.stores, of)
	localReg.Unlock()
	idbReg.Lock()
	forgetKeys(idbReg.origins, of)
	idbUnlock()
	swForget(of)
}

// swForget ends the registrations whose key is of those to go: their
// clients have no controller any more.
func swForget(of func(string) bool) {
	var fs []func()
	swState.Lock()
	all := map[*swRegistration]bool{}
	for k, r := range swState.regs {
		if of(k) {
			all[r] = true
			delete(swState.regs, k)
		}
	}
	for _, c := range swState.clients {
		if c.ctl != nil && of(c.ctl.key) { // (one unregistered, but in use, too)
			all[c.ctl] = true
		}
	}
	for r := range all {
		r.uninstalling = true
		r.unsubscribeAll()
		for _, c := range swState.clients {
			if c.ctl != r {
				continue
			}
			if c.ctl = nil; c.env != nil {
				env := c.env
				fs = append(fs, func() { env.swEmit("controller", map[string]any{"ver": nil}, nil, nil) })
			}
		}
		fs = append(fs, r.clear()...)
	}
	swState.Unlock()
	swDo(fs)
}
