package interp

import (
	"math"
	"weak"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- Map and Set

// mapData is a Map's or Set's entries, in insertion order (deleted ones
// left as holes until a compaction), and a hash index over them keyed by
// SameValueZero.
type mapData struct {
	set     bool // a Set's (values only)
	entries []mapEntry
	live    int
	slots   []int32 // open addressing: an entry's index, slotEmpty or slotGone
	iters   []weak.Pointer[mapIter]
}

type mapEntry struct {
	k, v value.Value // k is a hole: deleted
	h    uint32
}

const (
	slotEmpty int32 = -1
	slotGone  int32 = -2
)

// mapIter is a Map or Set iterator (or forEach's walk): i is the next
// entry, kept right when the entries are compacted or cleared.
type mapIter struct {
	set  bool     // a Set's
	m    *mapData // nil: done
	i    int
	kind uint8 // 0 keys, 1 values, 2 entries
}

// normKey is SameValueZero's key: -0 as +0, numbers as one kind.
func normKey(v value.Value) value.Value {
	if v.Kind() == value.KindFloat {
		f := v.Float64()
		if f == 0 {
			return value.Int(0)
		}
		if i := int32(f); float64(i) == f {
			return value.Int(i)
		}
	}
	return v
}

func hashKey(v value.Value) uint32 {
	if s := atom.StringOf(v); s != nil {
		return s.Hash()
	}
	if b := value.BigIntOf(v); b != nil {
		return atom.FromLatin1(b.Text(36)).Hash() ^ 0x9e3779b9
	}
	var x uint64
	switch v.Kind() {
	case value.KindInt:
		x = uint64(uint32(v.AsInt())) | 1<<40
	case value.KindFloat:
		f := v.Float64()
		if f != f {
			f = math.NaN()
		}
		x = math.Float64bits(f)
	case value.KindUndefined:
		x = 1
	case value.KindNull:
		x = 2
	case value.KindBool:
		x = 3
		if v.AsBool() {
			x = 4
		}
	default:
		x = uint64(uintptr(v.Pointer()))
		if v.IsTwin() {
			x = value.TwinOf(v)
		}
	}
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	return uint32(x) | 1
}

func sameKey(a, b value.Value) bool {
	if a.IsNumber() && b.IsNumber() {
		fa, fb := a.Float64(), b.Float64()
		return fa == fb || fa != fa && fb != fb
	}
	return atom.StrictEquals(a, b)
}

// find is k's entry index, or -1 (k normalized).
func (m *mapData) find(k value.Value, h uint32) int {
	if len(m.slots) == 0 {
		return -1
	}
	mask := uint32(len(m.slots) - 1)
	for i := h & mask; ; i = (i + 1) & mask {
		switch s := m.slots[i]; s {
		case slotEmpty:
			return -1
		case slotGone:
		default:
			if e := &m.entries[s]; e.h == h && sameKey(e.k, k) {
				return int(s)
			}
		}
	}
}

func (m *mapData) get(k value.Value) (value.Value, bool) {
	k = normKey(k)
	if i := m.find(k, hashKey(k)); i >= 0 {
		return m.entries[i].v, true
	}
	return value.Undefined, false
}

func (m *mapData) has(k value.Value) bool {
	k = normKey(k)
	return m.find(k, hashKey(k)) >= 0
}

func (m *mapData) put(k, v value.Value) {
	k = normKey(k)
	h := hashKey(k)
	if i := m.find(k, h); i >= 0 {
		m.entries[i].v = v
		return
	}
	if len(m.entries) == cap(m.entries) && m.live < len(m.entries)/2 {
		m.compact()
	}
	if (len(m.entries)+1)*2 > len(m.slots) {
		m.rehash(len(m.entries) + 1)
	}
	m.entries = append(m.entries, mapEntry{k: k, v: v, h: h})
	m.live++
	m.insertSlot(h, int32(len(m.entries)-1))
}

func (m *mapData) insertSlot(h uint32, idx int32) {
	mask := uint32(len(m.slots) - 1)
	i := h & mask
	for m.slots[i] >= 0 {
		i = (i + 1) & mask
	}
	m.slots[i] = idx
}

// rehash rebuilds the index with room for n entries.
func (m *mapData) rehash(n int) {
	size := 8
	for size < n*2 {
		size *= 2
	}
	m.slots = make([]int32, size)
	for i := range m.slots {
		m.slots[i] = slotEmpty
	}
	for i := range m.entries {
		if e := &m.entries[i]; !e.k.IsHole() {
			m.insertSlot(e.h, int32(i))
		}
	}
}

func (m *mapData) delete(k value.Value) bool {
	k = normKey(k)
	h := hashKey(k)
	if len(m.slots) == 0 {
		return false
	}
	mask := uint32(len(m.slots) - 1)
	for i := h & mask; ; i = (i + 1) & mask {
		switch s := m.slots[i]; s {
		case slotEmpty:
			return false
		case slotGone:
		default:
			if e := &m.entries[s]; e.h == h && sameKey(e.k, k) {
				m.slots[i] = slotGone
				e.k, e.v = value.Hole, value.Undefined
				m.live--
				return true
			}
		}
	}
}

// liveIters calls f with each live iterator, dropping the collected.
func (m *mapData) liveIters(f func(*mapIter)) {
	j := 0
	for _, w := range m.iters {
		if it := w.Value(); it != nil && it.m == m {
			f(it)
			m.iters[j] = w
			j++
		}
	}
	clear(m.iters[j:])
	m.iters = m.iters[:j]
}

// compact drops the deleted entries, moving iterators with them.
func (m *mapData) compact() {
	before := make([]int, len(m.entries)+1) // live entries before each index
	j := 0
	for i := range m.entries {
		before[i] = j
		if !m.entries[i].k.IsHole() {
			m.entries[j] = m.entries[i]
			j++
		}
	}
	before[len(m.entries)] = j
	clear(m.entries[j:])
	m.entries = m.entries[:j]
	m.liveIters(func(it *mapIter) { it.i = before[min(it.i, len(before)-1)] })
	m.rehash(j)
}

func (m *mapData) clear() {
	m.entries, m.slots, m.live = nil, nil, 0
	m.liveIters(func(it *mapIter) { it.i = 0 })
}

func (m *mapData) iter(kind uint8) *mapIter {
	it := &mapIter{set: m.set, m: m, kind: kind}
	if len(m.iters) >= 16 && len(m.iters)&(len(m.iters)-1) == 0 {
		m.liveIters(func(*mapIter) {}) // (sweep the collected now and then)
	}
	m.iters = append(m.iters, weak.Make(it))
	return it
}

// next is the iterator's next entry, or false when it's done.
func (it *mapIter) next() (mapEntry, bool) {
	m := it.m
	if m == nil {
		return mapEntry{}, false
	}
	for it.i < len(m.entries) {
		e := m.entries[it.i]
		it.i++
		if !e.k.IsHole() {
			return e, true
		}
	}
	it.m = nil
	return mapEntry{}, false
}

// mapIterStep is it's next value, and whether there was one.
func (rt *Runtime) mapIterStep(it *mapIter) (value.Value, bool) {
	e, ok := it.next()
	if !ok {
		return value.Undefined, false
	}
	second := e.v
	if it.set {
		second = e.k
	}
	switch it.kind {
	case 0:
		return e.k, true
	case 1:
		return second, true
	}
	return rt.NewArray([]value.Value{e.k, second}).Value(), true
}

func mapDataOf(v value.Value, set bool) *mapData {
	if o := object.Of(v); o != nil {
		if m, ok := o.Host().(*mapData); ok && m.set == set {
			return m
		}
	}
	return nil
}

func (rt *Runtime) setupMapSet() {
	for _, set := range []bool{false, true} {
		rt.setupCollection(set)
	}
	rt.setupWeakCollections()
}

func (rt *Runtime) setupCollection(set bool) {
	name, adder := "Map", "set"
	if set {
		name, adder = "Set", "add"
	}
	proto := object.New(rt.Realm, rt.ObjectProto)
	if set {
		rt.cloneProtosOf().set = proto
	} else {
		rt.cloneProtosOf().m = proto
	}
	ctor := rt.ctorGlobal(name, 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor %s requires 'new'", name)
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		o, th := rt.ordinaryCreateFromConstructor(nt, proto)
		if th != nil {
			return value.Undefined, th
		}
		o.SetHost(&mapData{set: set})
		src := arg(args, 0)
		if src.IsNullish() {
			return o.Value(), nil
		}
		add, th := rt.Get(o.Value(), rt.key(adder))
		if th != nil {
			return value.Undefined, th
		}
		if fnOfValue(add) == nil {
			return value.Undefined, rt.typeError("'%s' returned for property '%s' of object '#<%s>' is not a function", rt.describe(add), adder, name)
		}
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
			args := []value.Value{item}
			if !set {
				if !isObject(item) {
					rt.iterClose(it, true)
					return value.Undefined, rt.typeError("Iterator value %s is not an entry object", rt.describe(item))
				}
				k, th := rt.Get(item, rt.Atoms.IndexAtom(0))
				if th == nil {
					var v value.Value
					v, th = rt.Get(item, rt.Atoms.IndexAtom(1))
					args = []value.Value{k, v}
				}
				if th != nil {
					rt.iterClose(it, true)
					return value.Undefined, th
				}
			}
			if _, th := rt.Call(add, o.Value(), args); th != nil {
				rt.iterClose(it, true)
				return value.Undefined, th
			}
		}
	}, proto)
	rt.getter(&ctor.Object, rt.sym.species.Atom(), "[Symbol.species]", func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return this, nil
	})
	rt.tag(proto, name)

	this := func(rt *Runtime, v value.Value, m string) (*mapData, *Throw) {
		if d := mapDataOf(v, set); d != nil {
			return d, nil
		}
		return nil, rt.typeError("Method %s.prototype.%s called on incompatible receiver %s", name, m, rt.shown(v))
	}
	method := func(m string, length int, f func(rt *Runtime, d *mapData, this value.Value, args []value.Value) (value.Value, *Throw)) *Function {
		return rt.method(proto, m, length, func(rt *Runtime, tv value.Value, args []value.Value) (value.Value, *Throw) {
			d, th := this(rt, tv, m)
			if th != nil {
				return value.Undefined, th
			}
			return f(rt, d, tv, args)
		})
	}
	if set {
		method("add", 1, func(rt *Runtime, d *mapData, this value.Value, args []value.Value) (value.Value, *Throw) {
			d.put(arg(args, 0), value.Undefined)
			return this, nil
		})
		rt.setupSetMethods(proto)
	} else {
		method("getOrInsert", 2, func(rt *Runtime, d *mapData, _ value.Value, args []value.Value) (value.Value, *Throw) {
			if v, ok := d.get(arg(args, 0)); ok {
				return v, nil
			}
			d.put(arg(args, 0), arg(args, 1))
			return arg(args, 1), nil
		})
		method("getOrInsertComputed", 2, func(rt *Runtime, d *mapData, _ value.Value, args []value.Value) (value.Value, *Throw) {
			f := arg(args, 1)
			if fnOfValue(f) == nil {
				return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
			}
			k := normKey(arg(args, 0))
			if v, ok := d.get(k); ok {
				return v, nil
			}
			v, th := rt.Call(f, value.Undefined, []value.Value{k})
			if th != nil {
				return value.Undefined, th
			}
			d.put(k, v)
			return v, nil
		})
		method("get", 1, func(rt *Runtime, d *mapData, _ value.Value, args []value.Value) (value.Value, *Throw) {
			v, _ := d.get(arg(args, 0))
			return v, nil
		})
		method("set", 2, func(rt *Runtime, d *mapData, this value.Value, args []value.Value) (value.Value, *Throw) {
			d.put(arg(args, 0), arg(args, 1))
			return this, nil
		})
	}
	method("has", 1, func(rt *Runtime, d *mapData, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return value.Bool(d.has(arg(args, 0))), nil
	})
	method("delete", 1, func(rt *Runtime, d *mapData, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return value.Bool(d.delete(arg(args, 0))), nil
	})
	method("clear", 0, func(rt *Runtime, d *mapData, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		d.clear()
		return value.Undefined, nil
	})
	method("forEach", 1, func(rt *Runtime, d *mapData, this value.Value, args []value.Value) (value.Value, *Throw) {
		f := arg(args, 0)
		if fnOfValue(f) == nil {
			return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
		}
		it := d.iter(0)
		for {
			e, ok := it.next()
			if !ok {
				return value.Undefined, nil
			}
			v := e.v
			if set {
				v = e.k
			}
			if _, th := rt.Call(f, arg(args, 1), []value.Value{v, e.k, this}); th != nil {
				return value.Undefined, th
			}
		}
	})
	rt.getter(proto, rt.key("size"), "size", func(rt *Runtime, tv value.Value, _ []value.Value) (value.Value, *Throw) {
		d, th := this(rt, tv, "size")
		if th != nil {
			return value.Undefined, th
		}
		return value.Int(int32(d.live)), nil
	})

	// Map Iterator and Set Iterator
	ip := object.New(rt.Realm, rt.IteratorProto)
	next := rt.method(ip, "next", 0, func(rt *Runtime, tv value.Value, _ []value.Value) (value.Value, *Throw) {
		var it *mapIter
		if o := object.Of(tv); o != nil {
			it, _ = o.Host().(*mapIter)
		}
		if it == nil || it.set != set {
			return value.Undefined, rt.typeError("next method called on an incompatible receiver %s", rt.shown(tv))
		}
		v, more := rt.mapIterStep(it)
		return rt.iterResult(v, !more).Value(), nil
	})
	if set {
		rt.setIterNext = next
	} else {
		rt.mapIterNext = next
	}
	rt.tag(ip, name+" Iterator")
	iterMethod := func(m string, kind uint8) *Function {
		return method(m, 0, func(rt *Runtime, d *mapData, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			o := object.New(rt.Realm, ip)
			o.SetHost(d.iter(kind))
			return o.Value(), nil
		})
	}
	var def *Function
	if set {
		def = iterMethod("values", 1)
		proto.DefineOwnProperty(rt.key("keys"), object.Property{Value: def.Value(), Flags: object.Writable | object.Configurable})
		iterMethod("entries", 2)
	} else {
		iterMethod("keys", 0)
		iterMethod("values", 1)
		def = iterMethod("entries", 2)
	}
	proto.DefineOwnProperty(rt.sym.iterator.Atom(), object.Property{Value: def.Value(), Flags: object.Writable | object.Configurable})

	if !set {
		rt.method(&ctor.Object, "groupBy", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			f := arg(args, 1)
			if fnOfValue(f) == nil {
				return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
			}
			if arg(args, 0).IsNullish() {
				return value.Undefined, rt.typeError("Map.groupBy called on null or undefined")
			}
			it, next, th := rt.getIterator(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			d := &mapData{}
			for n := 0; ; n++ {
				v, done, th := rt.iterStep(it, next)
				if th != nil {
					return value.Undefined, th
				}
				if done {
					break
				}
				k, th := rt.Call(f, value.Undefined, []value.Value{v, value.Number(float64(n))})
				if th != nil {
					rt.iterClose(it, true)
					return value.Undefined, th
				}
				g, ok := d.get(k)
				if !ok {
					g = rt.NewArray(nil).Value()
					d.put(k, g)
				}
				ga := object.Of(g)
				ga.SetIndex(ga.Length(), v)
			}
			o := object.New(rt.Realm, proto)
			o.SetHost(d)
			return o.Value(), nil
		})
	}
}

