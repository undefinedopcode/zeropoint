package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Explicit resource management: using and await using declarations,
// DisposableStack, AsyncDisposableStack and SuppressedError.

// disposer is a DisposeCapability: what a scope with using declarations
// (or a DisposableStack) has to dispose of, the last first.
type disposer struct {
	res []resource
	// needsAwait: there was an await using of null, which waits a turn
	// if nothing else has (hasAwaited).
	needsAwait, hasAwaited bool
}

// resource is a value to dispose of.
type resource struct {
	v, method value.Value // (method undefined: an await using's null)
	async     bool
	call      uint8
}

// How a resource's method is called.
const (
	callThis  uint8 = iota // v.method()
	callSync               // (an await using's with only a Symbol.dispose) v.method(), its result not waited for
	callAdopt              // method(v)
	callDefer              // method()
)

// addResource is AddDisposableResource(d, v, async).
func (rt *Runtime) addResource(d *disposer, v value.Value, async bool) *Throw {
	if v.IsNullish() {
		if async {
			d.res = append(d.res, resource{v: value.Undefined, method: value.Undefined, async: true})
		}
		return nil
	}
	if !isObject(v) {
		return rt.typeError("An object is expected with `using` declarations")
	}
	r := resource{v: v, async: async}
	key := rt.sym.dispose
	var m value.Value
	var th *Throw
	if async {
		if m, th = rt.Get(v, rt.sym.asyncDispose.Atom()); th != nil {
			return th
		}
		if m.IsNullish() {
			r.call = callSync
		} else {
			key = rt.sym.asyncDispose
		}
	}
	if m.IsNullish() {
		if m, th = rt.Get(v, key.Atom()); th != nil {
			return th
		}
	}
	if fnOfValue(m) == nil {
		return rt.typeError("%s is not a function", rt.shown(key.Value()))
	}
	r.method = m
	d.res = append(d.res, r)
	return nil
}

// completion is how what's being disposed of ended: with a throw, or not.
type completion struct {
	thrown bool
	err    value.Value
}

// suppress makes e, thrown by a disposal, the completion's error: one
// it already had is suppressed by it.
func (rt *Runtime) suppress(c *completion, e value.Value) {
	if c.thrown {
		s := rt.newError("SuppressedError", "An error was suppressed during disposal")
		rt.hidden(s, "error", e)
		rt.hidden(s, "suppressed", c.err)
		e = s.Value()
	}
	c.thrown, c.err = true, e
}

// disposeSome runs d's disposals (DisposeResources) up to one that's to
// be waited for: a promise (or any value) to await, before it's called
// again. It throws only what can't be caught.
func (rt *Runtime) disposeSome(d *disposer, c *completion) (wait value.Value, pending bool, th *Throw) {
	for n := len(d.res) - 1; n >= 0; n = len(d.res) - 1 {
		r := d.res[n]
		if !r.async && d.needsAwait && !d.hasAwaited {
			d.needsAwait = false
			return value.Undefined, true, nil
		}
		d.res[n] = resource{}
		d.res = d.res[:n]
		if r.method.IsUndefined() {
			d.needsAwait = true
			continue
		}
		this, args := r.v, []value.Value(nil)
		switch r.call {
		case callAdopt:
			this, args = value.Undefined, []value.Value{r.v}
		case callDefer:
			this = value.Undefined
		}
		x, th := rt.Call(r.method, this, args)
		if th != nil && th.uncatchable {
			return value.Undefined, false, th
		}
		switch {
		case r.async && r.call == callSync:
			// (as if it were an async function's: a throw's waited for too)
			x = value.Undefined
			if th != nil {
				o, p := rt.newPromise(rt.promiseProto)
				rt.settle(p, pRejected, th.Value)
				x = o.Value()
			}
		case th != nil:
			rt.suppress(c, th.Value)
			continue
		case !r.async:
			continue
		}
		d.hasAwaited = true
		return x, true, nil
	}
	if d.needsAwait && !d.hasAwaited {
		d.needsAwait = false
		return value.Undefined, true, nil
	}
	return value.Undefined, false, nil
}

// disposerAt is the disposer in a frame's register (nil: nothing's been
// added). It's in an object of its own, that no script sees.
func disposerAt(v value.Value) *disposer {
	if o := object.Of(v); o != nil {
		d, _ := o.Host().(*disposer)
		return d
	}
	return nil
}

// usingOp is OpUsing.
func (rt *Runtime) usingOp(v, stack value.Value, reg uint32, async bool) *Throw {
	if v.IsNullish() && !async {
		return nil
	}
	d := disposerAt(stack)
	if d == nil {
		d = &disposer{}
		o := object.New(rt.Realm, nil)
		o.SetHost(d)
		rt.setReg(reg, o.Value())
	}
	return rt.addResource(d, v, async)
}

