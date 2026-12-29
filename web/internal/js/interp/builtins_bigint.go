package interp

import (
	"cmp"
	"math"
	"math/big"
	"math/bits"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// BigInt: the operators on BigInts, the conversions and the BigInt
// global.

// maxBigBits is the largest BigInt made (more is a RangeError).
const maxBigBits = 1 << 24

var bigOne = big.NewInt(1)

// bigResult is v, whose integer is r, unless that's too big.
func (rt *Runtime) bigResult(v value.Value, r *big.Int) (value.Value, *Throw) {
	if r.BitLen() > maxBigBits {
		return value.Undefined, rt.rangeError("Maximum BigInt size exceeded")
	}
	return v, nil
}

// bigArith is x op y with x or y a BigInt.
func (rt *Runtime) bigArith(op compiler.Op, x, y value.Value) (value.Value, *Throw) {
	a, b := value.BigIntOf(x), value.BigIntOf(y)
	if a == nil || b == nil {
		return value.Undefined, rt.typeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	v, r := value.BigRoom()
	switch op {
	case compiler.OpAdd:
		r.Add(a, b)
	case compiler.OpSub:
		r.Sub(a, b)
	case compiler.OpMul:
		if a.BitLen()+b.BitLen() > maxBigBits+1 {
			return value.Undefined, rt.rangeError("Maximum BigInt size exceeded")
		}
		r.Mul(a, b)
	case compiler.OpDiv, compiler.OpMod:
		if b.Sign() == 0 {
			return value.Undefined, rt.rangeError("Division by zero")
		}
		if op == compiler.OpDiv {
			r.Quo(a, b)
		} else {
			r.Rem(a, b)
		}
	case compiler.OpExp:
		if b.Sign() < 0 {
			return value.Undefined, rt.rangeError("Exponent must be positive")
		}
		if a.CmpAbs(bigOne) > 0 && (!b.IsInt64() || b.Int64()*int64(a.BitLen()-1) > maxBigBits) {
			return value.Undefined, rt.rangeError("Maximum BigInt size exceeded")
		}
		if a.CmpAbs(bigOne) <= 0 && !b.IsInt64() {
			// 0, 1 or -1 to a huge power: only the parity matters
			b = new(big.Int).And(b, bigOne)
			if b.Sign() == 0 && a.Sign() != 0 {
				b.SetInt64(2)
			}
		}
		r.Exp(a, b, nil)
	case compiler.OpBitAnd:
		r.And(a, b)
	case compiler.OpBitOr:
		r.Or(a, b)
	case compiler.OpBitXor:
		r.Xor(a, b)
	case compiler.OpShl, compiler.OpSar:
		left := (op == compiler.OpShl) == (b.Sign() >= 0)
		n := int64(math.MaxInt64) // (|b|, or more than any use)
		if b.IsInt64() && b.Int64() != math.MinInt64 {
			n = max(b.Int64(), -b.Int64())
		}
		if left {
			if a.Sign() == 0 {
				return x, nil
			}
			if n > maxBigBits || n+int64(a.BitLen()) > maxBigBits {
				return value.Undefined, rt.rangeError("Maximum BigInt size exceeded")
			}
			r.Lsh(a, uint(n))
		} else if n > int64(a.BitLen()) {
			if a.Sign() < 0 {
				r.SetInt64(-1)
			}
		} else {
			r.Rsh(a, uint(n))
		}
	case compiler.OpShr:
		return value.Undefined, rt.typeError("BigInts have no unsigned right shift, use >> instead")
	default:
		panic("interp: bigArith of " + op.String())
	}
	return rt.bigResult(v, r)
}

// bigUnary is op x for a BigInt x.
func (rt *Runtime) bigUnary(op compiler.Op, a *big.Int) (value.Value, *Throw) {
	v, r := value.BigRoom()
	switch op {
	case compiler.OpNeg:
		r.Neg(a)
	case compiler.OpBitNot:
		r.Not(a)
	case compiler.OpInc:
		r.Add(a, bigOne)
	case compiler.OpDec:
		r.Sub(a, bigOne)
	default:
		panic("interp: bigUnary of " + op.String())
	}
	return rt.bigResult(v, r)
}

// bigCmpNum compares a BigInt with a number: ok is false for NaN.
func bigCmpNum(a *big.Int, f float64) (int, bool) {
	switch {
	case math.IsNaN(f):
		return 0, false
	case math.IsInf(f, 1):
		return -1, true
	case math.IsInf(f, -1):
		return 1, true
	}
	if a.IsInt64() {
		if n := a.Int64(); n >= -1<<53 && n <= 1<<53 {
			return cmp.Compare(float64(n), f), true // (exact)
		}
	}
	return new(big.Float).SetInt(a).Cmp(new(big.Float).SetFloat64(f)), true
}

// bigCompare is x op y for <, <=, > and >= with x or y a BigInt (and
// the other a BigInt or a number).
func bigCompare(op compiler.Op, x, y value.Value) bool {
	a, b := value.BigIntOf(x), value.BigIntOf(y)
	var c int
	switch {
	case a != nil && b != nil:
		c = a.Cmp(b)
	case a != nil:
		var ok bool
		if c, ok = bigCmpNum(a, y.Float64()); !ok {
			return false
		}
	default:
		var ok bool
		if c, ok = bigCmpNum(b, x.Float64()); !ok {
			return false
		}
		c = -c
	}
	switch op {
	case compiler.OpLt:
		return c < 0
	case compiler.OpLe:
		return c <= 0
	case compiler.OpGt:
		return c > 0
	}
	return c >= 0
}

// bigLow64 is a's low 64 bits in two's complement.
func bigLow64(a *big.Int) uint64 {
	var u uint64
	for i, w := range a.Bits() {
		if i*bits.UintSize >= 64 {
			break
		}
		u |= uint64(w) << (i * bits.UintSize)
	}
	if a.Sign() < 0 {
		u = -u
	}
	return u
}

// stringToBigInt is StringToBigInt(s): nil if s isn't one.
func stringToBigInt(s *atom.String) *big.Int {
	t := value.TrimJSSpace(s.String())
	r := new(big.Int)
	if t == "" {
		return r
	}
	base := 10
	if len(t) > 2 && t[0] == '0' {
		switch t[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			t = t[2:]
		}
	}
	digits := t
	if base == 10 && (t[0] == '+' || t[0] == '-') {
		digits = t[1:]
	}
	if digits == "" || strings.ContainsAny(digits, "+-_") {
		return nil
	}
	if _, ok := r.SetString(t, base); !ok {
		return nil
	}
	return r
}

// bigToFloat is a BigInt's nearest number.
func bigToFloat(a *big.Int) float64 {
	if a.IsInt64() {
		return float64(a.Int64())
	}
	f, _ := new(big.Float).SetInt(a).Float64()
	return f
}

// ToBigInt is ToBigInt(v).
func (rt *Runtime) ToBigInt(v value.Value) (*big.Int, *Throw) {
	p, th := rt.ToPrimitive(v, "number")
	if th != nil {
		return nil, th
	}
	switch p.Kind() {
	case value.KindBigInt:
		return value.BigIntOf(p), nil
	case value.KindBool:
		if p.AsBool() {
			return big.NewInt(1), nil
		}
		return new(big.Int), nil
	case value.KindString:
		if b := stringToBigInt(atom.StringOf(p)); b != nil {
			return b, nil
		}
		return nil, rt.syntaxError("Cannot convert %s to a BigInt", atom.StringOf(p).String())
	}
	return nil, rt.typeError("Cannot convert %s to a BigInt", rt.describe(p))
}

// numberToBigInt is NumberToBigInt(f).
func (rt *Runtime) numberToBigInt(f float64) (*big.Int, *Throw) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return nil, rt.rangeError("The number %s cannot be converted to a BigInt because it is not an integer", value.NumberToString(f))
	}
	if math.Abs(f) < 1<<63 {
		return big.NewInt(int64(f)), nil
	}
	b, _ := new(big.Float).SetFloat64(f).Int(nil)
	return b, nil
}