// ---- WeakMap and WeakSet

// weakData is a WeakMap's or WeakSet's entries, keyed weakly: an entry
// whose key's been collected is swept now and then. (Its value is held
// strongly, so a value that refers to its own key keeps both.)
type weakData struct {
	set   bool
	m     map[weak.Pointer[value.Header]]value.Value
	sweep int // the size to sweep at next
}

func weakKey(v value.Value) weak.Pointer[value.Header] {
	return weak.Make((*value.Header)(v.Pointer()))
}

func (w *weakData) put(k, v value.Value) {
	if w.m == nil {
		w.m = map[weak.Pointer[value.Header]]value.Value{}
		w.sweep = 64
	}
	w.m[weakKey(k)] = v
	if len(w.m) >= w.sweep {
		for wk := range w.m {
			if wk.Value() == nil {
				delete(w.m, wk)
			}
		}
		w.sweep = max(64, len(w.m)*2)
	}
}

// canBeHeldWeakly is CanBeHeldWeakly: an object, or a symbol not in the
// registry.
func (rt *Runtime) canBeHeldWeakly(v value.Value) bool {
	if isObject(v) {
		return true
	}
	if s := atom.SymbolOf(v); s != nil {
		return !rt.symRegistered(s)
	}
	return false
}

func (rt *Runtime) setupWeakCollections() {
	for _, set := range []bool{false, true} {
		set := set
		name, adder := "WeakMap", "set"
		if set {
			name, adder = "WeakSet", "add"
		}
		proto := object.New(rt.Realm, rt.ObjectProto)
		rt.tag(proto, name)
		this := func(rt *Runtime, v value.Value, m string) (*weakData, *Throw) {
			if o := object.Of(v); o != nil {
				if w, ok := o.Host().(*weakData); ok && w.set == set {
					return w, nil
				}
			}
			return nil, rt.typeError("Method %s.prototype.%s called on incompatible receiver %s", name, m, rt.shown(v))
		}
		method := func(m string, length int, f func(rt *Runtime, w *weakData, this value.Value, args []value.Value) (value.Value, *Throw)) {
			rt.method(proto, m, length, func(rt *Runtime, tv value.Value, args []value.Value) (value.Value, *Throw) {
				w, th := this(rt, tv, m)
				if th != nil {
					return value.Undefined, th
				}
				return f(rt, w, tv, args)
			})
		}
		invalid := func(rt *Runtime, v value.Value) *Throw {
			if set {
				return rt.typeError("Invalid value used in weak set")
			}
			return rt.typeError("Invalid value used as weak map key")
		}
		add := func(rt *Runtime, w *weakData, this value.Value, args []value.Value) (value.Value, *Throw) {
			k := arg(args, 0)
			if !rt.canBeHeldWeakly(k) {
				return value.Undefined, invalid(rt, k)
			}
			w.put(k, arg(args, 1))
			return this, nil
		}
		if set {
			method("add", 1, add)
		} else {
			method("set", 2, add)
			method("getOrInsert", 2, func(rt *Runtime, w *weakData, _ value.Value, args []value.Value) (value.Value, *Throw) {
				k := arg(args, 0)
				if !rt.canBeHeldWeakly(k) {
					return value.Undefined, invalid(rt, k)
				}
				if v, ok := w.m[weakKey(k)]; ok {
					return v, nil
				}
				w.put(k, arg(args, 1))
				return arg(args, 1), nil
			})
			method("getOrInsertComputed", 2, func(rt *Runtime, w *weakData, _ value.Value, args []value.Value) (value.Value, *Throw) {
				k, f := arg(args, 0), arg(args, 1)
				if !rt.canBeHeldWeakly(k) {
					return value.Undefined, invalid(rt, k)
				}
				if fnOfValue(f) == nil {
					return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
				}
				if v, ok := w.m[weakKey(k)]; ok {
					return v, nil
				}
				v, th := rt.Call(f, value.Undefined, []value.Value{k})
				if th != nil {
					return value.Undefined, th
				}
				w.put(k, v)
				return v, nil
			})
			method("get", 1, func(rt *Runtime, w *weakData, _ value.Value, args []value.Value) (value.Value, *Throw) {
				if k := arg(args, 0); rt.canBeHeldWeakly(k) {
					if v, ok := w.m[weakKey(k)]; ok {
						return v, nil
					}
				}
				return value.Undefined, nil
			})
		}
		method("has", 1, func(rt *Runtime, w *weakData, _ value.Value, args []value.Value) (value.Value, *Throw) {
			if k := arg(args, 0); rt.canBeHeldWeakly(k) {
				_, ok := w.m[weakKey(k)]
				return value.Bool(ok), nil
			}
			return value.False, nil
		})
		method("delete", 1, func(rt *Runtime, w *weakData, _ value.Value, args []value.Value) (value.Value, *Throw) {
			if k := arg(args, 0); rt.canBeHeldWeakly(k) {
				wk := weakKey(k)
				if _, ok := w.m[wk]; ok {
					delete(w.m, wk)
					return value.True, nil
				}
			}
			return value.False, nil
		})
		rt.ctorGlobal(name, 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			return value.Undefined, rt.typeError("Constructor %s requires 'new'", name)
		}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
			o, th := rt.ordinaryCreateFromConstructor(nt, proto)
			if th != nil {
				return value.Undefined, th
			}
			o.SetHost(&weakData{set: set})
			src := arg(args, 0)
			if src.IsNullish() {
				return o.Value(), nil
			}
			addFn, th := rt.Get(o.Value(), rt.key(adder))
			if th != nil {
				return value.Undefined, th
			}
			if fnOfValue(addFn) == nil {
				return value.Undefined, rt.typeError("'%s' returned for property '%s' of object '#<%s>' is not a function", rt.describe(addFn), adder, name)
			}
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
				args := []value.Value{item}
				if !set {
					if !isObject(item) {
						rt.iterClose(it, true)
						return value.Undefined, rt.typeError("Iterator value %s is not an entry object", rt.describe(item))
					}
					k, th := rt.Get(item, rt.Atoms.IndexAtom(0))
					if th == nil {
						var v value.Value
						v, th = rt.Get(item, rt.Atoms.IndexAtom(1))
						args = []value.Value{k, v}
					}
					if th != nil {
						rt.iterClose(it, true)
						return value.Undefined, th
					}
				}
				if _, th := rt.Call(addFn, o.Value(), args); th != nil {
					rt.iterClose(it, true)
					return value.Undefined, th
				}
			}
		}, proto)
	}
}

