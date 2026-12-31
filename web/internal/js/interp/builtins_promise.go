package interp

import (
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Promises and the job queue.

const (
	pPending uint8 = iota
	pFulfilled
	pRejected
)

// promise is a promise object's state.
type promise struct {
	state     uint8
	handled   bool // [[PromiseIsHandled]]
	result    value.Value
	reactions []reaction // (pending)
	obj       *object.Object
}

// RejectionOp is what a rejection tracker is told: a promise was
// rejected with no handler, or one was added to a promise rejected
// without one.
type RejectionOp uint8

const (
	RejectionReject RejectionOp = iota
	RejectionHandle
)

// SetRejectionTracker sets HostPromiseRejectionTracker: f is told of
// promises rejected with no handlers, and of handlers added later.
func (rt *Runtime) SetRejectionTracker(f func(p value.Value, op RejectionOp)) {
	rt.rejectionTracker = f
}

// reaction is what's done when a promise settles: a then's handlers
// and the capability they settle, or (native) an await's resumption.
type reaction struct {
	cap      *capability
	onF, onR value.Value // (undefined: none)
	native   func(rt *Runtime, v value.Value, rejected bool)
	awaiter  *generator // an await's: the async function awaiting
}

// combiElem is what a Promise combinator's element function is for: the
// combinator ("all"), the element's index, the combinator's promise.
type combiElem struct {
	kind  string
	index int
	cap   *capability
}

// capability is a PromiseCapability. One for a %Promise% made here has
// o and p and no functions till they're needed (resolveFn, rejectFn).
type capability struct {
	promise         value.Value
	resolve, reject value.Value
	o               *object.Object
	p               *promise
	done            bool // (o's: resolved)
}

func promiseOf(v value.Value) *promise {
	if o := object.Of(v); o != nil {
		if p, ok := o.Host().(*promise); ok {
			return p
		}
	}
	return nil
}

// enqueue adds a job to the queue, to run in the realm that's current.
func (rt *Runtime) enqueue(job func()) {
	if id := rt.realmID; id != 0 { // (jobs start in the first)
		st, run := rt.cur, job
		job = func() {
			// (its realm's window may have gone, and its number be another's)
			if rt.realmAt(id) != st {
				run()
				return
			}
			prev := rt.switchRealm(id)
			run()
			rt.switchRealm(prev)
		}
	}
	rt.jobs = append(rt.jobs, job)
}

// RunJobs runs queued jobs (promise reactions) till there are none.
func (rt *Runtime) RunJobs() error {
	if th := rt.runJobs(); th != nil {
		return rt.errorOf(th)
	}
	return nil
}

func (rt *Runtime) runJobs() *Throw {
	defer func(was bool) { rt.inJobs = was }(rt.inJobs)
	rt.inJobs = true
	for {
		for rt.jobHead < len(rt.jobs) {
			// Stopped (interrupted): the jobs not yet run stay queued,
			// for when the stop's over; other scripts' work is in them.
			if atomic.LoadUint32(&rt.interrupted)&^uint32(yieldBit|profBit) != 0 {
				return &Throw{Value: atom.New("interrupted").Value(), uncatchable: true}
			}
			j := rt.jobs[rt.jobHead]
			rt.jobs[rt.jobHead] = nil
			rt.jobHead++
			j()
			if th := rt.pendingThrow; th != nil {
				rt.pendingThrow = nil
				return th
			}
		}
		rt.jobs, rt.jobHead = rt.jobs[:0], 0
		// ClearKeptObjects, then any FinalizationRegistry cleanups due
		clear(rt.kept)
		rt.kept = rt.kept[:0]
		if !rt.queueCleanups() {
			return nil
		}
	}
}

// InJobs says whether a queued job is being run.
func (rt *Runtime) InJobs() bool { return rt.inJobs }

// OnlyBuiltins says whether all the script running, if any, is that of
// files MarkBuiltin marked.
func (rt *Runtime) OnlyBuiltins() bool {
	for i := range rt.frames {
		if f := rt.frames[i].f; f != nil && (f.File == nil || !rt.builtinFiles[f.File.Name()]) {
			return false
		}
	}
	return true
}

// PendingJobs is how many jobs are queued (left by a stop).
func (rt *Runtime) PendingJobs() int { return len(rt.jobs) - rt.jobHead }

// DropJobs empties the job queue.
func (rt *Runtime) DropJobs() { rt.jobs, rt.jobHead = nil, 0 }

// jobThrow notes a throw out of a job: only an interrupt matters.
func (rt *Runtime) jobThrow(th *Throw) {
	if th != nil && th.uncatchable {
		rt.pendingThrow = th
	}
}

func (rt *Runtime) newPromise(proto *object.Object) (*object.Object, *promise) {
	o := object.New(rt.Realm, proto)
	p := &promise{obj: o}
	o.SetHost(p)
	return o, p
}

// resolvingFunctions are CreateResolvingFunctions(o).
func (rt *Runtime) resolvingFunctions(o *object.Object, p *promise) (value.Value, value.Value) {
	already := false
	res := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if !already {
			already = true
			rt.resolveWith(o, p, arg(args, 0))
		}
		return value.Undefined, nil
	})
	rej := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if !already {
			already = true
			rt.settle(p, pRejected, arg(args, 0))
		}
		return value.Undefined, nil
	})
	return res.Value(), rej.Value()
}

