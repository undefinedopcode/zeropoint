package object

import (
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ElemKind is how an object's indexed properties are stored. An object
// only ever moves to a more general kind, in this order.
type ElemKind uint8

const (
	PackedInt   ElemKind = iota // int32s, no holes
	PackedFloat                 // float64s, no holes
	PackedAny                   // values, no holes
	Holey                       // values, with value.Hole for missing ones
	Sparse                      // a map: far-apart indexes, or attributes other than Default
)

// maxGap is how far past the end an element can be stored before the
// elements become sparse rather than holey.
const maxGap = 1024

// Elements are an object's indexed properties.
type Elements struct {
	kind     ElemKind
	lengthRO bool   // an array's length is read-only
	length   uint32 // an array's length
	// The dense kinds' elements: n of them, with room for room, at p:
	// int32s, float64s or values, by the kind (see ints, floats and
	// vals; one slice's worth, as an object only uses one).
	n, room uint32
	p       unsafe.Pointer
	sparse  map[uint32]elemProp
}

func (e *Elements) ints() []int32       { return unsafe.Slice((*int32)(e.p), e.room)[:e.n] }
func (e *Elements) floats() []float64   { return unsafe.Slice((*float64)(e.p), e.room)[:e.n] }
func (e *Elements) vals() []value.Value { return unsafe.Slice((*value.Value)(e.p), e.room)[:e.n] }

// int, float and val are where dense element i is (i < n: not checked
// but by the callers).
func (e *Elements) int(i uint32) *int32 { return (*int32)(unsafe.Add(e.p, uintptr(i)*4)) }

func (e *Elements) float(i uint32) *float64 { return (*float64)(unsafe.Add(e.p, uintptr(i)*8)) }

func (e *Elements) val(i uint32) *value.Value {
	return (*value.Value)(unsafe.Add(e.p, uintptr(i)*unsafe.Sizeof(value.Value{})))
}

// setInts makes the elements s (its kind PackedInt already, or about to
// be); setFloats and setVals likewise.
func (e *Elements) setInts(s []int32) {
	e.p, e.n, e.room = unsafe.Pointer(unsafe.SliceData(s)), uint32(len(s)), uint32(cap(s))
}

func (e *Elements) setFloats(s []float64) {
	e.p, e.n, e.room = unsafe.Pointer(unsafe.SliceData(s)), uint32(len(s)), uint32(cap(s))
}

func (e *Elements) setVals(s []value.Value) {
	e.p, e.n, e.room = unsafe.Pointer(unsafe.SliceData(s)), uint32(len(s)), uint32(cap(s))
}

type elemProp struct {
	v     value.Value
	flags Flags
}

// Kind is the elements' kind.
func (e *Elements) Kind() ElemKind { return e.kind }

// ElemKind is o's elements' kind (PackedInt when it has none).
func (o *Object) ElemKind() ElemKind {
	if o.elems == nil {
		return PackedInt
	}
	return o.elems.kind
}

// Len is one past the highest index stored densely (for Sparse, one
// past the highest index).
func (e *Elements) Len() uint32 {
	if e == nil {
		return 0
	}
	if e.kind != Sparse {
		return e.n
	}
	var n uint32
	for i := range e.sparse {
		n = max(n, i+1)
	}
	return n
}

func (e *Elements) get(i uint32) (value.Value, Flags, bool) {
	if e == nil {
		return value.Undefined, 0, false
	}
	switch e.kind {
	case PackedInt:
		if i < e.n {
			return value.Int(*e.int(i)), Default, true
		}
	case PackedFloat:
		if i < e.n {
			return value.Float(*e.float(i)), Default, true
		}
	case PackedAny, Holey:
		if i < e.n {
			if v := *e.val(i); !v.IsHole() {
				return v, Default, true
			}
		}
	default:
		if p, ok := e.sparse[i]; ok {
			return p.v, p.flags, true
		}
	}
	return value.Undefined, 0, false
}

// GetIndex is o's own element i (an *Accessor's value for an accessor).
func (o *Object) GetIndex(i uint32) (value.Value, bool) {
	if o.flags&classed == 0 {
		v, _, ok := o.elems.get(i)
		return v, ok
	}
	if f := o.ext.class.GetIndex; f != nil {
		if v, ok := f(o, i); ok {
			return v, true
		}
	}
	return o.getOwn(o.shape.realm.Atoms.IndexAtom(i))
}

// PutIndex is SetIndex for an assignment (o[i] = v by [[Set]]): it
// also reports false when adding the element would need a look along
// the prototype chain (some prototype has elements or is a Proxy).
// SetIndex, which doesn't look, is for defining elements on objects
// being built.
func (o *Object) PutIndex(i uint32, v value.Value) bool {
	// An element that's there, and plain (not an accessor or read-only,
	// which are Sparse's): no prototype matters.
	if e := o.elems; e != nil && o.flags&classed == 0 && e.kind < Sparse && i < e.Len() && (e.kind != Holey || !e.val(i).IsHole()) {
		e.set(i, v)
		return true
	}
	if o.shape.realm.indexedProtos {
		if _, _, ok := o.elems.get(i); !ok {
			return false
		}
	}
	return o.SetIndex(i, v)
}

// SetIndex is o[i] = v for an own element or a new one: the fast path
// of Set with an index key. It reports false when it can't do it here
// (a class hook, an accessor or read-only element, a non-extensible
// object), for the caller to use Set.
func (o *Object) SetIndex(i uint32, v value.Value) bool {
	e := o.elems
	if o.flags&classed != 0 || e == nil && o.shape.nonExt {
		return false
	}
	if e != nil && e.kind < Sparse && i < e.Len() && (e.kind != Holey || !e.val(i).IsHole()) {
		e.set(i, v)
		return true
	}
	if _, f, ok := e.get(i); ok {
		if f != Default {
			return false
		}
		e.set(i, v)
		return true
	}
	if o.shape.nonExt || o.shape.array && i >= e.length && e.lengthRO {
		return false
	}
	if o.flags&isProto != 0 {
		o.shape.realm.indexedProtos = true
	}
	if o.elems == nil {
		o.elems = &Elements{}
	}
	if !o.elems.add(i, v) {
		return false
	}
	if o.shape.array && i >= o.elems.length {
		o.elems.length = i + 1
	}
	return true
}

// set stores v at an index the elements hold (a sparse element keeping
// its flags).
func (e *Elements) set(i uint32, v value.Value) {
	switch e.kind {
	case PackedInt:
		if v.IsInt() {
			*e.int(i) = v.AsInt()
			return
		}
		if v.IsFloat() {
			e.toFloat()
			*e.float(i) = v.AsFloat()
			return
		}
		e.toAny(PackedAny)
		*e.val(i) = v
	case PackedFloat:
		if v.IsNumber() {
			*e.float(i) = v.Float64()
			return
		}
		e.toAny(PackedAny)
		*e.val(i) = v
	case PackedAny, Holey:
		*e.val(i) = v
	default:
		f := Default
		if p, ok := e.sparse[i]; ok {
			f = p.flags // (a writable element keeps its other attributes)
		}
		e.sparse[i] = elemProp{v, f}
	}
}

// roomier is s with room for another element: where the array is longer
// than what's in it (its length was set, and it's being filled), room
// for 64 or double at once, as far as its length.
func roomier[T any](s []T, length uint32) []T {
	if len(s) < cap(s) || uint32(len(s))+1 >= length {
		return s
	}
	return append(make([]T, 0, min(int(length), max(64, 2*len(s)))), s...)
}

// Elem is o's own plain element i (of an object with no hooks); false
// if there's none such.
func (o *Object) Elem(i uint32) (value.Value, bool) {
	e := o.elems
	if o.flags&classed != 0 || e == nil || e.kind >= Sparse || i >= e.Len() {
		return value.Undefined, false
	}
	v, _, ok := e.get(i)
	return v, ok
}

// Unindexed reports whether o has no elements, nor what it inherits from.
func (o *Object) Unindexed() bool {
	return o.flags&classed == 0 && (o.elems == nil || o.elems.kind < Sparse && o.elems.Len() == 0) && !o.shape.realm.indexedProtos
}

// add stores a new element at i.
func (e *Elements) add(i uint32, v value.Value) bool {
	n := e.Len()
	switch {
	case e.kind == Sparse:
		e.sparse[i] = elemProp{v, Default}
		return true
	case i < n: // a hole
		*e.val(i) = v
		return true
	case i == n:
		switch e.kind {
		case PackedInt:
			if v.IsInt() {
				e.setInts(append(roomier(e.ints(), e.length), v.AsInt()))
				return true
			}
			if v.IsFloat() {
				e.toFloat()
				e.setFloats(append(e.floats(), v.AsFloat()))
				return true
			}
			e.toAny(PackedAny)
		case PackedFloat:
			if v.IsNumber() {
				e.setFloats(append(roomier(e.floats(), e.length), v.Float64()))
				return true
			}
			e.toAny(PackedAny)
		}
		e.setVals(append(roomier(e.vals(), e.length), v))
		return true
	case i-n <= maxGap || i < 2*n:
		e.toAny(Holey)
		for uint32(len(e.vals())) < i {
			e.setVals(append(e.vals(), value.Hole))
		}
		e.setVals(append(e.vals(), v))
		return true
	}
	e.toSparse()
	e.sparse[i] = elemProp{v, Default}
	return true
}

func (e *Elements) toFloat() {
	if e.kind != PackedInt {
		return
	}
	fs := make([]float64, len(e.ints()), max(cap(e.ints()), 4))
	for i, x := range e.ints() {
		fs[i] = float64(x)
	}
	e.kind = PackedFloat
	e.setFloats(fs)
}

// toAny moves packed numbers to values, as kind (PackedAny or Holey).
func (e *Elements) toAny(kind ElemKind) {
	switch e.kind {
	case PackedInt:
		vs := make([]value.Value, len(e.ints()), max(cap(e.ints()), 4))
		for i, x := range e.ints() {
			vs[i] = value.Int(x)
		}
		e.setVals(vs)
	case PackedFloat:
		vs := make([]value.Value, len(e.floats()), max(cap(e.floats()), 4))
		for i, x := range e.floats() {
			vs[i] = value.Float(x)
		}
		e.setVals(vs)
	}
	if kind > e.kind {
		e.kind = kind
	}
}

func (e *Elements) toSparse() {
	if e.kind == Sparse {
		return
	}
	n := e.Len()
	m := make(map[uint32]elemProp, n)
	for i := uint32(0); i < n; i++ {
		if v, _, ok := e.get(i); ok {
			m[i] = elemProp{v, Default}
		}
	}
	e.p, e.n, e.room, e.sparse, e.kind = nil, 0, 0, m, Sparse
}

func (e *Elements) delete(i uint32) bool {
	_, f, ok := e.get(i)
	if !ok {
		return true
	}
	if f&Configurable == 0 {
		return false
	}
	if e.kind == Sparse {
		delete(e.sparse, i)
		return true
	}
	e.toAny(Holey)
	*e.val(i) = value.Hole
	return true
}

// defineIndex makes or replaces element i with flags.
func (o *Object) defineIndex(i uint32, v value.Value, f Flags) bool {
	e := o.elems
	if _, _, exists := e.get(i); !exists && (o.shape.nonExt || o.shape.array && i >= e.length && e.lengthRO) {
		return false
	}
	if e == nil {
		e = &Elements{}
		o.elems = e
	}
	if o.flags&isProto != 0 {
		o.shape.realm.indexedProtos = true
	}
	if o.shape.array && i >= e.length {
		e.length = i + 1
	}
	if f == Default && v.HeapKind() != value.KindAccessor {
		if _, _, ok := e.get(i); ok && e.kind != Sparse {
			e.set(i, v)
			return true
		}
		if e.kind == Sparse {
			e.sparse[i] = elemProp{v, f}
			return true
		}
		return e.add(i, v)
	}
	e.toSparse()
	e.sparse[i] = elemProp{v, f}
	return true
}

// indexes are the elements' indexes, ascending.
func (e *Elements) indexes() []uint32 {
	if e == nil {
		return nil
	}
	if e.kind == Sparse {
		return sortedIndexes(e.sparse)
	}
	n := e.Len()
	is := make([]uint32, 0, n)
	for i := uint32(0); i < n; i++ {
		if e.kind != Holey || !e.val(i).IsHole() {
			is = append(is, i)
		}
	}
	return is
}

// LengthWritable reports whether an array's length is writable.
func (o *Object) LengthWritable() bool { return o.elems == nil || !o.elems.lengthRO }

// OwnElement is GetIndex without o's class: what o's elements hold.
func (o *Object) OwnElement(i uint32) (value.Value, bool) {
	v, _, ok := o.elems.get(i)
	return v, ok
}

// CopyElements copies o's first len(to) elements there, if they're all
// there and plain; it reports whether it did.
func (o *Object) CopyElements(to []value.Value) bool {
	e := o.elems
	if len(to) == 0 {
		return true
	}
	if o.flags&classed != 0 || e == nil || e.kind > PackedAny || uint32(len(to)) > e.Len() {
		return false
	}
	switch e.kind {
	case PackedInt:
		for i := range to {
			to[i] = value.Int(*e.int(uint32(i)))
		}
	case PackedFloat:
		for i := range to {
			to[i] = value.Float(*e.float(uint32(i)))
		}
	default:
		copy(to, e.vals())
	}
	return true
}
