package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// The well-known symbols.
type wellKnown struct {
	iterator, asyncIterator, hasInstance, toPrimitive, toStringTag, species,
	isConcatSpreadable, unscopables, match, matchAll, replace, search, split, dispose, asyncDispose *atom.Symbol
}

// setupSymbols makes the well-known symbols (before anything that uses
// them as keys).
func (rt *Runtime) setupSymbols() {
	if rt.sym.iterator != nil {
		return // (the well-known symbols are all the realms')
	}
	mk := func(name string) *atom.Symbol { return rt.Atoms.NewSymbol(atom.New("Symbol." + name)) }
	rt.sym = wellKnown{
		iterator: mk("iterator"), asyncIterator: mk("asyncIterator"), hasInstance: mk("hasInstance"),
		toPrimitive: mk("toPrimitive"), toStringTag: mk("toStringTag"), species: mk("species"),
		isConcatSpreadable: mk("isConcatSpreadable"), unscopables: mk("unscopables"), match: mk("match"),
		matchAll: mk("matchAll"), replace: mk("replace"), search: mk("search"), split: mk("split"),
		dispose: mk("dispose"), asyncDispose: mk("asyncDispose"),
	}
}

// symMethod defines a method keyed by a symbol (named [desc]).
func (rt *Runtime) symMethod(o *object.Object, sym *atom.Symbol, length int, fn Native) *Function {
	f := rt.NewNative("["+sym.Description.String()+"]", length, fn)
	o.DefineOwnProperty(sym.Atom(), object.Property{Value: f.Value(), Flags: object.Writable | object.Configurable})
	return f
}

// getter defines an accessor with only a getter.
func (rt *Runtime) getter(o *object.Object, key atom.Atom, name string, fn Native) {
	f := rt.NewNative("get "+name, 0, fn)
	o.DefineOwnProperty(key, object.Property{Getter: f.Value(), Setter: value.Undefined, Flags: object.IsAccessor | object.Configurable})
}

// tag sets o's Symbol.toStringTag.
func (rt *Runtime) tag(o *object.Object, s string) {
	o.DefineOwnProperty(rt.sym.toStringTag.Atom(), object.Property{Value: atom.New(s).Value(), Flags: object.Configurable})
}

