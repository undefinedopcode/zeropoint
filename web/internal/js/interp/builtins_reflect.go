package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- Reflect

func (rt *Runtime) setupReflect() {
	r := rt.NewObject()
	rt.hidden(rt.Global, "Reflect", r.Value())
	rt.tag(r, "Reflect")

	target := func(rt *Runtime, args []value.Value, m string) (*object.Object, *Throw) {
		if o := object.Of(arg(args, 0)); o != nil {
			return o, nil
		}
		return nil, rt.typeError("Reflect.%s called on non-object", m)
	}
	// withKey is a method taking (target, key, ...).
	withKey := func(m string, length int, f func(rt *Runtime, o *object.Object, k atom.Atom, args []value.Value) (value.Value, *Throw)) {
		rt.method(r, m, length, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			o, th := target(rt, args, m)
			if th != nil {
				return value.Undefined, th
			}
			k, th := rt.ToPropertyKey(arg(args, 1))
			if th != nil {
				return value.Undefined, th
			}
			return f(rt, o, k, args)
		})
	}
	withTarget := func(m string, length int, f func(rt *Runtime, o *object.Object, args []value.Value) (value.Value, *Throw)) {
		rt.method(r, m, length, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			o, th := target(rt, args, m)
			if th != nil {
				return value.Undefined, th
			}
			return f(rt, o, args)
		})
	}
	argList := func(rt *Runtime, v value.Value) ([]value.Value, *Throw) {
		if !isObject(v) {
			return nil, rt.typeError("CreateListFromArrayLike called on non-object")
		}
		return rt.listFromArrayLike(v)
	}

	rt.reflectApply = rt.method(r, "apply", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		f := arg(args, 0)
		if fnOfValue(f) == nil {
			return value.Undefined, rt.typeError("Function.prototype.apply was called on %s, which is %s and not a function", rt.shown(f), rt.aType(f))
		}
		list, th := argList(rt, arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		return rt.Call(f, arg(args, 1), list)
	})
	rt.method(r, "construct", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		f := fnOfValue(arg(args, 0))
		if f == nil || !f.IsConstructor() {
			return value.Undefined, rt.typeError("%s is not a constructor", rt.describe(arg(args, 0)))
		}
		nt := f
		if len(args) > 2 {
			nt = fnOfValue(args[2])
			if nt == nil || !nt.IsConstructor() {
				return value.Undefined, rt.typeError("%s is not a constructor", rt.describe(args[2]))
			}
		}
		list, th := argList(rt, arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return rt.construct(f, list, &nt.Object)
	})
	withKey("defineProperty", 3, func(rt *Runtime, o *object.Object, k atom.Atom, args []value.Value) (value.Value, *Throw) {
		d, th := rt.toPropertyDescriptor(arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		ok, th := rt.defineOwn(o, k, d)
		return value.Bool(ok), th
	})
	withKey("deleteProperty", 2, func(rt *Runtime, o *object.Object, k atom.Atom, _ []value.Value) (value.Value, *Throw) {
		ok, th := rt.deleteProperty(o, k)
		return value.Bool(ok), th
	})
	withKey("get", 2, func(rt *Runtime, o *object.Object, k atom.Atom, args []value.Value) (value.Value, *Throw) {
		receiver := o.Value()
		if len(args) > 2 {
			receiver = args[2]
		}
		return rt.getProp(receiver, o, k)
	})
	withKey("getOwnPropertyDescriptor", 2, func(rt *Runtime, o *object.Object, k atom.Atom, _ []value.Value) (value.Value, *Throw) {
		p, ok, th := rt.getOwnProperty(o, k)
		if th != nil || !ok {
			return value.Undefined, th
		}
		return rt.fromPropertyDescriptor(p).Value(), nil
	})
	withTarget("getPrototypeOf", 1, func(rt *Runtime, o *object.Object, _ []value.Value) (value.Value, *Throw) {
		p, th := rt.getPrototypeOf(o)
		if th != nil || p == nil {
			return value.Null, th
		}
		return p.Value(), nil
	})
	withKey("has", 2, func(rt *Runtime, o *object.Object, k atom.Atom, _ []value.Value) (value.Value, *Throw) {
		ok, th := rt.hasProperty(o, k)
		return value.Bool(ok), th
	})
	withTarget("isExtensible", 1, func(rt *Runtime, o *object.Object, _ []value.Value) (value.Value, *Throw) {
		ok, th := rt.isExtensible(o)
		return value.Bool(ok), th
	})
	withTarget("ownKeys", 1, func(rt *Runtime, o *object.Object, _ []value.Value) (value.Value, *Throw) {
		keys, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		vals := make([]value.Value, len(keys))
		for i, k := range keys {
			vals[i] = rt.keyValue(k)
		}
		return rt.NewArray(vals).Value(), nil
	})
	withTarget("preventExtensions", 1, func(rt *Runtime, o *object.Object, _ []value.Value) (value.Value, *Throw) {
		ok, th := rt.preventExtensions(o)
		return value.Bool(ok), th
	})
	withKey("set", 3, func(rt *Runtime, o *object.Object, k atom.Atom, args []value.Value) (value.Value, *Throw) {
		receiver := o.Value()
		if len(args) > 3 {
			receiver = args[3]
		}
		ok, th := rt.setProp(o, k, arg(args, 2), receiver)
		return value.Bool(ok), th
	})
	withTarget("setPrototypeOf", 2, func(rt *Runtime, o *object.Object, args []value.Value) (value.Value, *Throw) {
		pv := arg(args, 1)
		p := object.Of(pv)
		if p == nil && !pv.IsNull() {
			return value.Undefined, rt.typeError("Object prototype may only be an Object or null: %s", rt.describe(pv))
		}
		ok, th := rt.setPrototypeOf(o, p)
		return value.Bool(ok), th
	})
}