// thisBigInt is thisBigIntValue(v).
func (rt *Runtime) thisBigInt(v value.Value, m string) (*big.Int, *Throw) {
	if b := value.BigIntOf(v); b != nil {
		return b, nil
	}
	if o := object.Of(v); o != nil {
		if p, ok := primitiveOf(o); ok {
			if b := value.BigIntOf(p); b != nil {
				return b, nil
			}
		}
	}
	return nil, rt.typeError("BigInt.prototype.%s requires that 'this' be a BigInt", m)
}

func (rt *Runtime) setupBigInt() {
	bp := rt.NewObject()
	rt.BigIntProto = bp
	ctor := rt.ctorGlobal("BigInt", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		p, th := rt.ToPrimitive(arg(args, 0), "number")
		if th != nil {
			return value.Undefined, th
		}
		var b *big.Int
		if p.IsNumber() {
			b, th = rt.numberToBigInt(p.Float64())
		} else {
			b, th = rt.ToBigInt(p)
		}
		if th != nil {
			return value.Undefined, th
		}
		return value.NewBigInt(b), nil
	}, func(rt *Runtime, _ []value.Value, _ *object.Object) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("BigInt is not a constructor")
	}, bp)
	c := &ctor.Object
	asN := func(name string, signed bool) {
		rt.method(c, name, 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			width, th := rt.toIndex(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			v := arg(args, 1)
			b := value.BigIntOf(v)
			if b == nil {
				if b, th = rt.ToBigInt(v); th != nil {
					return value.Undefined, th
				}
				v = value.NewBigInt(b)
			}
			if width > b.BitLen()+1 && (signed || b.Sign() >= 0) {
				return v, nil // (it fits)
			}
			if width <= 64 {
				u := bigLow64(b)
				if signed {
					if width == 0 {
						return value.BigFromInt64(0), nil
					}
					return value.BigFromInt64(int64(u<<(64-width)) >> (64 - width)), nil
				}
				if width < 64 {
					u &= 1<<width - 1
				}
				return value.BigFromUint64(u), nil
			}
			if width > maxBigBits {
				return value.Undefined, rt.rangeError("Maximum BigInt size exceeded")
			}
			mod := new(big.Int).Lsh(bigOne, uint(width))
			v, r := value.BigRoom()
			r.Mod(b, mod) // (Euclidean: non-negative)
			if signed && width > 0 && r.Bit(width-1) == 1 {
				r.Sub(r, mod)
			}
			return v, nil
		})
	}
	asN("asIntN", true)
	asN("asUintN", false)
	rt.method(bp, "toString", 0, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		b, th := rt.thisBigInt(this, "toString")
		if th != nil {
			return value.Undefined, th
		}
		radix := 10
		if r := arg(args, 0); !r.IsUndefined() {
			f, th := rt.toIntegerOrInfinity(r)
			if th != nil {
				return value.Undefined, th
			}
			if f < 2 || f > 36 {
				return value.Undefined, rt.rangeError("toString() radix argument must be between 2 and 36")
			}
			radix = int(f)
		}
		return atom.FromLatin1(b.Text(radix)).Value(), nil
	})
	rt.method(bp, "toLocaleString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := rt.thisBigInt(this, "toLocaleString")
		if th != nil {
			return value.Undefined, th
		}
		return atom.FromLatin1(b.String()).Value(), nil
	})
	rt.method(bp, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := rt.thisBigInt(this, "valueOf")
		if th != nil {
			return value.Undefined, th
		}
		if value.BigIntOf(this) != nil {
			return this, nil
		}
		return value.NewBigInt(b), nil
	})
	rt.tag(bp, "BigInt")
}