func (rt *Runtime) setupSymbol() {
	sp := rt.NewObject()
	rt.SymbolProto = sp
	if rt.symRegistry == nil {
		rt.symRegistry = map[string]*atom.Symbol{} // (all the realms')
	}
	registry := rt.symRegistry
	sym := rt.ctorGlobal("Symbol", 0, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		var desc *atom.String
		if d := arg(args, 0); !d.IsUndefined() {
			s, th := rt.ToString(d)
			if th != nil {
				return value.Undefined, th
			}
			desc = s
		}
		return rt.Atoms.NewSymbol(desc).Value(), nil
	}, func(rt *Runtime, _ []value.Value, _ *object.Object) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Symbol is not a constructor")
	}, sp)
	so := &sym.Object
	for name, s := range map[string]*atom.Symbol{
		"iterator": rt.sym.iterator, "asyncIterator": rt.sym.asyncIterator, "hasInstance": rt.sym.hasInstance,
		"toPrimitive": rt.sym.toPrimitive, "toStringTag": rt.sym.toStringTag, "species": rt.sym.species,
		"isConcatSpreadable": rt.sym.isConcatSpreadable, "unscopables": rt.sym.unscopables, "match": rt.sym.match,
		"matchAll": rt.sym.matchAll, "replace": rt.sym.replace, "search": rt.sym.search, "split": rt.sym.split,
		"dispose": rt.sym.dispose, "asyncDispose": rt.sym.asyncDispose,
	} {
		so.DefineOwnProperty(rt.key(name), object.Property{Value: s.Value()})
	}
	rt.method(so, "for", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		k, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if s, ok := registry[k.String()]; ok {
			return s.Value(), nil
		}
		s := rt.Atoms.NewSymbol(k)
		registry[k.String()] = s
		return s.Value(), nil
	})
	rt.method(so, "keyFor", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s := atom.SymbolOf(arg(args, 0))
		if s == nil {
			return value.Undefined, rt.typeError("%s is not a symbol", rt.describe(arg(args, 0)))
		}
		if s.Description != nil {
			if r, ok := registry[s.Description.String()]; ok && r == s {
				return s.Description.Value(), nil
			}
		}
		return value.Undefined, nil
	})
	thisSym := func(rt *Runtime, this value.Value, m string) (*atom.Symbol, *Throw) {
		if s := atom.SymbolOf(this); s != nil {
			return s, nil
		}
		if o := object.Of(this); o != nil {
			if b, ok := o.Host().(*primitiveBox); ok {
				if s := atom.SymbolOf(b.v); s != nil {
					return s, nil
				}
			}
		}
		return nil, rt.typeError("Symbol.prototype.%s requires that 'this' be a Symbol", m)
	}
	rt.method(sp, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		s, th := thisSym(rt, this, "toString")
		if th != nil {
			return value.Undefined, th
		}
		return symbolString(s).Value(), nil
	})
	rt.method(sp, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		s, th := thisSym(rt, this, "valueOf")
		if th != nil {
			return value.Undefined, th
		}
		return s.Value(), nil
	})
	rt.getter(sp, rt.key("description"), "description", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		s, th := thisSym(rt, this, "description")
		if th != nil || s.Description == nil {
			return value.Undefined, th
		}
		return s.Description.Value(), nil
	})
	f := rt.symMethod(sp, rt.sym.toPrimitive, 1, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		s, th := thisSym(rt, this, "[Symbol.toPrimitive]")
		if th != nil {
			return value.Undefined, th
		}
		return s.Value(), nil
	})
	sp.DefineOwnProperty(rt.sym.toPrimitive.Atom(), object.Property{Value: f.Value(), Flags: object.Configurable})
	rt.tag(sp, "Symbol")
}

// symbolString is Symbol(desc).
func symbolString(s *atom.Symbol) *atom.String {
	d := s.Description
	if d == nil {
		d = atom.Empty
	}
	return atom.Concat(atom.Concat(atom.New("Symbol("), d), atom.New(")"))
}

// ---- iterators

// arrayIter is an Array Iterator's state.
type arrayIter struct {
	o    *object.Object // nil once done
	i    uint32
	kind uint8 // 0 values, 1 keys, 2 entries
}

// stringIter is a String Iterator's state.
type stringIter struct {
	s    *atom.String // nil once done
	i    int
	done bool
}

