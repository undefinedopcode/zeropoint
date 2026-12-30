package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// enumerableOwn is EnumerableOwnProperties(o, kind): keys (0), values
// (1) or [key, value] entries (2), string keys only.
func (rt *Runtime) enumerableOwn(o *object.Object, kind int) ([]value.Value, *Throw) {
	keys, th := rt.ownKeys(o)
	if th != nil {
		return nil, th
	}
	var out []value.Value
	for _, k := range keys {
		if rt.Atoms.IsSymbol(k) {
			continue
		}
		p, ok, th := rt.getOwnProperty(o, k)
		if th != nil {
			return nil, th
		}
		if !ok || p.Flags&object.Enumerable == 0 {
			continue
		}
		if kind == 0 {
			out = append(out, rt.keyValue(k))
			continue
		}
		v, th := rt.getProp(o.Value(), o, k)
		if th != nil {
			return nil, th
		}
		if kind == 2 {
			v = rt.NewArray([]value.Value{rt.keyValue(k), v}).Value()
		}
		out = append(out, v)
	}
	return out, nil
}

func (rt *Runtime) setupObjectMore(c *object.Object) {
	rt.method(c, "assign", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		to, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		for _, src := range args[min(1, len(args)):] {
			if src.IsNullish() {
				continue
			}
			from, _ := rt.ToObject(src)
			keys, th := rt.ownKeys(from)
			if th != nil {
				return value.Undefined, th
			}
			for _, k := range keys {
				p, ok, th := rt.getOwnProperty(from, k)
				if th != nil {
					return value.Undefined, th
				}
				if !ok || p.Flags&object.Enumerable == 0 {
					continue
				}
				v, th := rt.getProp(from.Value(), from, k)
				if th != nil {
					return value.Undefined, th
				}
				if th := rt.setWithReceiver(to, k, v, to.Value(), true); th != nil {
					return value.Undefined, th
				}
			}
		}
		return to.Value(), nil
	})
	for name, kind := range map[string]int{"values": 1, "entries": 2} {
		kind := kind
		rt.method(c, name, 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			o, th := rt.ToObject(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			vals, th := rt.enumerableOwn(o, kind)
			if th != nil {
				return value.Undefined, th
			}
			return rt.NewArray(vals).Value(), nil
		})
	}
	rt.method(c, "fromEntries", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		src := arg(args, 0)
		if src.IsNullish() {
			return value.Undefined, rt.notIterable(src, nil, 0)
		}
		o := rt.NewObject()
		it, next, th := rt.getIterator(src)
		if th != nil {
			return value.Undefined, th
		}
		for {
			item, done, th := rt.iterStep(it, next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return o.Value(), nil
			}
			if !isObject(item) {
				rt.iterClose(it, true)
				return value.Undefined, rt.typeError("Iterator value %s is not an entry object", rt.describe(item))
			}
			k, th := rt.Get(item, rt.Atoms.IndexAtom(0))
			var v value.Value
			var key atom.Atom
			if th == nil {
				v, th = rt.Get(item, rt.Atoms.IndexAtom(1))
			}
			if th == nil {
				key, th = rt.ToPropertyKey(k)
			}
			if th != nil {
				rt.iterClose(it, true)
				return value.Undefined, th
			}
			createDataProperty(o, key, v)
		}
	})
	rt.method(c, "is", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return value.Bool(atom.SameValue(arg(args, 0), arg(args, 1))), nil
	})
	rt.method(c, "groupBy", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		f := arg(args, 1)
		if arg(args, 0).IsNullish() {
			return value.Undefined, rt.typeError("Object.groupBy called on null or undefined")
		}
		if fnOfValue(f) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
		}
		it, next, th := rt.getIterator(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		r := object.New(rt.Realm, nil)
		for n := 0; ; n++ {
			v, done, th := rt.iterStep(it, next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return r.Value(), nil
			}
			kv, th := rt.Call(f, value.Undefined, []value.Value{v, value.Number(float64(n))})
			var k atom.Atom
			if th == nil {
				k, th = rt.ToPropertyKey(kv)
			}
			if th != nil {
				rt.iterClose(it, true)
				return value.Undefined, th
			}
			g, ok := r.GetOwnProperty(k)
			if !ok {
				g.Value = rt.NewArray(nil).Value()
				createDataProperty(r, k, g.Value)
			}
			ga := object.Of(g.Value)
			ga.SetIndex(ga.Length(), v)
		}
	})
	rt.method(c, "hasOwn", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		key, th := rt.ToPropertyKey(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		_, ok, th := rt.getOwnProperty(o, key)
		return value.Bool(ok), th
	})
	rt.method(c, "getOwnPropertySymbols", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		keys, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		var out []value.Value
		for _, k := range keys {
			if rt.Atoms.IsSymbol(k) {
				out = append(out, rt.keyValue(k))
			}
		}
		return rt.NewArray(out).Value(), nil
	})
	rt.method(c, "getOwnPropertyDescriptors", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		keys, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		r := rt.NewObject()
		for _, k := range keys {
			p, ok, th := rt.getOwnProperty(o, k)
			if th != nil {
				return value.Undefined, th
			}
			if ok {
				createDataProperty(r, k, rt.fromPropertyDescriptor(p).Value())
			}
		}
		return r.Value(), nil
	})

	// Object.prototype.__proto__
	get := rt.NewNative("get __proto__", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.getPrototypeOf(o)
		if th != nil || p == nil {
			return value.Null, th
		}
		return p.Value(), nil
	})
	set := rt.NewNative("set __proto__", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if this.IsNullish() {
			return value.Undefined, rt.typeError("Object.prototype.__proto__ called on null or undefined")
		}
		pv := arg(args, 0)
		p := object.Of(pv)
		o := object.Of(this)
		if p == nil && !pv.IsNull() || o == nil {
			return value.Undefined, nil
		}
		ok, th := rt.setPrototypeOf(o, p)
		if th == nil && !ok {
			th = rt.typeError("Cyclic __proto__ value")
			if o.ProtoFixed() || o == rt.ObjectProto {
				th = rt.protoRefused(o, p)
			}
		}
		return value.Undefined, th
	})
	rt.ObjectProto.DefineOwnProperty(rt.key("__proto__"), object.Property{Getter: get.Value(), Setter: set.Value(), Flags: object.IsAccessor | object.Configurable})
}
