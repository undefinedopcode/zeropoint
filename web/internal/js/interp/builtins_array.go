package interp

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// arrayLike is an array method's this: the object, and its elements
// read and written by the spec's generic steps (with arrays' own
// elements taken directly where nothing can see the difference).
type arrayLike struct {
	rt *Runtime
	v  value.Value
	o  *object.Object
}

// requiresCoercible are the array methods whose this, null or
// undefined, V8 says so of (the others say ToObject's message).
var requiresCoercible = map[string]bool{
	"forEach": true, "map": true, "filter": true, "some": true, "every": true, "find": true, "findIndex": true,
	"findLast": true, "findLastIndex": true, "reduce": true, "reduceRight": true,
}

func (rt *Runtime) arrayThis(this value.Value, method string) (arrayLike, int, *Throw) {
	if this.IsNullish() && requiresCoercible[method] {
		return arrayLike{}, 0, rt.typeError("Array.prototype.%s called on null or undefined", method)
	}
	o, th := rt.ToObject(this)
	if th != nil {
		return arrayLike{}, 0, th
	}
	a := arrayLike{rt, o.Value(), o}
	n, th := rt.lengthOf(a.v, o)
	return a, n, th
}

func (a arrayLike) key(i int) atom.Atom {
	if i < math.MaxUint32 {
		return a.rt.Atoms.IndexAtom(uint32(i))
	}
	return a.rt.Atoms.InternString(value.NumberToString(float64(i)))
}

func (a arrayLike) get(i int) (value.Value, *Throw) {
	if i < math.MaxUint32 {
		if x, ok := a.o.GetIndex(uint32(i)); ok && x.HeapKind() != value.KindAccessor {
			return x, nil
		}
	}
	return a.rt.getProp(a.v, a.o, a.key(i))
}

func (a arrayLike) has(i int) (bool, *Throw) { return a.rt.hasProperty(a.o, a.key(i)) }

func (a arrayLike) set(i int, v value.Value) *Throw {
	if i < math.MaxUint32 && a.o.PutIndex(uint32(i), v) {
		return nil
	}
	return a.rt.Set(a.v, a.key(i), v, true)
}

func (a arrayLike) del(i int) *Throw {
	if ok, th := a.rt.deleteProperty(a.o, a.key(i)); th != nil {
		return th
	} else if !ok {
		return a.rt.typeError("Cannot delete property '%d' of %s", i, a.rt.shown(a.v))
	}
	return nil
}

func (a arrayLike) setLength(n int) *Throw {
	return a.rt.Set(a.v, a.rt.atoms.length, value.Number(float64(n)), true)
}

// relIndex is a relative index argument (negative: from the end),
// clamped to [0, n]; def is its default.
func (rt *Runtime) relIndex(v value.Value, n int, def int) (int, *Throw) {
	if v.IsUndefined() {
		return def, nil
	}
	f, th := rt.toIntegerOrInfinity(v)
	if th != nil {
		return 0, th
	}
	if f < 0 {
		f = math.Max(0, float64(n)+f)
	}
	return int(math.Min(f, float64(n))), nil
}

func (rt *Runtime) callback(v value.Value, method string) (value.Value, *Throw) {
	if fnOfValue(v) == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(v))
	}
	return v, nil
}

