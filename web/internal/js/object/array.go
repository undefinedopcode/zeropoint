package object

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// NewArray makes an empty array with prototype proto. Arrays are
// ordinary objects but for their length, which this package keeps:
// storing past the end extends it, and setting it shorter deletes the
// elements past it.
func NewArray(r *Realm, proto *Object) *Object {
	a := &array{}
	a.Header, a.shape, a.elems = value.Header{Kind: value.KindObject}, r.arrayRootFor(proto), &a.e
	return &a.Object
}

// array is an array with its elements' header, in one allocation.
type array struct {
	Object
	e Elements
}

// Bare reports whether o has no named properties of its own (but an
// array's length) and no hooks: only its prototype's, and elements.
func (o *Object) Bare() bool {
	return o.flags&classed == 0 && o.shape.n == 0 && o.shape.dict == nil
}

// SliceArray is a new array of array a's elements [i, j), if they're all
// there and plain (nil: not, or it has hooks).
func SliceArray(r *Realm, proto, a *Object, i, j uint32) *Object {
	e := a.elems
	if a.flags&classed != 0 || e.kind > PackedAny || j > e.Len() || i > j {
		return nil
	}
	b := NewArray(r, proto)
	b.elems.kind, b.elems.length = e.kind, j-i
	switch e.kind {
	case PackedInt:
		b.elems.setInts(append([]int32(nil), e.ints()[i:j]...))
	case PackedFloat:
		b.elems.setFloats(append([]float64(nil), e.floats()[i:j]...))
	default:
		b.elems.setVals(append([]value.Value(nil), e.vals()[i:j]...))
	}
	return b
}

// AppendArray adds array a's elements to array o's, if both's are all
// there and plain; it reports whether it did.
func (o *Object) AppendArray(a *Object) bool {
	e, f := o.elems, a.elems
	if (o.flags|a.flags)&classed != 0 || e.kind > PackedAny || f.kind > PackedAny || e.lengthRO || o.shape.nonExt || o.flags&isProto != 0 ||
		e.length != e.Len() || f.length != f.Len() || uint64(e.length)+uint64(f.length) > 1<<32-1 {
		return false
	}
	if f.length == 0 {
		return true
	}
	if e.length == 0 {
		e.kind, e.p, e.n, e.room = f.kind, nil, 0, 0
	}
	n := f.length
	switch {
	case e.kind == PackedInt && f.kind == PackedInt:
		e.setInts(append(e.ints(), f.ints()...))
	case e.kind == PackedFloat && f.kind == PackedFloat:
		e.setFloats(append(e.floats(), f.floats()...))
	case e.kind == PackedAny && f.kind == PackedAny:
		e.setVals(append(e.vals(), f.vals()...))
	default:
		for i := range n {
			v, _, _ := f.get(i)
			e.add(e.length+i, v)
		}
	}
	e.length += n
	return true
}

// NewArrayOf makes an array of vals (which it keeps).
func NewArrayOf(r *Realm, proto *Object, vals []value.Value) *Object {
	a := NewArray(r, proto)
	a.elems.kind, a.elems.length = PackedAny, uint32(len(vals))
	a.elems.setVals(vals)
	return a
}

// IsArray reports whether o is an array.
func (o *Object) IsArray() bool { return o.shape.array }

// Length is an array's length.
func (o *Object) Length() uint32 { return o.elems.length }

func (o *Object) lengthProperty() Property {
	f := Writable
	if o.elems.lengthRO {
		f = 0
	}
	return Property{Value: value.Number(float64(o.elems.length)), Flags: f}
}

// ValidLength is v as an array length, if it is a number that is one
// (the runtime converts other values, and throws the RangeError).
func ValidLength(v value.Value) (uint32, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f := v.Float64()
	n := uint32(f)
	return n, float64(n) == f && f <= math.MaxUint32
}

func (o *Object) setLengthValue(v value.Value) bool {
	n, ok := ValidLength(v)
	if !ok || o.elems.lengthRO {
		return false
	}
	return o.SetLength(n)
}

// SetLength sets an array's length, deleting the elements past it. It
// stops, and fails, at a non-configurable element.
func (o *Object) SetLength(n uint32) bool {
	e := o.elems
	if e.lengthRO && n != e.length {
		return false
	}
	if n >= e.length {
		e.length = n
		return true
	}
	ok := true
	switch e.kind {
	case PackedInt:
		e.setInts(e.ints()[:min(int(n), len(e.ints()))])
	case PackedFloat:
		e.setFloats(e.floats()[:min(int(n), len(e.floats()))])
	case PackedAny, Holey:
		if int(n) < len(e.vals()) {
			clear(e.vals()[n:])
			e.setVals(e.vals()[:n])
		}
	default:
		for _, i := range sortedIndexes(e.sparse) {
			if i >= n && e.sparse[i].flags&Configurable == 0 {
				n, ok = i+1, false
			}
		}
		for i := range e.sparse {
			if i >= n {
				delete(e.sparse, i)
			}
		}
	}
	e.length = n
	return ok
}

// defineLength is DefineOwnProperty of an array's length: its value
// must be a valid length, and it can only be made read-only.
func (o *Object) defineLength(p Property) bool {
	if p.IsAccessor() || p.Flags&(Enumerable|Configurable) != 0 {
		return false
	}
	n, ok := ValidLength(p.Value)
	if !ok {
		return false
	}
	if o.elems.lengthRO {
		return n == o.elems.length && p.Flags&Writable == 0
	}
	ok = o.SetLength(n)
	if p.Flags&Writable == 0 {
		o.elems.lengthRO = true
	}
	return ok
}