// disposeOp is OpDispose: the disposals of the scope whose registers
// start at base (its disposer, then how it ended: a kind, 1 for a throw,
// and a value), up to one to await.
func (rt *Runtime) disposeOp(base uint32, stack, kind, val value.Value) (value.Value, bool, *Throw) {
	d := disposerAt(stack)
	if d == nil {
		return value.Undefined, false, nil
	}
	c := completion{thrown: kind.IsInt() && kind.AsInt() == 1, err: val}
	wait, pending, th := rt.disposeSome(d, &c)
	if c.thrown {
		rt.setReg(base+1, value.Int(1))
		rt.setReg(base+2, c.err)
	}
	return wait, pending, th
}

// disposeErrOp is OpDisposeErr: an awaited disposal was rejected.
func (rt *Runtime) disposeErrOp(base uint32, e, kind, val value.Value) {
	c := completion{thrown: kind.IsInt() && kind.AsInt() == 1, err: val}
	rt.suppress(&c, e)
	rt.setReg(base+1, value.Int(1))
	rt.setReg(base+2, c.err)
}

// disposeAsync disposes of d, then settles c: with undefined, or the
// error there was.
func (rt *Runtime) disposeAsync(d *disposer, c *capability) *Throw {
	var end completion
	var run func() *Throw
	run = func() *Throw {
		for {
			wait, pending, th := rt.disposeSome(d, &end)
			if th != nil {
				return th
			}
			if !pending {
				break
			}
			w, th := rt.promiseResolve(rt.promiseCtor.Value(), wait)
			if th != nil {
				if th.uncatchable {
					return th
				}
				rt.suppress(&end, th.Value)
				continue
			}
			rt.performThen(object.Of(w), promiseOf(w), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
				if rejected {
					rt.suppress(&end, x)
				}
				rt.jobThrow(run())
			})
			return nil
		}
		if end.thrown {
			return rt.capReject(c, end.err)
		}
		return rt.capResolve(c, value.Undefined)
	}
	return run()
}

// disposableStack is a DisposableStack's state, or an
// AsyncDisposableStack's.
type disposableStack struct {
	d        disposer
	async    bool
	disposed bool
}

func (rt *Runtime) setupDispose(errCtor *Function) {
	rt.setupSuppressedError(errCtor)
	rt.setupDisposableStack("DisposableStack", false)
	rt.setupDisposableStack("AsyncDisposableStack", true)
}

