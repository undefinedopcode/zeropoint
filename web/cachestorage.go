package web

// Cache Storage (caches, CacheStorage, Cache): an origin's named caches
// of request and response pairs, which its windows and workers share.
// Kept in memory for the process's life (as IndexedDB is), keyed by
// storage key in its storage directory. The runtimes' side is
// zscript_sw.js's, over swOp's "cache." operations.

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"
)

var cacheState struct {
	sync.Mutex
	stores map[string]*cacheStore
}

// cacheStore is an origin's caches, by name, in the order they were
// made.
type cacheStore struct {
	names  []string
	caches map[string]*cacheList
}

// cacheList is a cache: its entries, in the order they were put.
type cacheList struct {
	entries []*cacheItem
}

type cacheItem struct {
	req  swRequestMeta
	resp swResponseMeta
	body []byte
	// hidden is an opaque response's own.
	hidden *hiddenBody
}

type cacheQuery struct {
	IgnoreSearch bool `json:"ignoreSearch"`
	IgnoreMethod bool `json:"ignoreMethod"`
	IgnoreVary   bool `json:"ignoreVary"`
}

type cacheArg struct {
	Name     string          `json:"name"`
	Request  *swRequestMeta  `json:"request"`
	Requests []swRequestMeta `json:"requests"`
	Response *swResponseMeta `json:"response"`
	// (put: each response's, and its body's length in body)
	Responses []swResponseMeta `json:"responses"`
	Lengths   []int            `json:"lengths"`
	Options   cacheQuery       `json:"options"`
}