// ---- the Set methods (union and the rest) and getOrInsert

// setRecord is GetSetRecord's: another set-like's size, has and keys.
type setRecord struct {
	o         value.Value
	size      float64
	has, keys value.Value
}

func (rt *Runtime) getSetRecord(v value.Value) (setRecord, *Throw) {
	if !isObject(v) {
		return setRecord{}, rt.typeError("%s is not an object", rt.describe(v))
	}
	raw, th := rt.Get(v, rt.key("size"))
	if th != nil {
		return setRecord{}, th
	}
	n, th := rt.toFloat(raw)
	if th != nil {
		return setRecord{}, th
	}
	if math.IsNaN(n) {
		return setRecord{}, rt.typeError("The 'size' property must be a number")
	}
	n = math.Trunc(n) + 0
	if n < 0 {
		return setRecord{}, rt.rangeError("'%s' is an invalid size", rt.describe(raw))
	}
	r := setRecord{o: v, size: n}
	for _, f := range []struct {
		name string
		dst  *value.Value
	}{{"has", &r.has}, {"keys", &r.keys}} {
		m, th := rt.Get(v, rt.key(f.name))
		if th != nil {
			return setRecord{}, th
		}
		if fnOfValue(m) == nil {
			return setRecord{}, rt.typeError("The '%s' property must be a function", f.name)
		}
		*f.dst = m
	}
	return r, nil
}

