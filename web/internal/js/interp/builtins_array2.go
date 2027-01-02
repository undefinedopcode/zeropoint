package interp

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// outArray is a method's result: a plain array the method made (filled
// by SetIndex), or whatever a species constructor made (filled by
// CreateDataPropertyOrThrow).
type outArray struct {
	rt    *Runtime
	o     *object.Object
	plain bool
}

func (a outArray) put(i int, v value.Value) *Throw {
	if a.plain && i < math.MaxUint32 && a.o.SetIndex(uint32(i), v) {
		return nil
	}
	k := arrayLike{a.rt, a.o.Value(), a.o}.key(i)
	ok, th := a.rt.defineOwn(a.o, k, dataDescriptor(v))
	if th == nil && !ok {
		th = a.rt.typeError("Cannot define property %d on %s", i, a.rt.describe(a.o.Value()))
	}
	return th
}

func (a outArray) setLength(n int) *Throw {
	if a.plain {
		a.o.SetLength(uint32(n))
		return nil
	}
	return a.rt.Set(a.o.Value(), a.rt.atoms.length, value.Number(float64(n)), true)
}

// arrayCreate is ArrayCreate(n).
func (rt *Runtime) arrayCreate(n int) (outArray, *Throw) {
	if n > math.MaxUint32 {
		return outArray{}, rt.rangeError("Invalid array length")
	}
	o := object.NewArray(rt.Realm, rt.ArrayProto)
	if n > 0 {
		o.SetLength(uint32(n))
	}
	return outArray{rt, o, true}, nil
}

// arraySpeciesCreate is ArraySpeciesCreate(orig, n).
func (rt *Runtime) arraySpeciesCreate(orig *object.Object, n int) (outArray, *Throw) {
	if orig.IsArray() && orig.Proto() == rt.ArrayProto && rt.arraySpeciesIntact(orig) {
		return rt.arrayCreate(n)
	}
	isArr, th := rt.isArray(orig.Value())
	if th != nil {
		return outArray{}, th
	}
	if !isArr {
		return rt.arrayCreate(n)
	}
	c, th := rt.Get(orig.Value(), rt.atoms.constructor)
	if th != nil {
		return outArray{}, th
	}
	if f := fnOfValue(c); f != nil && f.IsConstructor() {
		// (another realm's %Array% makes this realm's arrays)
		if r, th := rt.functionRealm(&f.Object); th != nil {
			return outArray{}, th
		} else if r != rt.realmID && f == rt.realmAt(r).arrayCtor {
			c = value.Undefined
		}
	}
	if co := object.Of(c); co != nil {
		if s, th := rt.Get(c, rt.sym.species.Atom()); th != nil {
			return outArray{}, th
		} else if s.IsNull() {
			c = value.Undefined
		} else {
			c = s
		}
	}
	if c.IsUndefined() || fnOfValue(c) == rt.arrayCtor {
		return rt.arrayCreate(n)
	}
	if f := fnOfValue(c); f == nil || !f.IsConstructor() {
		return outArray{}, rt.typeError("object.constructor[Symbol.species] is not a constructor")
	}
	v, th := rt.Construct(c, []value.Value{value.Number(float64(n))}, nil)
	if th != nil {
		return outArray{}, th
	}
	return outArray{rt, object.Of(v), false}, nil
}

// arraySpeciesIntact reports whether a plain array's species is Array:
// no own constructor, Array.prototype.constructor and Array[@@species]
// as built.
func (rt *Runtime) arraySpeciesIntact(o *object.Object) bool {
	if !o.Bare() {
		if _, ok := o.GetOwnProperty(rt.atoms.constructor); ok {
			return false
		}
	}
	c, _ := rt.arrayICs[0].Get(rt.ArrayProto, rt.atoms.constructor)
	if fnOfValue(c) != rt.arrayCtor {
		return false
	}
	s, _ := rt.arrayICs[1].Get(&rt.arrayCtor.Object, rt.sym.species.Atom())
	a := object.AccessorOf(s)
	return a != nil && a.Proxy == nil && fnOfValue(a.Get) == rt.speciesGetter
}

