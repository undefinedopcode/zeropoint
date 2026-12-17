package interp

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value/ftoa"
)

// f16round rounds x to the nearest float16 (ties to even).
func f16round(x float64) float64 {
	a := math.Abs(x)
	if math.IsNaN(x) || math.IsInf(x, 0) || a == 0 {
		return x
	}
	if a >= 65520 {
		return math.Copysign(math.Inf(1), x)
	}
	q := math.Ldexp(1, -24) // (subnormal spacing)
	if a >= math.Ldexp(1, -14) {
		_, e := math.Frexp(a) // a = f * 2^e, f in [0.5, 1)
		q = math.Ldexp(1, e-11)
	}
	return math.Copysign(math.RoundToEven(a/q)*q, x)
}

// setupMathMore adds the rest of Math's functions to m.
func (rt *Runtime) setupMathMore(m *object.Object, one func(string, func(float64) float64)) {
	one("acosh", math.Acosh)
	one("asinh", math.Asinh)
	one("atanh", math.Atanh)
	one("cosh", math.Cosh)
	one("sinh", math.Sinh)
	one("tanh", math.Tanh)
	one("expm1", math.Expm1)
	one("log1p", math.Log1p)
	one("fround", func(x float64) float64 { return float64(float32(x)) })
	one("f16round", f16round)
	one("clz32", func(x float64) float64 { return float64(bits.LeadingZeros32(value.ToUint32(x))) })
	rt.method(m, "imul", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		a, th := rt.toFloat(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		b, th := rt.toFloat(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return value.Int(int32(value.ToUint32(a) * value.ToUint32(b))), nil
	})
	rt.method(m, "hypot", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		xs := make([]float64, len(args))
		for i, a := range args {
			f, th := rt.toFloat(a)
			if th != nil {
				return value.Undefined, th
			}
			xs[i] = f
		}
		nan, big := false, 0.0
		for _, x := range xs {
			if math.IsInf(x, 0) {
				return value.Number(math.Inf(1)), nil
			}
			nan = nan || math.IsNaN(x)
			big = math.Max(big, math.Abs(x))
		}
		if nan {
			return value.Number(math.NaN()), nil
		}
		if big == 0 {
			return value.Int(0), nil
		}
		sum := 0.0
		for _, x := range xs {
			r := x / big
			sum += r * r
		}
		return value.Number(math.Sqrt(sum) * big), nil
	})
	rt.method(m, "sumPrecise", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		if v.IsNullish() {
			return value.Undefined, rt.typeError("Math.sumPrecise requires an iterable")
		}
		it, next, th := rt.getIterator(v)
		if th != nil {
			return value.Undefined, th
		}
		sum := new(big.Float).SetPrec(2200)
		minusZero, posInf, negInf, nan := true, false, false, false
		for {
			x, done, th := rt.iterStep(it, next)
			if th != nil {
				return value.Undefined, th
			}
			if done {
				break
			}
			if !x.IsNumber() {
				th := rt.typeError("Math.sumPrecise: %s is not a number", rt.describe(x))
				rt.iterClose(it, true)
				return value.Undefined, th
			}
			f := x.Float64()
			switch {
			case math.IsNaN(f):
				nan = true
			case math.IsInf(f, 1):
				posInf = true
			case math.IsInf(f, -1):
				negInf = true
			case f == 0 && math.Signbit(f):
			default:
				minusZero = false
				sum.Add(sum, new(big.Float).SetFloat64(f))
			}
		}
		switch {
		case nan || posInf && negInf:
			return value.Number(math.NaN()), nil
		case posInf:
			return value.Number(math.Inf(1)), nil
		case negInf:
			return value.Number(math.Inf(-1)), nil
		case minusZero:
			return value.Number(math.Copysign(0, -1)), nil
		}
		f, _ := sum.Float64()
		return value.Number(f + 0), nil
	})
}

func ftoaString(x float64, mode ftoa.FToStrMode, prec int) value.Value {
	var buf [128]byte
	return atom.FromLatin1(string(ftoa.FToStr(x, mode, prec, buf[:0]))).Value()
}

// setupNumberMore adds the rest of Number's functions.
func (rt *Runtime) setupNumberMore(c, np *object.Object, thisNum func(*Runtime, value.Value, string) (value.Value, *Throw)) {
	rt.method(c, "isFinite", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		f := v.Float64()
		return value.Bool(v.IsNumber() && !math.IsInf(f, 0) && !math.IsNaN(f)), nil
	})
	rt.method(c, "isSafeInteger", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		f := v.Float64()
		return value.Bool(v.IsNumber() && !math.IsInf(f, 0) && f == math.Trunc(f) && math.Abs(f) <= 1<<53-1), nil
	})
	rt.method(np, "toFixed", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := thisNum(rt, this, "toFixed")
		if th != nil {
			return value.Undefined, th
		}
		d, th := rt.toIntegerOrInfinity(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		if d < 0 || d > 100 || math.IsInf(d, 0) {
			return value.Undefined, rt.rangeError("toFixed() digits argument must be between 0 and 100")
		}
		x := n.Float64()
		if math.IsNaN(x) || math.Abs(x) >= 1e21 || math.IsInf(x, 0) {
			return rt.mustString(n), nil
		}
		return ftoaString(x, ftoa.ModeFixed, int(d)), nil
	})
	rt.method(np, "toExponential", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := thisNum(rt, this, "toExponential")
		if th != nil {
			return value.Undefined, th
		}
		fd := arg(args, 0)
		f, th := rt.toIntegerOrInfinity(fd)
		if th != nil {
			return value.Undefined, th
		}
		x := n.Float64()
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return rt.mustString(n), nil
		}
		if f < 0 || f > 100 {
			return value.Undefined, rt.rangeError("toExponential() argument must be between 0 and 100")
		}
		if fd.IsUndefined() {
			return ftoaString(x, ftoa.ModeStandardExponential, 0), nil
		}
		return ftoaString(x, ftoa.ModeExponential, int(f)+1), nil
	})
	rt.method(np, "toPrecision", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := thisNum(rt, this, "toPrecision")
		if th != nil {
			return value.Undefined, th
		}
		pv := arg(args, 0)
		if pv.IsUndefined() {
			return rt.mustString(n), nil
		}
		p, th := rt.toIntegerOrInfinity(pv)
		if th != nil {
			return value.Undefined, th
		}
		x := n.Float64()
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return rt.mustString(n), nil
		}
		if p < 1 || p > 100 {
			return value.Undefined, rt.rangeError("toPrecision() argument must be between 1 and 100")
		}
		return ftoaString(x, ftoa.ModePrecision, int(p)), nil
	})
	rt.method(np, "toLocaleString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		n, th := thisNum(rt, this, "toLocaleString")
		if th != nil {
			return value.Undefined, th
		}
		return rt.mustString(n), nil
	})
}

// shareParsers makes Number.parseFloat and parseInt the globals (once
// both exist).
func (rt *Runtime) shareParsers() {
	n, _ := rt.Global.GetOwnProperty(rt.key("Number"))
	c := object.Of(n.Value)
	for _, name := range []string{"parseFloat", "parseInt"} {
		p, _ := rt.Global.GetOwnProperty(rt.key(name))
		c.DefineOwnProperty(rt.key(name), object.Property{Value: p.Value, Flags: object.Writable | object.Configurable})
	}
}
