package web

import "net/url"

// storageKey is the key of a page at u's storage (localStorage,
// sessionStorage, BroadcastChannel): its origin, and in a frame where
// it or a frame it's in is of another site than the top level's, that
// top-level site too, as browsers partition storage: a site framed by
// others has a store under each, and can't follow the user across them.
// (A page at the top level, or framed by its own site, keeps its
// origin's.)
func (z *Zero) storageKey(u *url.URL) string { return storageKeyIn(u, z.frameAncestors()) }

// storageKeyIn is the storage key of a page at u in frames of above, nearest
// first.
func storageKeyIn(u *url.URL, above []*url.URL) string {
	o := origin(u)
	if o == "null" {
		return o
	}
	top, cross := chainSites(append([]*url.URL{u}, above...))
	if !cross {
		return o
	}
	return o + " in " + top
}

// sessionFor is the sessionStorage of a page at u: one for each storage
// key in the engine's tab (its top-level engine), kept through
// navigations and reloads while the tab lasts.
func (z *Zero) sessionFor(u *url.URL) *webStorage { return z.sessionOf(z.storageKey(u)) }

func (z *Zero) sessionOf(k string) *webStorage {
	if k == "null" {
		return newWebStorage("")
	}
	t := z.topEngine()
	t.sessMu.Lock()
	defer t.sessMu.Unlock()
	if t.sessions == nil {
		t.sessions = map[string]*webStorage{}
	}
	s := t.sessions[k]
	if s == nil {
		s = newWebStorage("")
		t.sessions[k] = s
	}
	return s
}
