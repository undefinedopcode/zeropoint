package js

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// WebIDL's conversions from JS values (https://webidl.spec.whatwg.org/
// #es-type-mapping), for bindings (the webidl package generates calls to
// them). Each panics with the TypeError (or what script code threw) when
// a value doesn't convert.

// Opt is an optional value: a WebIDL optional argument with no default,
// a dictionary member that may be missing, or a nullable primitive (OK
// false: null).
type Opt[T any] struct {
	V  T
	OK bool
}

// Some is v, present.
func Some[T any](v T) Opt[T] { return Opt[T]{v, true} }

// Entry is a record's entry.
type Entry[T any] struct {
	Key   string
	Value T
}

// IntMode is how an integer conversion treats values out of its range:
// wrap them (the default), clamp them ([Clamp]) or throw
// ([EnforceRange]).
type IntMode uint8

const (
	IntWrap IntMode = iota
	IntClamp
	IntEnforce
)

// IDLInt is v as a WebIDL integer type of bits bits (8, 16, 32 or 64),
// signed or not (ConvertToInt). An unsigned result is its bits in an
// int64 (for 64 bits, use uint64(result)).
func (r *Runtime) IDLInt(v Value, bits uint, signed bool, mode IntMode) int64 {
	if r.foreign() {
		return inRealm(r, func() int64 { return r.IDLInt(v, bits, signed, mode) })
	}
	var x float64
	if v.raw().IsInt() {
		if i := int64(v.raw().AsInt()); mode == IntWrap && bits == 32 {
			if signed {
				return i
			}
			return int64(uint32(i))
		}
		x = float64(v.raw().AsInt())
	} else {
		x = r.ToNumber(v)
	}
	var lo, hi float64
	switch {
	case bits == 64 && signed:
		lo, hi = -(1<<53 - 1), 1<<53-1
	case bits == 64:
		lo, hi = 0, 1<<53-1
	case signed:
		lo, hi = -math.Ldexp(1, int(bits)-1), math.Ldexp(1, int(bits)-1)-1
	default:
		lo, hi = 0, math.Ldexp(1, int(bits))-1
	}
	switch mode {
	case IntEnforce:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			panic(r.TypeError("Value is not a finite number"))
		}
		x = math.Trunc(x)
		if x < lo || x > hi {
			panic(r.TypeError("Value is outside the '%s' value range", intTypeName(bits, signed)))
		}
		return int64(x)
	case IntClamp:
		if math.IsNaN(x) {
			return 0
		}
		x = math.Min(math.Max(x, lo), hi)
		return int64(math.RoundToEven(x))
	}
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return 0
	}
	x = math.Trunc(x)
	if bits == 64 {
		// (modulo 2^64, as a signed or unsigned value's bits)
		if x >= -9223372036854775808 && x < 9223372036854775808 {
			return int64(x)
		}
		m := math.Mod(x, 18446744073709551616)
		if m < 0 {
			m += 18446744073709551616
		}
		if m >= 9223372036854775808 {
			return int64(uint64(m-9223372036854775808) | 1<<63)
		}
		return int64(m)
	}
	m := math.Mod(x, math.Ldexp(1, int(bits)))
	if m < 0 {
		m += math.Ldexp(1, int(bits))
	}
	u := uint64(m)
	if signed && u >= 1<<(bits-1) {
		return int64(u) - int64(1)<<bits
	}
	return int64(u)
}

func intTypeName(bits uint, signed bool) string {
	n := map[uint]string{8: "byte", 16: "short", 32: "long", 64: "long long"}[bits]
	if bits == 8 {
		if signed {
			return "byte"
		}
		return "octet"
	}
	if !signed {
		n = "unsigned " + n
	}
	return n
}

// IDLDouble is v as a WebIDL double (restricted: a TypeError for NaN and
// the infinities) or unrestricted double.
func (r *Runtime) IDLDouble(v Value, restricted bool) float64 {
	if r.foreign() {
		return inRealm(r, func() float64 { return r.IDLDouble(v, restricted) })
	}
	x := r.ToNumber(v)
	if restricted && (math.IsNaN(x) || math.IsInf(x, 0)) {
		panic(r.TypeError("The provided double value is non-finite."))
	}
	return x
}

// IDLFloat is v as a WebIDL float (restricted) or unrestricted float.
func (r *Runtime) IDLFloat(v Value, restricted bool) float32 {
	if r.foreign() {
		return inRealm(r, func() float32 { return r.IDLFloat(v, restricted) })
	}
	x := r.ToNumber(v)
	if restricted && (math.IsNaN(x) || math.IsInf(x, 0)) {
		panic(r.TypeError("The provided float value is non-finite."))
	}
	f := float32(x)
	if restricted && math.IsInf(float64(f), 0) {
		panic(r.TypeError("The provided float value is non-finite."))
	}
	return f
}

// IDLString is v as a DOMString (nullToEmpty: [LegacyNullToEmptyString]).
func (r *Runtime) IDLString(v Value, nullToEmpty bool) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.IDLString(v, nullToEmpty) })
	}
	if nullToEmpty && v.IsNull() {
		return ""
	}
	if v.IsSymbol() {
		panic(r.TypeError("Cannot convert a Symbol value to a string"))
	}
	return r.ToString(v)
}

// IDLUSVString is v as a USVString: lone surrogates become U+FFFD (Go
// strings hold UTF-8, which has none, so ToString's already did).
func (r *Runtime) IDLUSVString(v Value) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.IDLUSVString(v) })
	}
	return r.IDLString(v, false)
}