// hasIn is ToBoolean(Call(r.has, r.o, [v])).
func (rt *Runtime) hasIn(r setRecord, v value.Value) (bool, *Throw) {
	b, th := rt.Call(r.has, r.o, []value.Value{v})
	return truthy(b), th
}

// eachKey calls f with each of r's keys (from its keys()) until f says
// stop (and the iterator's closed).
func (rt *Runtime) eachKey(r setRecord, f func(k value.Value) (stop bool)) *Throw {
	it, th := rt.Call(r.keys, r.o, nil)
	if th != nil {
		return th
	}
	if !isObject(it) {
		return rt.typeError("keys() result %s is not an object", rt.describe(it))
	}
	next, th := rt.Get(it, rt.atoms.next)
	if th != nil {
		return th
	}
	if fnOfValue(next) == nil {
		return rt.typeError("%s is not a function", rt.shownAt(next))
	}
	for {
		v, done, th := rt.iterStep(it, next)
		if th != nil || done {
			return th
		}
		if f(normKey(v)) {
			return rt.iterClose(it, false)
		}
	}
}

func (d *mapData) copy() *mapData {
	c := &mapData{set: d.set}
	for _, e := range d.entries {
		if !e.k.IsHole() {
			c.put(e.k, e.v)
		}
	}
	return c
}

