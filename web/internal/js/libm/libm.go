// Package libm is Math's functions as Chrome gives them, to the last
// digit, the same on every machine.
//
// V8 takes them from LLVM's libc, whose results are correctly rounded:
// the double nearest the true value. So are these: they're worked out to
// about 100 bits (as the sum of two doubles) and rounded once, which gives
// the nearest double but for about one argument in 2^40. (Go's own are
// within a digit or so, and differ by processor.) acosh, asinh, atanh and
// hypot are V8's own formulas, over these; pow is the C library's.
package libm

import (
	"math"
	"math/big"
	"sync"
)

// dd is a number as h + l, |l| at most half a digit of h.
type dd struct{ h, l float64 }

func twoSum(a, b float64) dd {
	s := a + b
	t := s - a
	return dd{s, (a - (s - t)) + (b - t)}
}

// quick is twoSum for |a| >= |b|.
func quick(a, b float64) dd {
	s := a + b
	return dd{s, b - (s - a)}
}

func twoProd(a, b float64) dd {
	p := float64(a * b)
	return dd{p, math.FMA(a, b, -p)}
}

func (a dd) add(b dd) dd {
	s, t := twoSum(a.h, b.h), twoSum(a.l, b.l)
	s = quick(s.h, s.l+t.h)
	return quick(s.h, s.l+t.l)
}

func (a dd) addF(b float64) dd {
	s := twoSum(a.h, b)
	return quick(s.h, s.l+a.l)
}

func (a dd) neg() dd { return dd{-a.h, -a.l} }

func (a dd) mul(b dd) dd {
	p := twoProd(a.h, b.h)
	return quick(p.h, p.l+(float64(a.h*b.l)+float64(a.l*b.h)))
}

func (a dd) mulF(b float64) dd {
	p := twoProd(a.h, b)
	return quick(p.h, p.l+float64(a.l*b))
}

// scale is a times a power of two.
func (a dd) scale(p float64) dd { return dd{float64(a.h * p), float64(a.l * p)} }

func (a dd) div(b dd) dd {
	q := a.h / b.h
	r := a.add(b.mulF(q).neg())
	q2 := r.h / b.h
	r = r.add(b.mulF(q2).neg())
	return quick(q, q2).addF(r.h / b.h)
}

func (a dd) sqrt() dd {
	if a.h == 0 {
		return dd{}
	}
	s := math.Sqrt(a.h)
	r := a.add(twoProd(s, s).neg())
	d := r.h / (2 * s)
	x := quick(s, d)
	r = a.add(x.mul(x).neg())
	return x.addF(r.h / (2 * s))
}

func (a dd) f() float64 { return a.h + a.l }

// ldexp is a * 2^k rounded (once, if that's among the smallest doubles).
func (a dd) ldexp(k int) float64 {
	a = quick(a.h, a.l)
	_, e := math.Frexp(a.h)
	if a.h == 0 || e+k > -1020 {
		return math.Ldexp(a.h, k)
	}
	x := new(big.Float).SetPrec(300).SetFloat64(a.h)
	x.Add(x, new(big.Float).SetFloat64(a.l))
	x.SetMantExp(x, k)
	f, _ := x.Float64()
	return f
}

// ---------------------------------------------------------------- exp --

// expm is e^x as a * 2^k, for |x| up to about 750.
func expm(x dd) (a dd, k int) {
	n := math.RoundToEven(x.h * (4096 / math.Ln2))
	i := int(n)
	// r = x - n*ln2/4096: n's first product is exact, and so is what it
	// leaves.
	r := twoSum(x.h-float64(n*ln2Step[0]), x.l)
	r = r.add(twoProd(n, ln2Step[1]).neg()).add(twoProd(n, ln2Step[2]).neg())
	// e^r, |r| < 2^-13.
	r2 := r.mul(r)
	h := r.h
	p := float64(r2.h*h) * (1.0/6 + h*(1.0/24+h*(1.0/120+h*(1.0/720))))
	e := r.add(r2.scale(0.5)).addF(p)
	j, m := i&63, (i>>6)&63
	t := expHi[m].mul(expLo[j])
	return t.add(t.mul(e)), i >> 12
}

func Exp(x float64) float64 {
	switch {
	case x != x || x == 0:
		return 1 + x
	case x > 709.79:
		return math.Inf(1)
	case x < -745.14:
		return 0
	case math.Abs(x) < 0x1p-54:
		return 1
	}
	a, k := expm(dd{x, 0})
	return a.ldexp(k)
}

