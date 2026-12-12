package interp

import (
	"runtime"
	"unsafe"
	"weak"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// WeakRef and FinalizationRegistry, over Go's weak pointers and
// runtime.AddCleanup. A target a WeakRef is made for or derefs is kept
// alive till the jobs run out (ClearKeptObjects).

type weakRef struct{ p weak.Pointer[value.Header] }

// finCell is a FinalizationRegistry cell.
type finCell struct {
	reg      *finRegistry
	held     value.Value
	token    weak.Pointer[value.Header]
	hasToken bool
	gone     bool // unregistered, or cleaned up
}

type finRegistry struct {
	cleanup value.Value
	cells   []*finCell
}

// SetFinalizationScheduler sets how FinalizationRegistry callbacks run:
// schedule is called on another goroutine with a job to run on the
// runtime's goroutine, as a task of the embedder's; the job returns
// what the callback threw. nil: they run as jobs, when the queue drains.
func (rt *Runtime) SetFinalizationScheduler(schedule func(job func() error)) {
	rt.finScheduler = schedule
}

// keep is AddToKeptObjects.
func (rt *Runtime) keep(v value.Value) { rt.kept = append(rt.kept, v) }

// finalized notes cells whose targets were collected (called on the
// cleanup goroutine).
func (rt *Runtime) finalized(c *finCell) {
	if s := rt.finScheduler; s != nil {
		s(func() error {
			if c.gone {
				return nil
			}
			c.gone = true
			_, th := rt.Call(c.reg.cleanup, value.Undefined, []value.Value{c.held})
			if th != nil {
				return rt.errorOf(th)
			}
			return rt.RunJobs()
		})
		return
	}
	rt.finMu.Lock()
	rt.finDue = append(rt.finDue, c)
	rt.finMu.Unlock()
}

// queueCleanups queues the cleanup jobs of collected targets: false if
// there were none.
func (rt *Runtime) queueCleanups() bool {
	rt.finMu.Lock()
	due := rt.finDue
	rt.finDue = nil
	rt.finMu.Unlock()
	for _, c := range due {
		c := c
		rt.enqueue(func() {
			if c.gone {
				return
			}
			c.gone = true
			_, th := rt.Call(c.reg.cleanup, value.Undefined, []value.Value{c.held})
			rt.jobThrow(th)
		})
	}
	return len(due) > 0
}

func (rt *Runtime) setupWeakRefs() {
	wp := rt.NewObject()
	rt.tag(wp, "WeakRef")
	rt.ctorGlobal("WeakRef", 1, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor WeakRef requires 'new'")
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		t := arg(args, 0)
		if !rt.canBeHeldWeakly(t) {
			return value.Undefined, rt.typeError("WeakRef: invalid target")
		}
		o, th := rt.ordinaryCreateFromConstructor(nt, wp)
		if th != nil {
			return value.Undefined, th
		}
		rt.keep(t)
		o.SetHost(&weakRef{weakKey(t)})
		return o.Value(), nil
	}, wp)
	rt.method(wp, "deref", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		var w *weakRef
		if o := object.Of(this); o != nil {
			w, _ = o.Host().(*weakRef)
		}
		if w == nil {
			return value.Undefined, rt.typeError("WeakRef.prototype.deref called on incompatible receiver")
		}
		h := w.p.Value()
		if h == nil {
			return value.Undefined, nil
		}
		v := value.FromHeap(unsafe.Pointer(h))
		rt.keep(v)
		return v, nil
	})

	fp := rt.NewObject()
	rt.tag(fp, "FinalizationRegistry")
	rt.ctorGlobal("FinalizationRegistry", 1, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor FinalizationRegistry requires 'new'")
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		cb := arg(args, 0)
		if fnOfValue(cb) == nil {
			return value.Undefined, rt.typeError("FinalizationRegistry: cleanup must be callable")
		}
		o, th := rt.ordinaryCreateFromConstructor(nt, fp)
		if th != nil {
			return value.Undefined, th
		}
		o.SetHost(&finRegistry{cleanup: cb})
		return o.Value(), nil
	}, fp)
	regOf := func(this value.Value, m string) (*finRegistry, *Throw) {
		if o := object.Of(this); o != nil {
			if r, ok := o.Host().(*finRegistry); ok {
				return r, nil
			}
		}
		return nil, rt.typeError("FinalizationRegistry.prototype.%s called on incompatible receiver", m)
	}
	rt.method(fp, "register", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		r, th := regOf(this, "register")
		if th != nil {
			return value.Undefined, th
		}
		t, held, tok := arg(args, 0), arg(args, 1), arg(args, 2)
		if !rt.canBeHeldWeakly(t) {
			return value.Undefined, rt.typeError("FinalizationRegistry.prototype.register: invalid target")
		}
		if atom.SameValue(t, held) {
			return value.Undefined, rt.typeError("FinalizationRegistry.prototype.register: target and holdings must not be same")
		}
		if !tok.IsUndefined() && !rt.canBeHeldWeakly(tok) {
			return value.Undefined, rt.typeError("FinalizationRegistry.prototype.register: invalid unregister token")
		}
		c := &finCell{reg: r, held: held}
		if !tok.IsUndefined() {
			c.token, c.hasToken = weakKey(tok), true
		}
		r.cells = append(r.cells, c)
		runtime.AddCleanup((*value.Header)(t.Pointer()), rt.finalized, c)
		return value.Undefined, nil
	})
	rt.method(fp, "unregister", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		r, th := regOf(this, "unregister")
		if th != nil {
			return value.Undefined, th
		}
		tok := arg(args, 0)
		if !rt.canBeHeldWeakly(tok) {
			return value.Undefined, rt.typeError("FinalizationRegistry.prototype.unregister: invalid unregister token")
		}
		k := weakKey(tok)
		removed := false
		keep := r.cells[:0]
		for _, c := range r.cells {
			if c.hasToken && c.token == k && !c.gone {
				c.gone, removed = true, true
				continue
			}
			if !c.gone {
				keep = append(keep, c)
			}
		}
		clear(r.cells[len(keep):])
		r.cells = keep
		return value.Bool(removed), nil
	})
}
