package interp

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// The Iterator constructor, Iterator.from and concat, and the iterator
// helpers (Iterator.prototype.map and the rest).

// iterRecord is an Iterator Record: the iterator and its next method.
type iterRecord struct{ it, next value.Value }

// getIteratorDirect is GetIteratorDirect(v).
func (rt *Runtime) getIteratorDirect(v value.Value) (iterRecord, *Throw) {
	if !isObject(v) {
		return iterRecord{}, rt.typeError("%s is not an object", rt.describe(v))
	}
	next, th := rt.Get(v, rt.key("next"))
	return iterRecord{v, next}, th
}

// getIteratorFlattenable is GetIteratorFlattenable(v, primitives):
// strings allowed as iterables when strings is set.
func (rt *Runtime) getIteratorFlattenable(v value.Value, strings bool) (iterRecord, *Throw) {
	if !isObject(v) && !(strings && v.HeapKind() == value.KindString) {
		return iterRecord{}, rt.typeError("%s is not an iterable or iterator", rt.describe(v))
	}
	m, th := rt.getMethodSym(v, rt.sym.iterator.Atom())
	if th != nil {
		return iterRecord{}, th
	}
	it := v
	if !m.IsUndefined() {
		if it, th = rt.Call(m, v, nil); th != nil {
			return iterRecord{}, th
		}
	}
	if !isObject(it) {
		return iterRecord{}, rt.typeError("%s is not an object", rt.describe(it))
	}
	return rt.getIteratorDirect(it)
}

// closeWith is IteratorClose(it, completion): for a throw (th set) the
// iterator's own errors are dropped and th goes on.
func (rt *Runtime) closeWith(it value.Value, th *Throw) *Throw {
	if th != nil {
		rt.iterClose(it, true)
		return th
	}
	return rt.iterClose(it, false)
}

// iterHelper is an Iterator Helper object's state: step makes the next
// value (done when there are no more), close ends it early (return()).
type iterHelper struct {
	step    func(rt *Runtime) (value.Value, bool, *Throw)
	close   func(rt *Runtime) *Throw
	started bool
	running bool
	done    bool
}

func (rt *Runtime) newIterHelper(h *iterHelper) value.Value {
	o := object.New(rt.Realm, rt.iterHelperProto)
	o.SetHost(h)
	return o.Value()
}

// iterHelperRun is a helper method's body: this must be an object, the
// callback callable (else the iterator is closed), then the iterator
// read.
func (rt *Runtime) iterHelperStart(this, fn value.Value, name string, needFn bool) (iterRecord, *Throw) {
	if !isObject(this) {
		return iterRecord{}, rt.typeError("Iterator.prototype.%s called on non-object", name)
	}
	if needFn && fnOfValue(fn) == nil {
		return iterRecord{}, rt.closeWith(this, rt.typeError("%s is not a function", rt.shownAt(fn)))
	}
	return rt.getIteratorDirect(this)
}

// limitArg is take's and drop's limit, closing this on a bad one.
func (rt *Runtime) limitArg(this, v value.Value) (float64, *Throw) {
	if !isObject(this) {
		return 0, rt.typeError("Iterator.prototype method called on non-object")
	}
	n, th := rt.toFloat(v)
	if th != nil {
		return 0, rt.closeWith(this, th)
	}
	if math.IsNaN(n) {
		return 0, rt.closeWith(this, rt.rangeError("%s must be positive", rt.describe(v)))
	}
	l, _ := rt.toIntegerOrInfinity(value.Number(n))
	if l < 0 {
		return 0, rt.closeWith(this, rt.rangeError("%s must be positive", rt.describe(v)))
	}
	return l, nil
}