// expm1 is e^x - 1, precise for small x too; |x| at most 60.
func expm1(x dd) dd {
	if math.Abs(x.h) > 0x1p-6 {
		a, k := expm(x)
		return a.scale(math.Ldexp(1, k)).addF(-1)
	}
	// x + x²/2 + x³/6 + …
	h := x.h
	p := 1.0/720 + h*(1.0/5040+h*(1.0/40320+h*(1.0/362880+h*(1.0/3628800+h*(1.0/39916800+h*(1.0/479001600))))))
	q := inv120.add(twoProd(p, h))
	q = q.mul(x).add(inv24)
	q = q.mul(x).add(sixth)
	q = q.mul(x).addF(0.5)
	return x.add(x.mul(x).mul(q))
}

func Expm1(x float64) float64 {
	switch {
	case x != x || math.Abs(x) < 0x1p-54:
		return x
	case x > 709.79:
		return math.Inf(1)
	case x < -40:
		return -1
	case x > 60:
		a, k := expm(dd{x, 0})
		if k < 110 {
			a = a.addF(-math.Ldexp(1, -k))
		}
		return a.ldexp(k)
	}
	return expm1(dd{x, 0}).f()
}

func Sinh(x float64) float64 {
	a := math.Abs(x)
	var r float64
	switch {
	case x != x || a < 0x1p-27 || a > math.MaxFloat64:
		return x
	case a > 710.48:
		r = math.Inf(1)
	case a > 40:
		v, k := expm(dd{a, 0})
		r = v.ldexp(k - 1)
	default:
		e := expm1(dd{a, 0})
		r = e.add(e.div(e.addF(1))).scale(0.5).f()
	}
	return math.Copysign(r, x)
}

func Cosh(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x:
		return x
	case a < 0x1p-27:
		return 1
	case a > 710.48:
		return math.Inf(1)
	}
	v, k := expm(dd{a, 0})
	if a > 40 {
		return v.ldexp(k - 1)
	}
	v = v.scale(math.Ldexp(1, k))
	return v.add(dd{1, 0}.div(v)).scale(0.5).f()
}

func Tanh(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x || a < 0x1p-27:
		return x
	case a > 20:
		return math.Copysign(1, x)
	}
	e := expm1(dd{2 * a, 0})
	return math.Copysign(e.div(e.addF(2)).f(), x)
}

// ---------------------------------------------------------------- log --

// logParts is log(x) as e*ln2 + m, for x > 0 (normal).
func logParts(x dd) (e int, m dd) {
	f, e := math.Frexp(x.h) // f in [0.5, 1)
	if f < math.Sqrt2/2 {
		f, e = 2*f, e-1
	}
	l := math.Ldexp(x.l, -e)
	i := int(f*128) - 64
	c := invT[i]
	r := twoProd(f, c)
	if l != 0 {
		r = r.add(twoProd(l, c))
	}
	r = twoSum(r.h-1, r.l)
	m = logT[i]
	if j := math.RoundToEven(r.h * 8192); j != 0 {
		// (1 + r)/(1 + j/8192) - 1 = (r - j/8192)/(1 + j/8192)
		s := j / 8192
		r = r.addF(-s).div(dd{1 + s, 0})
		m = m.add(logT2[int(j)+160])
	}
	// log(1 + r), |r| < 2^-13.
	h := r.h
	r2 := r.mul(r)
	t := r2.mul(r).mul(third)
	p := float64(r2.h*r2.h) * (-1.0/4 + h*(1.0/5+h*(-1.0/6+h*(1.0/7+h*(-1.0/8)))))
	return e, m.add(r.add(r2.scale(-0.5)).add(t.addF(p)))
}

func logdd(x dd) dd {
	e, m := logParts(x)
	if e == 0 {
		return m
	}
	n := float64(e)
	return dd{n * ln2C[0], 0}.addF(n * ln2C[1]).add(twoProd(n, ln2C[2])).add(m)
}

// logArg sees to log's special values; x is a normal positive number
// times 2^-k otherwise.
func logArg(x float64) (r float64, k int, done bool) {
	switch {
	case x != x || x > math.MaxFloat64:
		return x, 0, true
	case x < 0:
		return math.NaN(), 0, true
	case x == 0:
		return math.Inf(-1), 0, true
	case x < 0x1p-1000:
		return x * 0x1p100, 100, false
	}
	return x, 0, false
}

func log(x float64) dd {
	v, k, _ := logArg(x)
	r := logdd(dd{v, 0})
	if k != 0 {
		r = r.add(dd{ln2C[0], 0}.addF(ln2C[1]).addF(ln2C[2]).mulF(-float64(k)))
	}
	return r
}

func Log(x float64) float64 {
	if r, _, done := logArg(x); done {
		return r
	}
	return log(x).f()
}

func Log10(x float64) float64 {
	if r, _, done := logArg(x); done {
		return r
	}
	return log(x).mul(invLn10).f()
}

func Log2(x float64) float64 {
	v, k, done := logArg(x)
	if done {
		return v
	}
	e, m := logParts(dd{v, 0})
	return m.mul(invLn2).add(dd{float64(e - k), 0}).f()
}

