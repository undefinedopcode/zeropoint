// Package temporal is the arithmetic of ECMAScript's Temporal: ISO dates
// and times, exact times and durations in nanoseconds, time zones,
// calendars, and their ISO 8601 / RFC 9557 strings. The script objects
// over it are interp's.
//
// Function names follow the specification's operations where there's one.
package temporal

import (
	"math"
	"math/big"
	"math/bits"
)

// Int is a 128-bit integer: a number of nanoseconds, as an exact time
// (since 1970) or a duration of up to 2**53 seconds. (Nothing here comes
// near its range.)
type Int struct {
	hi int64
	lo uint64
}

// I is n as an Int.
func I(n int64) Int { return Int{n >> 63, uint64(n)} }

func (a Int) Add(b Int) Int {
	lo, c := bits.Add64(a.lo, b.lo, 0)
	return Int{a.hi + b.hi + int64(c), lo}
}

func (a Int) Neg() Int {
	lo, c := bits.Sub64(0, a.lo, 0)
	return Int{-a.hi - int64(c), lo}
}

func (a Int) Sub(b Int) Int { return a.Add(b.Neg()) }

// Mul is a * n.
func (a Int) Mul(n int64) Int {
	neg := (a.hi < 0) != (n < 0)
	x := a.Abs()
	m := uint64(n)
	if n < 0 {
		m = -m
	}
	hi, lo := bits.Mul64(x.lo, m)
	r := Int{int64(hi + uint64(x.hi)*m), lo}
	if neg {
		return r.Neg()
	}
	return r
}

func (a Int) Sign() int {
	switch {
	case a.hi < 0:
		return -1
	case a.hi == 0 && a.lo == 0:
		return 0
	}
	return 1
}

func (a Int) Abs() Int {
	if a.hi < 0 {
		return a.Neg()
	}
	return a
}

func (a Int) Cmp(b Int) int {
	switch {
	case a.hi < b.hi || a.hi == b.hi && a.lo < b.lo:
		return -1
	case a == b:
		return 0
	}
	return 1
}

// QuoRem is a / b (b > 0) truncated, and what's left (of a's sign).
func (a Int) QuoRem(b Int) (q, r Int) {
	x := a.Abs()
	if b.hi == 0 {
		h, rem := bits.Div64(0, uint64(x.hi), b.lo)
		l, rem := bits.Div64(rem, x.lo, b.lo)
		q, r = Int{int64(h), l}, Int{0, rem}
	} else {
		bq, br := new(big.Int).QuoRem(x.Big(), b.Big(), new(big.Int))
		q, r = FromBig(bq), FromBig(br)
	}
	if a.hi < 0 {
		return q.Neg(), r.Neg()
	}
	return q, r
}

// FloorDiv is a / b (b > 0) towards minus infinity, and the remainder
// (not negative).
func (a Int) FloorDiv(b Int) (q, r Int) {
	q, r = a.QuoRem(b)
	if r.hi < 0 {
		return q.Sub(I(1)), r.Add(b)
	}
	return q, r
}

// Int64 is a, which must fit.
func (a Int) Int64() int64 { return int64(a.lo) }

// Big is a as a big.Int.
func (a Int) Big() *big.Int {
	x := a.Abs()
	b := new(big.Int).SetUint64(uint64(x.hi))
	b.Lsh(b, 64).Or(b, new(big.Int).SetUint64(x.lo))
	if a.hi < 0 {
		b.Neg(b)
	}
	return b
}

// FromBig is b, which must fit.
func FromBig(b *big.Int) Int {
	x := new(big.Int).Abs(b)
	lo := new(big.Int).And(x, new(big.Int).SetUint64(math.MaxUint64)).Uint64()
	r := Int{int64(x.Rsh(x, 64).Uint64()), lo}
	if b.Sign() < 0 {
		return r.Neg()
	}
	return r
}

// Float64 is the nearest number to a.
func (a Int) Float64() float64 {
	if a.hi == 0 && a.lo < 1<<53 {
		return float64(a.lo)
	}
	f, _ := new(big.Float).SetInt(a.Big()).Float64()
	return f
}

// FromFloat is f, an integer below 2**126.
func FromFloat(f float64) Int {
	if math.Abs(f) < 1<<62 {
		return I(int64(f))
	}
	b, _ := new(big.Float).SetFloat64(f).Int(nil)
	return FromBig(b)
}

// ratio is the nearest number to a / b.
func ratio(a, b *big.Int) float64 {
	f, _ := new(big.Rat).SetFrac(a, b).Float64()
	return f
}