func (rt *Runtime) setupDisposableStack(name string, async bool) {
	proto := rt.NewObject()
	rt.ctorGlobal(name, 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor %s requires 'new'", name)
	}, func(rt *Runtime, _ []value.Value, nt *object.Object) (value.Value, *Throw) {
		o, th := rt.ordinaryCreateFromConstructor(nt, proto)
		if th != nil {
			return value.Undefined, th
		}
		o.SetHost(&disposableStack{async: async})
		return o.Value(), nil
	}, proto)
	stackOf := func(this value.Value) *disposableStack {
		if o := object.Of(this); o != nil {
			if s, ok := o.Host().(*disposableStack); ok && s.async == async {
				return s
			}
		}
		return nil
	}
	receiver := func(rt *Runtime, this value.Value, m string) (*disposableStack, *Throw) {
		s := stackOf(this)
		if s == nil {
			return nil, rt.typeError("Method %s called on incompatible receiver %s", m, rt.shown(this))
		}
		return s, nil
	}
	// live defines a method for a stack that's not been disposed of.
	live := func(m string, length int, f func(rt *Runtime, s *disposableStack, args []value.Value) (value.Value, *Throw)) {
		full := name + ".prototype." + m
		rt.method(proto, m, length, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			s, th := receiver(rt, this, full)
			if th != nil {
				return value.Undefined, th
			}
			if s.disposed {
				return value.Undefined, rt.referenceError("Cannot call %s on an already-disposed DisposableStack", full)
			}
			return f(rt, s, args)
		})
	}
	live("use", 1, func(rt *Runtime, s *disposableStack, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		return v, rt.addResource(&s.d, v, async)
	})
	var dispose *Function
	if async {
		dispose = rt.method(proto, "disposeAsync", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			c, th := rt.newCapability(rt.promiseCtor.Value())
			if th != nil {
				return value.Undefined, th
			}
			s := stackOf(this)
			switch {
			case s == nil:
				th = rt.capReject(c, rt.typeError("Receiver is not an %s", name).Value)
			case s.disposed:
				th = rt.capResolve(c, value.Undefined)
			default:
				s.disposed = true
				th = rt.disposeAsync(&s.d, c)
			}
			return c.promise, th
		})
	} else {
		dispose = rt.method(proto, "dispose", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			s, th := receiver(rt, this, name+".prototype.dispose")
			if th != nil || s.disposed {
				return value.Undefined, th
			}
			s.disposed = true
			var c completion
			if _, _, th := rt.disposeSome(&s.d, &c); th != nil {
				return value.Undefined, th
			}
			if c.thrown {
				return value.Undefined, &Throw{Value: c.err}
			}
			return value.Undefined, nil
		})
	}
	live("adopt", 2, func(rt *Runtime, s *disposableStack, args []value.Value) (value.Value, *Throw) {
		v, f := arg(args, 0), arg(args, 1)
		if fnOfValue(f) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shown(f))
		}
		s.d.res = append(s.d.res, resource{v: v, method: f, async: async, call: callAdopt})
		return v, nil
	})
	live("defer", 1, func(rt *Runtime, s *disposableStack, args []value.Value) (value.Value, *Throw) {
		f := arg(args, 0)
		if fnOfValue(f) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shown(f))
		}
		s.d.res = append(s.d.res, resource{method: f, async: async, call: callDefer})
		return value.Undefined, nil
	})
	live("move", 0, func(rt *Runtime, s *disposableStack, _ []value.Value) (value.Value, *Throw) {
		o := object.New(rt.Realm, proto)
		o.SetHost(&disposableStack{d: s.d, async: async})
		s.d, s.disposed = disposer{}, true
		return o.Value(), nil
	})
	rt.getter(proto, rt.key("disposed"), "disposed", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		s, th := receiver(rt, this, "get "+name+".prototype.disposed")
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(s.disposed), nil
	})
	sym := rt.sym.dispose
	if async {
		sym = rt.sym.asyncDispose
	}
	proto.DefineOwnProperty(sym.Atom(), object.Property{Value: dispose.Value(), Flags: object.Writable | object.Configurable})
	rt.tag(proto, name)
}

func (rt *Runtime) setupSuppressedError(errCtor *Function) {
	proto := object.New(rt.Realm, rt.errorProtos["Error"])
	rt.errorProtos["SuppressedError"] = proto
	ctor := func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		o, th := rt.ordinaryCreateFromConstructor(nt, proto)
		if th != nil {
			return value.Undefined, th
		}
		rt.newErrorTag(o)
		if m := arg(args, 2); !m.IsUndefined() {
			s, th := rt.ToString(m)
			if th != nil {
				return value.Undefined, th
			}
			o.DefineOwnProperty(rt.atoms.message, object.Property{Value: s.Value(), Flags: object.Writable | object.Configurable})
		}
		rt.hidden(o, "error", arg(args, 0))
		rt.hidden(o, "suppressed", arg(args, 1))
		return o.Value(), nil
	}
	var self *Function
	self = rt.ctorGlobal("SuppressedError", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return ctor(rt, args, &self.Object)
	}, ctor, proto)
	self.SetProto(&errCtor.Object)
	rt.hidden(proto, "name", atom.New("SuppressedError").Value())
	rt.hidden(proto, "message", atom.Empty.Value())
}

// asyncIterDispose is %AsyncIteratorPrototype%[Symbol.asyncDispose]:
// the iterator's return(), waited for.
func (rt *Runtime) asyncIterDispose(this value.Value) (value.Value, *Throw) {
	c, th := rt.newCapability(rt.promiseCtor.Value())
	if th != nil {
		return value.Undefined, th
	}
	reject := func(th *Throw) (value.Value, *Throw) {
		if th.uncatchable {
			return value.Undefined, th
		}
		return c.promise, rt.capReject(c, th.Value)
	}
	m, th := rt.getMethod(this, "return")
	if th != nil {
		return reject(th)
	}
	if m.IsUndefined() {
		return c.promise, rt.capResolve(c, value.Undefined)
	}
	x, th := rt.Call(m, this, []value.Value{value.Undefined})
	if th != nil {
		return reject(th)
	}
	w, th := rt.promiseResolve(rt.promiseCtor.Value(), x)
	if th != nil {
		return reject(th)
	}
	rt.performThen(object.Of(w), promiseOf(w), value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
		if rejected {
			rt.jobThrow(rt.capReject(c, x))
		} else {
			rt.jobThrow(rt.capResolve(c, value.Undefined))
		}
	})
	return c.promise, nil
}
