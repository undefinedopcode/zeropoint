package web

import (
	"slices"
	"strconv"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Web Locks (navigator.locks): named locks that every window and worker of
// an origin shares, in whichever tab, each held till the callback it was
// given to is done with it, or the window or worker is gone.

// webLock is a lock that's held or waited for.
type webLock struct {
	id     uint64
	e      *scriptEnv
	name   string
	shared bool
	client string
}

// lockRoom is an origin's locks: those held, and those waited for in the
// order they were asked for.
type lockRoom struct{ held, queue []*webLock }

// webLocks are the origins' (lockKey), from any goroutine.
var webLocks struct {
	sync.Mutex
	rooms map[string]*lockRoom
	last  uint64
}

// lockKey is whose locks e's are; ok is false for an opaque origin, that has
// none.
func (e *scriptEnv) lockKey() (key string, ok bool) {
	if e.z.docOrigin() == "null" {
		return "", false
	}
	return e.z.storageDir + "\x00" + e.z.storageKey(e.z.pageURL()), true
}

// free says whether l can be had now: nothing held, nor anything asked for
// before it, stands in its way.
func (r *lockRoom) free(l *webLock) bool {
	for _, h := range r.held {
		if h.name == l.name && !(h.shared && l.shared) {
			return false
		}
	}
	for _, q := range r.queue {
		if q == l {
			break
		}
		if q.name == l.name {
			return false
		}
	}
	return true
}

// next gives out what can be.
func (r *lockRoom) next() {
	for i := 0; i < len(r.queue); {
		if l := r.queue[i]; r.free(l) {
			r.queue = slices.Delete(r.queue, i, i+1)
			r.give(l)
		} else {
			i++
		}
	}
}

func (r *lockRoom) give(l *webLock) {
	r.held = append(r.held, l)
	l.tell("given")
}

// tell has the page of l's told what's become of it.
func (l *webLock) tell(what string) {
	e := l.e
	e.post(func() {
		if e.lockFn.IsObject() {
			e.call(e.lockFn, js.Undefined, e.value(float64(l.id)), e.value(what))
		}
	})
}

// askLock asks for a lock: how is "" to wait for it, "now" to have it only
// if it's free, "steal" to take it from whoever has it.
func (e *scriptEnv) askLock(key, name string, shared bool, how, client string) uint64 {
	webLocks.Lock()
	defer webLocks.Unlock()
	if webLocks.rooms == nil {
		webLocks.rooms = map[string]*lockRoom{}
	}
	r := webLocks.rooms[key]
	if r == nil {
		r = &lockRoom{}
		webLocks.rooms[key] = r
	}
	webLocks.last++
	l := &webLock{id: webLocks.last, e: e, name: name, shared: shared, client: client}
	e.lockRoom = key
	switch how {
	case "steal":
		r.held = slices.DeleteFunc(r.held, func(h *webLock) bool {
			if h.name == name {
				h.tell("stolen")
				return true
			}
			return false
		})
		r.give(l)
	case "now":
		if r.free(l) {
			r.give(l)
		} else {
			l.tell("taken")
		}
	default:
		r.queue = append(r.queue, l)
		r.next()
	}
	return l.id
}

// dropLocks gives up e's locks, held or waited for: that of id, or all (0).
func (e *scriptEnv) dropLocks(id uint64) {
	if e.lockRoom == "" {
		return
	}
	webLocks.Lock()
	defer webLocks.Unlock()
	r := webLocks.rooms[e.lockRoom]
	if r == nil {
		return
	}
	mine := func(l *webLock) bool { return l.e == e && (id == 0 || l.id == id) }
	r.held = slices.DeleteFunc(r.held, mine)
	r.queue = slices.DeleteFunc(r.queue, mine)
	r.next()
	if len(r.held)+len(r.queue) == 0 {
		delete(webLocks.rooms, e.lockRoom)
	}
}

// lockList is an origin's locks as query() has them: those held, and those
// waited for, each its name, its mode and whose it is.
func lockList(key string) (held, pending []any) {
	webLocks.Lock()
	defer webLocks.Unlock()
	row := func(l *webLock) any {
		mode := "exclusive"
		if l.shared {
			mode = "shared"
		}
		return []any{l.name, mode, l.client}
	}
	held, pending = []any{}, []any{}
	if r := webLocks.rooms[key]; r != nil {
		for _, l := range r.held {
			held = append(held, row(l))
		}
		for _, l := range r.queue {
			pending = append(pending, row(l))
		}
	}
	return held, pending
}

// setupLocks gives zscript_device.js its operations: lockState() is "" if
// locks can be used here, else the name of the error; lockAsk, lockDrop,
// lockList(fn) and lockTold(fn) are the rest.
func (e *scriptEnv) setupLocks(host *js.Object) {
	host.SetOperation("lockState", 0, func(js.Call) js.Value {
		if e.closed || e.worker == nil && !e.fullyActive() {
			return js.Str("InvalidStateError")
		}
		if _, ok := e.lockKey(); !ok {
			return js.Str("SecurityError")
		}
		return js.Str("")
	})
	host.SetOperation("lockTold", 1, func(c js.Call) js.Value { e.lockFn = c.Arg(0); return js.Undefined })
	host.SetOperation("lockAsk", 4, func(c js.Call) js.Value {
		key, _ := e.lockKey()
		return js.Float(float64(e.askLock(key, c.Arg(0).String(), c.Arg(1).Truthy(), c.Arg(2).String(), c.Arg(3).String())))
	})
	host.SetOperation("lockDrop", 1, func(c js.Call) js.Value {
		if id, err := strconv.ParseUint(c.Arg(0).String(), 10, 64); err == nil && id > 0 {
			e.dropLocks(id)
		}
		return js.Undefined
	})
	host.SetOperation("lockList", 1, func(c js.Call) js.Value {
		fn := c.Arg(0)
		key, _ := e.lockKey()
		e.post(func() {
			held, pending := lockList(key)
			e.call(fn, js.Undefined, e.value(held), e.value(pending))
		})
		return js.Undefined
	})
}