func (rt *Runtime) setupArray() {
	rt.ArrayProto = object.NewArray(rt.Realm, rt.ObjectProto)
	ap := rt.ArrayProto
	mkArray := func(rt *Runtime, args []value.Value, proto *object.Object) (value.Value, *Throw) {
		if len(args) == 1 && args[0].IsNumber() {
			n, ok := object.ValidLength(args[0])
			if !ok {
				return value.Undefined, rt.rangeError("Invalid array length")
			}
			a := object.NewArray(rt.Realm, proto)
			a.SetLength(n)
			return a.Value(), nil
		}
		return object.NewArrayOf(rt.Realm, proto, append([]value.Value(nil), args...)).Value(), nil
	}
	ctor := rt.ctorGlobal("Array", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return mkArray(rt, args, rt.ArrayProto)
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		p, th := rt.protoFromConstructor(nt, rt.ArrayProto)
		if th != nil {
			return value.Undefined, th
		}
		return mkArray(rt, args, p)
	}, ap)
	c := &ctor.Object
	rt.method(c, "isArray", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		ok, th := rt.isArray(arg(args, 0))
		return value.Bool(ok), th
	})
	rt.method(c, "from", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.arrayFrom(this, ctor, args)
	})
	rt.method(c, "of", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		f := fnOfValue(this)
		if f == nil || f == ctor || !f.IsConstructor() {
			return rt.NewArray(append([]value.Value(nil), args...)).Value(), nil
		}
		v, th := rt.Construct(this, []value.Value{value.Number(float64(len(args)))}, nil)
		if th != nil {
			return value.Undefined, th
		}
		out := outArray{rt, object.Of(v), false}
		for i, x := range args {
			if th := out.put(i, x); th != nil {
				return value.Undefined, th
			}
		}
		return v, out.setLength(len(args))
	})
	rt.setupArrayMore(ctor)

	rt.method(ap, "push", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if o := object.Of(this); o != nil && o.IsArray() {
			n := o.Length()
			i := 0
			for ; i < len(args) && n+uint32(i) < math.MaxUint32 && o.PutIndex(n+uint32(i), args[i]); i++ {
			}
			if i == len(args) && (i > 0 || o.LengthWritable()) {
				return value.Number(float64(o.Length())), nil
			}
		}
		a, n, th := rt.arrayThis(this, "push")
		if th != nil {
			return value.Undefined, th
		}
		if n+len(args) > 1<<53-1 {
			return value.Undefined, rt.typeError("Pushing %d elements on an array-like of length %d is disallowed", len(args), n)
		}
		for _, v := range args {
			if th := a.set(n, v); th != nil {
				return value.Undefined, th
			}
			n++
		}
		return value.Number(float64(n)), a.setLength(n)
	})
	rt.method(ap, "pop", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "pop")
		if th != nil {
			return value.Undefined, th
		}
		if n == 0 {
			return value.Undefined, a.setLength(0)
		}
		v, th := a.get(n - 1)
		if th != nil {
			return value.Undefined, th
		}
		if th := a.del(n - 1); th != nil {
			return value.Undefined, th
		}
		return v, a.setLength(n - 1)
	})
	rt.method(ap, "shift", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "shift")
		if th != nil {
			return value.Undefined, th
		}
		if n == 0 {
			return value.Undefined, a.setLength(0)
		}
		first, th := a.get(0)
		if th != nil {
			return value.Undefined, th
		}
		if th := rt.moveElems(a, 1, 0, n-1); th != nil {
			return value.Undefined, th
		}
		if th := a.del(n - 1); th != nil {
			return value.Undefined, th
		}
		return first, a.setLength(n - 1)
	})
	rt.method(ap, "unshift", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "unshift")
		if th != nil {
			return value.Undefined, th
		}
		if k := len(args); k > 0 {
			if n+k > 1<<53-1 {
				return value.Undefined, rt.typeError("Unshifting %d elements on an array-like of length %d is disallowed", k, n)
			}
			if th := rt.moveElems(a, 0, k, n); th != nil {
				return value.Undefined, th
			}
			for i, v := range args {
				if th := a.set(i, v); th != nil {
					return value.Undefined, th
				}
			}
		}
		return value.Number(float64(n + len(args))), a.setLength(n + len(args))
	})
	rt.method(ap, "slice", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "slice")
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 1), n, n)
		if th != nil {
			return value.Undefined, th
		}
		if start <= end && a.o.IsArray() && end <= int(a.o.Length()) && a.o.Proto() == rt.ArrayProto && rt.arraySpeciesIntact(a.o) {
			if o := object.SliceArray(rt.Realm, rt.ArrayProto, a.o, uint32(start), uint32(end)); o != nil {
				return o.Value(), nil
			}
		}
		out, th := rt.arraySpeciesCreate(a.o, max(end-start, 0))
		if th != nil {
			return value.Undefined, th
		}
		j := 0
		for i := start; i < end; i, j = i+1, j+1 {
			if h, th := a.has(i); th != nil {
				return value.Undefined, th
			} else if !h {
				continue
			}
			v, th := a.get(i)
			if th != nil {
				return value.Undefined, th
			}
			if th := out.put(j, v); th != nil {
				return value.Undefined, th
			}
		}
		return out.o.Value(), out.setLength(max(j, 0))
	})
	rt.method(ap, "splice", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "splice")
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 0), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		del := 0
		switch {
		case len(args) == 1:
			del = n - start
		case len(args) > 1:
			d, th := rt.toIntegerOrInfinity(args[1])
			if th != nil {
				return value.Undefined, th
			}
			del = int(math.Min(math.Max(d, 0), float64(n-start)))
		}
		var items []value.Value
		if len(args) > 2 {
			items = args[2:]
		}
		if n+len(items)-del > 1<<53-1 {
			return value.Undefined, rt.typeError("Splicing would make an array-like's length exceed 2^53-1")
		}
		removed, th := rt.arraySpeciesCreate(a.o, del)
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; i < del; i++ {
			if h, th := a.has(start + i); th != nil {
				return value.Undefined, th
			} else if h {
				v, th := a.get(start + i)
				if th != nil {
					return value.Undefined, th
				}
				if th := removed.put(i, v); th != nil {
					return value.Undefined, th
				}
			}
		}
		if th := removed.setLength(del); th != nil {
			return value.Undefined, th
		}
		if len(items) != del {
			if th := rt.moveElems(a, start+del, start+len(items), n-start-del); th != nil {
				return value.Undefined, th
			}
			for i := n - 1; i >= n-del+len(items); i-- {
				if th := a.del(i); th != nil {
					return value.Undefined, th
				}
			}
		}
		for i, v := range items {
			if th := a.set(start+i, v); th != nil {
				return value.Undefined, th
			}
		}
		return removed.o.Value(), a.setLength(n - del + len(items))
	})
	rt.method(ap, "concat", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		out, th := rt.arraySpeciesCreate(o, 0)
		if th != nil {
			return value.Undefined, th
		}
		n := 0
		for i := -1; i < len(args); i++ {
			x := o.Value()
			if i >= 0 {
				x = args[i]
			}
			spread, th := rt.isConcatSpreadable(x)
			if th != nil {
				return value.Undefined, th
			}
			if !spread {
				if n >= 1<<53-1 {
					return value.Undefined, rt.typeError("Array too long")
				}
				if th := out.put(n, x); th != nil {
					return value.Undefined, th
				}
				n++
				continue
			}
			xo := object.Of(x)
			if out.plain && xo.IsArray() && int(out.o.Length()) == n && out.o.AppendArray(xo) {
				n = int(out.o.Length())
				continue
			}
			l, th := rt.lengthOf(x, xo)
			if th != nil {
				return value.Undefined, th
			}
			if n+l > 1<<53-1 {
				return value.Undefined, rt.typeError("Array too long")
			}
			xa := arrayLike{rt, x, xo}
			for i := 0; i < l; i++ {
				if h, th := xa.has(i); th != nil {
					return value.Undefined, th
				} else if h {
					v, th := xa.get(i)
					if th != nil {
						return value.Undefined, th
					}
					if th := out.put(n+i, v); th != nil {
						return value.Undefined, th
					}
				}
			}
			n += l
		}
		return out.o.Value(), out.setLength(n)
	})
	join := func(rt *Runtime, this value.Value, sepv value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "concat")
		if th != nil {
			return value.Undefined, th
		}
		sep := atom.New(",")
		if !sepv.IsUndefined() {
			if sep, th = rt.ToString(sepv); th != nil {
				return value.Undefined, th
			}
		}
		if slices.Contains(rt.joining, a.o) {
			return atom.Empty.Value(), nil
		}
		rt.joining = append(rt.joining, a.o)
		defer rt.joined()
		var parts []uint16
		latin := sep.IsLatin1()
		var room [256]byte
		lb := room[:0]
		for i := 0; i < n; i++ {
			if len(lb)+len(parts) > atom.MaxLen {
				return value.Undefined, rt.rangeError("Invalid string length")
			}
			if i > 0 {
				if latin {
					lb = append(lb, sep.Latin1()...)
				} else {
					parts = append(parts, sep.UTF16()...)
				}
			}
			v, th := a.get(i)
			if th != nil {
				return value.Undefined, th
			}
			if v.IsNullish() {
				continue
			}
			s, th := rt.ToString(v)
			if th != nil {
				return value.Undefined, th
			}
			if latin && s.IsLatin1() {
				lb = append(lb, s.Latin1()...)
				continue
			}
			if latin {
				parts = append(parts, atom.FromLatin1(string(lb)).UTF16()...)
				lb, latin = nil, false
			}
			parts = append(parts, s.UTF16()...)
		}
		if len(lb)+len(parts) > atom.MaxLen {
			return value.Undefined, rt.rangeError("Invalid string length")
		}
		if latin {
			return atom.FromLatin1(string(lb)).Value(), nil
		}
		return atom.FromUTF16(parts).Value(), nil
	}
	rt.method(ap, "join", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return join(rt, this, arg(args, 0))
	})
	rt.method(ap, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		f, th := rt.getProp(o.Value(), o, rt.key("join"))
		if th != nil {
			return value.Undefined, th
		}
		if fnOfValue(f) == nil {
			return rt.objectToString(o.Value())
		}
		return rt.Call(f, o.Value(), nil)
	})
	rt.method(ap, "reverse", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "reverse")
		if th != nil {
			return value.Undefined, th
		}
		for lo, hi := 0, n-1; lo < hi; lo, hi = lo+1, hi-1 {
			var lv, hv value.Value
			lh, th := a.has(lo)
			if th != nil {
				return value.Undefined, th
			}
			if lh {
				if lv, th = a.get(lo); th != nil {
					return value.Undefined, th
				}
			}
			hh, th := a.has(hi)
			if th != nil {
				return value.Undefined, th
			}
			if hh {
				if hv, th = a.get(hi); th != nil {
					return value.Undefined, th
				}
			}
			if !lh && !hh {
				continue
			}
			for _, x := range []struct {
				i   int
				has bool
				v   value.Value
			}{{lo, hh, hv}, {hi, lh, lv}} {
				var th *Throw
				if x.has {
					th = a.set(x.i, x.v)
				} else {
					th = a.del(x.i)
				}
				if th != nil {
					return value.Undefined, th
				}
			}
		}
		return a.v, nil
	})
	search := func(name string, last, includes bool) {
		rt.method(ap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			a, n, th := rt.arrayThis(this, name)
			if th != nil {
				return value.Undefined, th
			}
			notFound := value.Int(-1)
			if includes {
				notFound = value.False
			}
			if n == 0 {
				return notFound, nil
			}
			x := arg(args, 0)
			from, step, stop := 0, 1, n
			if last {
				from, step, stop = n-1, -1, -1
				if len(args) > 1 {
					f, th := rt.toIntegerOrInfinity(args[1])
					if th != nil {
						return value.Undefined, th
					}
					if f < 0 {
						f += float64(n)
					}
					from = int(math.Min(f, float64(n-1)))
				}
			} else if len(args) > 1 {
				f, th := rt.relIndex(args[1], n, 0)
				if th != nil {
					return value.Undefined, th
				}
				from = f
			}
			for i := from; i != stop && i >= 0 && i < n; i += step {
				if !includes {
					if h, th := a.has(i); th != nil {
						return value.Undefined, th
					} else if !h {
						continue
					}
				}
				v, th := a.get(i)
				if th != nil {
					return value.Undefined, th
				}
				if includes {
					if atom.SameValue(v, x) || v.IsNumber() && x.IsNumber() && value.NumEquals(v, x) {
						return value.True, nil
					}
				} else if atom.StrictEquals(v, x) {
					return value.Number(float64(i)), nil
				}
			}
			return notFound, nil
		})
	}
	search("indexOf", false, false)
	search("lastIndexOf", true, false)
	search("includes", false, true)

	// The iterating methods: fn(element, index, array) for each element
	// present.
	const (
		itForEach = iota
		itMap
		itFilter
		itSome
		itEvery
		itFind
		itFindIndex
	)
	iterate := func(name string, kind int) {
		rt.method(ap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			a, n, th := rt.arrayThis(this, name)
			if th != nil {
				return value.Undefined, th
			}
			fn, th := rt.callback(arg(args, 0), name)
			if th != nil {
				return value.Undefined, th
			}
			thisArg := arg(args, 1)
			var out outArray
			switch kind {
			case itMap:
				if out, th = rt.arraySpeciesCreate(a.o, n); th != nil {
					return value.Undefined, th
				}
			case itFilter:
				if out, th = rt.arraySpeciesCreate(a.o, 0); th != nil {
					return value.Undefined, th
				}
			}
			outN := 0
			var cargs [3]value.Value
			for i := 0; i < n; i++ {
				v, own := a.o.Elem(uint32(i))
				if !own {
					if kind != itFind && kind != itFindIndex {
						if h, th := a.has(i); th != nil {
							return value.Undefined, th
						} else if !h {
							continue
						}
					}
					var th *Throw
					if v, th = a.get(i); th != nil {
						return value.Undefined, th
					}
				}
				cargs = [3]value.Value{v, value.Number(float64(i)), a.v}
				r, th := rt.Call(fn, thisArg, cargs[:])
				if th != nil {
					return value.Undefined, th
				}
				switch kind {
				case itMap:
					if th := out.put(i, r); th != nil {
						return value.Undefined, th
					}
				case itFilter:
					if truthy(r) {
						if th := out.put(outN, v); th != nil {
							return value.Undefined, th
						}
						outN++
					}
				case itSome:
					if truthy(r) {
						return value.True, nil
					}
				case itEvery:
					if !truthy(r) {
						return value.False, nil
					}
				case itFind:
					if truthy(r) {
						return v, nil
					}
				case itFindIndex:
					if truthy(r) {
						return value.Number(float64(i)), nil
					}
				}
			}
			switch kind {
			case itMap, itFilter:
				return out.o.Value(), nil
			case itSome:
				return value.False, nil
			case itEvery:
				return value.True, nil
			case itFindIndex:
				return value.Int(-1), nil
			}
			return value.Undefined, nil
		})
	}
	iterate("forEach", itForEach)
	iterate("map", itMap)
	iterate("filter", itFilter)
	iterate("some", itSome)
	iterate("every", itEvery)
	iterate("find", itFind)
	iterate("findIndex", itFindIndex)
	reduce := func(name string, right bool) {
		rt.method(ap, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			a, n, th := rt.arrayThis(this, name)
			if th != nil {
				return value.Undefined, th
			}
			fn, th := rt.callback(arg(args, 0), name)
			if th != nil {
				return value.Undefined, th
			}
			i, step := 0, 1
			if right {
				i, step = n-1, -1
			}
			var acc value.Value
			if len(args) > 1 {
				acc = args[1]
			} else {
				for ; i >= 0 && i < n; i += step {
					if h, th := a.has(i); th != nil {
						return value.Undefined, th
					} else if h {
						break
					}
				}
				if i < 0 || i >= n {
					return value.Undefined, rt.typeError("Reduce of empty array with no initial value")
				}
				if acc, th = a.get(i); th != nil {
					return value.Undefined, th
				}
				i += step
			}
			var cargs [4]value.Value
			for ; i >= 0 && i < n; i += step {
				if h, th := a.has(i); th != nil {
					return value.Undefined, th
				} else if !h {
					continue
				}
				v, th := a.get(i)
				if th != nil {
					return value.Undefined, th
				}
				cargs = [4]value.Value{acc, v, value.Number(float64(i)), a.v}
				if acc, th = rt.Call(fn, value.Undefined, cargs[:]); th != nil {
					return value.Undefined, th
				}
			}
			return acc, nil
		})
	}
	reduce("reduce", false)
	reduce("reduceRight", true)
	rt.method(ap, "fill", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		a, n, th := rt.arrayThis(this, "fill")
		if th != nil {
			return value.Undefined, th
		}
		start, th := rt.relIndex(arg(args, 1), n, 0)
		if th != nil {
			return value.Undefined, th
		}
		end, th := rt.relIndex(arg(args, 2), n, n)
		if th != nil {
			return value.Undefined, th
		}
		for i := start; i < end; i++ {
			if th := a.set(i, arg(args, 0)); th != nil {
				return value.Undefined, th
			}
		}
		return a.v, nil
	})
	rt.method(ap, "sort", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		cmp := arg(args, 0)
		if !cmp.IsUndefined() && fnOfValue(cmp) == nil {
			return value.Undefined, rt.typeError("The comparison function must be either a function or undefined: %s", rt.shown(cmp))
		}
		a, n, th := rt.arrayThis(this, "sort")
		if th != nil {
			return value.Undefined, th
		}
		var vals []value.Value
		for i := 0; i < n; i++ {
			if h, th := a.has(i); th != nil {
				return value.Undefined, th
			} else if !h {
				continue
			}
			v, th := a.get(i)
			if th != nil {
				return value.Undefined, th
			}
			vals = append(vals, v)
		}
		vals, th = rt.sortValues(vals, cmp)
		if th != nil {
			return value.Undefined, th
		}
		i := 0
		for _, v := range vals {
			if th := a.set(i, v); th != nil {
				return value.Undefined, th
			}
			i++
		}
		for ; i < n; i++ {
			if th := a.del(i); th != nil {
				return value.Undefined, th
			}
		}
		return a.v, nil
	})
}

