package web

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Requests to be sent later (fetchLater): when their page goes, or the time
// they were given is up, whichever's first.
//
// They wait in the page's memory, so there's only so much of them: 512 KB
// for a page and its frames of its own origin, 64 KB of that for any one
// origin they're sent to, and 8 KB for each of (sixteen) frames of other
// origins.

const (
	latePage     = 512 << 10 // a page's
	lateFrames   = 128 << 10 // kept back for the frames of other origins
	lateOrigin   = 64 << 10  // to one origin; and a frame's that's allowed it all
	lateMinimal  = 8 << 10   // a frame's of another origin
	lateMinimals = 16        // how many frames have that
)

// lateRequest is one waiting.
type lateRequest struct {
	req     hostRequest
	body    []byte
	origin  string // where it goes
	size    int
	book    *lateBook
	control *Zero // whose allowance it's from
	sent    js.Value
	stop    func()
}

// lateBook is what a tab's documents have waiting, by the engine whose
// allowance it's from, and what its frames' allowances are.
type lateBook struct {
	mu     sync.Mutex
	used   map[*Zero]map[string]int
	quotas map[*Zero]lateQuota
}

type lateQuota struct {
	n  int
	of *Zero // the one whose frame it is
}

// lateControl is the engine whose allowance z's document's are from: the
// outermost it's of one origin with, all the way.
func (z *Zero) lateControl() *Zero {
	for z.host != nil && z.host.parent != nil && z.docOrigin() != "null" && z.docOrigin() == z.host.parent.docOrigin() {
		z = z.host.parent
	}
	return z
}

// quota is how many bytes control may have waiting for all origins. The
// book's held.
func (b *lateBook) quota(control *Zero) int {
	if q, ok := b.quotas[control]; ok {
		return q.n
	}
	full, minimal := control.featureAllowed("deferred-fetch", false), control.featureAllowed("deferred-fetch-minimal", true)
	if control.host == nil || control.host.parent == nil {
		n := latePage
		switch {
		case !full:
			return 0
		case !minimal:
			n += lateFrames
		}
		for _, q := range b.quotas {
			if q.of == control && q.n == lateOrigin {
				n -= q.n
			}
		}
		return n
	}
	of, n := control.host.parent.lateControl(), 0
	switch {
	case full && b.left(of, "") >= lateOrigin:
		n = lateOrigin
	case minimal:
		had := 0
		for _, q := range b.quotas {
			if q.of == of && q.n == lateMinimal {
				had++
			}
		}
		if had < lateMinimals {
			n = lateMinimal
		}
	}
	if b.quotas == nil {
		b.quotas = map[*Zero]lateQuota{}
	}
	b.quotas[control] = lateQuota{n, of}
	return n
}

// left is what's left of control's allowance for requests to origin ("":
// whatever they're to).
func (b *lateBook) left(control *Zero, origin string) int {
	n := b.quota(control)
	for _, u := range b.used[control] {
		n -= u
	}
	if origin != "" {
		n = min(n, lateOrigin-b.used[control][origin])
	}
	return max(0, n)
}

// take has size of control's allowance for origin (or gives it back), and
// says how much there was if that's too much.
func (b *lateBook) take(control *Zero, origin string, size int) (had int, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if size > 0 {
		if had = b.left(control, origin); size > had {
			return had, false
		}
	}
	if b.used == nil {
		b.used = map[*Zero]map[string]int{}
	}
	if b.used[control] == nil {
		b.used[control] = map[string]int{}
	}
	if b.used[control][origin] += size; b.used[control][origin] <= 0 {
		delete(b.used[control], origin)
	}
	return had, true
}

// gone forgets a document's allowance: its frame shows another now.
func (b *lateBook) gone(z *Zero) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.quotas, z)
}

// setupLater gives the prelude later(req, body, size, after, sent): the
// request kept till its page goes, or for after ms (if it isn't negative),
// sent called when it is. It returns its id, or how much was left if it's
// more, as {left}. laterCancel(id) forgets one.
func (e *scriptEnv) setupLater(host *js.Object, args func(js.Call) (hostRequest, []byte)) {
	if e.worker != nil || !e.secureContext() {
		return
	}
	host.SetOperation("later", 0, func(c js.Call) js.Value {
		req, body := args(c)
		req.Keepalive = true
		if req.ReferrerPolicy == "" {
			req.ReferrerPolicy = e.z.docPolicy() // (by the time it's sent, the page may have gone)
		}
		l := &lateRequest{book: &e.z.top().lates, req: req, body: body, origin: urlOrigin(req.URL), size: int(c.Arg(2).ToInteger()), control: e.z.lateControl(), sent: c.Arg(4)}
		if had, ok := l.book.take(l.control, l.origin, l.size); !ok {
			o := e.vm.NewObject()
			o.Set("left", e.vm.ToValue(had))
			return o.Value()
		}
		e.fetchSeq++
		id := e.fetchSeq
		if e.later == nil {
			e.later = map[int64]*lateRequest{}
		}
		e.later[id] = l
		if ms := c.Arg(3).ToNumber(); ms == 0 {
			e.post(func() { e.sendLate(id) })
		} else if ms > 0 {
			t := e.z.waits.after(time.Duration(min(ms, 1<<40)*float64(time.Millisecond)), func() {
				e.post(func() { e.sendLate(id) })
			})
			l.stop = func() { t.Stop() }
		}
		return e.vm.ToValue(id)
	})
	host.SetOperation("laterCancel", 1, func(c js.Call) js.Value {
		e.dropLate(c.Arg(0).ToInteger())
		return js.Undefined
	})
}

// dropLate takes the one with an id off the list (nil: it's gone already).
func (e *scriptEnv) dropLate(id int64) *lateRequest {
	l := e.later[id]
	if l == nil {
		return nil
	}
	delete(e.later, id)
	if l.stop != nil {
		l.stop()
	}
	l.book.take(l.control, l.origin, -l.size)
	return l
}

// sendLate sends one now; nobody waits for its answer.
func (e *scriptEnv) sendLate(id int64) {
	l := e.dropLate(id)
	if l == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(e.ctx), beaconWait)
	go func() {
		defer cancel()
		start := time.Now()
		reply, rc, err := e.open(ctx, l.req, l.body)
		if err == nil {
			rc.Close()
		}
		e.post(func() { e.logRequest(l.req, reply, 0, time.Since(start), err) })
	}()
	if !e.closed {
		e.call(l.sent, js.Undefined)
	}
}

// sendAllLate sends what's waiting: its page is going.
func (e *scriptEnv) sendAllLate() {
	for _, id := range slices.Sorted(maps.Keys(e.later)) {
		e.sendLate(id)
	}
	if e.worker == nil {
		e.z.top().lates.gone(e.z)
	}
}

func urlOrigin(s string) string {
	if u, err := refURL(nil, s); err == nil {
		return origin(u)
	}
	return strings.ToLower(s)
}