// isConcatSpreadable is IsConcatSpreadable(v).
func (rt *Runtime) isConcatSpreadable(v value.Value) (bool, *Throw) {
	o := object.Of(v)
	if o == nil {
		return false, nil
	}
	s, _ := rt.arrayICs[2].Get(o, rt.sym.isConcatSpreadable.Atom())
	if object.AccessorOf(s) != nil {
		var th *Throw
		if s, th = rt.getProp(v, o, rt.sym.isConcatSpreadable.Atom()); th != nil {
			return false, th
		}
	}
	if !s.IsUndefined() {
		return truthy(s), nil
	}
	return rt.isArray(v)
}

// sortValues sorts vals by cmp (undefined: by string), undefineds last,
// stably.
func (rt *Runtime) sortValues(vals []value.Value, cmp value.Value) ([]value.Value, *Throw) {
	var defined []value.Value
	undefs := 0
	for _, v := range vals {
		if v.IsUndefined() {
			undefs++
		} else {
			defined = append(defined, v)
		}
	}
	if !cmp.IsUndefined() {
		if th := rt.sortByAsking(defined, cmp, false, timSort); th != nil {
			return nil, th
		}
	} else if th := rt.sortByString(defined); th != nil {
		return nil, th
	}
	for ; undefs > 0; undefs-- {
		defined = append(defined, value.Undefined)
	}
	return defined, nil
}

// sortByAsking sorts vals with sort, which goes by whether cmp, a page's
// function, says less than none of two (or, more, more than none).
func (rt *Runtime) sortByAsking(vals []value.Value, cmp value.Value, more bool, sort func([]value.Value, func(x, y value.Value) (bool, bool)) bool) *Throw {
	var err *Throw
	args := make([]value.Value, 2)
	keeps := fnOfValue(cmp).code == nil // (a script's copies them)
	sort(vals, func(x, y value.Value) (bool, bool) {
		var r value.Value
		if keeps {
			args = make([]value.Value, 2)
		}
		args[0], args[1] = x, y
		if r, err = rt.Call(cmp, value.Undefined, args); err != nil {
			return false, false
		}
		if r.IsInt() {
			n := r.AsInt()
			return n < 0 && !more || n > 0 && more, true
		}
		var f float64
		f, err = rt.toFloat(r)
		return f < 0 && !more || f > 0 && more, err == nil
	})
	return err
}

// sortByString sorts vals by what they are as strings, made once for each,
// unless there are objects, whose toString pages hear.
func (rt *Runtime) sortByString(vals []value.Value) *Throw {
	var err *Throw
	if slices.ContainsFunc(vals, func(v value.Value) bool { return isObject(v) || v.Kind() == value.KindSymbol }) {
		timSort(vals, func(x, y value.Value) (bool, bool) {
			sx, th := rt.ToString(x)
			if err = th; th != nil {
				return false, false
			}
			sy, th := rt.ToString(y)
			if err = th; th != nil {
				return false, false
			}
			return atom.Compare(sx, sy) < 0, true
		})
		return err
	}
	type named struct {
		s *atom.String
		v value.Value
	}
	ns := make([]named, len(vals))
	for i, v := range vals {
		s, th := rt.ToString(v)
		if th != nil {
			return th
		}
		ns[i] = named{s, v}
	}
	slices.SortStableFunc(ns, func(x, y named) int { return atom.Compare(x.s, y.s) })
	for i := range ns {
		vals[i] = ns[i].v
	}
	return nil
}

// flatten is FlattenIntoArray: it returns the next target index.
func (rt *Runtime) flatten(target outArray, src arrayLike, n, start int, depth float64, mapper, thisArg value.Value) (int, *Throw) {
	ti := start
	for i := 0; i < n; i++ {
		if h, th := src.has(i); th != nil {
			return 0, th
		} else if !h {
			continue
		}
		v, th := src.get(i)
		if th != nil {
			return 0, th
		}
		if !mapper.IsUndefined() {
			if v, th = rt.Call(mapper, thisArg, []value.Value{v, value.Number(float64(i)), src.v}); th != nil {
				return 0, th
			}
		}
		if depth > 0 {
			isArr, th := rt.isArray(v)
			if th != nil {
				return 0, th
			}
			if isArr {
				vo := object.Of(v)
				vn, th := rt.lengthOf(v, vo)
				if th != nil {
					return 0, th
				}
				if ti, th = rt.flatten(target, arrayLike{rt, v, vo}, vn, ti, depth-1, value.Undefined, value.Undefined); th != nil {
					return 0, th
				}
				continue
			}
		}
		if ti >= 1<<53-1 {
			return 0, rt.typeError("Array too long")
		}
		if th := target.put(ti, v); th != nil {
			return 0, th
		}
		ti++
	}
	return ti, nil
}

