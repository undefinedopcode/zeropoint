package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Async generators and async iteration.
//
// An async generator's next, throw and return calls queue requests,
// each with a promise. It runs one at a time: a yield settles the first
// request's promise (and goes on with the next request if there is
// one), an await suspends it till the awaited promise settles, and its
// end settles the rest.

// genAwaitReturn: an async generator that's finished (or not started)
// awaiting a return()'s value.
const genAwaitReturn uint8 = 4

type agRequest struct {
	mode int32 // 0 next, 1 throw, 2 return
	v    value.Value
	cap  *capability
}

// agEnqueue is an async generator's next, throw or return.
func (rt *Runtime) agEnqueue(this value.Value, mode int32, v value.Value) (value.Value, *Throw) {
	c, _ := rt.newCapability(rt.promiseCtor.Value())
	g := genOf(this)
	if g == nil || !g.async {
		rt.capReject(c, rt.newError("TypeError", [...]string{"next", "throw", "return"}[mode]+" called on an object that isn't an async generator").Value())
		return c.promise, nil
	}
	switch mode {
	case 0:
		if g.state == genDone {
			rt.capResolve(c, rt.iterResult(value.Undefined, true).Value())
			return c.promise, nil
		}
	case 1:
		if g.state == genStart {
			g.state, g.saved = genDone, nil
		}
		if g.state == genDone {
			rt.capReject(c, v)
			return c.promise, nil
		}
	}
	g.queue = append(g.queue, agRequest{mode, v, c})
	switch {
	case mode == 2 && (g.state == genStart || g.state == genDone):
		g.state, g.saved = genAwaitReturn, nil
		rt.agAwaitReturn(g)
	case g.state == genStart || g.state == genYield:
		rt.agResume(g, mode, v)
	}
	return c.promise, nil
}

// agResume resumes g at its start or a yield; a return awaits its value
// first.
func (rt *Runtime) agResume(g *generator, mode int32, v value.Value) {
	g.state = genRunning
	if mode != 2 {
		rt.agStep(g, mode, v)
		return
	}
	p, th := rt.promiseResolve(rt.promiseCtor.Value(), v)
	if th != nil {
		rt.agStep(g, 1, th.Value)
		return
	}
	rt.performThen(object.Of(p), promiseOf(p), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
		if rejected {
			rt.agStep(g, 1, x)
		} else {
			rt.agStep(g, 2, x)
		}
	})
}

// agStep runs g resumed with mode and v till it awaits, yields to no
// waiting request, or ends.
func (rt *Runtime) agStep(g *generator, mode int32, v value.Value) {
	if id := g.fn.code.Realm; id != rt.realmID {
		defer rt.switchRealm(rt.switchRealm(id))
	}
	for {
		r, suspended, th := rt.runGen(g, mode, v)
		switch {
		case th != nil:
			rt.jobThrow(th)
			g.state = genDone
			rt.agComplete(g, 1, th.Value, true)
			rt.agDrain(g)
			return
		case !suspended:
			g.state = genDone
			rt.agComplete(g, 0, r, true)
			rt.agDrain(g)
			return
		case g.kind == 2:
			g.state = genRunning
			p, th := rt.promiseResolve(rt.promiseCtor.Value(), r)
			if th != nil {
				mode, v = 1, th.Value
				continue
			}
			rt.performThen(object.Of(p), promiseOf(p), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
				if rejected {
					rt.agStep(g, 1, x)
				} else {
					rt.agStep(g, 0, x)
				}
			})
			return
		}
		// (a yield)
		rt.agComplete(g, 0, r, false)
		if len(g.queue) == 0 {
			return // (suspended at the yield)
		}
		next := g.queue[0]
		if next.mode == 2 {
			rt.agResume(g, 2, next.v)
			return
		}
		g.state = genRunning
		mode, v = next.mode, next.v
	}
}

// agComplete settles g's first request: a throw (mode 1) rejects it,
// else it's fulfilled with an iterator result.
func (rt *Runtime) agComplete(g *generator, mode int32, v value.Value, done bool) {
	req := g.queue[0]
	g.queue = g.queue[1:]
	if mode == 1 {
		rt.capReject(req.cap, v)
	} else {
		rt.capResolve(req.cap, rt.iterResult(v, done).Value())
	}
}

// agDrain settles a finished g's waiting requests.
func (rt *Runtime) agDrain(g *generator) {
	g.saved = nil
	for len(g.queue) > 0 {
		next := g.queue[0]
		switch next.mode {
		case 2:
			g.state = genAwaitReturn
			rt.agAwaitReturn(g)
			return
		case 1:
			rt.agComplete(g, 1, next.v, true)
		default:
			rt.agComplete(g, 0, value.Undefined, true)
		}
	}
	g.state = genDone
}

