package web

import (
	"slices"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// The storage event: a window's change to localStorage (or a tab's to
// sessionStorage) told to the others that have the same one, in this tab
// or another, as pages keep their tabs in step (signed out in one, signed
// out in all).

// storageObj is a storage and the object a window's scripts have for it.
type storageObj struct {
	s   *webStorage
	obj js.Value
}

// join makes e one of s's windows.
func (s *webStorage) join(e *scriptEnv) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = append(s.users, e)
}

// storageLeave is e's window gone from its storages'.
func (e *scriptEnv) storageLeave() {
	for _, o := range e.storageObjs {
		o.s.mu.Lock()
		o.s.users = slices.DeleteFunc(o.s.users, func(x *scriptEnv) bool { return x == e })
		o.s.mu.Unlock()
	}
	e.storageObjs = nil
}

// tell posts the windows that have s, but for by's own (nil: it's the
// browser that did it), a storage event: key is what changed (nil: all of
// it was cleared), from old to now (nil: not there). Locked.
func (s *webStorage) tell(by *scriptEnv, key, old, now *string) {
	var url string
	for _, x := range s.users {
		if x == by {
			continue
		}
		if url == "" && by != nil {
			url = by.d.url.String()
		}
		x.post(func() { x.storageChanged(s, key, old, now, url) })
	}
}

func (e *scriptEnv) storageChanged(s *webStorage, key, old, now *string, url string) {
	if e.gone() || !e.wants("storage") {
		return
	}
	area := js.Null
	for _, o := range e.storageObjs {
		if o.s == s {
			area = o.obj
		}
	}
	val := func(p *string) any {
		if p == nil {
			return js.Null
		}
		return *p
	}
	e.fire(windowKey{}, &jsEvent{typ: "storage", kind: "StorageEvent", trusted: true, init: map[string]any{
		"key": val(key), "oldValue": val(old), "newValue": val(now), "url": url, "storageArea": area}})
}

// memStores are the localStorages of a page kept nowhere, and of the
// windows it opens.
type memStores struct {
	mu sync.Mutex
	m  map[string]*webStorage
}

func (m *memStores) get(origin string) *webStorage {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m[origin] == nil {
		m.m[origin] = newWebStorage("")
	}
	return m.m[origin]
}

// memSet is z's tab's.
func (z *Zero) memSet() *memStores {
	t := z.topEngine()
	if t.memStores == nil {
		t.memStores = &memStores{m: map[string]*webStorage{}}
	}
	return t.memStores
}

// sessionsFrom gives z, a window of its own that t's opens, a copy of t's
// sessionStorage.
func (z *Zero) sessionsFrom(t *Zero) {
	t.sessMu.Lock()
	defer t.sessMu.Unlock()
	z.sessMu.Lock()
	defer z.sessMu.Unlock()
	z.sessions = map[string]*webStorage{}
	for k, s := range t.sessions {
		c := newWebStorage("")
		s.mu.Lock()
		for _, x := range s.order {
			c.order, c.items[x] = append(c.order, x), s.items[x]
		}
		c.size = s.size
		s.mu.Unlock()
		z.sessions[k] = c
	}
}