// cacheOp is one of the "cache." operations (e's origin's caches).
func (e *scriptEnv) cacheOp(name string, arg, body []byte, reply func(res any, body []byte, err *swErr)) {
	key, opaque := e.idbOrigin()
	if opaque {
		reply(nil, nil, swError("SecurityError", "An attempt was made to break through the security policy of the user agent."))
		return
	}
	var a cacheArg
	if len(arg) > 0 {
		if err := json.Unmarshal(arg, &a); err != nil {
			reply(nil, nil, swError("TypeError", err.Error()))
			return
		}
	}
	cacheState.Lock()
	defer cacheState.Unlock()
	if cacheState.stores == nil {
		cacheState.stores = map[string]*cacheStore{}
	}
	st := cacheState.stores[key]
	if st == nil {
		st = &cacheStore{caches: map[string]*cacheList{}}
		cacheState.stores[key] = st
	}
	switch name {
	case "cache.open":
		if st.caches[a.Name] == nil {
			st.caches[a.Name] = &cacheList{}
			st.names = append(st.names, a.Name)
		}
		reply(a.Name, nil, nil)
	case "cache.has":
		reply(st.caches[a.Name] != nil, nil, nil)
	case "cache.drop":
		if st.caches[a.Name] == nil {
			reply(false, nil, nil)
			return
		}
		delete(st.caches, a.Name)
		for i, n := range st.names {
			if n == a.Name {
				st.names = append(st.names[:i:i], st.names[i+1:]...)
				break
			}
		}
		reply(true, nil, nil)
	case "cache.names":
		out := append([]string{}, st.names...)
		reply(out, nil, nil)
	case "cache.match", "cache.matchAll", "cache.keys":
		// (match with no name: every cache, in order)
		lists := []*cacheList{}
		if a.Name != "" || name != "cache.match" {
			if c := st.caches[a.Name]; c != nil {
				lists = append(lists, c)
			} else if name != "cache.match" {
				reply(nil, nil, swError("InvalidStateError", "The cache was deleted."))
				return
			}
		} else {
			for _, n := range st.names {
				lists = append(lists, st.caches[n])
			}
		}
		var found []*cacheItem
		for _, c := range lists {
			for _, en := range c.entries {
				if a.Request == nil || en.matches(a.Request, a.Options) {
					found = append(found, en)
					if name == "cache.match" {
						break
					}
				}
			}
			if name == "cache.match" && len(found) > 0 {
				break
			}
		}
		switch name {
		case "cache.match":
			if len(found) == 0 {
				reply(nil, nil, nil)
				return
			}
			reply(found[0].resp, found[0].body, nil)
		case "cache.matchAll":
			// (the bodies one after another; lengths, -1 for none)
			all := []byte{}
			metas, lens := []swResponseMeta{}, []int{}
			for _, en := range found {
				metas = append(metas, en.resp)
				if en.body == nil {
					lens = append(lens, -1)
					continue
				}
				lens = append(lens, len(en.body))
				all = append(all, en.body...)
			}
			reply(map[string]any{"responses": metas, "lengths": lens}, all, nil)
		case "cache.keys":
			out := []swRequestMeta{}
			for _, en := range found {
				out = append(out, en.req)
			}
			reply(out, nil, nil)
		}
	case "cache.put":
		c := st.caches[a.Name]
		if c == nil {
			reply(nil, nil, swError("InvalidStateError", "The cache was deleted."))
			return
		}
		if len(a.Requests) != len(a.Responses) || len(a.Lengths) != len(a.Responses) {
			reply(nil, nil, swError("TypeError", "a malformed put"))
			return
		}
		// (all, or none: a batch)
		news := make([]*cacheItem, len(a.Requests))
		off := 0
		for i := range a.Requests {
			en := &cacheItem{req: a.Requests[i], resp: a.Responses[i], hidden: hiddenByID(a.Responses[i].Hidden)}
			if n := a.Lengths[i]; n >= 0 {
				if off+n > len(body) {
					reply(nil, nil, swError("TypeError", "a malformed put"))
					return
				}
				en.body = body[off : off+n : off+n]
				off += n
			}
			for _, o := range news[:i] {
				if o.matches(&en.req, cacheQuery{}) {
					reply(nil, nil, swError("InvalidStateError", "Failed to execute 'addAll' on 'Cache': duplicate requests ("+en.req.URL+")."))
					return
				}
			}
			news[i] = en
		}
		for _, en := range news {
			keep := c.entries[:0]
			for _, o := range c.entries {
				if !o.matches(&en.req, cacheQuery{}) {
					keep = append(keep, o)
				}
			}
			c.entries = append(keep, en)
		}
		go func() {
			// (an opaque one's body may be on its way still: it's put once
			// it's here, or not at all)
			var failed error
			for _, en := range news {
				if en.hidden != nil {
					if <-en.hidden.done; en.hidden.err != nil {
						failed = en.hidden.err
					}
				}
			}
			if failed == nil {
				reply(nil, nil, nil)
				return
			}
			cacheState.Lock()
			c.entries = slices.DeleteFunc(c.entries, func(en *cacheItem) bool { return slices.Contains(news, en) })
			cacheState.Unlock()
			reply(nil, nil, swError("TypeError", "Failed to fetch"))
		}()
	case "cache.delete":
		c := st.caches[a.Name]
		if c == nil || a.Request == nil {
			reply(false, nil, nil)
			return
		}
		keep, gone := c.entries[:0], false
		for _, o := range c.entries {
			if o.matches(a.Request, a.Options) {
				gone = true
				continue
			}
			keep = append(keep, o)
		}
		c.entries = keep
		reply(gone, nil, nil)
	default:
		reply(nil, nil, swError("NotSupportedError", "not supported: "+name))
	}
}

// matches says whether en's request is q, as the Cache's query
// algorithm has it.
func (en *cacheItem) matches(q *swRequestMeta, o cacheQuery) bool {
	if !o.IgnoreMethod && q.Method != "" && q.Method != "GET" {
		return false
	}
	if cacheURL(en.req.URL, o.IgnoreSearch) != cacheURL(q.URL, o.IgnoreSearch) {
		return false
	}
	if o.IgnoreVary {
		return true
	}
	for _, h := range en.resp.Headers {
		if !strings.EqualFold(h[0], "vary") {
			continue
		}
		for _, f := range strings.Split(h[1], ",") {
			f = strings.ToLower(strings.TrimSpace(f))
			if f == "*" {
				return false
			}
			if f != "" && headerOf(en.req.Headers, f) != headerOf(q.Headers, f) {
				return false
			}
		}
	}
	return true
}

// cacheURL is u as a cache compares it: without its fragment (or, if
// asked, its query).
func cacheURL(s string, noSearch bool) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	u.Fragment, u.RawFragment = "", ""
	if noSearch {
		u.RawQuery, u.ForceQuery = "", false
	}
	return u.String()
}

func headerOf(hs [][2]string, name string) string {
	var vs []string
	for _, h := range hs {
		if strings.EqualFold(h[0], name) {
			vs = append(vs, h[1])
		}
	}
	return strings.Join(vs, ", ")
}