// setupArrayMore adds Array's newer methods and Array[@@species].
func (rt *Runtime) setupArrayMore(ctor *Function) {
	ap := rt.ArrayProto
	rt.arrayCtor = ctor
	rt.getter(&ctor.Object, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	if s, ok := ctor.GetOwnProperty(rt.sym.species.Atom()); ok {
		rt.speciesGetter = fnOfValue(s.Getter)
	}

	rt.method(ap, "at", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "at")
		if th != nil {
			return value.Undefined, th
		}
		f, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if f < 0 {
			f += float64(n)
		}
		if f < 0 || f >= float64(n) {
			return value.Undefined, nil
		}
		return a.get(int(f))
	})
	rt.method(ap, "copyWithin", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "copyWithin")
		if th != nil {
			return value.Undefined, th
		}
		to, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		from, th := rt.relIndex(arg(args, 1), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 2), n, n)
		if th != nil {
			return value.Undefined, th
		}
		count := min(end-from, n-to)
		if count <= 0 {
			return a.v, nil
		}
		dir := 1
		if from < to && to < from+count {
			dir, from, to = -1, from+count-1, to+count-1
		}
		for ; count > 0; count-- {
			if h, th := a.has(from); th != nil {
				return value.Undefined, th
			} else if h {
				v, th := a.get(from)
				if th != nil {
					return value.Undefined, th
				}
				if th := a.set(to, v); th != nil {
					return value.Undefined, th
				}
			} else if th := a.del(to); th != nil {
				return value.Undefined, th
			}
			from, to = from+dir, to+dir
		}
		return a.v, nil
	})
	findLast := func(name string, index bool) {
		rt.method(ap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			a, n, th := rt.arrayThis(this, name)
			if th != nil {
				return value.Undefined, th
			}
			fn, th := rt.callback(arg(args, 0), name)
			if th != nil {
				return value.Undefined, th
			}
			for i := n - 1; i >= 0; i-- {
				v, th := a.get(i)
				if th != nil {
					return value.Undefined, th
				}
				r, th := rt.Call(fn, arg(args, 1), []value.Value{v, value.Number(float64(i)), a.v})
				if th != nil {
					return value.Undefined, th
				}
				if truthy(r) {
					if index {
						return value.Number(float64(i)), nil
					}
					return v, nil
				}
			}
			if index {
				return value.Int(-1), nil
			}
			return value.Undefined, nil
		})
	}
	findLast("findLast", false)
	findLast("findLastIndex", true)
	rt.method(ap, "flat", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "flat")
		if th != nil {
			return value.Undefined, th
		}
		depth := 1.0
		if d := arg(args, 0); !d.IsUndefined() {
			if depth, th = rt.toIntegerOrInfinity(d); th != nil {
				return value.Undefined, th
			}
			depth = math.Max(depth, 0)
		}
		out, th := rt.arraySpeciesCreate(a.o, 0)
		if th != nil {
			return value.Undefined, th
		}
		_, th = rt.flatten(out, a, n, 0, depth, value.Undefined, value.Undefined)
		return out.o.Value(), th
	})
	rt.method(ap, "flatMap", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "flatMap")
		if th != nil {
			return value.Undefined, th
		}
		fn, th := rt.callback(arg(args, 0), "flatMap")
		if th != nil {
			return value.Undefined, th
		}
		out, th := rt.arraySpeciesCreate(a.o, 0)
		if th != nil {
			return value.Undefined, th
		}
		_, th = rt.flatten(out, a, n, 0, 1, fn, arg(args, 1))
		return out.o.Value(), th
	})
	rt.method(ap, "toReversed", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "toReversed")
		if th != nil {
			return value.Undefined, th
		}
		out, th := rt.arrayCreate(n)
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < n; i++ {
			v, th := a.get(n - 1 - i)
			if th != nil {
				return value.Undefined, th
			}
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
		}
		return out.o.Value(), nil
	})
	rt.method(ap, "toSorted", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		cmp := arg(args, 0)
		if !cmp.IsUndefined() && fnOfValue(cmp) == nil {
			return value.Undefined, rt.typeError("The comparison function must be either a function or undefined: %s", rt.shown(cmp))
		}
		a, n, th := rt.arrayThis(this, "toSorted")
		if th != nil {
			return value.Undefined, th
		}
		out, th := rt.arrayCreate(n)
		if th != nil {
			return value.Undefined, th
		}
		vals := make([]value.Value, n)
		for i := range vals {
			if vals[i], th = a.get(i); th != nil {
				return value.Undefined, th
			}
		}
		if vals, th = rt.sortValues(vals, cmp); th != nil {
			return value.Undefined, th
		}
		for i, v := range vals {
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
		}
		return out.o.Value(), nil
	})
	rt.method(ap, "toSpliced", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "toSpliced")
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		skip := 0
		switch {
		case len(args) == 1:
			skip = n - start
		case len(args) > 1:
			d, th := rt.toIntegerOrInfinity(args[1])
			if th != nil {
				return value.Undefined, th
			}
			skip = int(math.Min(math.Max(d, 0), float64(n-start)))
		}
		var items []value.Value
		if len(args) > 2 {
			items = args[2:]
		}
		newLen := n + len(items) - skip
		if newLen > 1<<53-1 {
			return value.Undefined, rt.typeError("Invalid array length")
		}
		out, th := rt.arrayCreate(newLen)
		if th != nil {
			return value.Undefined, th
		}
		i := 0
		for ; i < start; i++ {
			v, th := a.get(i)
			if th != nil {
				return value.Undefined, th
			}
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
		}
		for _, v := range items {
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
			i++
		}
		for r := start + skip; i < newLen; i, r = i+1, r+1 {
			v, th := a.get(r)
			if th != nil {
				return value.Undefined, th
			}
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
		}
		return out.o.Value(), nil
	})
	rt.method(ap, "with", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "with")
		if th != nil {
			return value.Undefined, th
		}
		rel, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		at := rel
		if rel < 0 {
			at = float64(n) + rel
		}
		if at >= float64(n) || at < 0 {
			return value.Undefined, rt.rangeError("Invalid index : %v", rel)
		}
		out, th := rt.arrayCreate(n)
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < n; i++ {
			v := arg(args, 1)
			if i != int(at) {
				if v, th = a.get(i); th != nil {
					return value.Undefined, th
				}
			}
			if th := out.put(i, v); th != nil {
				return value.Undefined, th
			}
		}
		return out.o.Value(), nil
	})
	rt.method(ap, "toLocaleString", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "toLocaleString")
		if th != nil {
			return value.Undefined, th
		}
		if slices.Contains(rt.joining, a.o) {
			return atom.Empty.Value(), nil
		}
		rt.joining = append(rt.joining, a.o)
		defer rt.joined()
		var out []uint16
		for i := 0; i < n; i++ {
			if i > 0 {
				out = append(out, ',')
			}
			v, th := a.get(i)
			if th != nil {
				return value.Undefined, th
			}
			if v.IsNullish() {
				continue
			}
			r, th := rt.invoke(v, "toLocaleString", rt.localeArgs(args)...)
			if th != nil {
				return value.Undefined, th
			}
			s, th := rt.ToString(r)
			if th != nil {
				return value.Undefined, th
			}
			out = append(out, s.UTF16()...)
		}
		return atom.FromUTF16(out).Value(), nil
	})
	un := object.New(rt.Realm, nil)
	for _, name := range []string{"at", "copyWithin", "entries", "fill", "find", "findIndex", "findLast", "findLastIndex", "flat", "flatMap", "includes", "keys", "toReversed", "toSorted", "toSpliced", "values"} {
		un.DefineOwnProperty(rt.key(name), object.Property{Value: value.Bool(true), Flags: object.Default})
	}
	ap.DefineOwnProperty(rt.sym.unscopables.Atom(), object.Property{Value: un.Value(), Flags: object.Configurable})
}
