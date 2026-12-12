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
	return &Object{Header: value.Header{Kind: value.KindObject}, shape: r.arrayRootFor(proto), elems: &Elements{}}
}

// NewArrayOf makes an array of vals (which it keeps).
func NewArrayOf(r *Realm, proto *Object, vals []value.Value) *Object {
	a := NewArray(r, proto)
	a.elems.kind, a.elems.vals, a.elems.length = PackedAny, vals, uint32(len(vals))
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
		e.ints = e.ints[:min(int(n), len(e.ints))]
	case PackedFloat:
		e.floats = e.floats[:min(int(n), len(e.floats))]
	case PackedAny, Holey:
		if int(n) < len(e.vals) {
			clear(e.vals[n:])
			e.vals = e.vals[:n]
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