func (rt *Runtime) setupIteratorHelpers() {
	ip := rt.IteratorProto
	var ctor *Function
	ctor = rt.ctorGlobal("Iterator", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor Iterator requires 'new'")
	}, func(rt *Runtime, _ []value.Value, nt *object.Object) (value.Value, *Throw) {
		if nt == nil || nt == &ctor.Object {
			return value.Undefined, rt.typeError("Abstract class Iterator not directly constructable")
		}
		o, th := rt.ordinaryCreateFromConstructor(nt, ip)
		if th != nil {
			return value.Undefined, th
		}
		return o.Value(), nil
	}, ip)

	// constructor and @@toStringTag: accessors whose setters ignore the
	// prototype (SetterThatIgnoresPrototypeProperties)
	ignoringSetter := func(key atom.Atom, name string, get value.Value) {
		g := rt.NewNative("get "+name, 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			return get, nil
		})
		s := rt.NewNative("set "+name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			o := object.Of(this)
			if o == nil {
				return value.Undefined, rt.typeError("Iterator setter called on non-object")
			}
			if o == ip {
				return value.Undefined, rt.typeError("Cannot assign to read only property '%s' of Iterator.prototype", name)
			}
			_, ok, th := rt.getOwnProperty(o, key)
			if th != nil {
				return value.Undefined, th
			}
			v := arg(args, 0)
			if !ok {
				if ok, th := rt.defineOwn(o, key, dataDescriptor(v)); th != nil || !ok {
					if th == nil {
						th = rt.typeError("Cannot define property %s", name)
					}
					return value.Undefined, th
				}
				return value.Undefined, nil
			}
			return value.Undefined, rt.Set(this, key, v, true)
		})
		ip.DefineOwnProperty(key, object.Property{Getter: g.Value(), Setter: s.Value(), Flags: object.IsAccessor | object.Configurable})
	}
	ip.Delete(rt.atoms.constructor)
	ignoringSetter(rt.atoms.constructor, "constructor", ctor.Value())
	ignoringSetter(rt.sym.toStringTag.Atom(), "[Symbol.toStringTag]", atom.New("Iterator").Value())
	rt.symMethod(ip, rt.sym.dispose, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		m, th := rt.getMethodSym(this, rt.key("return"))
		if th != nil || m.IsUndefined() {
			return value.Undefined, th
		}
		_, th = rt.Call(m, this, nil)
		return value.Undefined, th
	})

	// %IteratorHelperPrototype%
	hp := object.New(rt.Realm, ip)
	rt.iterHelperProto = hp
	rt.tag(hp, "Iterator Helper")
	helperOf := func(rt *Runtime, this value.Value, m string) (*iterHelper, *Throw) {
		if o := object.Of(this); o != nil {
			if h, ok := o.Host().(*iterHelper); ok {
				return h, nil
			}
		}
		return nil, rt.typeError("Iterator Helper.prototype.%s called on incompatible receiver %s", m, rt.shown(this))
	}
	rt.method(hp, "next", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		h, th := helperOf(rt, this, "next")
		if th != nil {
			return value.Undefined, th
		}
		if h.running {
			return value.Undefined, rt.typeError("Generator is already running")
		}
		if h.done {
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		h.started, h.running = true, true
		v, done, th := h.step(rt)
		h.running = false
		if th != nil || done {
			h.done = true
			if th != nil {
				return value.Undefined, th
			}
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		return rt.iterResult(v, false).Value(), nil
	})
	rt.method(hp, "return", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		h, th := helperOf(rt, this, "return")
		if th != nil {
			return value.Undefined, th
		}
		if h.running {
			return value.Undefined, rt.typeError("Generator is already running")
		}
		if h.done {
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		h.done = true
		// (suspended at the start it's completed, not executing, while
		// the iterators close; after a yield it resumes to close them)
		h.running = h.started
		th = h.close(rt)
		h.running = false
		if th != nil {
			return value.Undefined, th
		}
		return rt.iterResult(value.Undefined, true).Value(), nil
	})

	// the lazy helpers
	// the eager ones
	eager := func(name string, body func(rt *Runtime, r iterRecord, fn value.Value) (value.Value, *Throw)) {
		length := 1
		if name == "toArray" {
			length = 0
		}
		rt.method(ip, name, length, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			fn := arg(args, 0)
			r, th := rt.iterHelperStart(this, fn, name, name != "toArray")
			if th != nil {
				return value.Undefined, th
			}
			return body(rt, r, fn)
		})
	}
	rt.method(ip, "reduce", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		r, th := rt.iterHelperStart(this, fn, "reduce", true)
		if th != nil {
			return value.Undefined, th
		}
		counter := 0
		acc := arg(args, 1)
		if len(args) < 2 {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return value.Undefined, rt.typeError("Reduce of empty iterator with no initial value")
			}
			acc, counter = v, 1
		}
		for ; ; counter++ {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return acc, nil
			}
			if acc, th = rt.Call(fn, value.Undefined, []value.Value{acc, v, value.Number(float64(counter))}); th != nil {
				return value.Undefined, rt.closeWith(r.it, th)
			}
		}
	})

	eager("toArray", func(rt *Runtime, r iterRecord, _ value.Value) (value.Value, *Throw) {
		var out []value.Value
		for {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return rt.NewArray(out).Value(), nil
			}
			out = append(out, v)
		}
	})
	// each calls fn on every value, stopping (and closing) when stop
	// says to, with what result says.
	each := func(name string, stop func(v, r value.Value) bool, found func(v value.Value) value.Value, none value.Value) {
		eager(name, func(rt *Runtime, r iterRecord, fn value.Value) (value.Value, *Throw) {
			for counter := 0; ; counter++ {
				v, done, th := rt.iterStep(r.it, r.next)
				if th != nil {
					return value.Undefined, th
				}
				if done {
					return none, nil
				}
				res, th := rt.Call(fn, value.Undefined, []value.Value{v, value.Number(float64(counter))})
				if th != nil {
					return value.Undefined, rt.closeWith(r.it, th)
				}
				if stop != nil && stop(v, res) {
					return found(v), rt.closeWith(r.it, nil)
				}
			}
		})
	}
	each("forEach", nil, nil, value.Undefined)
	each("some", func(_, r value.Value) bool { return truthy(r) }, func(value.Value) value.Value { return value.Bool(true) }, value.Bool(false))
	each("every", func(_, r value.Value) bool { return !truthy(r) }, func(value.Value) value.Value { return value.Bool(false) }, value.Bool(true))
	each("find", func(_, r value.Value) bool { return truthy(r) }, func(v value.Value) value.Value { return v }, value.Undefined)
	// the lazy ones
	rt.method(ip, "map", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		r, th := rt.iterHelperStart(this, fn, "map", true)
		if th != nil {
			return value.Undefined, th
		}
		counter := 0
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				v, done, th := rt.iterStep(r.it, r.next)
				if th != nil || done {
					return value.Undefined, done, th
				}
				m, th := rt.Call(fn, value.Undefined, []value.Value{v, value.Number(float64(counter))})
				if th != nil {
					return value.Undefined, false, rt.closeWith(r.it, th)
				}
				counter++
				return m, false, nil
			},
			close: func(rt *Runtime) *Throw { return rt.closeWith(r.it, nil) },
		}), nil
	})
	rt.method(ip, "filter", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		r, th := rt.iterHelperStart(this, fn, "filter", true)
		if th != nil {
			return value.Undefined, th
		}
		counter := 0
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				for {
					v, done, th := rt.iterStep(r.it, r.next)
					if th != nil || done {
						return value.Undefined, done, th
					}
					keep, th := rt.Call(fn, value.Undefined, []value.Value{v, value.Number(float64(counter))})
					if th != nil {
						return value.Undefined, false, rt.closeWith(r.it, th)
					}
					counter++
					if truthy(keep) {
						return v, false, nil
					}
				}
			},
			close: func(rt *Runtime) *Throw { return rt.closeWith(r.it, nil) },
		}), nil
	})
	rt.method(ip, "take", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		limit, th := rt.limitArg(this, arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.getIteratorDirect(this)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				if limit == 0 {
					return value.Undefined, true, rt.closeWith(r.it, nil)
				}
				if !math.IsInf(limit, 1) {
					limit--
				}
				return rt.iterStep(r.it, r.next)
			},
			close: func(rt *Runtime) *Throw { return rt.closeWith(r.it, nil) },
		}), nil
	})
	rt.method(ip, "drop", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		limit, th := rt.limitArg(this, arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.getIteratorDirect(this)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				for ; limit > 0; limit-- {
					_, done, th := rt.iterStep(r.it, r.next)
					if th != nil || done {
						return value.Undefined, done, th
					}
				}
				return rt.iterStep(r.it, r.next)
			},
			close: func(rt *Runtime) *Throw { return rt.closeWith(r.it, nil) },
		}), nil
	})
	rt.method(ip, "flatMap", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		fn := arg(args, 0)
		r, th := rt.iterHelperStart(this, fn, "flatMap", true)
		if th != nil {
			return value.Undefined, th
		}
		counter := 0
		var inner *iterRecord
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				for {
					if inner != nil {
						v, done, th := rt.iterStep(inner.it, inner.next)
						if th != nil {
							return value.Undefined, false, rt.closeWith(r.it, th)
						}
						if !done {
							return v, false, nil
						}
						inner = nil
					}
					v, done, th := rt.iterStep(r.it, r.next)
					if th != nil || done {
						return value.Undefined, done, th
					}
					m, th := rt.Call(fn, value.Undefined, []value.Value{v, value.Number(float64(counter))})
					if th != nil {
						return value.Undefined, false, rt.closeWith(r.it, th)
					}
					counter++
					ir, th := rt.getIteratorFlattenable(m, false)
					if th != nil {
						return value.Undefined, false, rt.closeWith(r.it, th)
					}
					inner = &ir
				}
			},
			close: func(rt *Runtime) *Throw {
				if inner != nil {
					if th := rt.closeWith(inner.it, nil); th != nil {
						return rt.closeWith(r.it, th)
					}
				}
				return rt.closeWith(r.it, nil)
			},
		}), nil
	})

	// (join and includes close the iterator on a bad argument, before
	// they've read anything of it)
	recv := func(this value.Value, name string) *Throw {
		if !isObject(this) {
			return rt.typeError("Iterator.prototype.%s called on non-object", name)
		}
		return nil
	}
	rt.method(ip, "join", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if th := recv(this, "join"); th != nil {
			return value.Undefined, th
		}
		sep := atom.New(",")
		if a := arg(args, 0); !a.IsUndefined() {
			s, th := rt.ToString(a)
			if th != nil {
				return value.Undefined, rt.closeWith(this, th)
			}
			sep = s
		}
		r, th := rt.getIteratorDirect(this)
		if th != nil {
			return value.Undefined, th
		}
		out := atom.Empty
		for i := 0; ; i++ {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return out.Value(), nil
			}
			if i > 0 {
				out = atom.Concat(out, sep)
			}
			if !v.IsNullish() {
				s, th := rt.ToString(v)
				if th != nil {
					return value.Undefined, rt.closeWith(r.it, th)
				}
				out = atom.Concat(out, s)
			}
			if out.Len() > atom.MaxLen {
				return value.Undefined, rt.closeWith(r.it, rt.rangeError("Invalid string length"))
			}
		}
	})
	rt.method(ip, "includes", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if th := recv(this, "includes"); th != nil {
			return value.Undefined, th
		}
		skip := 0.0
		if a := arg(args, 1); !a.IsUndefined() {
			if !a.IsNumber() || a.Float64() != math.Trunc(a.Float64()) {
				return value.Undefined, rt.closeWith(this, rt.typeError("skippedElements argument must be undefined or an integer"))
			}
			if skip = a.Float64(); skip < 0 || skip > 1<<53-1 && !math.IsInf(skip, 1) {
				return value.Undefined, rt.closeWith(this, rt.rangeError("%s must be positive", rt.shown(a)))
			}
		}
		r, th := rt.getIteratorDirect(this)
		if th != nil {
			return value.Undefined, th
		}
		for ; ; skip-- {
			v, done, th := rt.iterStep(r.it, r.next)
			if th != nil || done {
				return value.Bool(false), th
			}
			if x := arg(args, 0); skip <= 0 && (atom.SameValue(v, x) || v.IsNumber() && x.IsNumber() && value.NumEquals(v, x)) {
				return value.Bool(true), rt.closeWith(r.it, nil)
			}
		}
	})

	// Iterator.from and %WrapForValidIteratorPrototype%
	wp := object.New(rt.Realm, ip)
	wrapped := func(rt *Runtime, this value.Value) (*iterRecord, *Throw) {
		if o := object.Of(this); o != nil {
			if r, ok := o.Host().(*iterRecord); ok {
				return r, nil
			}
		}
		return nil, rt.typeError("incompatible receiver %s", rt.shown(this))
	}
	rt.method(wp, "next", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		r, th := wrapped(rt, this)
		if th != nil {
			return value.Undefined, th
		}
		return rt.Call(r.next, r.it, nil)
	})
	rt.method(wp, "return", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		r, th := wrapped(rt, this)
		if th != nil {
			return value.Undefined, th
		}
		m, th := rt.getMethodSym(r.it, rt.key("return"))
		if th != nil {
			return value.Undefined, th
		}
		if m.IsUndefined() {
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		return rt.Call(m, r.it, nil)
	})
	rt.method(&ctor.Object, "from", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if v := arg(args, 0); !isObject(v) && v.HeapKind() != value.KindString {
			return value.Undefined, rt.typeError("Iterator.from called on non-object")
		}
		r, th := rt.getIteratorFlattenable(arg(args, 0), true)
		if th != nil {
			return value.Undefined, th
		}
		is, th := rt.ordinaryHasInstance(ctor.Value(), r.it)
		if th != nil {
			return value.Undefined, th
		}
		if is {
			return r.it, nil
		}
		o := object.New(rt.Realm, wp)
		o.SetHost(&r)
		return o.Value(), nil
	})
	rt.method(&ctor.Object, "zip", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.iteratorZip(arg(args, 0), arg(args, 1), false)
	})
	rt.method(&ctor.Object, "zipKeyed", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.iteratorZip(arg(args, 0), arg(args, 1), true)
	})
	rt.method(&ctor.Object, "concat", 0, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		type source struct{ open, iterable value.Value }
		var srcs []source
		for _, item := range args {
			if !isObject(item) {
				return value.Undefined, rt.typeError("%s is not an object", rt.describe(item))
			}
			m, th := rt.getMethodSym(item, rt.sym.iterator.Atom())
			if th != nil {
				return value.Undefined, th
			}
			if m.IsUndefined() {
				return value.Undefined, rt.notIterable(item, nil, 0)
			}
			srcs = append(srcs, source{m, item})
		}
		var cur *iterRecord
		return rt.newIterHelper(&iterHelper{
			step: func(rt *Runtime) (value.Value, bool, *Throw) {
				for {
					if cur == nil {
						if len(srcs) == 0 {
							return value.Undefined, true, nil
						}
						s := srcs[0]
						srcs = srcs[1:]
						it, th := rt.Call(s.open, s.iterable, nil)
						if th != nil {
							return value.Undefined, false, th
						}
						r, th := rt.getIteratorDirect(it)
						if th != nil {
							return value.Undefined, false, th
						}
						cur = &r
					}
					v, done, th := rt.iterStep(cur.it, cur.next)
					if th != nil {
						return value.Undefined, false, th
					}
					if !done {
						return v, false, nil
					}
					cur = nil
				}
			},
			close: func(rt *Runtime) *Throw {
				if cur != nil {
					return rt.closeWith(cur.it, nil)
				}
				return nil
			},
		}), nil
	})
}