func (rt *Runtime) setupIterators() {
	ip := rt.NewObject()
	rt.IteratorProto = ip
	rt.symMethod(ip, rt.sym.iterator, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	rt.iterResultShape = rt.Realm.RootShape(rt.ObjectProto).WithProperty(rt.key("value"), object.Default).WithProperty(rt.key("done"), object.Default)

	aip := object.New(rt.Realm, ip)
	rt.arrayIterProto = aip
	rt.arrayIterNext = rt.method(aip, "next", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o := object.Of(this)
		var it *arrayIter
		if o != nil {
			it, _ = o.Host().(*arrayIter)
		}
		if it == nil {
			return value.Undefined, rt.typeError("next method called on an object that isn't an Array Iterator")
		}
		v, done, th := rt.arrayIterStep(it)
		if th != nil {
			return value.Undefined, th
		}
		return rt.iterResult(v, done).Value(), nil
	})
	rt.tag(aip, "Array Iterator")

	mk := func(kind uint8) Native {
		return func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			o, th := rt.ToObject(this)
			if th != nil {
				return value.Undefined, th
			}
			return rt.newArrayIter(o, kind).Value(), nil
		}
	}
	ap := rt.ArrayProto
	rt.arrayValues = rt.method(ap, "values", 0, mk(0))
	ap.DefineOwnProperty(rt.sym.iterator.Atom(), object.Property{Value: rt.arrayValues.Value(), Flags: object.Writable | object.Configurable})
	rt.method(ap, "keys", 0, mk(1))
	rt.method(ap, "entries", 0, mk(2))

	sip := object.New(rt.Realm, ip)
	rt.method(sip, "next", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o := object.Of(this)
		var it *stringIter
		if o != nil {
			it, _ = o.Host().(*stringIter)
		}
		if it == nil {
			return value.Undefined, rt.typeError("next method called on an object that isn't a String Iterator")
		}
		if it.s == nil || it.i >= it.s.Len() {
			it.s = nil
			return rt.iterResult(value.Undefined, true).Value(), nil
		}
		n := 1
		if c := it.s.At(it.i); c >= 0xd800 && c < 0xdc00 && it.i+1 < it.s.Len() {
			if d := it.s.At(it.i + 1); d >= 0xdc00 && d < 0xe000 {
				n = 2
			}
		}
		v := it.s.Slice(it.i, it.i+n)
		it.i += n
		return rt.iterResult(v.Value(), false).Value(), nil
	})
	rt.tag(sip, "String Iterator")
	rt.symMethod(rt.StringProto, rt.sym.iterator, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if this.IsNullish() {
			return value.Undefined, rt.typeError("String.prototype[Symbol.iterator] called on null or undefined")
		}
		s, th := rt.ToString(this)
		if th != nil {
			return value.Undefined, th
		}
		o := object.New(rt.Realm, sip)
		o.SetHost(&stringIter{s: s})
		return o.Value(), nil
	})
}

func (rt *Runtime) newArrayIter(o *object.Object, kind uint8) *object.Object {
	it := object.New(rt.Realm, rt.arrayIterProto)
	it.SetHost(&arrayIter{o: o, kind: kind})
	return it
}

// iterResult is {value: v, done: done}.
func (rt *Runtime) iterResult(v value.Value, done bool) *object.Object {
	o := &object.Object{}
	o.InitWithShape(rt.iterResultShape, []value.Value{v, value.Bool(done)})
	return o
}

// arrayIterStep is an Array Iterator's next step.
func (rt *Runtime) arrayIterStep(it *arrayIter) (value.Value, bool, *Throw) {
	o := it.o
	if o == nil {
		return value.Undefined, true, nil
	}
	var n int64
	if o.IsArray() {
		n = int64(o.Length())
	} else if t := rt.taOf(o.Value()); t != nil {
		l, oob := t.length()
		if oob {
			return value.Undefined, false, rt.typeError("Cannot perform Array Iterator.prototype.next on a detached or out-of-bounds ArrayBuffer")
		}
		n = int64(l)
	} else {
		l, th := rt.lengthOf(o.Value(), o)
		if th != nil {
			return value.Undefined, false, th
		}
		n = int64(l)
	}
	i := it.i
	if int64(i) >= n {
		it.o = nil
		return value.Undefined, true, nil
	}
	it.i++
	if it.kind == 1 {
		return value.Number(float64(i)), false, nil
	}
	v, ok := o.GetIndex(i)
	if !ok || object.AccessorOf(v) != nil || v.IsHole() {
		var th *Throw
		v, th = rt.Get(o.Value(), rt.Atoms.IndexAtom(i))
		if th != nil {
			return value.Undefined, false, th
		}
	}
	if it.kind == 2 {
		return object.NewArrayOf(rt.Realm, rt.ArrayProto, []value.Value{value.Number(float64(i)), v}).Value(), false, nil
	}
	return v, false, nil
}

// getIterator is GetIterator(v, sync): the iterator and its next method.
func (rt *Runtime) getIterator(v value.Value) (value.Value, value.Value, *Throw) {
	return rt.getIteratorAs(v, nil, 0)
}

