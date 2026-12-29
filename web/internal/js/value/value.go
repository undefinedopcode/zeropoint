// Package value is the new engine's JS value: 16 bytes, with numbers,
// booleans, undefined and null held inline, so they never allocate.
//
// A Value's ref is nil (undefined), a pointer to one of the kind
// sentinels below (null, booleans, ints, floats, and the hole an array
// leaves), or a pointer to a heap value. Every heap type starts with a
// Header, whose kind byte says what it is; the packages that own heap
// types (atom for strings and symbols, object for objects) convert
// between their pointers and Values with FromHeap and Pointer. No Go
// pointer is ever kept in bits, so the GC sees every reference.
//
// The bit layout is private to this package: the engine's public API
// wraps Value rather than exposing it.
package value

import (
	"math"
	"unsafe"
)

// Value is a JS value.
type Value struct {
	bits uint64         // float64 bits, an int32, or a boolean
	ref  unsafe.Pointer // nil, a kind sentinel, or a heap value
}

// Kind is what a value is.
type Kind uint8

const (
	KindUndefined Kind = iota
	KindNull
	KindBool
	KindInt   // a number held as an int32
	KindFloat // a number held as a float64
	KindHole  // an array's missing element: never seen by scripts

	// Heap kinds: the first byte of a heap value's Header.

	KindString
	KindSymbol
	KindBigInt
	KindObject
	KindAccessor // a getter/setter pair in a property slot: never seen by scripts
)

// Header starts every heap type, so a Value's kind can be read through
// its pointer.
type Header struct {
	Kind Kind
	// Twin: an object that's the same as others of its twin number (a
	// window, as each of its realms and the scripts of others have it).
	Twin bool
}

// TwinOf is a twin object's number (package object's).
var TwinOf func(v Value) uint64

// IsTwin reports whether v is an object with twins.
func (v Value) IsTwin() bool { return v.HeapKind() == KindObject && (*Header)(v.ref).Twin }

// SameTwins reports whether a and b are one object's twins.
func SameTwins(a, b Value) bool { return a.IsTwin() && b.IsTwin() && TwinOf(a) == TwinOf(b) }

// The sentinels: only their addresses matter. They're one array, so
// whether a pointer is one is a single range check (IsHeap).
var sentinels [5]Header

var (
	pNull  = unsafe.Pointer(&sentinels[0])
	pBool  = unsafe.Pointer(&sentinels[1])
	pInt   = unsafe.Pointer(&sentinels[2])
	pFloat = unsafe.Pointer(&sentinels[3])
	pHole  = unsafe.Pointer(&sentinels[4])
)

var (
	Undefined = Value{}
	Null      = Value{ref: pNull}
	True      = Value{bits: 1, ref: pBool}
	False     = Value{ref: pBool}
	Hole      = Value{ref: pHole}

	NaN    = Float(math.NaN())
	PosInf = Float(math.Inf(1))
	NegInf = Float(math.Inf(-1))
)

// Int is i as a number.
func Int(i int32) Value { return Value{bits: uint64(uint32(i)), ref: pInt} }

// Float is f as a number, held as a float even when it is integral.
func Float(f float64) Value { return Value{bits: math.Float64bits(f), ref: pFloat} }

// Number is f as a number: an int when it is one (and not -0).
func Number(f float64) Value {
	if i := int32(f); float64(i) == f && (i != 0 || !math.Signbit(f)) {
		return Int(i)
	}
	return Float(f)
}

// Bool is b as a boolean.
func Bool(b bool) Value {
	if b {
		return True
	}
	return False
}

// FromHeap is the value of a heap object, p, which must point to a type
// that starts with a Header, its Kind set. The kind's kept in the value
// too (a heap value has no other use for its bits), so HeapKind needn't
// read through p.
func FromHeap(p unsafe.Pointer) Value {
	return Value{bits: uint64((*Header)(p).Kind), ref: p}
}

// Kind is v's kind.
func (v Value) Kind() Kind {
	switch v.ref {
	case nil:
		return KindUndefined
	case pInt:
		return KindInt
	case pFloat:
		return KindFloat
	case pBool:
		return KindBool
	case pNull:
		return KindNull
	case pHole:
		return KindHole
	}
	return (*Header)(v.ref).Kind
}

// Pointer is v's heap pointer when it has one (see IsHeap).
func (v Value) Pointer() unsafe.Pointer { return v.ref }

// IsHeap reports whether v is a heap value (a string, symbol, BigInt,
// object or accessor).
func (v Value) IsHeap() bool {
	return v.ref != nil && uintptr(v.ref)-uintptr(unsafe.Pointer(&sentinels)) >= unsafe.Sizeof(sentinels)
}

// HeapKind is v's kind when v is a heap value, else 0 (KindUndefined).
func (v Value) HeapKind() Kind {
	if v.IsHeap() {
		if k := Kind(v.bits); k != KindUndefined {
			return k
		}
		return (*Header)(v.ref).Kind // (made before its kind was set)
	}
	return KindUndefined
}

func (v Value) IsUndefined() bool { return v.ref == nil }
func (v Value) IsNull() bool      { return v.ref == pNull }
func (v Value) IsNullish() bool   { return v.ref == nil || v.ref == pNull }
func (v Value) IsBool() bool      { return v.ref == pBool }
func (v Value) IsInt() bool       { return v.ref == pInt }
func (v Value) IsFloat() bool     { return v.ref == pFloat }
func (v Value) IsNumber() bool    { return v.ref == pInt || v.ref == pFloat }
func (v Value) IsHole() bool      { return v.ref == pHole }

// AsInt is an int value's int32 (meaningless for other kinds).
func (v Value) AsInt() int32 { return int32(uint32(v.bits)) }

// AsFloat is a float value's float64 (meaningless for other kinds).
func (v Value) AsFloat() float64 { return math.Float64frombits(v.bits) }

// AsBool is a boolean value's bool (meaningless for other kinds).
func (v Value) AsBool() bool { return v.bits != 0 }

// Float64 is a number value as a float64; NaN for other kinds.
func (v Value) Float64() float64 {
	switch v.ref {
	case pInt:
		return float64(v.AsInt())
	case pFloat:
		return v.AsFloat()
	}
	return math.NaN()
}

// Identical reports whether a and b are the same bits and reference.
// For heap values it is reference identity, so it is not string
// equality.
func (a Value) Identical(b Value) bool { return a.ref == b.ref && a.bits == b.bits }