// IDLByteString is v as a ByteString: a TypeError if a code unit is
// above 0xFF; the result holds the code units as bytes.
func (r *Runtime) IDLByteString(v Value) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.IDLByteString(v) })
	}
	s := r.IDLString(v, false)
	var b strings.Builder
	for _, c := range s {
		if c > 0xFF {
			panic(r.TypeError("Value is not a valid ByteString."))
		}
		b.WriteByte(byte(c))
	}
	return b.String()
}

// IDLEnum is v as a member of an enumeration called name.
func (r *Runtime) IDLEnum(v Value, name string, values ...string) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.IDLEnum(v, name, values...) })
	}
	s := r.ToString(v)
	for _, x := range values {
		if s == x {
			return s
		}
	}
	panic(r.TypeError("The provided value '%s' is not a valid enum value of type %s.", s, name))
}

// IDLObject is v as an object type.
func (r *Runtime) IDLObject(v Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.IDLObject(v) })
	}
	if o := v.Object(); o != nil {
		return o
	}
	panic(r.TypeError("Value is not an object."))
}

// IDLCallback is v as a callback function (nil: null or undefined,
// allowed if nullable). legacy: [LegacyTreatNonObjectAsNull], as event
// handler attributes have it (any non-object is null).
func (r *Runtime) IDLCallback(v Value, nullable, legacy bool) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.IDLCallback(v, nullable, legacy) })
	}
	o := v.Object()
	switch {
	case legacy:
		return o
	case o != nil && o.IsFunction():
		return o
	case nullable && v.IsNullish():
		return nil
	}
	panic(r.TypeError("The provided value is not a function."))
}

// IDLSequence is v's values as a sequence<T> (by its iterator).
func (r *Runtime) IDLSequence(v Value) []Value {
	if r.foreign() {
		return inRealm(r, func() []Value { return r.IDLSequence(v) })
	}
	o := v.Object()
	if o == nil {
		panic(r.TypeError("The provided value cannot be converted to a sequence."))
	}
	if o.raw().IsArray() && o.raw().Class() == nil && !r.arrayIteratorChanged(o) {
		n := o.Len()
		out := make([]Value, n)
		for i := range out {
			out[i] = o.GetIndex(i)
		}
		return out
	}
	var out []Value
	r.Iterate(o.Value(), func(x Value) bool { out = append(out, x); return true })
	return out
}

// arrayIteratorChanged reports whether an array's iteration could differ
// from its elements in order (its @@iterator or %ArrayIteratorPrototype%.next
// replaced): then the sequence is read by the iterator.
func (r *Runtime) arrayIteratorChanged(o *Object) bool {
	return !r.rt.ArrayIterationPristine(o.raw())
}

// Iterate calls f with each value v's iterator gives (till f returns
// false: the iterator is then closed). It panics if v isn't iterable.
func (r *Runtime) Iterate(v Value, f func(Value) bool) {
	if r.foreign() {
		inRealm(r, func() struct{} { r.Iterate(v, f); return struct{}{} })
		return
	}
	r.must(r.rt.Iterate(v.raw(), func(x value.Value) bool { return f(Value(x)) }))
}

// IDLRecord is v as a record<DOMString, T>: its own enumerable string
// keys and their values.
func (r *Runtime) IDLRecord(v Value) []Entry[Value] {
	if r.foreign() {
		return inRealm(r, func() []Entry[Value] { return r.IDLRecord(v) })
	}
	o := v.Object()
	if o == nil {
		panic(r.TypeError("The provided value cannot be converted to a record."))
	}
	ks, th := r.rt.OwnKeys(o.raw())
	r.must(th)
	tab := r.rt.Atoms
	var out []Entry[Value]
	for _, k := range ks {
		if tab.IsSymbol(k) {
			continue
		}
		p, ok, th := r.rt.GetOwnProperty(o.raw(), k)
		r.must(th)
		if !ok || p.Flags&object.Enumerable == 0 {
			continue
		}
		out = append(out, Entry[Value]{tab.Name(k).String(), o.GetKey(Key(k))})
	}
	return out
}

// IDLBufferSource is v's bytes as a BufferSource (an ArrayBuffer or a
// view of one; they're shared, not copied).
func (r *Runtime) IDLBufferSource(v Value) []byte {
	if r.foreign() {
		return inRealm(r, func() []byte { return r.IDLBufferSource(v) })
	}
	if o := v.Object(); o != nil {
		if b, ok := o.BufferSource(); ok {
			return b
		}
	}
	panic(r.TypeError("The provided value is not of type '(ArrayBuffer or ArrayBufferView)'."))
}

// Dict is a dictionary's object as it's being converted: nil for
// undefined and null (all members missing).
func (r *Runtime) Dict(v Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.Dict(v) })
	}
	if v.IsNullish() {
		return nil
	}
	if o := v.Object(); o != nil {
		return o
	}
	panic(r.TypeError("The provided value is not of type 'object'."))
}

// Member is a dictionary member's value (undefined if d is nil).
func (d *Object) Member(name string) Value {
	if d == nil {
		return Undefined
	}
	return d.Get(name)
}

// ArgError is the TypeError for argument i (from 0) of what ("'add' on
// 'Node'"), not being of type t.
func (r *Runtime) ArgError(what string, i int, t string) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.ArgError(what, i, t) })
	}
	return r.TypeError("Failed to execute %s: parameter %d is not of type '%s'.", what, i+1, t)
}

// NotEnoughArgs is the TypeError for too few arguments.
func (r *Runtime) NotEnoughArgs(what string, need, got int) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.NotEnoughArgs(what, need, got) })
	}
	return r.TypeError("Failed to execute %s: %d argument%s required, but only %d present.", what, need, plural(need), got)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