// resolveWith is a promise resolve function's work: o follows x if it's
// a thenable, else is fulfilled with it.
func (rt *Runtime) resolveWith(o *object.Object, p *promise, x value.Value) {
	if p.state != pPending {
		return
	}
	xo := object.Of(x)
	if xo == o {
		rt.settle(p, pRejected, rt.newError("TypeError", "Chaining cycle detected for promise #<Promise>").Value())
		return
	}
	if xo == nil {
		rt.settle(p, pFulfilled, x)
		return
	}
	then, th := rt.Get(x, rt.key("then"))
	if th != nil {
		rt.jobThrow(th)
		rt.settle(p, pRejected, th.Value)
		return
	}
	if fnOfValue(then) == nil {
		rt.settle(p, pFulfilled, x)
		return
	}
	rt.enqueue(func() {
		res, rej := rt.resolvingFunctions(o, p)
		if _, th := rt.Call(then, x, []value.Value{res, rej}); th != nil {
			rt.jobThrow(th)
			rt.Call(rej, value.Undefined, []value.Value{th.Value})
		}
	})
}

// settle fulfills or rejects p with v, queueing its reactions.
func (rt *Runtime) settle(p *promise, state uint8, v value.Value) {
	if p.state != pPending {
		return
	}
	p.state, p.result = state, v
	if state == pRejected && !p.handled && rt.rejectionTracker != nil {
		rt.rejectionTracker(p.obj.Value(), RejectionReject)
	}
	rs := p.reactions
	p.reactions = nil
	for _, r := range rs {
		rt.queueReaction(r, v, state == pRejected)
	}
}

func (rt *Runtime) queueReaction(r reaction, v value.Value, rejected bool) {
	rt.enqueue(func() { rt.reactionJob(r, v, rejected) })
}

// reactionJob is a PromiseReactionJob.
func (rt *Runtime) reactionJob(r reaction, v value.Value, rejected bool) {
	if r.native != nil {
		r.native(rt, v, rejected)
		return
	}
	h := r.onF
	if rejected {
		h = r.onR
	}
	res := v
	var th *Throw
	switch {
	case !h.IsUndefined():
		res, th = rt.Call(h, value.Undefined, []value.Value{v})
		rt.jobThrow(th)
	case rejected:
		th = &Throw{Value: v}
	}
	if r.cap == nil {
		return
	}
	if th != nil {
		rt.jobThrow(rt.capReject(r.cap, th.Value))
	} else {
		rt.jobThrow(rt.capResolve(r.cap, res))
	}
}

// performThen is PerformPromiseThen (or, native set, an await's).
func (rt *Runtime) performThen(o *object.Object, p *promise, onF, onR value.Value, cap *capability, native func(*Runtime, value.Value, bool)) {
	if fnOfValue(onF) == nil {
		onF = value.Undefined
	}
	if fnOfValue(onR) == nil {
		onR = value.Undefined
	}
	r := reaction{cap: cap, onF: onF, onR: onR, native: native}
	if p.state == pRejected && !p.handled && rt.rejectionTracker != nil {
		rt.rejectionTracker(p.obj.Value(), RejectionHandle)
	}
	p.handled = true
	switch p.state {
	case pPending:
		p.reactions = append(p.reactions, r)
	default:
		rt.queueReaction(r, p.result, p.state == pRejected)
	}
}