// agAwaitReturn settles a finished g's first request, a return, with
// its value once that settles.
func (rt *Runtime) agAwaitReturn(g *generator) {
	next := g.queue[0]
	p, th := rt.promiseResolve(rt.promiseCtor.Value(), next.v)
	if th != nil {
		g.state = genDone
		rt.agComplete(g, 1, th.Value, true)
		rt.agDrain(g)
		return
	}
	rt.performThen(object.Of(p), promiseOf(p), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
		g.state = genDone
		if rejected {
			rt.agComplete(g, 1, x, true)
		} else {
			rt.agComplete(g, 0, x, true)
		}
		rt.agDrain(g)
	})
}

// getAsyncIterator is GetIterator(v, async): its Symbol.asyncIterator
// method's, or its sync iterator wrapped.
func (rt *Runtime) getAsyncIterator(v value.Value) (value.Value, value.Value, *Throw) {
	m, th := rt.getMethodSym(v, rt.sym.asyncIterator.Atom())
	if th != nil {
		return value.Undefined, value.Undefined, th
	}
	if m.IsUndefined() {
		it, next, th := rt.getIterator(v)
		if th != nil {
			return value.Undefined, value.Undefined, th
		}
		o := object.New(rt.Realm, rt.asyncFromSyncProto)
		o.SetHost(&syncIterRec{it, next})
		an, th := rt.Get(o.Value(), rt.key("next"))
		return o.Value(), an, th
	}
	it, th := rt.Call(m, v, nil)
	if th != nil {
		return value.Undefined, value.Undefined, th
	}
	if !isObject(it) {
		return value.Undefined, value.Undefined, rt.typeError("Result of the Symbol.asyncIterator method is not an object")
	}
	next, th := rt.Get(it, rt.key("next"))
	return it, next, th
}

// getMethodSym is GetMethod(v, key).
func (rt *Runtime) getMethodSym(v value.Value, key atom.Atom) (value.Value, *Throw) {
	if v.IsNullish() {
		return value.Undefined, rt.typeError("%s is not async iterable", rt.describe(v))
	}
	m, th := rt.Get(v, key)
	if th != nil || m.IsNullish() {
		return value.Undefined, th
	}
	if fnOfValue(m) == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(m))
	}
	return m, nil
}

type syncIterRec struct{ it, next value.Value }

// iterResultOp is OpIterResult.
func (rt *Runtime) iterResultOp(r value.Value, itReg uint32, done int32, valueWhenDone bool) (value.Value, int32, *Throw) {
	if !isObject(r) {
		return value.Hole, -1, rt.typeError("Iterator result %s is not an object", rt.describe(r))
	}
	d, th := rt.Get(r, rt.key("done"))
	if th != nil {
		return value.Hole, -1, th
	}
	if truthy(d) {
		rt.setReg(itReg, value.Undefined)
		if !valueWhenDone {
			return value.Undefined, done, nil
		}
		v, th := rt.Get(r, rt.key("value"))
		if th != nil {
			return value.Hole, -1, th
		}
		return v, done, nil
	}
	v, th := rt.Get(r, rt.key("value"))
	if th != nil {
		return value.Hole, -1, th
	}
	return v, -1, nil
}

// asyncCloseOp is OpAsyncClose: the result of it's return(), or a jump
// to skip if there's none (or, quietly, an error).
func (rt *Runtime) asyncCloseOp(it value.Value, quiet bool, skip int32) (value.Value, int32, *Throw) {
	if it.IsUndefined() {
		return value.Hole, skip, nil
	}
	m, th := rt.getMethod(it, "return")
	if th == nil && !m.IsUndefined() {
		var r value.Value
		if r, th = rt.Call(m, it, nil); th == nil {
			return r, -1, nil
		}
	}
	if th != nil && (!quiet || th.uncatchable) {
		return value.Hole, -1, th
	}
	return value.Hole, skip, nil
}

// delegateAsync is OpDelegateA: an async yield* step's call.
func (rt *Runtime) delegateAsync(it, next value.Value, mode int32, v value.Value, noReturn, noThrow int32) (value.Value, int32, *Throw) {
	switch mode {
	case 1:
		m, th := rt.getMethod(it, "throw")
		if th != nil {
			return value.Hole, -1, th
		}
		if m.IsUndefined() {
			rm, th := rt.getMethod(it, "return")
			if th != nil {
				return value.Hole, -1, th
			}
			if rm.IsUndefined() {
				return value.Undefined, noThrow, nil
			}
			r, th := rt.Call(rm, it, nil)
			if th != nil {
				return value.Hole, -1, th
			}
			return r, noThrow, nil
		}
		r, th := rt.Call(m, it, []value.Value{v})
		return r, -1, th
	case 2:
		m, th := rt.getMethod(it, "return")
		if th != nil {
			return value.Hole, -1, th
		}
		if m.IsUndefined() {
			return v, noReturn, nil
		}
		r, th := rt.Call(m, it, []value.Value{v})
		return r, -1, th
	}
	r, th := rt.Call(next, it, []value.Value{v})
	return r, -1, th
}