func Log1p(x float64) float64 {
	switch {
	case x != x || math.Abs(x) < 0x1p-54 || x > math.MaxFloat64:
		return x
	case x < -1:
		return math.NaN()
	case x == -1:
		return math.Inf(-1)
	}
	return logdd(twoSum(1, x)).f()
}

func Cbrt(x float64) float64 {
	if x != x || x == 0 || math.IsInf(x, 0) {
		return x
	}
	f, e := math.Frexp(x)
	for e%3 != 0 {
		f, e = f/2, e+1
	}
	y := math.Cbrt(f)
	r := twoProd(y, y).mulF(y).addF(-f)
	d := r.h / (3 * y * y)
	return math.Ldexp(twoSum(y, -d).addF(-d*d/y).f(), e/3)
}

// ------------------------------------------------------- trigonometry --

var twoOverPi = sync.OnceValue(func() *big.Int {
	n, _ := new(big.Int).SetString(piBig, 16)
	return n
})

// reduce is x as n*pi/256 + r, n modulo 512 (x finite).
func reduce(x float64) (n int, r dd) {
	if math.Abs(x) < math.Pi/512 {
		return 0, dd{x, 0}
	}
	if math.Abs(x) < 0x1p24 {
		k := math.RoundToEven(x * (256 / math.Pi))
		p, q := twoProd(k, piStep[0]), twoProd(k, piStep[1])
		s := twoSum(x-p.h, -p.l)
		t := twoSum(s.h, -q.h)
		c := twoSum(s.l, t.l)
		if math.Abs(t.h) > 0x1p-30 {
			u := twoSum(c.h, -q.l)
			return int(int64(k) & 511), quick(t.h, u.h).addF(u.l + c.l - float64(k*piStep[2]))
		}
	}
	// Exactly: x * 256/pi, of which only what's under 512 matters.
	f, e := math.Frexp(x)
	m := new(big.Int).SetInt64(int64(f * (1 << 53)))
	e -= 53
	m.Mul(m, twoOverPi()) // x * 2/pi = m * 2^(e-1300)
	sh := 1300 - e - 7    // x * 256/pi = m * 2^-sh
	k := new(big.Int).Add(m, new(big.Int).Lsh(big.NewInt(1), uint(sh-1)))
	k.Rsh(k, uint(sh))
	m.Sub(m, new(big.Int).Lsh(k, uint(sh)))
	b := new(big.Float).SetPrec(200).SetInt(m)
	b.SetMantExp(b, -sh)
	h, _ := b.Float64()
	l, _ := b.Sub(b, new(big.Float).SetFloat64(h)).Float64()
	return int(new(big.Int).And(k, big.NewInt(511)).Int64()), dd{h, l}.mul(dd{piStep[0], piStep[1]})
}

// quarter is sin(n*pi/256), n in [0, 512).
func quarter(n int) dd {
	if n >= 256 {
		return quarter(n - 256).neg()
	}
	if n > 128 {
		n = 256 - n
	}
	return sinT[n]
}

// sincos is the sine and cosine of n*pi/256 + r.
func sincos(n int, r dd) (s, c dd) {
	r2 := r.mul(r)
	h := r2.h
	// sin r = r - r³/6 + r⁵/120 - …, cos r = 1 - r²/2 + r⁴/24 - …
	p := r2.mul(inv120.addF(h * (-1.0/5040 + h*(1.0/362880+h*(-1.0/39916800)))))
	sr := r.add(r.mul(r2).mul(p.add(sixth.neg())))
	q := r2.mul(inv24.addF(h * (-1.0/720 + h*(1.0/40320+h*(-1.0/3628800)))))
	cr := r2.mul(q.addF(-0.5)) // (less 1)
	if n == 0 {
		return sr, cr.addF(1)
	}
	a, b := quarter(n), quarter((n+128)&511)
	return a.add(a.mul(cr)).add(b.mul(sr)), b.add(b.mul(cr)).add(a.mul(sr).neg())
}

func Sin(x float64) float64 {
	if math.Abs(x) < 0x1p-27 {
		return x
	} else if x-x != 0 {
		return math.NaN()
	}
	s, _ := sincos(reduce(x))
	return s.f()
}

func Cos(x float64) float64 {
	if x-x != 0 {
		return x - x
	}
	if math.Abs(x) < 0x1p-27 {
		return 1
	}
	_, c := sincos(reduce(x))
	return c.f()
}

func Tan(x float64) float64 {
	if math.Abs(x) < 0x1p-27 {
		return x
	} else if x-x != 0 {
		return math.NaN()
	}
	s, c := sincos(reduce(x))
	return s.div(c).f()
}