// newCapability is NewPromiseCapability(C).
func (rt *Runtime) newCapability(C value.Value) (*capability, *Throw) {
	if rt.promiseCtor != nil && fnOfValue(C) == rt.promiseCtor {
		o, p := rt.newPromise(rt.promiseProto)
		return &capability{promise: o.Value(), o: o, p: p}, nil
	}
	cf := fnOfValue(C)
	if cf == nil || !cf.IsConstructor() {
		return nil, rt.typeError("%s is not a constructor", rt.describe(C))
	}
	res, rej := value.Undefined, value.Undefined
	executor := rt.NewNative("", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if !res.IsUndefined() || !rej.IsUndefined() {
			return value.Undefined, rt.typeError("Promise executor has already been invoked with non-undefined arguments")
		}
		res, rej = arg(args, 0), arg(args, 1)
		return value.Undefined, nil
	})
	pv, th := rt.construct(cf, []value.Value{executor.Value()}, &cf.Object)
	if th != nil {
		return nil, th
	}
	if fnOfValue(res) == nil || fnOfValue(rej) == nil {
		return nil, rt.typeError("Promise resolve or reject function is not callable")
	}
	return &capability{promise: pv, resolve: res, reject: rej}, nil
}

func (rt *Runtime) capResolve(c *capability, v value.Value) *Throw {
	if c.o != nil && c.resolve.IsUndefined() {
		if !c.done {
			c.done = true
			rt.resolveWith(c.o, c.p, v)
		}
		return nil
	}
	_, th := rt.Call(c.resolveFn(rt), value.Undefined, []value.Value{v})
	return th
}

func (rt *Runtime) capReject(c *capability, v value.Value) *Throw {
	if c.o != nil && c.reject.IsUndefined() {
		if !c.done {
			c.done = true
			rt.settle(c.p, pRejected, v)
		}
		return nil
	}
	_, th := rt.Call(c.rejectFn(rt), value.Undefined, []value.Value{v})
	return th
}

// resolveFn and rejectFn are c's functions (made for o's if need be).
func (c *capability) resolveFn(rt *Runtime) value.Value {
	if c.resolve.IsUndefined() {
		c.makeFns(rt)
	}
	return c.resolve
}

func (c *capability) rejectFn(rt *Runtime) value.Value {
	if c.reject.IsUndefined() {
		c.makeFns(rt)
	}
	return c.reject
}

func (c *capability) makeFns(rt *Runtime) {
	res := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if !c.done {
			c.done = true
			rt.resolveWith(c.o, c.p, arg(args, 0))
		}
		return value.Undefined, nil
	})
	rej := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if !c.done {
			c.done = true
			rt.settle(c.p, pRejected, arg(args, 0))
		}
		return value.Undefined, nil
	})
	c.resolve, c.reject = res.Value(), rej.Value()
}

// promiseResolve is PromiseResolve(C, x).
func (rt *Runtime) promiseResolve(C, x value.Value) (value.Value, *Throw) {
	if promiseOf(x) != nil {
		xc, th := rt.Get(x, rt.atoms.constructor)
		if th != nil {
			return value.Undefined, th
		}
		if atom.StrictEquals(xc, C) {
			return x, nil
		}
	}
	c, th := rt.newCapability(C)
	if th != nil {
		return value.Undefined, th
	}
	if th := rt.capResolve(c, x); th != nil {
		return value.Undefined, th
	}
	return c.promise, nil
}

