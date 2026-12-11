// Package jsspike is a throwaway prototype of the engine core proposed
// in the engine design spec: 16-byte struct values, shapes with the
// prototype in the root shape, polymorphic inline caches with a
// prototype epoch, and a register bytecode interpreter whose JS calls
// stay in one loop. It runs only the subset of JS that a few benchmark
// kernels need, so its speed can be compared with the sobek fork's.
package jsspike

import (
	"math"
	"unsafe"
)

// Value is a JS value in 16 bytes. ref is nil for undefined, one of the
// kind sentinels below, or a pointer to a heap value whose first byte
// is its kind.
type Value struct {
	bits uint64
	ref  unsafe.Pointer
}

var kNull, kBool, kInt, kFloat byte

var (
	pNull  = unsafe.Pointer(&kNull)
	pBool  = unsafe.Pointer(&kBool)
	pInt   = unsafe.Pointer(&kInt)
	pFloat = unsafe.Pointer(&kFloat)
)

// Heap kinds: the first byte of each heap value.
const (
	hObject uint8 = iota + 1
	hString
	hAccessor
)

type String struct {
	kind uint8
	s    string
}

var (
	Undefined = Value{}
	Null      = Value{ref: pNull}
	True      = Value{bits: 1, ref: pBool}
	False     = Value{ref: pBool}
)

func Int(i int32) Value { return Value{bits: uint64(uint32(i)), ref: pInt} }

func Float(f float64) Value { return Value{bits: math.Float64bits(f), ref: pFloat} }

// Num is f as an int when it is one (not -0), as the interpreter's int
// path expects.
func Num(f float64) Value {
	if i := int32(f); float64(i) == f && (i != 0 || !math.Signbit(f)) {
		return Int(i)
	}
	return Float(f)
}

func Bool(b bool) Value {
	if b {
		return True
	}
	return False
}

func ObjectValue(o *Object) Value { return Value{ref: unsafe.Pointer(o)} }

func StringValue(s string) Value {
	return Value{ref: unsafe.Pointer(&String{kind: hString, s: s})}
}

func (v Value) IsUndefined() bool { return v.ref == nil }
func (v Value) isInt() bool       { return v.ref == pInt }
func (v Value) isFloat() bool     { return v.ref == pFloat }
func (v Value) int() int32        { return int32(uint32(v.bits)) }
func (v Value) float() float64    { return math.Float64frombits(v.bits) }

func (v Value) isHeap() bool {
	return v.ref != nil && v.ref != pNull && v.ref != pBool && v.ref != pInt && v.ref != pFloat
}

// Object is v's object, or nil.
func (v Value) Object() *Object {
	if v.isHeap() && *(*uint8)(v.ref) == hObject {
		return (*Object)(v.ref)
	}
	return nil
}

// ToFloat is v as a number (undefined NaN, objects NaN: the kernels
// need no more).
func (v Value) ToFloat() float64 {
	switch v.ref {
	case pInt:
		return float64(v.int())
	case pFloat:
		return v.float()
	case pBool:
		return float64(v.bits)
	case pNull:
		return 0
	}
	return math.NaN()
}

func (v Value) toInt32() int32 {
	if v.ref == pInt {
		return v.int()
	}
	f := v.ToFloat()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 4294967296))))
}

func (v Value) truthy() bool {
	switch v.ref {
	case nil, pNull:
		return false
	case pBool:
		return v.bits != 0
	case pInt:
		return v.bits != 0
	case pFloat:
		f := v.float()
		return f != 0 && !math.IsNaN(f)
	}
	if *(*uint8)(v.ref) == hString {
		return (*String)(v.ref).s != ""
	}
	return true
}

func strictEquals(a, b Value) bool {
	if a.ref == b.ref {
		if a.ref == pFloat {
			return a.float() == b.float()
		}
		if a.isHeap() && *(*uint8)(a.ref) == hString {
			return true
		}
		return a.bits == b.bits
	}
	if (a.ref == pInt || a.ref == pFloat) && (b.ref == pInt || b.ref == pFloat) {
		return a.ToFloat() == b.ToFloat()
	}
	if a.isHeap() && b.isHeap() && *(*uint8)(a.ref) == hString && *(*uint8)(b.ref) == hString {
		return (*String)(a.ref).s == (*String)(b.ref).s
	}
	return false
}