// atan is atan(y/x), for y >= 0 and x > 0.
func atan(y, x dd) dd {
	inv := y.h > x.h
	if inv {
		x, y = y, x
	}
	k := math.RoundToEven(y.h / x.h * 64)
	t := y
	if k != 0 {
		c := k / 64
		t, x = y.add(x.mulF(-c)), x.add(y.mulF(c))
	}
	t = t.div(x)
	t2 := t.mul(t)
	h := t2.h
	p := t2.mul(fifth.addF(h * (-1.0/7 + h*(1.0/9+h*(-1.0/11+h*(1.0/13+h*(-1.0/15)))))))
	r := t.add(t.mul(t2).mul(p.add(third.neg())))
	if k != 0 {
		r = r.add(atanT[int(k)])
	}
	if inv {
		return piHalf.add(r.neg())
	}
	return r
}

func Atan(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x || a < 0x1p-27:
		return x
	case a > 0x1p60:
		return math.Copysign(piHalf.h, x)
	}
	return math.Copysign(atan(dd{a, 0}, dd{1, 0}).f(), x)
}

func Atan2(y, x float64) float64 {
	if x != x || y != y || x == 0 || y == 0 || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return math.Atan2(y, x)
	}
	fy, ey := math.Frexp(math.Abs(y))
	fx, ex := math.Frexp(math.Abs(x))
	var r dd
	switch d := ey - ex; {
	case d > 110:
		r = piHalf
	case d < -110:
		if x < 0 {
			r = pi
			break
		}
		return y / x
	default:
		if d > 0 {
			fx = math.Ldexp(fx, -d)
		} else {
			fy = math.Ldexp(fy, d)
		}
		r = atan(dd{fy, 0}, dd{fx, 0})
		if x < 0 {
			r = pi.add(r.neg())
		}
	}
	return math.Copysign(r.f(), y)
}

func Asin(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x || a < 0x1p-27:
		return x
	case a > 1:
		return math.NaN()
	case a == 1:
		return math.Copysign(piHalf.h, x)
	}
	return math.Copysign(atan(dd{a, 0}, twoSum(1, -a).mul(twoSum(1, a)).sqrt()).f(), x)
}

func Acos(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x || a > 1:
		return math.NaN()
	case x == 1:
		return 0
	case x == -1:
		return pi.h
	case a < 0x1p-60:
		return piHalf.h
	}
	r := atan(twoSum(1, -a).mul(twoSum(1, a)).sqrt(), dd{a, 0})
	if x < 0 {
		r = pi.add(r.neg())
	}
	return r.f()
}

// ----------------------------------------------------- V8's formulas --

// (float64() keeps a product from being fused with the sum it's in, as
// ARM compilers do.)

func Acosh(x float64) float64 {
	switch {
	case x < 1:
		return math.NaN()
	case x != x || x > math.MaxFloat64:
		return x
	case x >= 0x1p28:
		return Log(x) + math.Ln2
	case x == 1:
		return 0
	case x > 2:
		return Log(float64(2*x) - 1/(x+math.Sqrt(float64(x*x)-1)))
	}
	t := x - 1
	return Log1p(t + math.Sqrt(float64(2*t)+float64(t*t)))
}

func Asinh(x float64) float64 {
	a := math.Abs(x)
	var w float64
	switch {
	case x != x || a < 0x1p-28 || a > math.MaxFloat64:
		return x
	case a > 0x1p28:
		w = Log(a) + math.Ln2
	case a > 2:
		w = Log(float64(2*a) + 1/(math.Sqrt(float64(x*x)+1)+a))
	default:
		t := float64(x * x)
		w = Log1p(a + t/(1+math.Sqrt(1+t)))
	}
	return math.Copysign(w, x)
}

func Atanh(x float64) float64 {
	a := math.Abs(x)
	switch {
	case x != x || a > 1:
		return math.NaN()
	case a == 1:
		return math.Copysign(math.Inf(1), x)
	case a < 0x1p-28:
		return x
	}
	var t float64
	if a < 0.5 {
		t = a + a
		t = 0.5 * Log1p(t+float64(t*a)/(1-a))
	} else {
		t = 0.5 * Log1p((a+a)/(1-a))
	}
	return math.Copysign(t, x)
}

// Hypot is the square root of the sum of the squares of vs.
func Hypot(vs ...float64) float64 {
	largest, nan := 0.0, false
	for _, v := range vs {
		if math.IsInf(v, 0) {
			return math.Inf(1)
		}
		nan = nan || v != v
		largest = max(largest, math.Abs(v))
	}
	if nan {
		return math.NaN()
	}
	if largest == 0 || len(vs) == 1 {
		return largest
	}
	sum, comp := 0.0, 0.0
	for _, v := range vs {
		n := math.Abs(v) / largest
		s := float64(n*n) - comp
		p := sum + s
		comp = (p - sum) - s
		sum = p
	}
	return math.Sqrt(sum) * largest
}
