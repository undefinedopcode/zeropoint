// Package js is the new JavaScript engine's public API: what an
// embedder (zeropoint's web package) uses to run scripts and bind its
// objects to them.
//
// A Value is 16 bytes and never boxed: numbers, booleans, null and
// undefined are held inline. A *Object is the engine's own object, so
// wrapping one costs nothing; its methods find their Runtime through it.
//
// Errors follow the fork's convention inside native functions: methods
// that can run script code (Get, Set, ToString...) panic with an
// *Exception when it throws, and the native function's trampoline turns
// that back into a throw. Outside a native function, run such code
// under Runtime.Try. Methods that start script running from the host
// (RunScript, Call...) return the *Exception as an error instead.
package js

import (
	"math"
	"math/big"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Value is a JS value. The zero Value is undefined.
type Value value.Value

func (v Value) raw() value.Value { return value.Value(v) }

var (
	Undefined = Value(value.Undefined)
	Null      = Value(value.Null)
	True      = Value(value.True)
	False     = Value(value.False)
)

// Bool is b as a Value.
func Bool(b bool) Value { return Value(value.Bool(b)) }

// Int is i as a number.
func Int(i int) Value {
	if int(int32(i)) == i {
		return Value(value.Int(int32(i)))
	}
	return Value(value.Number(float64(i)))
}

// Float is f as a number.
func Float(f float64) Value { return Value(value.Number(f)) }

// Str is s as a string (Go strings are UTF-8; JS strings are UTF-16:
// invalid UTF-8 becomes U+FFFD).
func Str(s string) Value { return Value(atom.New(s).Value()) }

// IsUndefined reports whether v is undefined.
func (v Value) IsUndefined() bool { return v.raw().IsUndefined() }

// IsNull reports whether v is null.
func (v Value) IsNull() bool { return v.raw().IsNull() }

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool { return v.raw().IsUndefined() || v.raw().IsNull() }

// IsBool reports whether v is a boolean.
func (v Value) IsBool() bool { return v.raw().Kind() == value.KindBool }

// IsNumber reports whether v is a number.
func (v Value) IsNumber() bool { return v.raw().IsNumber() }

// IsString reports whether v is a string.
func (v Value) IsString() bool { return v.raw().Kind() == value.KindString }

// IsSymbol reports whether v is a symbol.
func (v Value) IsSymbol() bool { return v.raw().Kind() == value.KindSymbol }

// IsBigInt reports whether v is a BigInt.
func (v Value) IsBigInt() bool { return v.raw().Kind() == value.KindBigInt }

// IsObject reports whether v is an object (functions included).
func (v Value) IsObject() bool { return object.Of(v.raw()) != nil }

// IsFunction reports whether v is callable.
func (v Value) IsFunction() bool {
	o := object.Of(v.raw())
	return o != nil && o.IsCallable()
}

// Object is v as an object (nil: it isn't one).
func (v Value) Object() *Object { return (*Object)(object.Of(v.raw())) }

// AsString is v's text if it's a string.
func (v Value) AsString() (string, bool) {
	if s := atom.StringOf(v.raw()); s != nil {
		return s.String(), true
	}
	return "", false
}

// AsFloat is v's value if it's a number.
func (v Value) AsFloat() (float64, bool) {
	if v.raw().IsNumber() {
		return v.raw().Float64(), true
	}
	return 0, false
}

// AsBool is v's value if it's a boolean.
func (v Value) AsBool() (bool, bool) {
	if v.IsBool() {
		return v.raw() == value.True, true
	}
	return false, false
}

// AsSymbol is v as a symbol (nil: it isn't one).
func (v Value) AsSymbol() *Symbol { return (*Symbol)(atom.SymbolOf(v.raw())) }

// Truthy is ToBoolean(v).
func (v Value) Truthy() bool {
	r := v.raw()
	switch r.Kind() {
	case value.KindUndefined, value.KindNull:
		return false
	case value.KindBool:
		return r == value.True
	case value.KindInt, value.KindFloat:
		f := r.Float64()
		return f != 0 && !math.IsNaN(f)
	case value.KindString:
		return atom.StringOf(r).Len() > 0
	case value.KindBigInt:
		return value.BigIntOf(r).Sign() != 0
	}
	return !object.IsHTMLDDA(r)
}

// StrictEquals is v === w.
func (v Value) StrictEquals(w Value) bool { return atom.StrictEquals(v.raw(), w.raw()) }

// SameValue is Object.is(v, w).
func (v Value) SameValue(w Value) bool { return atom.SameValue(v.raw(), w.raw()) }

// Typeof is typeof v.
func (v Value) Typeof() string {
	switch v.raw().Kind() {
	case value.KindUndefined:
		return "undefined"
	case value.KindNull:
		return "object"
	case value.KindBool:
		return "boolean"
	case value.KindInt, value.KindFloat:
		return "number"
	case value.KindString:
		return "string"
	case value.KindSymbol:
		return "symbol"
	case value.KindBigInt:
		return "bigint"
	}
	if v.IsFunction() {
		return "function"
	}
	return "object"
}

// Symbol is a JS symbol.
type Symbol atom.Symbol

// Value is s as a Value.
func (s *Symbol) Value() Value { return Value((*atom.Symbol)(s).Value()) }

// Key is s as a property key.
func (s *Symbol) Key() Key { return Key((*atom.Symbol)(s).Atom()) }

// Desc is s's description.
func (s *Symbol) Desc() string {
	if d := (*atom.Symbol)(s).Description; d != nil {
		return d.String()
	}
	return ""
}

// Key is a property key, interned (Runtime.Key): faster to look up than
// a string, which is interned each time.
type Key atom.Atom

// ---- conversions without a runtime (an object's is found through it)

// String is ToString(v), except that a symbol is "Symbol(desc)" rather
// than a TypeError. An object's toString can run script code: it panics
// with what that throws.
func (v Value) String() string {
	switch v.raw().Kind() {
	case value.KindString:
		return atom.StringOf(v.raw()).String()
	case value.KindSymbol:
		return "Symbol(" + v.AsSymbol().Desc() + ")"
	case value.KindBigInt:
		return value.BigIntOf(v.raw()).String()
	}
	if o := v.Object(); o != nil {
		return o.Runtime().ToString(v)
	}
	if v.IsNumber() {
		return value.NumberToString(v.raw().Float64())
	}
	return primitiveString(v)
}

func primitiveString(v Value) string {
	switch {
	case v.IsUndefined():
		return "undefined"
	case v.IsNull():
		return "null"
	case v.raw().Kind() == value.KindBool:
		if v.Truthy() {
			return "true"
		}
		return "false"
	}
	return ""
}

// ToNumber is ToNumber(v), except that a symbol is NaN and a BigInt its
// nearest number rather than a TypeError.
func (v Value) ToNumber() float64 {
	switch v.raw().Kind() {
	case value.KindString:
		return atom.StringOf(v.raw()).ToNumber().Float64()
	case value.KindSymbol:
		return math.NaN()
	case value.KindBigInt:
		f, _ := new(big.Float).SetInt(value.BigIntOf(v.raw())).Float64()
		return f
	}
	if o := v.Object(); o != nil {
		return o.Runtime().ToNumber(v)
	}
	return v.raw().ToNumber().Float64()
}

// ToInteger is ToIntegerOrInfinity(v) as an int64 (NaN: 0; saturating),
// with ToNumber's exceptions.
func (v Value) ToInteger() int64 {
	if v.raw().IsInt() {
		return int64(v.raw().AsInt())
	}
	f := v.ToNumber()
	switch {
	case math.IsNaN(f):
		return 0
	case f >= 9223372036854775807:
		return math.MaxInt64
	case f <= -9223372036854775808:
		return math.MinInt64
	}
	return int64(f)
}

// Export is v as a Go value (Runtime.Export's; a primitive needs no
// runtime).
func (v Value) Export() any {
	if o := v.Object(); o != nil {
		return o.Runtime().Export(v)
	}
	switch v.raw().Kind() {
	case value.KindString:
		return v.String()
	case value.KindBool:
		return v.Truthy()
	case value.KindSymbol:
		return v.AsSymbol()
	case value.KindBigInt:
		return value.BigIntOf(v.raw())
	}
	if v.IsNumber() {
		return v.raw().Float64()
	}
	return nil
}
