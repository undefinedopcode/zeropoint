package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// setReg sets the top frame's register r (JS may have moved the stack).
func (rt *Runtime) setReg(r uint32, v value.Value) {
	c := &rt.frames[len(rt.frames)-1]
	rt.stack[int(c.base)+int(r)] = v
}

// iterNextOp is OpIterNext: the iterator's next value, or (done, or
// once it's thrown) undefined and a jump, the iterator register cleared
// so it's neither stepped nor closed again.
func (rt *Runtime) iterNextOp(it, next value.Value, itReg uint32, done int32) (value.Value, int32, *Throw) {
	if it.IsUndefined() {
		return value.Undefined, done, nil
	}
	v, fin, th := rt.iterStep(it, next)
	if th != nil || fin {
		rt.setReg(itReg, value.Undefined)
		if th != nil {
			return value.Hole, -1, th
		}
		return value.Undefined, done, nil
	}
	return v, -1, nil
}

// iterRest is an array of the iterator's remaining values.
func (rt *Runtime) iterRest(it, next value.Value, itReg uint32) (value.Value, int32, *Throw) {
	var vals []value.Value
	if !it.IsUndefined() {
		for {
			v, fin, th := rt.iterStep(it, next)
			if th != nil || fin {
				rt.setReg(itReg, value.Undefined)
				if th != nil {
					return value.Hole, -1, th
				}
				break
			}
			vals = append(vals, v)
		}
	}
	return rt.NewArray(vals).Value(), -1, nil
}

// objRest is a new object with src's own enumerable properties but the
// keys in except.
func (rt *Runtime) objRest(src value.Value, except []value.Value) (value.Value, int32, *Throw) {
	o := rt.NewObject()
	skip := make([]atom.Atom, 0, len(except))
	for _, k := range except {
		a, th := rt.ToPropertyKey(k)
		if th != nil {
			return value.Hole, -1, th
		}
		skip = append(skip, a)
	}
	if th := rt.copyData(o, src, skip); th != nil {
		return value.Hole, -1, th
	}
	return o.Value(), -1, nil
}

// copyData is CopyDataProperties: src's own enumerable properties
// (symbols too) onto o, but the keys in skip.
func (rt *Runtime) copyData(o *object.Object, src value.Value, skip []atom.Atom) *Throw {
	if src.IsNullish() {
		return nil
	}
	so, th := rt.ToObject(src)
	if th != nil {
		return th
	}
	keys, th := rt.ownKeys(so)
	if th != nil {
		return th
	}
next:
	for _, k := range keys {
		for _, s := range skip {
			if s == k {
				continue next
			}
		}
		p, ok, th := rt.getOwnProperty(so, k)
		if th != nil {
			return th
		}
		if !ok || p.Flags&object.Enumerable == 0 {
			continue
		}
		v, th := rt.Get(so.Value(), k)
		if th != nil {
			return th
		}
		createDataProperty(o, k, v)
	}
	return nil
}

// arrAppend appends to an array being built: v (kind 0), a hole (1),
// or v's values (2, a spread).
func (rt *Runtime) arrAppend(a *object.Object, v value.Value, kind uint32, f *compiler.Func, pc int) *Throw {
	n := a.Length()
	switch kind {
	case 0:
		a.SetIndex(n, v)
	case 1:
		a.SetLength(n + 1)
	case 2:
		if o := object.Of(v); o != nil && o.IsArray() && rt.plainArrayIter(o) {
			// (an array, iterated the built-in way: its elements)
			if a.AppendArray(o) {
				return nil
			}
			for i := uint32(0); i < o.Length(); i++ {
				e, ok := o.GetIndex(i)
				if !ok || e.IsHole() || object.AccessorOf(e) != nil {
					var th *Throw
					if e, th = rt.Get(o.Value(), rt.Atoms.IndexAtom(i)); th != nil {
						return th
					}
				}
				a.SetIndex(n, e)
				n++
			}
			return nil
		}
		it, next, th := rt.getIteratorAs(v, f, pc)
		if th != nil {
			return th
		}
		for {
			e, fin, th := rt.iterStep(it, next)
			if th != nil {
				return th
			}
			if fin {
				return nil
			}
			a.SetIndex(n, e)
			n++
		}
	}
	return nil
}

// plainArrayIter reports whether iterating array o is just its
// elements: its Symbol.iterator and %ArrayIteratorPrototype%.next are
// the built-ins.
func (rt *Runtime) plainArrayIter(o *object.Object) bool {
	m, _ := o.Get(rt.sym.iterator.Atom())
	if fnOfValue(m) != rt.arrayValues {
		return false
	}
	n, _ := rt.arrayIterProto.Get(rt.atoms.next)
	return fnOfValue(n) == rt.arrayIterNext
}

// denseValues are array a's elements, as a list.
func (rt *Runtime) denseValues(a *object.Object) []value.Value {
	vals := make([]value.Value, a.Length())
	if a.CopyElements(vals) {
		return vals
	}
	for i := range vals {
		v, ok := a.GetIndex(uint32(i))
		if !ok || v.IsHole() {
			v = value.Undefined
		}
		vals[i] = v
	}
	return vals
}

// callArr is f(...args) with this (or new f(...args)).
func (rt *Runtime) callArr(f, this value.Value, args *object.Object, isNew bool) (value.Value, int32, *Throw) {
	vals := rt.denseValues(args)
	var v value.Value
	var th *Throw
	if isNew {
		v, th = rt.Construct(f, vals, nil)
	} else {
		v, th = rt.Call(f, this, vals)
	}
	if th != nil {
		return value.Hole, -1, th
	}
	return v, -1, nil
}