// notIterable is the TypeError for v, not iterable: named by its source
// (what the op at pc in f iterates), if known; else as V8 names a value
// a built-in was given.
func (rt *Runtime) notIterable(v value.Value, f *compiler.Func, pc int) *Throw {
	if text := rt.spanText(f, pc); text != "" {
		return rt.typeError("%s is not iterable", text)
	}
	return rt.typeError("%s is not iterable (cannot read property Symbol(Symbol.iterator))", rt.shownAt(v))
}

// getIteratorAs is getIterator of v that the op at pc in f iterates (f
// nil: a built-in's), for its message if v isn't iterable.
func (rt *Runtime) getIteratorAs(v value.Value, f *compiler.Func, pc int) (value.Value, value.Value, *Throw) {
	if v.IsNullish() {
		return value.Undefined, value.Undefined, rt.notIterable(v, f, pc)
	}
	m, th := rt.Get(v, rt.sym.iterator.Atom())
	if th != nil {
		return value.Undefined, value.Undefined, th
	}
	if fnOfValue(m) == nil {
		return value.Undefined, value.Undefined, rt.notIterable(v, f, pc)
	}
	if isObject(v) && fnOfValue(m) == rt.arrayValues {
		it := rt.newArrayIter(object.Of(v), 0).Value()
		next, th := rt.Get(it, rt.atoms.next)
		return it, next, th
	}
	it, th := rt.Call(m, v, nil)
	if th != nil {
		return value.Undefined, value.Undefined, th
	}
	if !isObject(it) {
		return value.Undefined, value.Undefined, rt.typeError("Result of the Symbol.iterator method is not an object")
	}
	next, th := rt.Get(it, rt.atoms.next)
	return it, next, th
}

// iterStep is the next value of the iterator it (next its next
// method), or done.
func (rt *Runtime) iterStep(it, next value.Value) (value.Value, bool, *Throw) {
	if fnOfValue(next) == rt.arrayIterNext {
		// (the built-in next: no call, no result object)
		if a, ok := object.Of(it).Host().(*arrayIter); ok {
			return rt.arrayIterStep(a)
		}
	}
	if f := fnOfValue(next); f != nil && (f == rt.mapIterNext || f == rt.setIterNext) {
		if m, ok := object.Of(it).Host().(*mapIter); ok && m.set == (f == rt.setIterNext) {
			v, more := rt.mapIterStep(m)
			return v, !more, nil
		}
	}
	r, th := rt.Call(next, it, nil)
	if th != nil {
		return value.Undefined, false, th
	}
	if !isObject(r) {
		return value.Undefined, false, rt.typeError("Iterator result %s is not an object", rt.describe(r))
	}
	d, th := rt.Get(r, rt.atoms.done)
	if th != nil {
		return value.Undefined, false, th
	}
	if truthy(d) {
		return value.Undefined, true, nil
	}
	v, th := rt.Get(r, rt.atoms.value)
	return v, false, th
}

// iterClose is IteratorClose: quiet for a throw's (its own errors
// dropped, the throw going on).
func (rt *Runtime) iterClose(it value.Value, quiet bool) *Throw {
	m, th := rt.Get(it, rt.atoms.ret)
	if th != nil {
		if quiet && !th.uncatchable {
			return nil
		}
		return th
	}
	if m.IsNullish() {
		return nil
	}
	if fnOfValue(m) == nil {
		if quiet {
			return nil
		}
		return rt.typeError("%s is not a function", rt.shownAt(m))
	}
	r, th := rt.Call(m, it, nil)
	if quiet {
		if th != nil && th.uncatchable {
			return th
		}
		return nil
	}
	if th != nil {
		return th
	}
	if !isObject(r) {
		return rt.typeError("Iterator result %s is not an object", rt.describe(r))
	}
	return nil
}

// symRegistered reports whether s is in the global symbol registry
// (made by Symbol.for).
func (rt *Runtime) symRegistered(s *atom.Symbol) bool {
	if s.Description == nil {
		return false
	}
	r, ok := rt.symRegistry[s.Description.String()]
	return ok && r == s
}