// asyncFromSync is an async-from-sync iterator's next (0), throw (1)
// or return (2).
func (rt *Runtime) asyncFromSync(this value.Value, mode int32, args []value.Value) (value.Value, *Throw) {
	c, _ := rt.newCapability(rt.promiseCtor.Value())
	rec, _ := object.Of(this).Host().(*syncIterRec)
	reject := func(th *Throw) (value.Value, *Throw) {
		if th.uncatchable {
			return value.Undefined, th
		}
		rt.capReject(c, th.Value)
		return c.promise, nil
	}
	var r value.Value
	var th *Throw
	closeOnRejection := true
	switch mode {
	case 0:
		r, th = rt.Call(rec.next, rec.it, args[:min(len(args), 1)])
	case 1:
		var m value.Value
		if m, th = rt.getMethod(rec.it, "throw"); th == nil {
			if m.IsUndefined() {
				if th := rt.iterClose(rec.it, false); th != nil {
					return reject(th)
				}
				return reject(rt.typeError("The iterator does not provide a 'throw' method"))
			}
			r, th = rt.Call(m, rec.it, args[:min(len(args), 1)])
		}
	case 2:
		closeOnRejection = false
		var m value.Value
		if m, th = rt.getMethod(rec.it, "return"); th == nil {
			if m.IsUndefined() {
				rt.capResolve(c, rt.iterResult(arg(args, 0), true).Value())
				return c.promise, nil
			}
			r, th = rt.Call(m, rec.it, args[:min(len(args), 1)])
		}
	}
	if th != nil {
		return reject(th)
	}
	if !isObject(r) {
		return reject(rt.typeError("Iterator result %s is not an object", rt.describe(r)))
	}
	d, th := rt.Get(r, rt.key("done"))
	if th != nil {
		return reject(th)
	}
	done := truthy(d)
	v, th := rt.Get(r, rt.key("value"))
	if th != nil {
		return reject(th)
	}
	w, th := rt.promiseResolve(rt.promiseCtor.Value(), v)
	if th != nil {
		if !done && closeOnRejection {
			rt.iterClose(rec.it, true)
		}
		return reject(th)
	}
	rt.performThen(object.Of(w), promiseOf(w), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
		if !rejected {
			rt.capResolve(c, rt.iterResult(x, done).Value())
			return
		}
		if !done && closeOnRejection {
			rt.jobThrow(rt.iterClose(rec.it, true))
		}
		rt.capReject(c, x)
	})
	return c.promise, nil
}

func (rt *Runtime) setupAsyncGenerators() {
	// %AsyncIteratorPrototype%
	aip := object.New(rt.Realm, rt.ObjectProto)
	rt.symMethod(aip, rt.sym.asyncIterator, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	rt.symMethod(aip, rt.sym.asyncDispose, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return rt.asyncIterDispose(this)
	})

	// %AsyncGeneratorFunction.prototype% and %AsyncGeneratorPrototype%
	afp := object.New(rt.Realm, rt.FunctionProto)
	agp := object.New(rt.Realm, aip)
	rt.agFnProto, rt.asyncGenProto = afp, agp
	afp.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: agp.Value(), Flags: object.Configurable})
	agp.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: afp.Value(), Flags: object.Configurable})
	rt.tag(afp, "AsyncGeneratorFunction")
	rt.tag(agp, "AsyncGenerator")
	for i, name := range []string{"next", "throw", "return"} {
		mode := int32(i)
		rt.method(agp, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			return rt.agEnqueue(this, mode, arg(args, 0))
		})
	}
	agf := rt.NewNativeCtor("AsyncGeneratorFunction", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.newFunction(args, 3, nil)
	}, func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
		return rt.newFunction(args, 3, newTarget)
	}, nil)
	agf.SetProto(&rt.functionCtor.Object)
	agf.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: afp.Value()})
	afp.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: agf.Value(), Flags: object.Configurable})
	rt.agFnShape = rt.Realm.RootShape(afp).WithProperty(rt.atoms.length, object.Configurable).WithProperty(rt.atoms.name, object.Configurable).WithProperty(rt.atoms.prototype, object.Writable)

	// %AsyncFromSyncIteratorPrototype%
	asp := object.New(rt.Realm, aip)
	rt.asyncFromSyncProto = asp
	for i, name := range []string{"next", "throw", "return"} {
		mode := int32(i)
		rt.method(asp, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			return rt.asyncFromSync(this, mode, args)
		})
	}
}