func (rt *Runtime) setupSetMethods(proto *object.Object) {
	newSet := func(rt *Runtime, d *mapData) value.Value {
		o := object.New(rt.Realm, proto)
		o.SetHost(d)
		return o.Value()
	}
	// method is a Set method taking another set-like.
	method := func(name string, f func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw)) {
		rt.method(proto, name, 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			d := mapDataOf(this, true)
			if d == nil {
				return value.Undefined, rt.typeError("Method Set.prototype.%s called on incompatible receiver %s", name, rt.shown(this))
			}
			r, th := rt.getSetRecord(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			return f(rt, d, r)
		})
	}
	// each calls f with each of d's elements, live, until it says stop.
	each := func(d *mapData, f func(k value.Value) (stop bool, th *Throw)) *Throw {
		it := d.iter(0)
		for {
			e, ok := it.next()
			if !ok {
				return nil
			}
			if stop, th := f(e.k); stop || th != nil {
				it.m = nil
				return th
			}
		}
	}
	method("union", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		res := d.copy()
		th := rt.eachKey(r, func(k value.Value) bool { res.put(k, value.Undefined); return false })
		return newSet(rt, res), th
	})
	method("intersection", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		res := &mapData{set: true}
		var th *Throw
		if float64(d.live) <= r.size {
			th = each(d, func(k value.Value) (bool, *Throw) {
				in, th := rt.hasIn(r, k)
				if in {
					res.put(k, value.Undefined)
				}
				return false, th
			})
		} else {
			th = rt.eachKey(r, func(k value.Value) bool {
				if d.has(k) {
					res.put(k, value.Undefined)
				}
				return false
			})
		}
		return newSet(rt, res), th
	})
	method("difference", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		res := d.copy()
		var th *Throw
		if float64(d.live) <= r.size {
			th = each(d, func(k value.Value) (bool, *Throw) {
				in, th := rt.hasIn(r, k)
				if in {
					res.delete(k)
				}
				return false, th
			})
		} else {
			th = rt.eachKey(r, func(k value.Value) bool { res.delete(k); return false })
		}
		return newSet(rt, res), th
	})
	method("symmetricDifference", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		res := d.copy()
		th := rt.eachKey(r, func(k value.Value) bool {
			if d.has(k) {
				res.delete(k)
			} else {
				res.put(k, value.Undefined)
			}
			return false
		})
		return newSet(rt, res), th
	})
	method("isSubsetOf", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		if float64(d.live) > r.size {
			return value.False, nil
		}
		result := true
		th := each(d, func(k value.Value) (bool, *Throw) {
			in, th := rt.hasIn(r, k)
			result = result && in
			return !in, th
		})
		return value.Bool(result), th
	})
	method("isSupersetOf", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		if float64(d.live) < r.size {
			return value.False, nil
		}
		result := true
		th := rt.eachKey(r, func(k value.Value) bool {
			result = d.has(k)
			return !result
		})
		return value.Bool(result), th
	})
	method("isDisjointFrom", func(rt *Runtime, d *mapData, r setRecord) (value.Value, *Throw) {
		result := true
		var th *Throw
		if float64(d.live) <= r.size {
			th = each(d, func(k value.Value) (bool, *Throw) {
				in, th := rt.hasIn(r, k)
				result = !in
				return in, th
			})
		} else {
			th = rt.eachKey(r, func(k value.Value) bool {
				result = !d.has(k)
				return !result
			})
		}
		return value.Bool(result), th
	})
}