// speciesConstructor is SpeciesConstructor(o, def).
func (rt *Runtime) speciesConstructor(o value.Value, def *Function) (value.Value, *Throw) {
	c, th := rt.Get(o, rt.atoms.constructor)
	if th != nil {
		return value.Undefined, th
	}
	if c.IsUndefined() {
		return def.Value(), nil
	}
	if !isObject(c) {
		return value.Undefined, rt.typeError("object.constructor is not an object")
	}
	s, th := rt.Get(c, rt.sym.species.Atom())
	if th != nil {
		return value.Undefined, th
	}
	if s.IsNullish() {
		return def.Value(), nil
	}
	if f := fnOfValue(s); f != nil && f.IsConstructor() {
		return s, nil
	}
	return value.Undefined, rt.typeError("object.constructor[Symbol.species] is not a constructor")
}

// invoke is Invoke(v, name, args).
func (rt *Runtime) invoke(v value.Value, name string, args ...value.Value) (value.Value, *Throw) {
	f, th := rt.Get(v, rt.key(name))
	if th != nil {
		return value.Undefined, th
	}
	return rt.Call(f, v, args)
}

func (rt *Runtime) setupPromise() {
	pp := object.New(rt.Realm, rt.ObjectProto)
	rt.promiseProto = pp
	ctor := func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		ex := arg(args, 0)
		if fnOfValue(ex) == nil {
			return value.Undefined, rt.typeError("Promise resolver %s is not a function", rt.shown(ex))
		}
		proto, th := rt.protoFromConstructor(nt, rt.promiseProto)
		if th != nil {
			return value.Undefined, th
		}
		o, p := rt.newPromise(proto)
		res, rej := rt.resolvingFunctions(o, p)
		if _, th := rt.Call(ex, value.Undefined, []value.Value{res, rej}); th != nil {
			if th.uncatchable {
				return value.Undefined, th
			}
			rt.Call(rej, value.Undefined, []value.Value{th.Value})
		}
		return o.Value(), nil
	}
	P := rt.ctorGlobal("Promise", 1, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Promise constructor cannot be invoked without 'new'")
	}, ctor, pp)
	rt.promiseCtor = P
	rt.tag(pp, "Promise")
	rt.getter(&P.Object, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})

	thisPromise := func(rt *Runtime, this value.Value, m string) (*promise, *Throw) {
		if p := promiseOf(this); p != nil {
			return p, nil
		}
		return nil, rt.typeError("Method Promise.prototype.%s called on incompatible receiver %s", m, rt.shown(this))
	}
	rt.method(pp, "then", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		p, th := thisPromise(rt, this, "then")
		if th != nil {
			return value.Undefined, th
		}
		C, th := rt.speciesConstructor(this, P)
		if th != nil {
			return value.Undefined, th
		}
		c, th := rt.newCapability(C)
		if th != nil {
			return value.Undefined, th
		}
		rt.performThen(object.Of(this), p, arg(args, 0), arg(args, 1), c, nil)
		return c.promise, nil
	})
	rt.method(pp, "catch", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.invoke(this, "then", value.Undefined, arg(args, 0))
	})
	rt.method(pp, "finally", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if !isObject(this) {
			return value.Undefined, rt.typeError("Method Promise.prototype.finally called on incompatible receiver %s", rt.shown(this))
		}
		C, th := rt.speciesConstructor(this, P)
		if th != nil {
			return value.Undefined, th
		}
		onFinally := arg(args, 0)
		if fnOfValue(onFinally) == nil {
			return rt.invoke(this, "then", onFinally, onFinally)
		}
		after := func(rt *Runtime, settle Native) (value.Value, *Throw) {
			r, th := rt.Call(onFinally, value.Undefined, nil)
			if th != nil {
				return value.Undefined, th
			}
			p, th := rt.promiseResolve(C, r)
			if th != nil {
				return value.Undefined, th
			}
			return rt.invoke(p, "then", rt.NewNative("", 0, settle).Value())
		}
		thenF := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, a []value.Value) (value.Value, *Throw) {
			v := arg(a, 0)
			return after(rt, func(*Runtime, value.Value, []value.Value) (value.Value, *Throw) { return v, nil })
		})
		catchF := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, a []value.Value) (value.Value, *Throw) {
			v := arg(a, 0)
			return after(rt, func(*Runtime, value.Value, []value.Value) (value.Value, *Throw) {
				return value.Undefined, &Throw{Value: v}
			})
		})
		return rt.invoke(this, "then", thenF.Value(), catchF.Value())
	})

	rt.method(&P.Object, "resolve", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if !isObject(this) {
			return value.Undefined, rt.typeError("PromiseResolve called on non-object")
		}
		return rt.promiseResolve(this, arg(args, 0))
	})
	rt.method(&P.Object, "reject", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		c, th := rt.newCapability(this)
		if th != nil {
			return value.Undefined, th
		}
		if th := rt.capReject(c, arg(args, 0)); th != nil {
			return value.Undefined, th
		}
		return c.promise, nil
	})
	rt.method(&P.Object, "withResolvers", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		c, th := rt.newCapability(this)
		if th != nil {
			return value.Undefined, th
		}
		o := rt.NewObject()
		createDataProperty(o, rt.key("promise"), c.promise)
		createDataProperty(o, rt.key("resolve"), c.resolveFn(rt))
		createDataProperty(o, rt.key("reject"), c.rejectFn(rt))
		return o.Value(), nil
	})
	rt.method(&P.Object, "try", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if !isObject(this) {
			return value.Undefined, rt.typeError("Promise.try called on non-object")
		}
		c, th := rt.newCapability(this)
		if th != nil {
			return value.Undefined, th
		}
		var rest []value.Value
		if len(args) > 1 {
			rest = args[1:]
		}
		r, th := rt.Call(arg(args, 0), value.Undefined, rest)
		if th != nil {
			if th.uncatchable {
				return value.Undefined, th
			}
			th = rt.capReject(c, th.Value)
		} else {
			th = rt.capResolve(c, r)
		}
		if th != nil {
			return value.Undefined, th
		}
		return c.promise, nil
	})
	for i, name := range []string{"all", "allSettled", "any", "race"} {
		kind := i
		rt.method(&P.Object, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			return rt.combinator(this, arg(args, 0), kind)
		})
	}
	// %AsyncFunction%
	afp := object.New(rt.Realm, rt.FunctionProto)
	rt.asyncFnProto = afp
	rt.tag(afp, "AsyncFunction")
	af := rt.NewNativeCtor("AsyncFunction", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.newFunction(args, 2, nil)
	}, func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
		return rt.newFunction(args, 2, newTarget)
	}, nil)
	af.SetProto(&rt.functionCtor.Object)
	af.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: afp.Value()})
	afp.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: af.Value(), Flags: object.Configurable})
	rt.asyncFnShape = rt.Realm.RootShape(afp).WithProperty(rt.atoms.length, object.Configurable).WithProperty(rt.atoms.name, object.Configurable)
}