// closeAll is IteratorCloseAll(iters, completion): each closed, last
// first.
func (rt *Runtime) closeAll(iters []*iterRecord, th *Throw) *Throw {
	for i := len(iters) - 1; i >= 0; i-- {
		th = rt.closeWith(iters[i].it, th)
	}
	return th
}

// iteratorZip is Iterator.zip (keyed: zipKeyed).
func (rt *Runtime) iteratorZip(iterables, optv value.Value, keyed bool) (value.Value, *Throw) {
	if !isObject(iterables) {
		return value.Undefined, rt.typeError("%s is not an object", rt.describe(iterables))
	}
	if !optv.IsUndefined() && !isObject(optv) {
		return value.Undefined, rt.typeError("options must be an object")
	}
	mode := "shortest"
	padOpt := value.Undefined
	if isObject(optv) {
		m, th := rt.Get(optv, rt.key("mode"))
		if th != nil {
			return value.Undefined, th
		}
		if !m.IsUndefined() {
			ms := atom.StringOf(m)
			if ms == nil || (ms.String() != "shortest" && ms.String() != "longest" && ms.String() != "strict") {
				return value.Undefined, rt.typeError("mode must be \"shortest\", \"longest\" or \"strict\"")
			}
			mode = ms.String()
		}
		if mode == "longest" {
			if padOpt, th = rt.Get(optv, rt.key("padding")); th != nil {
				return value.Undefined, th
			}
			if !padOpt.IsUndefined() && !isObject(padOpt) {
				return value.Undefined, rt.typeError("padding must be an object")
			}
		}
	}
	var iters []*iterRecord
	var keys []atom.Atom
	if keyed {
		o := object.Of(iterables)
		all, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		for _, k := range all {
			d, ok, th := rt.getOwnProperty(o, k)
			if th != nil {
				return value.Undefined, rt.closeAll(iters, th)
			}
			if !ok || d.Flags&object.Enumerable == 0 {
				continue
			}
			v, th := rt.Get(iterables, k)
			if th != nil {
				return value.Undefined, rt.closeAll(iters, th)
			}
			if v.IsUndefined() {
				continue
			}
			r, th := rt.getIteratorFlattenable(v, false)
			if th != nil {
				return value.Undefined, rt.closeAll(iters, th)
			}
			keys = append(keys, k)
			iters = append(iters, &r)
		}
	} else {
		in, next, th := rt.getIterator(iterables)
		if th != nil {
			return value.Undefined, th
		}
		for {
			v, done, th := rt.iterStep(in, next)
			if th != nil {
				return value.Undefined, rt.closeAll(iters, th)
			}
			if done {
				break
			}
			r, th := rt.getIteratorFlattenable(v, false)
			if th != nil {
				return value.Undefined, rt.closeAll(append([]*iterRecord{{in, next}}, iters...), th)
			}
			iters = append(iters, &r)
		}
	}
	n := len(iters)
	padding := make([]value.Value, n)
	for i := range padding {
		padding[i] = value.Undefined
	}
	if mode == "longest" && !padOpt.IsUndefined() {
		if keyed {
			for i, k := range keys {
				v, th := rt.Get(padOpt, k)
				if th != nil {
					return value.Undefined, rt.closeAll(iters, th)
				}
				padding[i] = v
			}
		} else {
			pit, pnext, th := rt.getIterator(padOpt)
			if th != nil {
				return value.Undefined, rt.closeAll(iters, th)
			}
			using := true
			for i := 0; i < n && using; i++ {
				v, done, th := rt.iterStep(pit, pnext)
				if th != nil {
					return value.Undefined, rt.closeAll(iters, th)
				}
				if done {
					using = false
				} else {
					padding[i] = v
				}
			}
			if using {
				if th := rt.closeWith(pit, nil); th != nil {
					return value.Undefined, rt.closeAll(iters, th)
				}
			}
		}
	}
	finish := func(results []value.Value) value.Value {
		if !keyed {
			return rt.NewArray(results).Value()
		}
		o := object.New(rt.Realm, nil)
		for i, k := range keys {
			o.DefineOwnProperty(k, object.Property{Value: results[i], Flags: object.Default})
		}
		return o.Value()
	}
	open := append([]*iterRecord(nil), iters...)
	remove := func(r *iterRecord) {
		for i, x := range open {
			if x == r {
				open = append(open[:i], open[i+1:]...)
				return
			}
		}
	}
	active := append([]*iterRecord(nil), iters...) // (nil once a longest one runs out)
	return rt.newIterHelper(&iterHelper{
		step: func(rt *Runtime) (value.Value, bool, *Throw) {
			if n == 0 {
				return value.Undefined, true, nil
			}
			results := make([]value.Value, n)
			for i := 0; i < n; i++ {
				r := active[i]
				if r == nil {
					results[i] = padding[i]
					continue
				}
				v, done, th := rt.iterStep(r.it, r.next)
				if th != nil {
					remove(r)
					return value.Undefined, false, rt.closeAll(open, th)
				}
				if !done {
					results[i] = v
					continue
				}
				remove(r)
				switch mode {
				case "shortest":
					return value.Undefined, true, rt.closeAll(open, nil)
				case "strict":
					if i != 0 {
						return value.Undefined, false, rt.closeAll(open, rt.typeError("Iterators passed to Iterator.zip in strict mode have different lengths"))
					}
					for k := 1; k < n; k++ {
						_, done, th := rt.iterStep(iters[k].it, iters[k].next)
						if th != nil {
							remove(iters[k])
							return value.Undefined, false, rt.closeAll(open, th)
						}
						if !done {
							return value.Undefined, false, rt.closeAll(open, rt.typeError("Iterators passed to Iterator.zip in strict mode have different lengths"))
						}
						remove(iters[k])
					}
					return value.Undefined, true, nil
				}
				if len(open) == 0 {
					return value.Undefined, true, nil
				}
				active[i] = nil
				results[i] = padding[i]
			}
			return finish(results), false, nil
		},
		close: func(rt *Runtime) *Throw { return rt.closeAll(open, nil) },
	}), nil
}
