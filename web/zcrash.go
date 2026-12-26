package web

import (
	"errors"
	"log"
	"net/url"
	"runtime/debug"
	"sync"
	"time"
)

var errCrashed = errors.New("Something went wrong in the browser while showing this page, so it was stopped. Reload it to try again.")

// crashed sees to a panic (x) on the page's goroutine: the page is gone,
// and one that says so shown in its place, from which it can be loaded
// again; rest is what was posted that hasn't run. The program goes on,
// unless the panic left something locked that others need, or that page
// can't be shown either.
func (z *Zero) crashed(x any, rest []threadPost) {
	th := z.th
	stack := debug.Stack()
	log.Printf("web: the page crashed: %v\n%s", x, stack)
	th.crashes++
	if th.crashes > 2 || !lockable(&z.mu) || !lockable(&th.mu) || !lockable(&th.frameMu) || th.ts != nil && !lockable(th.ts) {
		panic(x)
	}
	z.mu.Lock()
	u := z.pageURL()
	if u == nil {
		u = &url.URL{Scheme: "about", Opaque: "blank"}
	}
	if z.cancel != nil {
		z.cancel()
		z.cancel = nil
	}
	z.mu.Unlock()
	if z.js != nil {
		z.js.left = true // (it isn't told it's going)
	}
	if th.crashes > 1 {
		// (leaving the page did it: it's dropped as it is)
		z.js, z.cur, z.page = nil, nil, nil
		z.jsLive.Store(nil)
	}
	z.later = nil
	z.frameNow = time.Time{}
	z.showFailure(z.navNow(), u, "This page crashed", errCrashed)
	th.mu.Lock()
	th.queue = append(rest, th.queue...)
	th.dirty, th.painted = true, true
	th.mu.Unlock()
	th.kick(true)
}

// lockable says whether l can be locked soon (a panic hasn't left it
// locked).
func lockable(l interface {
	sync.Locker
	TryLock() bool
}) bool {
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if l.TryLock() {
			l.Unlock()
			return true
		}
	}
	return false
}