// combinator is Promise.all (kind 0), allSettled (1), any (2) or race
// (3) on iterable, with constructor C.
func (rt *Runtime) combinator(C, iterable value.Value, kind int) (value.Value, *Throw) {
	c, th := rt.newCapability(C)
	if th != nil {
		return value.Undefined, th
	}
	reject := func(th *Throw) (value.Value, *Throw) {
		if th.uncatchable {
			return value.Undefined, th
		}
		if th := rt.capReject(c, th.Value); th != nil {
			return value.Undefined, th
		}
		return c.promise, nil
	}
	resolveM, th := rt.Get(C, rt.key("resolve"))
	if th == nil && fnOfValue(resolveM) == nil {
		th = rt.typeError("Promise resolve is not a function")
	}
	if th != nil {
		return reject(th)
	}
	it, next, th := rt.getIterator(iterable)
	if th != nil {
		return reject(th)
	}
	var values []value.Value // (all, allSettled: results; any: errors)
	remaining := 1
	finish := func() *Throw {
		arr := rt.NewArray(values).Value()
		if kind == 2 {
			e := rt.newError("AggregateError", "All promises were rejected")
			e.SetProto(rt.errorProtos["AggregateError"])
			e.DefineOwnProperty(rt.key("errors"), object.Property{Value: arr, Flags: object.Writable | object.Configurable})
			return rt.capReject(c, e.Value())
		}
		return rt.capResolve(c, arr)
	}
	for index := 0; ; index++ {
		v, done, th := rt.iterStep(it, next)
		if th != nil {
			return reject(th)
		}
		if done {
			remaining--
			if remaining == 0 && kind != 3 {
				if th := finish(); th != nil {
					return reject(th)
				}
			}
			return c.promise, nil
		}
		np, th := rt.Call(resolveM, C, []value.Value{v})
		if th != nil {
			rt.iterClose(it, true)
			return reject(th)
		}
		var onF, onR value.Value
		if kind == 3 {
			onF, onR = c.resolveFn(rt), c.rejectFn(rt)
		} else {
			values = append(values, value.Undefined)
			i := index
			called := false
			element := func(f func(value.Value) value.Value) value.Value {
				e := rt.NewNative("", 1, func(rt *Runtime, _ value.Value, a []value.Value) (value.Value, *Throw) {
					if called {
						return value.Undefined, nil
					}
					called = true
					values[i] = f(arg(a, 0))
					if remaining--; remaining == 0 {
						return value.Undefined, finish()
					}
					return value.Undefined, nil
				})
				e.alt.elem = &combiElem{kind: [...]string{"all", "allSettled", "any"}[kind], index: i, cap: c}
				return e.Value()
			}
			settled := func(status, key string) func(value.Value) value.Value {
				return func(x value.Value) value.Value {
					o := rt.NewObject()
					createDataProperty(o, rt.key("status"), atom.New(status).Value())
					createDataProperty(o, rt.key(key), x)
					return o.Value()
				}
			}
			id := func(x value.Value) value.Value { return x }
			switch kind {
			case 0:
				onF, onR = element(id), c.rejectFn(rt)
			case 1:
				onF, onR = element(settled("fulfilled", "value")), element(settled("rejected", "reason"))
			case 2:
				onF, onR = c.resolveFn(rt), element(id)
			}
			remaining++
		}
		if _, th := rt.invoke(np, "then", onF, onR); th != nil {
			rt.iterClose(it, true)
			return reject(th)
		}
	}
}