// moveElems moves count elements from index from to index to (in the
// order that doesn't overwrite any before it's moved), holes included.
func (rt *Runtime) moveElems(a arrayLike, from, to, count int) *Throw {
	step := func(i int) *Throw {
		if h, th := a.has(from + i); th != nil {
			return th
		} else if h {
			v, th := a.get(from + i)
			if th != nil {
				return th
			}
			return a.set(to+i, v)
		}
		return a.del(to + i)
	}
	if from > to {
		for i := 0; i < count; i++ {
			if th := step(i); th != nil {
				return th
			}
		}
	} else {
		for i := count - 1; i >= 0; i-- {
			if th := step(i); th != nil {
				return th
			}
		}
	}
	return nil
}

// arrayFrom is Array.from(items, mapfn, thisArg) called on c.
func (rt *Runtime) arrayFrom(c value.Value, array *Function, args []value.Value) (value.Value, *Throw) {
	items, mapfn, thisArg := arg(args, 0), arg(args, 1), arg(args, 2)
	if !mapfn.IsUndefined() && fnOfValue(mapfn) == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(mapfn))
	}
	cf := fnOfValue(c)
	custom := cf != nil && cf != array && cf.IsConstructor()
	create := func(n []value.Value) (*object.Object, *Throw) {
		if !custom {
			return rt.NewArray(nil), nil
		}
		v, th := rt.construct(cf, n, &cf.Object)
		if th != nil {
			return nil, th
		}
		return object.Of(v), nil
	}
	var cargs [2]value.Value
	put := func(a *object.Object, i int, v value.Value) *Throw {
		if !mapfn.IsUndefined() {
			var th *Throw
			cargs = [2]value.Value{v, value.Number(float64(i))}
			if v, th = rt.Call(mapfn, thisArg, cargs[:]); th != nil {
				return th
			}
		}
		if !custom && a.IsArray() && a.SetIndex(uint32(i), v) {
			return nil
		}
		key := rt.Atoms.IndexAtom(uint32(i))
		if i > math.MaxUint32-2 {
			key = rt.key(value.NumberToString(float64(i)))
		}
		ok, th := rt.defineOwn(a, key, descriptor{Property: object.Property{Value: v, Flags: object.Default}, has: hasValue | hasWritable | hasEnumerable | hasConfigurable})
		if th == nil && !ok {
			th = rt.typeError("Cannot add property %d, object is not extensible", i)
		}
		return th
	}
	setLength := func(a *object.Object, n int) *Throw {
		return rt.setWithReceiver(a, rt.atoms.length, value.Number(float64(n)), a.Value(), true)
	}
	m, th := rt.Get(items, rt.sym.iterator.Atom())
	if th != nil {
		return value.Undefined, th
	}
	if !m.IsNullish() {
		if fnOfValue(m) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(m))
		}
		a, th := create(nil)
		if th != nil {
			return value.Undefined, th
		}
		it, th := rt.Call(m, items, nil)
		if th != nil {
			return value.Undefined, th
		}
		if !isObject(it) {
			return value.Undefined, rt.typeError("Result of the Symbol.iterator method is not an object")
		}
		next, th := rt.Get(it, rt.key("next"))
		if th != nil {
			return value.Undefined, th
		}
		for i := 0; ; i++ {
			v, done, th := rt.iterStep(it, next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				return a.Value(), setLength(a, i)
			}
			if th := put(a, i, v); th != nil {
				rt.iterClose(it, true)
				return value.Undefined, th
			}
		}
	}
	src, th := rt.ToObject(items)
	if th != nil {
		return value.Undefined, th
	}
	n, th := rt.lengthOf(src.Value(), src)
	if th != nil {
		return value.Undefined, th
	}
	a, th := create([]value.Value{value.Number(float64(n))})
	if th != nil {
		return value.Undefined, th
	}
	if !custom {
		if n > math.MaxUint32 {
			return value.Undefined, rt.rangeError("Invalid array length")
		}
		a.SetLength(uint32(n))
	}
	for i := 0; i < n; i++ {
		v := value.Undefined // (often all there is: {length: n})
		if !src.Unindexed() {
			if v, th = (arrayLike{rt, src.Value(), src}).get(i); th != nil {
				return value.Undefined, th
			}
		}
		if th := put(a, i, v); th != nil {
			return value.Undefined, th
		}
	}
	return a.Value(), setLength(a, n)
}

// joined ends the joining of the last array begun.
func (rt *Runtime) joined() {
	rt.joining[len(rt.joining)-1] = nil
	rt.joining = rt.joining[:len(rt.joining)-1]
}
