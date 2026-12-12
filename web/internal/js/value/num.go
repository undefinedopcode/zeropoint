package value

import "math"

// The arithmetic helpers take two number values (callers convert other
// kinds first) and never allocate. Ints stay ints while results fit,
// and become floats on overflow, a fraction or -0.

// Add is a + b.
func Add(a, b Value) Value {
	if a.ref == pInt && b.ref == pInt {
		s, o := add32(a.AsInt(), b.AsInt())
		if !o {
			return Int(s)
		}
	}
	return Float(a.Float64() + b.Float64())
}

// Sub is a - b.
func Sub(a, b Value) Value {
	if a.ref == pInt && b.ref == pInt {
		x, y := a.AsInt(), b.AsInt()
		d := x - y
		if (x^y)&(x^d) >= 0 {
			return Int(d)
		}
	}
	return Float(a.Float64() - b.Float64())
}

// Mul is a * b.
func Mul(a, b Value) Value {
	if a.ref == pInt && b.ref == pInt {
		p := int64(a.AsInt()) * int64(b.AsInt())
		if p == int64(int32(p)) && (p != 0 || (a.AsInt() >= 0 && b.AsInt() >= 0)) {
			return Int(int32(p))
		}
	}
	return Float(a.Float64() * b.Float64())
}

// Div is a / b.
func Div(a, b Value) Value {
	if a.ref == pInt && b.ref == pInt {
		x, y := a.AsInt(), b.AsInt()
		if y != 0 && !(x == math.MinInt32 && y == -1) && x%y == 0 && (x != 0 || y > 0) {
			return Int(x / y)
		}
	}
	return Number(a.Float64() / b.Float64())
}

// Mod is a % b.
func Mod(a, b Value) Value {
	if a.ref == pInt && b.ref == pInt {
		x, y := a.AsInt(), b.AsInt()
		if y != 0 && !(x == math.MinInt32 && y == -1) {
			r := x % y
			if r != 0 || x >= 0 {
				return Int(r)
			}
			return Float(math.Copysign(0, -1))
		}
	}
	return Number(mod(a.Float64(), b.Float64()))
}

// mod is JS's % on floats: the sign of the dividend, as math.Mod. Whole
// numbers below 2^53 (an int32 product that overflowed, say) take an
// integer remainder, much faster than math.Mod and exactly the same.
func mod(x, y float64) float64 {
	const lim = 1 << 53
	if x > -lim && x < lim && y > -lim && y < lim && y != 0 {
		if i, j := int64(x), int64(y); float64(i) == x && float64(j) == y {
			r := i % j
			if r == 0 && (x < 0 || x == 0 && math.Signbit(x)) {
				return math.Copysign(0, -1)
			}
			return float64(r)
		}
	}
	return math.Mod(x, y)
}

// Neg is -a.
func Neg(a Value) Value {
	if a.ref == pInt {
		if x := a.AsInt(); x != 0 && x != math.MinInt32 {
			return Int(-x)
		}
	}
	return Float(-a.Float64())
}

// Inc is a + 1.
func Inc(a Value) Value {
	if a.ref == pInt && a.AsInt() != math.MaxInt32 {
		return Int(a.AsInt() + 1)
	}
	return Float(a.Float64() + 1)
}

// Dec is a - 1.
func Dec(a Value) Value {
	if a.ref == pInt && a.AsInt() != math.MinInt32 {
		return Int(a.AsInt() - 1)
	}
	return Float(a.Float64() - 1)
}

// Exp is a ** b.
func Exp(a, b Value) Value {
	x, y := a.Float64(), b.Float64()
	if math.IsNaN(y) || ((x == 1 || x == -1) && math.IsInf(y, 0)) {
		return NaN
	}
	return Number(math.Pow(x, y))
}

func add32(x, y int32) (int32, bool) {
	s := x + y
	return s, (x^s)&(y^s) < 0
}

// ToInt32 is f converted to an int32 as JS's ToInt32 does.
func ToInt32(f float64) int32 {
	if i := int32(f); float64(i) == f {
		return i
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Mod(math.Trunc(f), 4294967296)
	return int32(uint32(int64(f)))
}

// ToUint32 is f converted to a uint32 as JS's ToUint32 does.
func ToUint32(f float64) uint32 { return uint32(ToInt32(f)) }

// Int32Of is a number value's ToInt32.
func Int32Of(v Value) int32 {
	if v.ref == pInt {
		return v.AsInt()
	}
	return ToInt32(v.Float64())
}

// The bitwise operators.

func And(a, b Value) Value { return Int(Int32Of(a) & Int32Of(b)) }
func Or(a, b Value) Value  { return Int(Int32Of(a) | Int32Of(b)) }
func Xor(a, b Value) Value { return Int(Int32Of(a) ^ Int32Of(b)) }
func Not(a Value) Value    { return Int(^Int32Of(a)) }

func Shl(a, b Value) Value { return Int(Int32Of(a) << (uint32(Int32Of(b)) & 31)) }
func Shr(a, b Value) Value { return Int(Int32Of(a) >> (uint32(Int32Of(b)) & 31)) }

// UShr is a >>> b, which may not fit an int32.
func UShr(a, b Value) Value {
	r := uint32(Int32Of(a)) >> (uint32(Int32Of(b)) & 31)
	if r <= math.MaxInt32 {
		return Int(int32(r))
	}
	return Float(float64(r))
}

// Cmp compares two numbers: -1, 0 or 1, or ok false when either is NaN.
func Cmp(a, b Value) (c int, ok bool) {
	if a.ref == pInt && b.ref == pInt {
		x, y := a.AsInt(), b.AsInt()
		switch {
		case x < y:
			return -1, true
		case x > y:
			return 1, true
		}
		return 0, true
	}
	x, y := a.Float64(), b.Float64()
	switch {
	case x < y:
		return -1, true
	case x > y:
		return 1, true
	case x == y:
		return 0, true
	}
	return 0, false
}

// NumEquals is a == b for numbers (NaN unequal to everything; 0 == -0).
func NumEquals(a, b Value) bool {
	if a.ref == pInt && b.ref == pInt {
		return a.bits == b.bits
	}
	return a.Float64() == b.Float64()
}

// SameNumber is SameValue for numbers: NaN is NaN, and 0 is not -0.
func SameNumber(a, b Value) bool {
	x, y := a.Float64(), b.Float64()
	if math.IsNaN(x) {
		return math.IsNaN(y)
	}
	return x == y && math.Signbit(x) == math.Signbit(y)
}

// ArrayIndex is a number as an array index (0 to 2^32-2), when its
// string is one.
func ArrayIndex(v Value) (uint32, bool) {
	if v.ref == pInt {
		if i := v.AsInt(); i >= 0 {
			return uint32(i), true
		}
		return 0, false
	}
	if v.ref == pFloat {
		f := v.AsFloat()
		if u := uint32(f); float64(u) == f && u != math.MaxUint32 { // (-0 is index 0: its string is "0")
			return u, true
		}
	}
	return 0, false
}