func (rt *Runtime) setupAggregateError(errCtor *Function) {
	ep := rt.errorProtos["Error"]
	proto := object.New(rt.Realm, ep)
	rt.errorProtos["AggregateError"] = proto
	ctor := func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		o, th := rt.ordinaryCreateFromConstructor(nt, proto)
		if th != nil {
			return value.Undefined, th
		}
		rt.newErrorTag(o)
		if m := arg(args, 1); !m.IsUndefined() {
			s, th := rt.ToString(m)
			if th != nil {
				return value.Undefined, th
			}
			o.DefineOwnProperty(rt.atoms.message, object.Property{Value: s.Value(), Flags: object.Writable | object.Configurable})
		}
		if th := rt.installErrorCause(o, arg(args, 2)); th != nil {
			return value.Undefined, th
		}
		errs, th := rt.iterableToList(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		o.DefineOwnProperty(rt.key("errors"), object.Property{Value: rt.NewArray(errs).Value(), Flags: object.Writable | object.Configurable})
		return o.Value(), nil
	}
	var self *Function
	self = rt.ctorGlobal("AggregateError", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return ctor(rt, args, &self.Object)
	}, ctor, proto)
	self.SetProto(&errCtor.Object)
	rt.hidden(proto, "name", atom.New("AggregateError").Value())
	rt.hidden(proto, "message", atom.Empty.Value())
}

// installErrorCause is InstallErrorCause(o, options).
func (rt *Runtime) installErrorCause(o *object.Object, opts value.Value) *Throw {
	if !isObject(opts) {
		return nil
	}
	has, th := rt.hasProperty(object.Of(opts), rt.key("cause"))
	if th != nil || !has {
		return th
	}
	cv, th := rt.Get(opts, rt.key("cause"))
	if th != nil {
		return th
	}
	o.DefineOwnProperty(rt.key("cause"), object.Property{Value: cv, Flags: object.Writable | object.Configurable})
	return nil
}

// iterableToList is the values of iterable v.
func (rt *Runtime) iterableToList(v value.Value) ([]value.Value, *Throw) {
	it, next, th := rt.getIterator(v)
	if th != nil {
		return nil, th
	}
	var out []value.Value
	for {
		x, done, th := rt.iterStep(it, next)
		if th != nil {
			return nil, th
		}
		if done {
			return out, nil
		}
		out = append(out, x)
	}
}
